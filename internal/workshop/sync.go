package workshop

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"pzmodtools/internal/uilang"
)

const (
	publishedFileDetailsURL = "https://api.steampowered.com/ISteamRemoteStorage/GetPublishedFileDetails/v1/"
	onlineBatchSize         = 50
	onlineTimeout           = 12 * time.Second
	timestampSkewSeconds    = 60
)

// SyncStatus describes how local staging compares against Steam Workshop.
type SyncStatus string

const (
	SyncUnpublished  SyncStatus = "unpublished"
	SyncUpToDate     SyncStatus = "synced"
	SyncLikelySynced SyncStatus = "likely_synced"
	SyncOutOfSync    SyncStatus = "out_of_sync"
	SyncCacheStale   SyncStatus = "cache_stale"
	SyncUnverified   SyncStatus = "unverified"
)

// flexInt64 accepts either a JSON number or a quoted decimal string.
type flexInt64 int64

func (f *flexInt64) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		unq, err := strconv.Unquote(s)
		if err != nil {
			return err
		}
		unq = strings.TrimSpace(unq)
		if unq == "" {
			*f = 0
			return nil
		}
		v, err := strconv.ParseInt(unq, 10, 64)
		if err != nil {
			return err
		}
		*f = flexInt64(v)
		return nil
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return err
	}
	*f = flexInt64(v)
	return nil
}

// OnlineItemDetails holds public metadata returned by Steam's GetPublishedFileDetails API.
type OnlineItemDetails struct {
	PublishedFileID string   `json:"publishedFileId"`
	Result          int      `json:"result"`
	Title           string   `json:"title"`
	Description     string   `json:"description"`
	TimeCreated     int64    `json:"timeCreated"`
	TimeUpdated     int64    `json:"timeUpdated"`
	FileSize        int64    `json:"fileSize"`
	Visibility      int      `json:"visibility"`
	Tags            []string `json:"tags"`
}

// OnlineFetcher fetches Workshop metadata for a list of PublishedFileIds.
type OnlineFetcher func(ctx context.Context, ids []string) (map[string]*OnlineItemDetails, error)

// ACFItemMeta holds installed workshop item metadata parsed from appworkshop_108600.acf.
type ACFItemMeta struct {
	Size        int64  `json:"size"`
	TimeUpdated int64  `json:"timeUpdated"`
	Manifest    string `json:"manifest"`
}

// SyncOptions configures online-vs-local Workshop version checking.
type SyncOptions struct {
	GameDir          string
	SteamWorkshopDir string
	SkipOnline       bool
	OnlineFetcher    OnlineFetcher
	Filter           FilterOptions
}

// SyncReport describes the comparison between a local Workshop folder, local Steam cache, and Steam Web API.
type SyncReport struct {
	FolderName         string     `json:"folderName"`
	WorkshopID         string     `json:"workshopId"`
	Status             SyncStatus `json:"status"`
	Summary            string     `json:"summary"`
	HasOnline          bool       `json:"hasOnline"`
	OnlineError        string     `json:"onlineError,omitempty"`
	OnlinePrivate      bool       `json:"onlinePrivate,omitempty"`
	OnlineTitle        string     `json:"onlineTitle,omitempty"`
	OnlineTimeUpdated  int64      `json:"onlineTimeUpdated,omitempty"`
	OnlineFileSize     int64      `json:"onlineFileSize,omitempty"`
	OnlineTags         []string   `json:"onlineTags,omitempty"`
	HasLocalCache      bool       `json:"hasLocalCache"`
	LocalCacheDir      string     `json:"localCacheDir,omitempty"`
	CacheTimeUpdated   int64      `json:"cacheTimeUpdated,omitempty"`
	CacheStale         bool       `json:"cacheStale"`
	LocalFileCount     int        `json:"localFileCount"`
	SteamFileCount     int        `json:"steamFileCount"`
	LocalLatestModTime int64      `json:"localLatestModTime,omitempty"`
	AddedFiles         []string   `json:"addedFiles"`
	ModifiedFiles      []string   `json:"modifiedFiles"`
	DeletedFiles       []string   `json:"deletedFiles"`
	TitleChanged       bool       `json:"titleChanged"`
	DescriptionChanged bool       `json:"descriptionChanged"`
	TagsChanged        bool       `json:"tagsChanged"`
	PreviewNewerHint   bool       `json:"previewNewerHint"`
	CheckedAt          int64      `json:"checkedAt"`
}

