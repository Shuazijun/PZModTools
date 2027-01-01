package gui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"pzmodtools/internal/steamugc"
	"pzmodtools/internal/workshop"

	"github.com/vivaui/viva/ui"
	uimarkdown "github.com/vivaui/viva/ui/markdown"
	"github.com/vivaui/viva/window"
)

// Options configures the desktop GUI runner.
type Options struct {
	WorkshopDir      string
	GameDir          string
	SteamDLL         string
	SteamWorkshopDir string
	OnlineFetcher    workshop.OnlineFetcher
	AutoSync         bool
	OpenPublisher    func(dllPath string) (steamugc.Publisher, error)
}

type uploadSnapshot struct {
	active    bool
	done      bool
	status    string
	processed uint64
	total     uint64
	newID     string
	resultURL string
	errMsg    string
	needsEULA bool
}

type syncSnapshot struct {
	reports map[string]*workshop.SyncReport
	manual  bool
}

type sidebarSyncInfo struct {
	status workshop.SyncStatus
	sub    string
}

type syncDiffLine struct {
	text string
	kind byte // '+', '~', '-'
}

// Model owns all GUI state on the window thread.
type Model struct {
	workshopDir      string
	gameDir          string
	steamDLL         string
	steamWorkshopDir string
	onlineFetcher    workshop.OnlineFetcher
	autoSync         bool
	allowedTags      []string
	openPublisher    func(dllPath string) (steamugc.Publisher, error)

	items              []*workshop.Item
	reports            map[string]*workshop.ValidationReport
	syncReports        map[string]*workshop.SyncReport
	selectedIdx        int
	searchQuery        string
	darkMode           bool
	lastDark           bool
	theme              ui.Theme
	page               *ui.Page
	invalidator        window.Invalidator
	initialSyncStarted bool

	// Editable fields for the selected mod
	editID            string
	editTitle         string
	editDesc          string
	editVisibilityIdx int
	editTags          []bool
	editChangeNote    string
	dirty             bool
	loadedFolder      string
	cachedPreviewDesc string
	cachedIssueLines  []string
	previewMD         uimarkdown.State
	previewShowRaw    bool

	// Multi-language Workshop metadata (workshop_i18n.json)
	steamLangCodes    []string
	editDefaultLang   string
	editActiveLang    string // "" = primary workshop.txt
	editTranslations  map[string]workshop.LocalizedText
	editLangTitle     string
	editLangDesc      string
	editAddLang       string
	i18nDirty         bool
	cachedExtraLangs  []string
	cachedLangSummary string

	// Cached sync display strings (rebuilt off the paint hot path)
	cachedSidebarSync  map[string]sidebarSyncInfo
	cachedSyncStatus   workshop.SyncStatus
	cachedSyncBadge    string
	cachedSyncSummary  string
	cachedSyncMeta     string
	cachedSyncMetaDiff string
	cachedSyncDiffs    []syncDiffLine
	cachedSyncMoreText string
	cachedSyncNote     string
	cachedSyncHasData  bool

	// Content filter (.workshopignore) state and cached preview strings
	filterEnabled       bool
	editIgnoreText      string
	ignoreDirty         bool
	cachedFilterBadge   string
	cachedFilterSummary string
	cachedExcludedLines []string
	cachedExcludedMore  string
	cachedExcludedCount int

	// Modal states
	showNewModal bool
	newFolder    string
	newModID     string
	newTitle     string
	newAuthor    string
	newVersion   string
	newDesc      string

	showPreviewModal bool
	previewSrcPath   string

	showConfirmModal bool

	// Active upload state mirrored onto the window thread in OnWake
	uploading       bool
	uploadStatus    string
	uploadProcessed uint64
	uploadTotal     uint64
	lastUploadURL   string
	lastUploadErr   string

	// Active sync state
	syncing bool

	// Background synchronization
	mu          sync.Mutex
	pending     *uploadSnapshot
	pendingSync *syncSnapshot

	toaster ui.Toaster
}

var visLabels = []string{"public", "friendsOnly", "private", "unlisted"}

func visLabel(v string) string {
	switch v {
	case "public":
		return "公开 (public)"
	case "friendsOnly":
		return "仅好友 (friendsOnly)"
	case "private":
		return "私密 (private)"
	case "unlisted":
		return "隐藏 (unlisted)"
	default:
		return v
	}
}

// NewModel initializes the GUI model and scans workshopDir.
func NewModel(opts Options) *Model {
	wsDir := strings.TrimSpace(opts.WorkshopDir)
	if wsDir == "" {
		wsDir = workshop.DefaultWorkshopDir()
	}
	gameDir := strings.TrimSpace(opts.GameDir)
	if gameDir == "" {
		gameDir = workshop.DetectGameDir()
	}
	openPub := opts.OpenPublisher
	if openPub == nil {
		openPub = steamugc.OpenClient
	}

	m := &Model{
		workshopDir:       wsDir,
		gameDir:           gameDir,
		steamDLL:          opts.SteamDLL,
		steamWorkshopDir:  strings.TrimSpace(opts.SteamWorkshopDir),
		onlineFetcher:     opts.OnlineFetcher,
		autoSync:          opts.AutoSync,
		allowedTags:       workshop.LoadAllowedTags(gameDir),
		openPublisher:     openPub,
		reports:           make(map[string]*workshop.ValidationReport),
		syncReports:       make(map[string]*workshop.SyncReport),
		cachedSidebarSync: make(map[string]sidebarSyncInfo),
		selectedIdx:       -1,
		theme:             ui.LightTheme(),
		newVersion:        "42.0.0",
		filterEnabled:     true,
		steamLangCodes:    workshop.SteamLanguageCodes(),
		editDefaultLang:   "english",
		editAddLang:       "schinese",
		editTranslations:  map[string]workshop.LocalizedText{},
		previewMD: uimarkdown.State{
			AutoHeight: true,
			Style:      uimarkdown.Style{Size: 13, LineHeight: 20},
		},
	}
	m.editTags = make([]bool, len(m.allowedTags))
	m.refresh("")
	return m
}