// ChangedFileCount returns the total number of added, modified, and deleted files.
func (r *SyncReport) ChangedFileCount() int {
	if r == nil {
		return 0
	}
	return len(r.AddedFiles) + len(r.ModifiedFiles) + len(r.DeletedFiles)
}

// HasMetadataDiff reports whether title, description, or tags differ from online.
func (r *SyncReport) HasMetadataDiff() bool {
	if r == nil {
		return false
	}
	return r.TitleChanged || r.DescriptionChanged || r.TagsChanged
}

// FetchOnlineDetails queries Steam's public GetPublishedFileDetails Web API.
func FetchOnlineDetails(ctx context.Context, ids []string) (map[string]*OnlineItemDetails, error) {
	return fetchOnlineDetailsFromURL(ctx, publishedFileDetailsURL, nil, ids)
}

func fetchOnlineDetailsFromURL(ctx context.Context, endpoint string, client *http.Client, ids []string) (map[string]*OnlineItemDetails, error) {
	unique := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if !IsValidSteamID(id) {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}

	out := make(map[string]*OnlineItemDetails, len(unique))
	if len(unique) == 0 {
		return out, nil
	}

	if client == nil {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.Proxy = systemProxyURL
		client = &http.Client{
			Timeout:   onlineTimeout,
			Transport: transport,
		}
	}

	type apiTag struct {
		Tag string `json:"tag"`
	}
	type apiItem struct {
		PublishedFileID string    `json:"publishedfileid"`
		Result          int       `json:"result"`
		Title           string    `json:"title"`
		Description     string    `json:"description"`
		TimeCreated     flexInt64 `json:"time_created"`
		TimeUpdated     flexInt64 `json:"time_updated"`
		FileSize        flexInt64 `json:"file_size"`
		Visibility      flexInt64 `json:"visibility"`
		Tags            []apiTag  `json:"tags"`
	}
	type apiResp struct {
		Response struct {
			PublishedFileDetails []apiItem `json:"publishedfiledetails"`
		} `json:"response"`
	}

	for start := 0; start < len(unique); start += onlineBatchSize {
		end := start + onlineBatchSize
		if end > len(unique) {
			end = len(unique)
		}
		batch := unique[start:end]

		form := url.Values{}
		form.Set("itemcount", strconv.Itoa(len(batch)))
		for i, id := range batch {
			form.Set(fmt.Sprintf("publishedfileids[%d]", i), id)
		}

		reqCtx := ctx
		var cancel context.CancelFunc
		if _, hasDeadline := ctx.Deadline(); !hasDeadline {
			reqCtx, cancel = context.WithTimeout(ctx, onlineTimeout)
		}
		req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
		if err != nil {
			if cancel != nil {
				cancel()
			}
			return out, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		resp, err := client.Do(req)
		if err != nil {
			if cancel != nil {
				cancel()
			}
			return out, err
		}
		body, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if cancel != nil {
			cancel()
		}
		if readErr != nil {
			return out, readErr
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return out, fmt.Errorf("Steam Web API returned HTTP %d", resp.StatusCode)
		}

		var parsed apiResp
		if err := json.Unmarshal(body, &parsed); err != nil {
			return out, fmt.Errorf("decode Steam Web API response: %w", err)
		}
		for _, item := range parsed.Response.PublishedFileDetails {
			tags := make([]string, 0, len(item.Tags))
			for _, t := range item.Tags {
				if v := strings.TrimSpace(t.Tag); v != "" {
					tags = append(tags, v)
				}
			}
			out[strings.TrimSpace(item.PublishedFileID)] = &OnlineItemDetails{
				PublishedFileID: strings.TrimSpace(item.PublishedFileID),
				Result:          item.Result,
				Title:           item.Title,
				Description:     item.Description,
				TimeCreated:     int64(item.TimeCreated),
				TimeUpdated:     int64(item.TimeUpdated),
				FileSize:        int64(item.FileSize),
				Visibility:      int(item.Visibility),
				Tags:            tags,
			}
		}
	}
	return out, nil
}

// ParseAppWorkshopACF parses "WorkshopItemsInstalled" entries from appworkshop_108600.acf.
func ParseAppWorkshopACF(acfPath string) (map[string]ACFItemMeta, error) {
	f, err := os.Open(acfPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	items := make(map[string]ACFItemMeta)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 16*1024), 1024*1024)

	depth := 0
	inInstalled := false
	installedDepth := 0
	currentID := ""
	currentDepth := 0
	pendingKey := ""

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		if line == "{" {
			depth++
			if !inInstalled && pendingKey == "WorkshopItemsInstalled" && depth == 2 {
				inInstalled = true
				installedDepth = depth
			} else if inInstalled && currentID == "" && depth == installedDepth+1 && IsValidSteamID(pendingKey) {
				currentID = pendingKey
				currentDepth = depth
			}
			pendingKey = ""
			continue
		}
		if line == "}" {
			if currentID != "" && depth == currentDepth {
				currentID = ""
				currentDepth = 0
			} else if inInstalled && depth == installedDepth {
				inInstalled = false
				installedDepth = 0
			}
			if depth > 0 {
				depth--
			}
			pendingKey = ""
			continue
		}

		tokens := parseVDFQuotedTokens(line)
		if len(tokens) == 1 {
			pendingKey = tokens[0]
			continue
		}
		if len(tokens) >= 2 && currentID != "" {
			meta := items[currentID]
			switch strings.ToLower(tokens[0]) {
			case "size":
				if v, err := strconv.ParseInt(tokens[1], 10, 64); err == nil {
					meta.Size = v
				}
			case "timeupdated":
				if v, err := strconv.ParseInt(tokens[1], 10, 64); err == nil {
					meta.TimeUpdated = v
				}
			case "manifest":
				meta.Manifest = tokens[1]
			}
			items[currentID] = meta
		}
	}
	return items, sc.Err()
}

func parseVDFQuotedTokens(line string) []string {
	var out []string
	i := 0
	for i < len(line) {
		for i < len(line) && line[i] != '"' {
			i++
		}
		if i >= len(line) {
			break
		}
		i++ // skip opening quote
		var b strings.Builder
		for i < len(line) && line[i] != '"' {
			if line[i] == '\\' && i+1 < len(line) {
				i++
			}
			b.WriteByte(line[i])
			i++
		}
		if i < len(line) {
			i++ // skip closing quote
		}
		out = append(out, b.String())
	}
	return out
}

// CheckSync checks a single Workshop item against Steam Web API and local Steam cache.
func CheckSync(ctx context.Context, item *Item, opts SyncOptions) *SyncReport {
	if item == nil {
		return nil
	}
	res := CheckSyncBatch(ctx, []*Item{item}, opts)
	return res[item.FolderPath]
}

// CheckSyncBatch checks multiple Workshop items with one batched Web API request and one ACF parse.
func CheckSyncBatch(ctx context.Context, items []*Item, opts SyncOptions) map[string]*SyncReport {
	reports := make(map[string]*SyncReport, len(items))
	if len(items) == 0 {
		return reports
	}

	steamWSDir := strings.TrimSpace(opts.SteamWorkshopDir)
	if steamWSDir == "" {
		gameDir := strings.TrimSpace(opts.GameDir)
		if gameDir == "" {
			gameDir = DetectGameDir()
		}
		steamWSDir = DetectSteamWorkshopDir(gameDir)
	}

	var acfItems map[string]ACFItemMeta
	if steamWSDir != "" {
		acfPath := filepath.Join(steamWSDir, fmt.Sprintf("appworkshop_%d.acf", AppID))
		if parsed, err := ParseAppWorkshopACF(acfPath); err == nil {
			acfItems = parsed
		}
	}

	var ids []string
	for _, it := range items {
		if it != nil && IsValidSteamID(it.ID) {
			ids = append(ids, strings.TrimSpace(it.ID))
		}
	}

	var onlineMap map[string]*OnlineItemDetails
	var onlineErrMsg string
	if !opts.SkipOnline && len(ids) > 0 {
		fetcher := opts.OnlineFetcher
		if fetcher == nil {
			fetcher = FetchOnlineDetails
		}
		fetched, err := fetcher(ctx, ids)
		if err != nil {
			onlineErrMsg = err.Error()
		}
		onlineMap = fetched
	}

	now := time.Now().Unix()
	for _, it := range items {
		if it == nil {
			continue
		}
		rep := buildSyncReport(it, steamWSDir, acfItems, onlineMap, onlineErrMsg, opts.Filter, now)
		reports[it.FolderPath] = rep
	}
	return reports
}