// SetInvalidator attaches the window/driver invalidator used to wake OnWake on upload progress.
func (m *Model) SetInvalidator(inv window.Invalidator) {
	m.invalidator = inv
}

func (m *Model) refresh(selectFolder string) {
	items, err := workshop.ScanWorkshopDir(m.workshopDir)
	if err != nil {
		m.toaster.Show("扫描失败", err.Error(), ui.ToastError)
		return
	}
	m.items = items
	clear(m.reports)
	filterOpts := m.currentFilterOptions()
	for _, it := range items {
		m.reports[it.FolderPath] = workshop.ValidateWithFilter(it, filterOpts)
	}

	target := selectFolder
	if target == "" {
		target = m.loadedFolder
	}
	idx := -1
	if target != "" {
		for i, it := range m.items {
			if it.FolderName == target || it.FolderPath == target {
				idx = i
				break
			}
		}
	}
	if idx < 0 && len(m.items) > 0 {
		idx = 0
	}
	m.selectIndex(idx, true)
	m.rebuildSidebarSyncCache()
}

func (m *Model) selectIndex(idx int, force bool) {
	if idx < 0 || idx >= len(m.items) {
		m.selectedIdx = -1
		m.loadedFolder = ""
		m.editID = ""
		m.editTitle = ""
		m.editDesc = ""
		m.editVisibilityIdx = 0
		for i := range m.editTags {
			m.editTags[i] = false
		}
		m.cachedPreviewDesc = ""
		m.cachedIssueLines = nil
		m.previewMD.Document = nil
		m.previewMD.Relayout()
		m.editDefaultLang = "english"
		m.editActiveLang = ""
		m.editTranslations = map[string]workshop.LocalizedText{}
		m.editLangTitle = ""
		m.editLangDesc = ""
		m.editAddLang = "schinese"
		m.i18nDirty = false
		m.cachedExtraLangs = nil
		m.cachedLangSummary = ""
		m.editIgnoreText = ""
		m.ignoreDirty = false
		m.cachedFilterBadge = ""
		m.cachedFilterSummary = ""
		m.cachedExcludedLines = nil
		m.cachedExcludedMore = ""
		m.cachedExcludedCount = 0
		m.dirty = false
		return
	}
	it := m.items[idx]
	if !force && m.selectedIdx == idx && m.loadedFolder == it.FolderPath {
		return
	}
	m.selectedIdx = idx
	m.loadedFolder = it.FolderPath
	m.editID = it.ID
	m.editTitle = it.Title
	m.editDesc = it.Description
	m.editVisibilityIdx = workshop.VisibilityToInt(it.Visibility)
	for i := range m.editTags {
		m.editTags[i] = false
	}
	for _, tag := range it.Tags {
		for i, allowed := range m.allowedTags {
			if strings.EqualFold(tag, allowed) {
				m.editTags[i] = true
				break
			}
		}
	}
	m.dirty = false
	if i18n, _, err := workshop.ReadWorkshopI18n(it.FolderPath); err == nil && i18n != nil {
		m.editDefaultLang = i18n.DefaultLanguage
		m.editTranslations = i18n.Translations
	} else {
		m.editDefaultLang = "english"
		m.editTranslations = map[string]workshop.LocalizedText{}
	}
	m.editActiveLang = ""
	m.editLangTitle = ""
	m.editLangDesc = ""
	if m.editDefaultLang == "schinese" {
		m.editAddLang = "english"
	} else {
		m.editAddLang = "schinese"
	}
	m.i18nDirty = false
	if txt, _, err := workshop.ReadModWorkshopIgnore(it.FolderPath); err == nil {
		m.editIgnoreText = txt
	} else {
		m.editIgnoreText = ""
	}
	m.ignoreDirty = false
	m.lastUploadURL = it.WorkshopURL()
	m.lastUploadErr = ""
	m.rebuildDerivedCache()
}

func (m *Model) selectedItem() *workshop.Item {
	if m.selectedIdx < 0 || m.selectedIdx >= len(m.items) {
		return nil
	}
	return m.items[m.selectedIdx]
}

func (m *Model) selectedReport() *workshop.ValidationReport {
	it := m.selectedItem()
	if it == nil {
		return nil
	}
	return m.reports[it.FolderPath]
}

func (m *Model) selectedTags() []string {
	var out []string
	for i, on := range m.editTags {
		if on {
			out = append(out, m.allowedTags[i])
		}
	}
	return out
}

func (m *Model) rebuildDerivedCache() {
	it := m.selectedItem()
	if it == nil {
		m.cachedPreviewDesc = ""
		m.cachedIssueLines = nil
		return
	}
	rep := m.reports[it.FolderPath]
	preview := &workshop.Item{
		FolderPath:  it.FolderPath,
		FolderName:  it.FolderName,
		ID:          strings.TrimSpace(m.editID),
		Title:       m.editTitle,
		Description: m.editDesc,
		Tags:        m.selectedTags(),
		Visibility:  workshop.IntToVisibility(m.editVisibilityIdx),
	}
	if rep != nil {
		preview.ModIDs = rep.ModIDs
		preview.MapFolders = rep.MapFolders
	}
	activeDesc := m.editDesc
	if m.editActiveLang != "" {
		activeDesc = m.editLangDesc
	}
	m.cachedPreviewDesc = preview.SubmitDescriptionFor(activeDesc)
	m.previewMD.Document = parseBBCodeToDocument(m.cachedPreviewDesc)
	m.previewMD.Relayout()

	i18n := m.currentWorkshopI18n()
	m.cachedExtraLangs = i18n.OrderedLanguages()
	if len(m.cachedExtraLangs) == 0 {
		m.cachedLangSummary = workshop.SteamLanguageLabel(i18n.DefaultLanguage)
	} else {
		labels := make([]string, 0, len(m.cachedExtraLangs)+1)
		labels = append(labels, i18n.DefaultLanguage+" (主)")
		labels = append(labels, m.cachedExtraLangs...)
		m.cachedLangSummary = strings.Join(labels, "、")
	}

	if rep == nil || len(rep.Issues) == 0 {
		m.cachedIssueLines = nil
	} else {
		lines := make([]string, len(rep.Issues))
		for i, iss := range rep.Issues {
			lines[i] = iss.String()
		}
		m.cachedIssueLines = lines
	}
	m.rebuildSyncCacheForSelected()
	m.rebuildFilterCacheForSelected()
}

func (m *Model) flushActiveTranslation() {
	if m.editActiveLang == "" {
		return
	}
	if m.editTranslations == nil {
		m.editTranslations = map[string]workshop.LocalizedText{}
	}
	m.editTranslations[m.editActiveLang] = workshop.LocalizedText{
		Title:       m.editLangTitle,
		Description: m.editLangDesc,
	}
}

func (m *Model) currentWorkshopI18n() *workshop.WorkshopI18n {
	def := m.editDefaultLang
	if def == "" {
		def = "english"
	}
	out := &workshop.WorkshopI18n{
		DefaultLanguage: def,
		Translations:    make(map[string]workshop.LocalizedText, len(m.editTranslations)),
	}
	for k, v := range m.editTranslations {
		out.Translations[k] = v
	}
	if m.editActiveLang != "" {
		out.Translations[m.editActiveLang] = workshop.LocalizedText{
			Title:       m.editLangTitle,
			Description: m.editLangDesc,
		}
	}
	return out
}

func (m *Model) switchActiveLang(lang string) {
	if m.editActiveLang == lang {
		return
	}
	m.flushActiveTranslation()
	m.editActiveLang = lang
	if lang == "" {
		m.editLangTitle = ""
		m.editLangDesc = ""
	} else {
		t := m.editTranslations[lang]
		m.editLangTitle = t.Title
		m.editLangDesc = t.Description
	}
	m.rebuildDerivedCache()
}

func (m *Model) addTranslationLang(lang string) {
	norm, err := workshop.NormalizeSteamLanguage(lang)
	if err != nil {
		m.toaster.Show("语言代码无效", err.Error(), ui.ToastError)
		return
	}
	def := m.editDefaultLang
	if def == "" {
		def = "english"
	}
	if norm == def {
		m.switchActiveLang("")
		m.toaster.Show("已切回主语言", workshop.SteamLanguageLabel(def), ui.ToastInfo)
		return
	}
	m.flushActiveTranslation()
	if m.editTranslations == nil {
		m.editTranslations = map[string]workshop.LocalizedText{}
	}
	if _, exists := m.editTranslations[norm]; !exists {
		m.editTranslations[norm] = workshop.LocalizedText{}
		m.i18nDirty = true
	}
	m.editActiveLang = norm
	t := m.editTranslations[norm]
	m.editLangTitle = t.Title
	m.editLangDesc = t.Description
	m.rebuildDerivedCache()
}

func (m *Model) removeActiveTranslation() {
	if m.editActiveLang == "" {
		return
	}
	removed := m.editActiveLang
	delete(m.editTranslations, removed)
	m.editActiveLang = ""
	m.editLangTitle = ""
	m.editLangDesc = ""
	m.i18nDirty = true
	m.rebuildDerivedCache()
	m.toaster.Show("已移除语言", workshop.SteamLanguageLabel(removed), ui.ToastInfo)
}

func (m *Model) currentFilterOptions() workshop.FilterOptions {
	opts := workshop.DefaultFilterOptions()
	opts.Disabled = !m.filterEnabled
	return opts
}