func buildSyncReport(it *Item, steamWSDir string, acfItems map[string]ACFItemMeta, onlineMap map[string]*OnlineItemDetails, onlineErrMsg string, filterOpts FilterOptions, checkedAt int64) *SyncReport {
	rep := &SyncReport{
		FolderName:    it.FolderName,
		WorkshopID:    strings.TrimSpace(it.ID),
		AddedFiles:    []string{},
		ModifiedFiles: []string{},
		DeletedFiles:  []string{},
		CheckedAt:     checkedAt,
	}

	if rep.WorkshopID == "" {
		rep.Status = SyncUnpublished
		rep.Summary = rep.FormatSummary(uilang.Current())
		return rep
	}

	// Ensure ModIDs and MapFolders are populated so SubmitDescription matches Steam accurately.
	itemCopy := *it
	if len(itemCopy.ModIDs) == 0 && len(itemCopy.MapFolders) == 0 {
		val := ValidateWithFilter(&itemCopy, filterOpts)
		itemCopy.ModIDs = val.ModIDs
		itemCopy.MapFolders = val.MapFolders
	}

	if onlineErrMsg != "" {
		rep.OnlineError = onlineErrMsg
	}

	if onlineMap != nil {
		if d, ok := onlineMap[rep.WorkshopID]; ok && d != nil {
			if d.Result == 1 {
				rep.HasOnline = true
				rep.OnlineTitle = d.Title
				rep.OnlineTimeUpdated = d.TimeUpdated
				rep.OnlineFileSize = d.FileSize
				rep.OnlineTags = append([]string(nil), d.Tags...)

				rep.TitleChanged = strings.TrimSpace(itemCopy.Title) != strings.TrimSpace(d.Title)
				rep.DescriptionChanged = normalizeDescForCompare(itemCopy.SubmitDescription()) != normalizeDescForCompare(d.Description)
				rep.TagsChanged = !equalTagSetsFold(itemCopy.Tags, d.Tags)
			} else if d.Result == 9 || d.Result == 15 || d.Result == 21 {
				// Private / not found / access denied in public Web API.
				rep.OnlinePrivate = true
			}
		}
	}

	// Hash local staging Contents directory with the same filter used for uploads.
	localFilter, _ := NewContentFilter(&itemCopy, filterOpts)
	localHashes, localLatest, err := hashDirectory(itemCopy.ContentFolder(), localFilter)
	if err == nil {
		rep.LocalFileCount = len(localHashes)
		rep.LocalLatestModTime = localLatest
	}

	// Check preview.png mtime hint against online timestamp.
	if rep.HasOnline && rep.OnlineTimeUpdated > 0 {
		if info, err := os.Stat(itemCopy.PreviewImage()); err == nil && !info.IsDir() {
			if info.ModTime().Unix() > rep.OnlineTimeUpdated+timestampSkewSeconds {
				rep.PreviewNewerHint = true
			}
		}
	}

	// Compare against local Steam downloaded workshop cache if present.
	var cacheHashErr error
	if steamWSDir != "" {
		cacheDir := filepath.Join(steamWSDir, "content", strconv.FormatUint(uint64(AppID), 10), rep.WorkshopID)
		if dirExists(cacheDir) {
			rep.HasLocalCache = true
			rep.LocalCacheDir = cacheDir
			if acfItems != nil {
				if meta, ok := acfItems[rep.WorkshopID]; ok {
					rep.CacheTimeUpdated = meta.TimeUpdated
				}
			}
			steamHashes, _, err := hashDirectory(cacheDir, nil)
			if err == nil {
				rep.SteamFileCount = len(steamHashes)
				added, modified, deleted := diffFileHashes(localHashes, steamHashes)
				rep.AddedFiles = added
				rep.ModifiedFiles = modified
				rep.DeletedFiles = deleted
			} else {
				cacheHashErr = err
				rep.HasLocalCache = false
			}
		}
	}

	if cacheHashErr != nil {
		msg := uilang.Pick("缓存读取失败: ", "Failed to read cache: ") + cacheHashErr.Error()
		if rep.OnlineError != "" {
			rep.OnlineError += "; " + msg
		} else {
			rep.OnlineError = msg
		}
	}

	if rep.HasOnline && rep.HasLocalCache && rep.OnlineTimeUpdated > 0 && rep.CacheTimeUpdated > 0 {
		rep.CacheStale = rep.OnlineTimeUpdated > rep.CacheTimeUpdated+timestampSkewSeconds
	}

	// Determine final sync status and summary.
	metaDiff := rep.HasMetadataDiff()
	fileDiffCount := rep.ChangedFileCount()

	switch {
	case rep.CacheStale:
		rep.Status = SyncCacheStale
	case rep.HasLocalCache:
		if fileDiffCount > 0 || metaDiff {
			rep.Status = SyncOutOfSync
		} else {
			rep.Status = SyncUpToDate
		}
	case rep.HasOnline:
		localNewer := rep.OnlineTimeUpdated > 0 && rep.LocalLatestModTime > rep.OnlineTimeUpdated+timestampSkewSeconds
		if metaDiff || localNewer {
			rep.Status = SyncOutOfSync
		} else {
			rep.Status = SyncLikelySynced
		}
	default:
		rep.Status = SyncUnverified
	}
	rep.Summary = rep.FormatSummary(uilang.Current())
	return rep
}