func (m *Model) rebuildFilterCacheForSelected() {
	it := m.selectedItem()
	if it == nil {
		m.cachedFilterBadge = ""
		m.cachedFilterSummary = ""
		m.cachedExcludedLines = nil
		m.cachedExcludedMore = ""
		m.cachedExcludedCount = 0
		return
	}
	if !m.filterEnabled {
		m.cachedFilterBadge = "已关闭"
		m.cachedFilterSummary = "自动过滤已关闭，上传时将直接提交 Contents/ 下的全部文件。"
		m.cachedExcludedLines = nil
		m.cachedExcludedMore = ""
		m.cachedExcludedCount = 0
		return
	}
	cf, err := workshop.NewContentFilter(it, m.currentFilterOptions())
	if err != nil {
		m.cachedFilterBadge = "规则错误"
		m.cachedFilterSummary = "读取 .workshopignore 失败: " + err.Error()
		m.cachedExcludedLines = nil
		m.cachedExcludedMore = ""
		m.cachedExcludedCount = 0
		return
	}
	plan, err := cf.ScanContents(it.ContentFolder())
	if err != nil {
		m.cachedFilterBadge = "未扫描"
		m.cachedFilterSummary = "无法扫描 Contents/ 目录: " + err.Error()
		m.cachedExcludedLines = nil
		m.cachedExcludedMore = ""
		m.cachedExcludedCount = 0
		return
	}

	exclCount := len(plan.ExcludedFiles)
	m.cachedExcludedCount = exclCount
	if exclCount == 0 {
		m.cachedFilterBadge = "无排除项"
	} else {
		m.cachedFilterBadge = fmt.Sprintf("排除 %d 项", exclCount)
	}

	ignoreInfo := fmt.Sprintf("已加载 %d 个 .workshopignore", len(plan.IgnoreFiles))
	if m.ignoreDirty {
		ignoreInfo += "（编辑区有未保存改动）"
	}
	if exclCount == 0 {
		m.cachedFilterSummary = fmt.Sprintf("将直接上传 %d 个文件（零拷贝）；%s。", len(plan.IncludedFiles), ignoreInfo)
		m.cachedExcludedLines = nil
		m.cachedExcludedMore = ""
		return
	}
	m.cachedFilterSummary = fmt.Sprintf("上传 %d 个文件，自动跳过 %d 项（使用临时目录，不修改源文件夹）；%s。", len(plan.IncludedFiles), exclCount, ignoreInfo)
	const maxExcludedLines = 15
	limit := min(exclCount, maxExcludedLines)
	m.cachedExcludedLines = append([]string(nil), plan.ExcludedFiles[:limit]...)
	if exclCount > maxExcludedLines {
		m.cachedExcludedMore = fmt.Sprintf("其余 %d 项未展开（可通过 CLI validate/publish --dry-run --json 查看）", exclCount-maxExcludedLines)
	} else {
		m.cachedExcludedMore = ""
	}
}

func (m *Model) onFilterToggled() {
	opts := m.currentFilterOptions()
	for _, it := range m.items {
		m.reports[it.FolderPath] = workshop.ValidateWithFilter(it, opts)
	}
	m.rebuildDerivedCache()
}

func (m *Model) saveWorkshopIgnore() bool {
	it := m.selectedItem()
	if it == nil {
		return false
	}
	if err := workshop.WriteModWorkshopIgnore(it.FolderPath, m.editIgnoreText); err != nil {
		m.toaster.Show("保存 .workshopignore 失败", err.Error(), ui.ToastError)
		return false
	}
	m.ignoreDirty = false
	m.reports[it.FolderPath] = workshop.ValidateWithFilter(it, m.currentFilterOptions())
	m.rebuildDerivedCache()
	if strings.TrimSpace(m.editIgnoreText) == "" {
		m.toaster.Show("已清空 .workshopignore", it.FolderName, ui.ToastSuccess)
	} else {
		m.toaster.Show("已保存 .workshopignore", it.FolderName, ui.ToastSuccess)
	}
	return true
}

func (m *Model) fillSampleWorkshopIgnore() {
	if strings.TrimSpace(m.editIgnoreText) == "" {
		m.editIgnoreText = workshop.SampleWorkshopIgnore
	} else {
		sep := "\n"
		if !strings.HasSuffix(m.editIgnoreText, "\n") {
			sep = "\n\n"
		}
		m.editIgnoreText += sep + workshop.SampleWorkshopIgnore
	}
	m.ignoreDirty = true
	m.rebuildFilterCacheForSelected()
	m.toaster.Show("已填入常用模板", "点击“保存 .workshopignore”后生效。", ui.ToastInfo)
}

func (m *Model) rebuildSidebarSyncCache() {
	clear(m.cachedSidebarSync)
	for _, it := range m.items {
		idText := it.ID
		if idText == "" {
			idText = "未发布"
		}
		rep := m.syncReports[it.FolderPath]
		if rep == nil {
			sub := idText
			if m.syncing && it.ID != "" {
				sub = idText + " · 核对中..."
			}
			m.cachedSidebarSync[it.FolderPath] = sidebarSyncInfo{sub: sub}
			continue
		}
		label := syncShortLabel(rep)
		sub := idText
		if label != "" && it.ID != "" {
			sub = idText + " · " + label
		} else if rep.Status == workshop.SyncUnpublished {
			sub = "未发布"
		}
		m.cachedSidebarSync[it.FolderPath] = sidebarSyncInfo{
			status: rep.Status,
			sub:    sub,
		}
	}
}

func (m *Model) rebuildSyncCacheForSelected() {
	it := m.selectedItem()
	if it == nil {
		m.cachedSyncHasData = false
		m.cachedSyncStatus = ""
		m.cachedSyncBadge = ""
		m.cachedSyncSummary = ""
		m.cachedSyncMeta = ""
		m.cachedSyncMetaDiff = ""
		m.cachedSyncDiffs = nil
		m.cachedSyncMoreText = ""
		m.cachedSyncNote = ""
		return
	}

	if strings.TrimSpace(it.ID) == "" {
		m.cachedSyncHasData = true
		m.cachedSyncStatus = workshop.SyncUnpublished
		m.cachedSyncBadge = "未发布"
		m.cachedSyncSummary = "尚未绑定 Workshop ID（首次点击上传将创建新的创意工坊物品）。"
		m.cachedSyncMeta = ""
		m.cachedSyncMetaDiff = ""
		m.cachedSyncDiffs = nil
		m.cachedSyncMoreText = ""
		m.cachedSyncNote = ""
		return
	}

	rep := m.syncReports[it.FolderPath]
	if rep == nil {
		m.cachedSyncHasData = false
		m.cachedSyncStatus = ""
		if m.syncing {
			m.cachedSyncBadge = "核对中..."
			m.cachedSyncSummary = "正在查询 Steam 创意工坊元数据并比对本地缓存文件哈希..."
		} else {
			m.cachedSyncBadge = "未核对"
			m.cachedSyncSummary = "点击“核对工坊版本”或“重新核对”对比在线版本与本地修改。"
		}
		m.cachedSyncMeta = ""
		m.cachedSyncMetaDiff = ""
		m.cachedSyncDiffs = nil
		m.cachedSyncMoreText = ""
		m.cachedSyncNote = ""
		return
	}

	m.cachedSyncHasData = true
	m.cachedSyncStatus = rep.Status
	m.cachedSyncBadge = syncBadgeLabel(rep)
	m.cachedSyncSummary = rep.Summary

	var metaParts []string
	if rep.HasOnline && rep.OnlineTimeUpdated > 0 {
		metaParts = append(metaParts, "工坊更新: "+formatUnixTime(rep.OnlineTimeUpdated))
	}
	if rep.HasLocalCache && rep.CacheTimeUpdated > 0 {
		metaParts = append(metaParts, "本地缓存: "+formatUnixTime(rep.CacheTimeUpdated))
	}
	if rep.LocalLatestModTime > 0 {
		metaParts = append(metaParts, "本地最新修改: "+formatUnixTime(rep.LocalLatestModTime))
	}
	if rep.HasLocalCache {
		metaParts = append(metaParts, fmt.Sprintf("文件数: 本地 %d / 缓存 %d", rep.LocalFileCount, rep.SteamFileCount))
	} else if rep.LocalFileCount > 0 {
		metaParts = append(metaParts, fmt.Sprintf("本地文件数: %d", rep.LocalFileCount))
	}
	m.cachedSyncMeta = strings.Join(metaParts, "  |  ")

	var md []string
	if rep.TitleChanged {
		md = append(md, fmt.Sprintf("标题不同（工坊: %q）", rep.OnlineTitle))
	}
	if rep.DescriptionChanged {
		md = append(md, "简介与工坊提交内容不一致")
	}
	if rep.TagsChanged {
		md = append(md, "标签不同（工坊: "+strings.Join(rep.OnlineTags, ", ")+"）")
	}
	m.cachedSyncMetaDiff = strings.Join(md, "；")

	const maxDiffLines = 20
	total := rep.ChangedFileCount()
	if total > 0 {
		lines := make([]syncDiffLine, 0, min(total, maxDiffLines))
		for _, p := range rep.AddedFiles {
			if len(lines) >= maxDiffLines {
				break
			}
			lines = append(lines, syncDiffLine{text: "+ " + p, kind: '+'})
		}
		for _, p := range rep.ModifiedFiles {
			if len(lines) >= maxDiffLines {
				break
			}
			lines = append(lines, syncDiffLine{text: "~ " + p, kind: '~'})
		}
		for _, p := range rep.DeletedFiles {
			if len(lines) >= maxDiffLines {
				break
			}
			lines = append(lines, syncDiffLine{text: "- " + p, kind: '-'})
		}
		m.cachedSyncDiffs = lines
		if total > maxDiffLines {
			m.cachedSyncMoreText = fmt.Sprintf("其余 %d 个变更文件未展开（可通过 CLI sync --json 查看完整列表）", total-maxDiffLines)
		} else {
			m.cachedSyncMoreText = ""
		}
	} else {
		m.cachedSyncDiffs = nil
		m.cachedSyncMoreText = ""
	}

	var notes []string
	if rep.OnlineError != "" {
		notes = append(notes, "在线查询异常: "+rep.OnlineError)
	}
	if rep.PreviewNewerHint {
		notes = append(notes, "提示: preview.png 修改时间晚于工坊更新时间（如更换过封面请推送更新）。")
	}
	if rep.HasLocalCache && rep.OnlinePrivate && rep.Status == workshop.SyncUpToDate {
		notes = append(notes, "提示: 该工坊物品为私密状态，当前仅完成本地订阅缓存的文件哈希核对。")
	}
	m.cachedSyncNote = strings.Join(notes, " ")
}

func syncShortLabel(rep *workshop.SyncReport) string {
	switch rep.Status {
	case workshop.SyncUnpublished:
		return "未发布"
	case workshop.SyncUpToDate:
		return "已同步"
	case workshop.SyncLikelySynced:
		return "可能已同步"
	case workshop.SyncCacheStale:
		return "缓存落后"
	case workshop.SyncOutOfSync:
		n := rep.ChangedFileCount()
		if n > 0 {
			return fmt.Sprintf("待推送(%d)", n)
		}
		return "待推送"
	case workshop.SyncUnverified:
		return "未核对"
	default:
		return ""
	}
}