// FormatSummary renders a localized human-readable summary from structured SyncReport fields.
func (r *SyncReport) FormatSummary(lang uilang.Lang) string {
	if r == nil {
		return ""
	}
	pick := func(zh, en string) string { return uilang.PickFor(lang, zh, en) }

	switch r.Status {
	case SyncUnpublished:
		return pick("尚未绑定 Workshop ID（首次发布将创建新物品）", "No Workshop ID assigned (first upload creates a new item)")
	case SyncCacheStale:
		return pick(
			"本地 Steam 订阅缓存落后于工坊最新版本，请等待 Steam 更新后重新核对",
			"Local Steam subscription cache is older than the online Workshop item; wait for Steam to update and recheck",
		)
	case SyncUpToDate:
		if r.PreviewNewerHint {
			return pick(
				"文件内容与本地 Steam 缓存一致，但 preview.png 修改时间晚于工坊",
				"Files match local Steam cache, but preview.png is newer than the online Workshop item",
			)
		}
		if r.HasOnline {
			return pick(
				"与 Steam 工坊及本地缓存一致（无未推送改动）",
				"In sync with Steam Workshop and local cache (no unpushed changes)",
			)
		}
		s := pick("文件内容与本地 Steam 缓存一致", "Files match local Steam cache")
		if r.OnlinePrivate {
			s += pick(
				"（工坊为私密/不可公开查询，未比对在线元数据）",
				" (item is private/unlisted via public Web API; online metadata not compared)",
			)
		}
		return s
	case SyncLikelySynced:
		return pick(
			"未订阅到本地缓存；标题/简介/标签及本地修改时间与工坊一致",
			"No local Steam cache found; title/description/tags and local mtimes match online Workshop",
		)
	case SyncOutOfSync:
		if r.HasLocalCache {
			return buildDiffSummaryFor(r, lang)
		}
		localNewer := r.HasOnline && r.OnlineTimeUpdated > 0 && r.LocalLatestModTime > r.OnlineTimeUpdated+timestampSkewSeconds
		return buildNoCacheDiffSummaryFor(r, localNewer, lang)
	case SyncUnverified:
		switch {
		case r.OnlinePrivate:
			return pick(
				"工坊物品为私密/仅好友/不可公开访问，且本机无订阅缓存",
				"Workshop item is private/friends-only/inaccessible via public Web API and not cached locally",
			)
		case r.OnlineError != "":
			return pick(
				"无法连接 Steam Web API，且本机无订阅缓存",
				"Unable to reach Steam Web API and no local Steam cache found",
			)
		default:
			return pick(
				"未找到在线数据或本机 Steam 订阅缓存",
				"No online Workshop data or local Steam subscription cache found",
			)
		}
	default:
		return r.Summary
	}
}

func buildDiffSummaryFor(rep *SyncReport, lang uilang.Lang) string {
	pick := func(zh, en string) string { return uilang.PickFor(lang, zh, en) }
	var parts []string
	if n := len(rep.AddedFiles); n > 0 {
		parts = append(parts, pick(fmt.Sprintf("新增 %d", n), fmt.Sprintf("added %d", n)))
	}
	if n := len(rep.ModifiedFiles); n > 0 {
		parts = append(parts, pick(fmt.Sprintf("修改 %d", n), fmt.Sprintf("modified %d", n)))
	}
	if n := len(rep.DeletedFiles); n > 0 {
		parts = append(parts, pick(fmt.Sprintf("删除 %d", n), fmt.Sprintf("deleted %d", n)))
	}
	var sections []string
	if len(parts) > 0 {
		sections = append(sections, pick(
			"文件变更（"+strings.Join(parts, "、")+"）",
			"files ("+strings.Join(parts, ", ")+")",
		))
	}
	var metaParts []string
	if rep.TitleChanged {
		metaParts = append(metaParts, pick("标题", "title"))
	}
	if rep.DescriptionChanged {
		metaParts = append(metaParts, pick("简介", "description"))
	}
	if rep.TagsChanged {
		metaParts = append(metaParts, pick("标签", "tags"))
	}
	if len(metaParts) > 0 {
		sections = append(sections, pick(
			"元数据变更（"+strings.Join(metaParts, "、")+"）",
			"metadata ("+strings.Join(metaParts, ", ")+")",
		))
	}
	return pick("有未推送改动：", "Unpushed changes: ") + strings.Join(sections, pick("；", "; "))
}

func buildNoCacheDiffSummaryFor(rep *SyncReport, localNewer bool, lang uilang.Lang) string {
	pick := func(zh, en string) string { return uilang.PickFor(lang, zh, en) }
	var sections []string
	if localNewer {
		sections = append(sections, pick(
			"本地文件内容修改时间晚于工坊更新时间（建议订阅以精确哈希比对）",
			"local files are newer than online Workshop update time (subscribe for exact SHA-256 diff)",
		))
	}
	var metaParts []string
	if rep.TitleChanged {
		metaParts = append(metaParts, pick("标题", "title"))
	}
	if rep.DescriptionChanged {
		metaParts = append(metaParts, pick("简介", "description"))
	}
	if rep.TagsChanged {
		metaParts = append(metaParts, pick("标签", "tags"))
	}
	if len(metaParts) > 0 {
		sections = append(sections, pick(
			"元数据变更（"+strings.Join(metaParts, "、")+"）",
			"metadata ("+strings.Join(metaParts, ", ")+")",
		))
	}
	return pick("可能有未推送改动：", "Possible unpushed changes: ") + strings.Join(sections, pick("；", "; "))
}

type hashedFile struct {
	displayPath string
	sha256Hex   string
}

func hashDirectory(root string, cf *ContentFilter) (map[string]hashedFile, int64, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, 0, err
	}
	if !info.IsDir() {
		return nil, 0, fmt.Errorf("%s is not a directory", root)
	}

	out := make(map[string]hashedFile)
	var latest int64
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		slashRel := filepath.ToSlash(rel)
		if slashRel == "." {
			return nil
		}
		if d.IsDir() {
			if cf != nil && cf.Enabled() && !cf.ShouldInclude(slashRel, true) && !cf.HasNegationUnder(slashRel) {
				return filepath.SkipDir
			}
			return nil
		}
		if cf != nil && cf.Enabled() && !cf.ShouldInclude(slashRel, false) {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			if mt := fi.ModTime().Unix(); mt > latest {
				latest = mt
			}
		}
		sum, err := sha256File(path)
		if err != nil {
			return err
		}
		key := strings.ToLower(slashRel)
		out[key] = hashedFile{
			displayPath: slashRel,
			sha256Hex:   sum,
		}
		return nil
	})
	return out, latest, err
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func diffFileHashes(localFiles, steamFiles map[string]hashedFile) (added, modified, deleted []string) {
	added = []string{}
	modified = []string{}
	deleted = []string{}

	for key, lf := range localFiles {
		sf, exists := steamFiles[key]
		if !exists {
			added = append(added, lf.displayPath)
		} else if lf.sha256Hex != sf.sha256Hex {
			modified = append(modified, lf.displayPath)
		}
	}
	for key, sf := range steamFiles {
		if _, exists := localFiles[key]; !exists {
			deleted = append(deleted, sf.displayPath)
		}
	}
	sort.Strings(added)
	sort.Strings(modified)
	sort.Strings(deleted)
	return added, modified, deleted
}

func normalizeDescForCompare(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t")
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func equalTagSetsFold(a, b []string) bool {
	sa := make(map[string]struct{}, len(a))
	for _, t := range a {
		if v := strings.ToLower(strings.TrimSpace(t)); v != "" {
			sa[v] = struct{}{}
		}
	}
	sb := make(map[string]struct{}, len(b))
	for _, t := range b {
		if v := strings.ToLower(strings.TrimSpace(t)); v != "" {
			sb[v] = struct{}{}
		}
	}
	if len(sa) != len(sb) {
		return false
	}
	for k := range sa {
		if _, ok := sb[k]; !ok {
			return false
		}
	}
	return true
}