func syncBadgeLabel(rep *workshop.SyncReport) string {
	switch rep.Status {
	case workshop.SyncUnpublished:
		return "未发布"
	case workshop.SyncUpToDate:
		return "已同步"
	case workshop.SyncLikelySynced:
		return "可能已同步"
	case workshop.SyncCacheStale:
		return "缓存落后"
	case workshop.SyncOutOfSync:
		return "待推送"
	case workshop.SyncUnverified:
		return "无法在线核对"
	default:
		return "未核对"
	}
}

func formatUnixTime(ts int64) string {
	if ts <= 0 {
		return "-"
	}
	return time.Unix(ts, 0).Local().Format("2006-01-02 15:04")
}

// StartSyncCheck runs a background check comparing local mods against Steam Web API and local cache.
// If targetFolder is empty, all scanned mods are checked; otherwise only the matching folder.
func (m *Model) StartSyncCheck(targetFolder string, manual bool) {
	if m.syncing {
		return
	}
	var targets []*workshop.Item
	for _, it := range m.items {
		if targetFolder != "" && it.FolderPath != targetFolder && it.FolderName != targetFolder {
			continue
		}
		cp := *it
		cp.Tags = append([]string(nil), it.Tags...)
		cp.ModIDs = append([]string(nil), it.ModIDs...)
		cp.MapFolders = append([]string(nil), it.MapFolders...)
		targets = append(targets, &cp)
	}
	if len(targets) == 0 {
		if manual {
			m.toaster.Show("无可核对 Mod", "当前列表为空。", ui.ToastInfo)
		}
		return
	}

	m.syncing = true
	m.rebuildSidebarSyncCache()
	m.rebuildSyncCacheForSelected()

	opts := workshop.SyncOptions{
		GameDir:          m.gameDir,
		SteamWorkshopDir: m.steamWorkshopDir,
		OnlineFetcher:    m.onlineFetcher,
		Filter:           m.currentFilterOptions(),
	}
	go m.runSyncWorker(targets, opts, manual)
}

func (m *Model) runSyncWorker(targets []*workshop.Item, opts workshop.SyncOptions, manual bool) {
	reps := workshop.CheckSyncBatch(context.Background(), targets, opts)
	m.mu.Lock()
	m.pendingSync = &syncSnapshot{
		reports: reps,
		manual:  manual,
	}
	m.mu.Unlock()
	if m.invalidator != nil {
		m.invalidator.Invalidate()
	}
}

func (m *Model) saveCurrent() bool {
	it := m.selectedItem()
	if it == nil {
		return false
	}
	id := strings.TrimSpace(m.editID)
	if id != "" && !workshop.IsValidSteamID(id) {
		m.toaster.Show("Workshop ID 无效", "必须为纯数字或留空（首次上传自动创建）。", ui.ToastError)
		return false
	}
	it.ID = id
	it.Title = m.editTitle
	it.Description = m.editDesc
	it.Visibility = workshop.IntToVisibility(m.editVisibilityIdx)
	it.Tags = m.selectedTags()

	if err := workshop.WriteWorkshopTxt(it); err != nil {
		m.toaster.Show("保存失败", err.Error(), ui.ToastError)
		return false
	}
	m.flushActiveTranslation()
	i18n := m.currentWorkshopI18n()
	if err := workshop.WriteWorkshopI18n(it.FolderPath, i18n); err != nil {
		m.toaster.Show("保存多语言配置失败", err.Error(), ui.ToastError)
		return false
	}
	m.dirty = false
	m.i18nDirty = false
	m.lastUploadURL = it.WorkshopURL()
	m.rebuildDerivedCache()
	if _, checked := m.syncReports[it.FolderPath]; checked && it.ID != "" {
		m.StartSyncCheck(it.FolderPath, false)
	}
	m.toaster.Show("已保存 workshop.txt", it.FolderName, ui.ToastSuccess)
	return true
}

func (m *Model) revalidateCurrent() {
	it := m.selectedItem()
	if it == nil {
		return
	}
	rep := workshop.ValidateWithFilter(it, m.currentFilterOptions())
	m.reports[it.FolderPath] = rep
	m.rebuildDerivedCache()
	if rep.Valid() {
		m.toaster.Show("校验通过", it.FolderName, ui.ToastSuccess)
	} else {
		m.toaster.Show("校验未通过", fmt.Sprintf("发现 %d 个问题", len(rep.Issues)), ui.ToastWarning)
	}
}

func (m *Model) generateDefaultPreview() {
	it := m.selectedItem()
	if it == nil {
		return
	}
	if err := workshop.GenerateDefaultPreview(it.PreviewImage(), m.editTitle); err != nil {
		m.toaster.Show("生成预览图失败", err.Error(), ui.ToastError)
		return
	}
	m.revalidateCurrent()
	m.toaster.Show("已生成 512x512 预览图", it.PreviewImage(), ui.ToastSuccess)
}

func (m *Model) importPreview() {
	it := m.selectedItem()
	if it == nil {
		return
	}
	src := strings.Trim(strings.TrimSpace(m.previewSrcPath), `"`)
	if src == "" {
		m.toaster.Show("请输入图片路径", "支持 PNG 或 JPEG 格式。", ui.ToastError)
		return
	}
	if _, err := os.Stat(src); err != nil {
		m.toaster.Show("文件不存在", src, ui.ToastError)
		return
	}
	if err := workshop.ConvertToPreview(src, it.PreviewImage()); err != nil {
		m.toaster.Show("转换预览图失败", err.Error(), ui.ToastError)
		return
	}
	m.showPreviewModal = false
	m.previewSrcPath = ""
	m.revalidateCurrent()
	m.toaster.Show("预览图已导入并裁剪为 512x512", filepath.Base(src), ui.ToastSuccess)
}

func (m *Model) createNewMod() {
	folder := strings.TrimSpace(m.newFolder)
	if folder == "" {
		m.toaster.Show("创建失败", "文件夹名不能为空。", ui.ToastError)
		return
	}
	it, err := workshop.ScaffoldNewMod(workshop.ScaffoldOptions{
		WorkshopDir: m.workshopDir,
		FolderName:  folder,
		ModID:       strings.TrimSpace(m.newModID),
		Title:       strings.TrimSpace(m.newTitle),
		Author:      strings.TrimSpace(m.newAuthor),
		VersionMin:  strings.TrimSpace(m.newVersion),
		Description: m.newDesc,
		Tags:        []string{"Build 42"},
		Visibility:  "private",
	})
	if err != nil {
		m.toaster.Show("创建失败", err.Error(), ui.ToastError)
		return
	}
	m.showNewModal = false
	m.newFolder = ""
	m.newModID = ""
	m.newTitle = ""
	m.newAuthor = ""
	m.newVersion = "42.0.0"
	m.newDesc = ""
	m.refresh(it.FolderName)
	m.toaster.Show("已创建新 Mod", it.FolderName, ui.ToastSuccess)
}

func (m *Model) openConfirmUpload() {
	it := m.selectedItem()
	if it == nil || m.uploading {
		return
	}
	if !m.saveCurrent() {
		return
	}
	if m.ignoreDirty && !m.saveWorkshopIgnore() {
		return
	}
	rep := workshop.ValidateWithFilter(it, m.currentFilterOptions())
	m.reports[it.FolderPath] = rep
	m.rebuildDerivedCache()
	if !rep.Valid() {
		m.toaster.Show("无法上传", fmt.Sprintf("请先修复 %d 个校验问题。", len(rep.Issues)), ui.ToastError)
		return
	}
	m.showConfirmModal = true
}

func (m *Model) startUpload() {
	it := m.selectedItem()
	if it == nil || m.uploading {
		return
	}
	// Snapshot everything on the window thread before spawning the worker.
	snapshotItem := *it
	snapshotItem.Tags = append([]string(nil), it.Tags...)
	snapshotItem.ModIDs = append([]string(nil), it.ModIDs...)
	snapshotItem.MapFolders = append([]string(nil), it.MapFolders...)
	changeNote := m.editChangeNote
	filterOpts := m.currentFilterOptions()
	i18nSnap := m.currentWorkshopI18n().Clone()
	dllPath := m.steamDLL
	if dllPath == "" && m.gameDir != "" {
		dllPath = workshop.DetectSteamDLL("", m.gameDir)
	}
	openPub := m.openPublisher

	m.showConfirmModal = false
	m.uploading = true
	m.uploadStatus = "正在准备上传内容..."
	m.uploadProcessed = 0
	m.uploadTotal = 0
	m.lastUploadErr = ""

	go m.runUploadWorker(snapshotItem, changeNote, dllPath, filterOpts, i18nSnap, openPub)
}

func (m *Model) runUploadWorker(item workshop.Item, changeNote, dllPath string, filterOpts workshop.FilterOptions, i18n *workshop.WorkshopI18n, openPub func(string) (steamugc.Publisher, error)) {
	publish := func(s uploadSnapshot) {
		m.mu.Lock()
		cp := s
		m.pending = &cp
		m.mu.Unlock()
		if m.invalidator != nil {
			m.invalidator.Invalidate()
		}
	}

	pub, err := openPub(dllPath)
	if err != nil {
		publish(uploadSnapshot{done: true, errMsg: "连接 Steamworks 失败: " + err.Error()})
		return
	}
	defer func() { _ = pub.Close() }()

	ctx := context.Background()
	var pubID uint64
	if item.ID == "" {
		publish(uploadSnapshot{active: true, status: "正在创建新创意工坊物品..."})
		newID, needsLegal, err := pub.CreateItem(ctx)
		if err != nil {
			publish(uploadSnapshot{done: true, errMsg: "创建失败: " + err.Error(), needsEULA: needsLegal})
			return
		}
		item.ID = strconv.FormatUint(newID, 10)
		pubID = newID
		_ = workshop.WriteWorkshopTxt(&item)
		publish(uploadSnapshot{active: true, status: "已获取 Workshop ID: " + item.ID, newID: item.ID, needsEULA: needsLegal})
	} else {
		pubID, err = workshop.ParseSteamID(item.ID)
		if err != nil {
			publish(uploadSnapshot{done: true, errMsg: err.Error()})
			return
		}
	}

	vis := workshop.VisibilityToInt(item.Visibility)
	if item.Title == "Mod Template" {
		vis = 2
	}

	uploadDir, plan, cleanup, err := workshop.PrepareFilteredUploadDir(&item, filterOpts)
	if err != nil {
		publish(uploadSnapshot{done: true, newID: item.ID, errMsg: "过滤上传文件失败: " + err.Error()})
		return
	}
	defer cleanup()
	if plan != nil && len(plan.ExcludedFiles) > 0 {
		publish(uploadSnapshot{
			active: true,
			status: fmt.Sprintf("已过滤 %d 项残留文件，正在上传...", len(plan.ExcludedFiles)),
			newID:  item.ID,
		})
	}

	defaultLang := "english"
	if i18n != nil && strings.TrimSpace(i18n.DefaultLanguage) != "" {
		defaultLang = i18n.DefaultLanguage
	}
	req := steamugc.UploadRequest{
		PublishedFileID: pubID,
		Language:        defaultLang,
		Title:           item.Title,
		Description:     item.SubmitDescription(),
		Visibility:      vis,
		Tags:            item.Tags,
		ContentDir:      uploadDir,
		PreviewFile:     item.PreviewImage(),
		ChangeNote:      changeNote,
	}

	res, err := pub.SubmitUpdate(ctx, req, func(p steamugc.UploadProgress) {
		publish(uploadSnapshot{
			active:    true,
			status:    p.StatusText,
			processed: p.Processed,
			total:     p.Total,
			newID:     item.ID,
		})
	})
	if err != nil {
		publish(uploadSnapshot{done: true, newID: item.ID, errMsg: err.Error(), needsEULA: res.NeedsLegalAgreement})
		return
	}
	finalID := strconv.FormatUint(res.PublishedFileID, 10)
	needsEULA := res.NeedsLegalAgreement

	extraLangs := i18n.OrderedLanguages()
	for idx, lang := range extraLangs {
		publish(uploadSnapshot{
			active:    true,
			status:    fmt.Sprintf("正在推送多语言元数据 [%s] (%d/%d)...", lang, idx+1, len(extraLangs)),
			processed: 100,
			total:     100,
			newID:     finalID,
		})
		loc := i18n.Translations[lang]
		locTitle := loc.Title
		if strings.TrimSpace(locTitle) == "" {
			locTitle = item.Title
		}
		locDesc := item.SubmitDescription()
		if strings.TrimSpace(loc.Description) != "" {
			locDesc = item.SubmitDescriptionFor(loc.Description)
		}
		locRes, locErr := pub.SubmitUpdate(ctx, steamugc.UploadRequest{
			PublishedFileID: res.PublishedFileID,
			Language:        lang,
			MetadataOnly:    true,
			Title:           locTitle,
			Description:     locDesc,
		}, nil)
		if locErr != nil {
			publish(uploadSnapshot{done: true, newID: finalID, errMsg: fmt.Sprintf("主内容已上传，但推送语言 %s 失败: %v", lang, locErr), needsEULA: needsEULA || locRes.NeedsLegalAgreement})
			return
		}
		needsEULA = needsEULA || locRes.NeedsLegalAgreement
	}

	publish(uploadSnapshot{
		done:      true,
		status:    "上传完成",
		processed: 100,
		total:     100,
		newID:     finalID,
		resultURL: "https://steamcommunity.com/sharedfiles/filedetails/?id=" + finalID,
		needsEULA: needsEULA,
	})
}

// OnWake applies background upload and sync snapshots on the window thread.
func (m *Model) OnWake() bool {
	m.mu.Lock()
	snap := m.pending
	m.pending = nil
	syncSnap := m.pendingSync
	m.pendingSync = nil
	m.mu.Unlock()

	changed := false

	if syncSnap != nil {
		changed = true
		m.syncing = false
		outOfSync := 0
		for k, v := range syncSnap.reports {
			m.syncReports[k] = v
			if v != nil && v.Status == workshop.SyncOutOfSync {
				outOfSync++
			}
		}
		m.rebuildSidebarSyncCache()
		m.rebuildSyncCacheForSelected()
		if syncSnap.manual {
			if outOfSync > 0 {
				m.toaster.Show("版本核对完成", fmt.Sprintf("发现 %d 个 Mod 有未推送改动。", outOfSync), ui.ToastWarning)
			} else {
				m.toaster.Show("版本核对完成", fmt.Sprintf("已核对 %d 个 Mod。", len(syncSnap.reports)), ui.ToastSuccess)
			}
		}
	}

	if snap != nil {
		changed = true
		if snap.newID != "" {
			if it := m.selectedItem(); it != nil {
				it.ID = snap.newID
			}
			m.editID = snap.newID
		}

		if snap.done {
			m.uploading = false
			if snap.errMsg != "" {
				m.uploadStatus = "上传失败"
				m.lastUploadErr = snap.errMsg
				m.toaster.Show("上传失败", snap.errMsg, ui.ToastError)
			} else {
				m.uploadStatus = snap.status
				m.uploadProcessed = snap.processed
				m.uploadTotal = snap.total
				m.lastUploadURL = snap.resultURL
				m.lastUploadErr = ""
				m.rebuildDerivedCache()
				if snap.needsEULA {
					m.toaster.Show("上传成功（需同意协议）", "请在 Steam 中接受创意工坊法律协议。", ui.ToastWarning)
				} else {
					m.toaster.Show("上传成功", snap.resultURL, ui.ToastSuccess)
				}
				if it := m.selectedItem(); it != nil {
					m.StartSyncCheck(it.FolderPath, false)
				}
			}
		} else {
			m.uploading = true
			m.uploadStatus = snap.status
			m.uploadProcessed = snap.processed
			m.uploadTotal = snap.total
		}
	}

	return changed
}
