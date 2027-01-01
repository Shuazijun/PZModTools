package gui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"pzmodtools/internal/steamugc"
	"pzmodtools/internal/uilang"
	"pzmodtools/internal/workshop"

	"github.com/vivaui/viva/gfx"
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
	UILang           string
	OpenPublisher    func(dllPath string) (steamugc.Publisher, error)
	OpenURL          func(rawURL string) error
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
	openURL          func(rawURL string) error

	items              []*workshop.Item
	reports            map[string]*workshop.ValidationReport
	syncReports        map[string]*workshop.SyncReport
	selectedIdx        int
	searchQuery        string
	darkMode           bool
	lastDark           bool
	uiLang             uilang.Lang
	theme              ui.Theme
	page               *ui.Page
	invalidator        window.Invalidator
	initialSyncStarted bool

	// Editable fields for the selected mod
	editID               string
	editTitle            string
	editDesc             string
	editVisibilityIdx    int
	editTags             []bool
	editChangeNote       string
	dirty                bool
	loadedFolder         string
	cachedPreviewDesc    string
	cachedIssueLines     []string
	cachedTitleBytesText string
	cachedTitleOverLimit bool
	cachedDescBytesText  string
	cachedDescOverLimit  bool
	cachedBBCodeWarn     string
	previewMD            uimarkdown.State
	previewShowRaw       bool
	cachedPreviewBitmap  gfx.Bitmap
	cachedPreviewPath    string
	cachedPreviewModTime time.Time
	cachedPreviewSize    int64
	nextBitmapID         uint64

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
	cachedFilterHasErr  bool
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

	showConfirmModal      bool
	showBatchConfirmModal bool

	// View navigation and unified sequential upload queue (window thread owned)
	activeView          activeView
	batchSelected       map[string]bool
	batchSearchQuery    string
	batchChangeNote     string
	batchPreflightItems []*workshop.Item
	uploadJobs          []*uploadJob
	nextJobID           int
	cachedQueue         queueSummaryCache
	activeRunBatch      bool
	activeRunSucceeded  []string
	activeRunFailed     int
	activeRunCancelled  int

	// Active upload state mirrored onto the window thread in OnWake
	uploading       bool
	uploadingFolder string
	uploadStatus    string
	uploadProcessed uint64
	uploadTotal     uint64
	lastUploadURL   string
	lastUploadErr   string

	// Active sync state
	syncing bool

	// Background synchronization
	mu             sync.Mutex
	pendingEvents  []uploadEvent
	queuedPayloads []*uploadJobPayload
	workerRunning  bool
	stopRequested  bool
	cancelWorker   context.CancelFunc
	pendingSync    *syncSnapshot

	toaster ui.Toaster
}

var visLabels = []string{"public", "friendsOnly", "private", "unlisted"}

func (m *Model) tr(zh, en string) string {
	return uilang.PickFor(m.uiLang, zh, en)
}

func (m *Model) visLabel(v string) string {
	switch v {
	case "public":
		return m.tr("公开 (public)", "Public")
	case "friendsOnly":
		return m.tr("仅好友 (friendsOnly)", "Friends Only")
	case "private":
		return m.tr("私密 (private)", "Private")
	case "unlisted":
		return m.tr("隐藏 (unlisted)", "Unlisted")
	default:
		return v
	}
}

func (m *Model) toggleUILang(persist bool) {
	if m.uiLang == uilang.EN {
		m.uiLang = uilang.ZH
	} else {
		m.uiLang = uilang.EN
	}
	uilang.Set(m.uiLang)
	if persist {
		_ = uilang.SavePreference(m.uiLang)
	}
	opts := m.currentFilterOptions()
	for _, it := range m.items {
		m.reports[it.FolderPath] = workshop.ValidateWithFilter(it, opts)
	}
	for _, rep := range m.syncReports {
		if rep != nil {
			rep.Summary = rep.FormatSummary(m.uiLang)
		}
	}
	m.rebuildDerivedCache()
	m.rebuildSidebarSyncCache()
	m.rebuildQueueCache()
}

// NewModel initializes the GUI model and scans workshopDir.
func NewModel(opts Options) *Model {
	lang := uilang.Current()
	if strings.TrimSpace(opts.UILang) != "" {
		if norm, ok := uilang.Normalize(opts.UILang); ok {
			lang = norm
		}
	}
	uilang.Set(lang)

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
		openPub = steamugc.OpenIsolatedClient
	}
	openURLFn := opts.OpenURL
	if openURLFn == nil {
		openURLFn = openBrowserURL
	}

	m := &Model{
		workshopDir:       wsDir,
		gameDir:           gameDir,
		steamDLL:          opts.SteamDLL,
		steamWorkshopDir:  strings.TrimSpace(opts.SteamWorkshopDir),
		onlineFetcher:     opts.OnlineFetcher,
		autoSync:          opts.AutoSync,
		uiLang:            lang,
		allowedTags:       workshop.LoadAllowedTags(gameDir),
		openPublisher:     openPub,
		openURL:           openURLFn,
		reports:           make(map[string]*workshop.ValidationReport),
		syncReports:       make(map[string]*workshop.SyncReport),
		cachedSidebarSync: make(map[string]sidebarSyncInfo),
		batchSelected:     make(map[string]bool),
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
		m.toaster.Show(m.tr("扫描失败", "Scan failed"), err.Error(), ui.ToastError)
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
	if len(m.batchSelected) > 0 {
		present := make(map[string]bool, len(m.items))
		for _, it := range m.items {
			present[it.FolderPath] = true
		}
		for k := range m.batchSelected {
			if !present[k] {
				delete(m.batchSelected, k)
			}
		}
	}
	m.rebuildQueueCache()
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
		m.cachedTitleBytesText = ""
		m.cachedTitleOverLimit = false
		m.cachedDescBytesText = ""
		m.cachedDescOverLimit = false
		m.cachedBBCodeWarn = ""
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
		m.cachedFilterHasErr = false
		m.cachedExcludedLines = nil
		m.cachedExcludedMore = ""
		m.cachedExcludedCount = 0
		m.clearPreviewBitmapCache()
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
	m.reloadPreviewBitmap(false)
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
		m.cachedTitleBytesText = ""
		m.cachedTitleOverLimit = false
		m.cachedDescBytesText = ""
		m.cachedDescOverLimit = false
		m.cachedBBCodeWarn = ""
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
	activeTitle := m.editTitle
	activeDesc := m.editDesc
	if m.editActiveLang != "" {
		activeTitle = m.editLangTitle
		activeDesc = m.editLangDesc
	}
	m.cachedPreviewDesc = preview.SubmitDescriptionFor(activeDesc)
	m.cachedTitleBytesText = fmt.Sprintf("%d / %d B", len(activeTitle), workshop.MaxTitleBytes)
	m.cachedTitleOverLimit = len(activeTitle) > workshop.MaxTitleBytes
	m.cachedDescBytesText = fmt.Sprintf("%d / %d B", len(m.cachedPreviewDesc), workshop.MaxDescriptionBytes)
	m.cachedDescOverLimit = len(m.cachedPreviewDesc) > workshop.MaxDescriptionBytes
	m.cachedBBCodeWarn = detectBBCodeWarnings(activeDesc, m.uiLang)
	m.previewMD.Document = parseBBCodeToDocumentForLang(m.cachedPreviewDesc, m.uiLang)
	m.previewMD.Relayout()

	i18n := m.currentWorkshopI18n()
	m.cachedExtraLangs = i18n.OrderedLanguages()
	if len(m.cachedExtraLangs) == 0 {
		m.cachedLangSummary = workshop.SteamLanguageLabel(i18n.DefaultLanguage)
	} else {
		labels := make([]string, 0, len(m.cachedExtraLangs)+1)
		labels = append(labels, i18n.DefaultLanguage+m.tr(" (主)", " (primary)"))
		labels = append(labels, m.cachedExtraLangs...)
		m.cachedLangSummary = strings.Join(labels, m.tr("、", ", "))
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
		m.toaster.Show(m.tr("语言代码无效", "Invalid language code"), err.Error(), ui.ToastError)
		return
	}
	def := m.editDefaultLang
	if def == "" {
		def = "english"
	}
	if norm == def {
		m.switchActiveLang("")
		m.toaster.Show(m.tr("已切回主语言", "Switched to primary language"), workshop.SteamLanguageLabel(def), ui.ToastInfo)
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
	m.toaster.Show(m.tr("已移除语言", "Removed language"), workshop.SteamLanguageLabel(removed), ui.ToastInfo)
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
		m.cachedFilterHasErr = false
		m.cachedExcludedLines = nil
		m.cachedExcludedMore = ""
		m.cachedExcludedCount = 0
		return
	}
	if !m.filterEnabled {
		m.cachedFilterBadge = m.tr("已关闭", "Disabled")
		m.cachedFilterSummary = m.tr(
			"自动过滤已关闭，上传时将直接提交 Contents/ 下的全部文件。",
			"Automatic filtering is disabled; all files under Contents/ will be uploaded.",
		)
		m.cachedFilterHasErr = false
		m.cachedExcludedLines = nil
		m.cachedExcludedMore = ""
		m.cachedExcludedCount = 0
		return
	}
	cf, err := workshop.NewContentFilter(it, m.currentFilterOptions())
	if err != nil {
		m.cachedFilterBadge = m.tr("规则错误", "Rule error")
		m.cachedFilterSummary = m.tr("读取 .workshopignore 失败: ", "Failed to read .workshopignore: ") + err.Error()
		m.cachedFilterHasErr = true
		m.cachedExcludedLines = nil
		m.cachedExcludedMore = ""
		m.cachedExcludedCount = 0
		return
	}
	plan, err := cf.ScanContents(it.ContentFolder())
	if err != nil {
		m.cachedFilterBadge = m.tr("未扫描", "Not scanned")
		m.cachedFilterSummary = m.tr("无法扫描 Contents/ 目录: ", "Failed to scan Contents/: ") + err.Error()
		m.cachedFilterHasErr = true
		m.cachedExcludedLines = nil
		m.cachedExcludedMore = ""
		m.cachedExcludedCount = 0
		return
	}

	m.cachedFilterHasErr = false
	exclCount := len(plan.ExcludedFiles)
	m.cachedExcludedCount = exclCount
	if exclCount == 0 {
		m.cachedFilterBadge = m.tr("无排除项", "None excluded")
	} else {
		m.cachedFilterBadge = m.tr(fmt.Sprintf("排除 %d 项", exclCount), fmt.Sprintf("%d excluded", exclCount))
	}

	ignoreInfo := m.tr(
		fmt.Sprintf("已加载 %d 个 .workshopignore", len(plan.IgnoreFiles)),
		fmt.Sprintf("%d .workshopignore loaded", len(plan.IgnoreFiles)),
	)
	if m.ignoreDirty {
		ignoreInfo += m.tr("（编辑区有未保存改动）", " (unsaved edits)")
	}
	if exclCount == 0 {
		m.cachedFilterSummary = m.tr(
			fmt.Sprintf("将直接上传 %d 个文件（零拷贝）；%s。", len(plan.IncludedFiles), ignoreInfo),
			fmt.Sprintf("Uploading %d files directly (zero-copy); %s.", len(plan.IncludedFiles), ignoreInfo),
		)
		m.cachedExcludedLines = nil
		m.cachedExcludedMore = ""
		return
	}
	m.cachedFilterSummary = m.tr(
		fmt.Sprintf("上传 %d 个文件，自动跳过 %d 项（使用临时目录，不修改源文件夹）；%s。", len(plan.IncludedFiles), exclCount, ignoreInfo),
		fmt.Sprintf("Uploading %d files, skipping %d item(s) via temp staging dir (source untouched); %s.", len(plan.IncludedFiles), exclCount, ignoreInfo),
	)
	const maxExcludedLines = 15
	limit := min(exclCount, maxExcludedLines)
	m.cachedExcludedLines = append([]string(nil), plan.ExcludedFiles[:limit]...)
	if exclCount > maxExcludedLines {
		m.cachedExcludedMore = m.tr(
			fmt.Sprintf("其余 %d 项未展开（可通过 CLI validate/publish --dry-run --json 查看）", exclCount-maxExcludedLines),
			fmt.Sprintf("...and %d more (use CLI validate/publish --dry-run --json to view all)", exclCount-maxExcludedLines),
		)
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
		m.toaster.Show(m.tr("保存 .workshopignore 失败", "Failed to save .workshopignore"), err.Error(), ui.ToastError)
		return false
	}
	m.ignoreDirty = false
	m.reports[it.FolderPath] = workshop.ValidateWithFilter(it, m.currentFilterOptions())
	m.rebuildDerivedCache()
	if strings.TrimSpace(m.editIgnoreText) == "" {
		m.toaster.Show(m.tr("已清空 .workshopignore", "Cleared .workshopignore"), it.FolderName, ui.ToastSuccess)
	} else {
		m.toaster.Show(m.tr("已保存 .workshopignore", "Saved .workshopignore"), it.FolderName, ui.ToastSuccess)
	}
	return true
}

func (m *Model) fillSampleWorkshopIgnore() {
	sample := workshop.SampleWorkshopIgnoreFor(m.uiLang)
	if strings.TrimSpace(m.editIgnoreText) == "" {
		m.editIgnoreText = sample
	} else {
		sep := "\n"
		if !strings.HasSuffix(m.editIgnoreText, "\n") {
			sep = "\n\n"
		}
		m.editIgnoreText += sep + sample
	}
	m.ignoreDirty = true
	m.rebuildFilterCacheForSelected()
	m.toaster.Show(m.tr("已填入常用模板", "Template inserted"), m.tr("点击“保存 .workshopignore”后生效。", "Click \"Save .workshopignore\" to apply."), ui.ToastInfo)
}

func (m *Model) rebuildSidebarSyncCache() {
	clear(m.cachedSidebarSync)
	for _, it := range m.items {
		idText := it.ID
		if idText == "" {
			idText = m.tr("未发布", "Unpublished")
		}
		rep := m.syncReports[it.FolderPath]
		if rep == nil {
			sub := idText
			if m.syncing && it.ID != "" {
				sub = idText + m.tr(" · 核对中...", " · Checking...")
			}
			m.cachedSidebarSync[it.FolderPath] = sidebarSyncInfo{sub: sub}
			continue
		}
		label := m.syncShortLabel(rep)
		sub := idText
		if label != "" && it.ID != "" {
			sub = idText + " · " + label
		} else if rep.Status == workshop.SyncUnpublished {
			sub = m.tr("未发布", "Unpublished")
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
		m.cachedSyncBadge = m.tr("未发布", "Unpublished")
		m.cachedSyncSummary = m.tr(
			"尚未绑定 Workshop ID（首次点击上传将创建新的创意工坊物品）。",
			"No Workshop ID assigned (first upload creates a new Workshop item).",
		)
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
			m.cachedSyncBadge = m.tr("核对中...", "Checking...")
			m.cachedSyncSummary = m.tr(
				"正在查询 Steam 创意工坊元数据并比对本地缓存文件哈希...",
				"Querying Steam Workshop metadata and comparing local cache SHA-256 hashes...",
			)
		} else {
			m.cachedSyncBadge = m.tr("未核对", "Not checked")
			m.cachedSyncSummary = m.tr(
				"点击“核对工坊版本”或“重新核对”对比在线版本与本地修改。",
				"Click \"Check Sync\" or \"Recheck\" to compare online Workshop with local files.",
			)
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
	m.cachedSyncBadge = m.syncBadgeLabel(rep)
	m.cachedSyncSummary = rep.FormatSummary(m.uiLang)

	var metaParts []string
	if rep.HasOnline && rep.OnlineTimeUpdated > 0 {
		metaParts = append(metaParts, m.tr("工坊更新: ", "Online: ")+formatUnixTime(rep.OnlineTimeUpdated))
	}
	if rep.HasLocalCache && rep.CacheTimeUpdated > 0 {
		metaParts = append(metaParts, m.tr("本地缓存: ", "Cache: ")+formatUnixTime(rep.CacheTimeUpdated))
	}
	if rep.LocalLatestModTime > 0 {
		metaParts = append(metaParts, m.tr("本地最新修改: ", "Local mtime: ")+formatUnixTime(rep.LocalLatestModTime))
	}
	if rep.HasLocalCache {
		metaParts = append(metaParts, m.tr(
			fmt.Sprintf("文件数: 本地 %d / 缓存 %d", rep.LocalFileCount, rep.SteamFileCount),
			fmt.Sprintf("Files: local %d / cache %d", rep.LocalFileCount, rep.SteamFileCount),
		))
	} else if rep.LocalFileCount > 0 {
		metaParts = append(metaParts, m.tr(
			fmt.Sprintf("本地文件数: %d", rep.LocalFileCount),
			fmt.Sprintf("Local files: %d", rep.LocalFileCount),
		))
	}
	m.cachedSyncMeta = strings.Join(metaParts, "  |  ")

	var md []string
	if rep.TitleChanged {
		md = append(md, m.tr(
			fmt.Sprintf("标题不同（工坊: %q）", rep.OnlineTitle),
			fmt.Sprintf("Title differs (online: %q)", rep.OnlineTitle),
		))
	}
	if rep.DescriptionChanged {
		md = append(md, m.tr("简介与工坊提交内容不一致", "Description differs from online"))
	}
	if rep.TagsChanged {
		md = append(md, m.tr(
			"标签不同（工坊: "+strings.Join(rep.OnlineTags, ", ")+"）",
			"Tags differ (online: "+strings.Join(rep.OnlineTags, ", ")+")",
		))
	}
	m.cachedSyncMetaDiff = strings.Join(md, m.tr("；", "; "))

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
			m.cachedSyncMoreText = m.tr(
				fmt.Sprintf("其余 %d 个变更文件未展开（可通过 CLI sync --json 查看完整列表）", total-maxDiffLines),
				fmt.Sprintf("...and %d more changed file(s) (use CLI sync --json to view all)", total-maxDiffLines),
			)
		} else {
			m.cachedSyncMoreText = ""
		}
	} else {
		m.cachedSyncDiffs = nil
		m.cachedSyncMoreText = ""
	}

	var notes []string
	if rep.OnlineError != "" {
		notes = append(notes, m.tr("在线查询异常: ", "Online query error: ")+rep.OnlineError)
	}
	if rep.PreviewNewerHint {
		notes = append(notes, m.tr(
			"提示: preview.png 修改时间晚于工坊更新时间（如更换过封面请推送更新）。",
			"Note: preview.png is newer than the online Workshop item.",
		))
	}
	if rep.HasLocalCache && rep.OnlinePrivate && rep.Status == workshop.SyncUpToDate {
		notes = append(notes, m.tr(
			"提示: 该工坊物品为私密状态，当前仅完成本地订阅缓存的文件哈希核对。",
			"Note: Item is private; only local cache SHA-256 hash comparison was performed.",
		))
	}
	m.cachedSyncNote = strings.Join(notes, " ")
}

func (m *Model) syncShortLabel(rep *workshop.SyncReport) string {
	switch rep.Status {
	case workshop.SyncUnpublished:
		return m.tr("未发布", "New")
	case workshop.SyncUpToDate:
		return m.tr("已同步", "Synced")
	case workshop.SyncLikelySynced:
		return m.tr("可能已同步", "Likely synced")
	case workshop.SyncCacheStale:
		return m.tr("缓存落后", "Cache stale")
	case workshop.SyncOutOfSync:
		n := rep.ChangedFileCount()
		if n > 0 {
			return m.tr(fmt.Sprintf("待推送(%d)", n), fmt.Sprintf("Out of sync (%d)", n))
		}
		return m.tr("待推送", "Out of sync")
	case workshop.SyncUnverified:
		return m.tr("未核对", "Unverified")
	default:
		return ""
	}
}

func (m *Model) syncBadgeLabel(rep *workshop.SyncReport) string {
	switch rep.Status {
	case workshop.SyncUnpublished:
		return m.tr("未发布", "Unpublished")
	case workshop.SyncUpToDate:
		return m.tr("已同步", "Synced")
	case workshop.SyncLikelySynced:
		return m.tr("可能已同步", "Likely synced")
	case workshop.SyncCacheStale:
		return m.tr("缓存落后", "Cache stale")
	case workshop.SyncOutOfSync:
		return m.tr("待推送", "Out of sync")
	case workshop.SyncUnverified:
		return m.tr("无法在线核对", "Unverified")
	default:
		return m.tr("未核对", "Not checked")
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
	if targetFolder == "" {
		m.startSyncCheckFolders(nil, manual)
		return
	}
	m.startSyncCheckFolders([]string{targetFolder}, manual)
}

func (m *Model) startSyncCheckFolders(folders []string, manual bool) {
	if m.syncing {
		return
	}
	filterSet := make(map[string]bool, len(folders))
	for _, f := range folders {
		if f != "" {
			filterSet[f] = true
		}
	}
	var targets []*workshop.Item
	for _, it := range m.items {
		if len(filterSet) > 0 && !filterSet[it.FolderPath] && !filterSet[it.FolderName] {
			continue
		}
		cp := cloneWorkshopItem(it)
		targets = append(targets, &cp)
	}
	if len(targets) == 0 {
		if manual {
			m.toaster.Show(m.tr("无可核对 Mod", "No mods to check"), m.tr("当前列表为空。", "The mod list is empty."), ui.ToastInfo)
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

func (m *Model) findItemByPath(folderPath string) *workshop.Item {
	for _, it := range m.items {
		if it.FolderPath == folderPath {
			return it
		}
	}
	return nil
}

func (m *Model) findDuplicateIDOwner(folderPath, id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	for _, it := range m.items {
		if it.FolderPath != folderPath && strings.TrimSpace(it.ID) == id {
			return it.FolderName
		}
	}
	return ""
}

func (m *Model) saveCurrent() bool {
	it := m.selectedItem()
	if it == nil {
		return false
	}
	id := strings.TrimSpace(m.editID)
	if id != "" && !workshop.IsValidSteamID(id) {
		m.toaster.Show(m.tr("Workshop ID 无效", "Invalid Workshop ID"), m.tr("必须为纯数字或留空（首次上传自动创建）。", "Must be digits only or empty (created on first upload)."), ui.ToastError)
		return false
	}
	if other := m.findDuplicateIDOwner(it.FolderPath, id); other != "" {
		m.toaster.Show(
			m.tr("Workshop ID 重复", "Duplicate Workshop ID"),
			m.tr(
				fmt.Sprintf("ID %s 已被 %s 使用，已阻止保存以防覆盖错误工坊物品。", id, other),
				fmt.Sprintf("ID %s is already used by %s; save blocked to prevent overwriting the wrong Workshop item.", id, other),
			),
			ui.ToastError,
		)
		return false
	}
	it.ID = id
	it.Title = m.editTitle
	it.Description = m.editDesc
	it.Visibility = workshop.IntToVisibility(m.editVisibilityIdx)
	it.Tags = m.selectedTags()

	if err := workshop.WriteWorkshopTxt(it); err != nil {
		m.toaster.Show(m.tr("保存失败", "Save failed"), err.Error(), ui.ToastError)
		return false
	}
	m.flushActiveTranslation()
	i18n := m.currentWorkshopI18n()
	if err := workshop.WriteWorkshopI18n(it.FolderPath, i18n); err != nil {
		m.toaster.Show(m.tr("保存多语言配置失败", "Failed to save workshop_i18n.json"), err.Error(), ui.ToastError)
		return false
	}
	m.dirty = false
	m.i18nDirty = false
	m.lastUploadURL = it.WorkshopURL()
	m.reports[it.FolderPath] = workshop.ValidateWithFilter(it, m.currentFilterOptions())
	m.rebuildDerivedCache()
	if _, checked := m.syncReports[it.FolderPath]; checked && it.ID != "" {
		m.StartSyncCheck(it.FolderPath, false)
	}
	m.toaster.Show(m.tr("已保存 workshop.txt", "Saved workshop.txt"), it.FolderName, ui.ToastSuccess)
	return true
}

func (m *Model) revalidateCurrent() {
	it := m.selectedItem()
	if it == nil {
		return
	}
	if other := m.findDuplicateIDOwner(it.FolderPath, strings.TrimSpace(it.ID)); other != "" {
		m.toaster.Show(
			m.tr("Workshop ID 重复", "Duplicate Workshop ID"),
			m.tr(
				fmt.Sprintf("ID %s 已被 %s 使用，已阻止上传以防覆盖错误工坊物品。", strings.TrimSpace(it.ID), other),
				fmt.Sprintf("ID %s is already used by %s; upload blocked to prevent overwriting the wrong Workshop item.", strings.TrimSpace(it.ID), other),
			),
			ui.ToastError,
		)
		return
	}
	rep := workshop.ValidateWithFilter(it, m.currentFilterOptions())
	m.reports[it.FolderPath] = rep
	m.reloadPreviewBitmap(false)
	m.rebuildDerivedCache()
	if rep.Valid() {
		m.toaster.Show(m.tr("校验通过", "Validation passed"), it.FolderName, ui.ToastSuccess)
	} else {
		m.toaster.Show(m.tr("校验未通过", "Validation failed"), m.tr(fmt.Sprintf("发现 %d 个问题", len(rep.Issues)), fmt.Sprintf("%d issue(s) found", len(rep.Issues))), ui.ToastWarning)
	}
}

func (m *Model) openWorkshopURL(rawURL string) {
	u := strings.TrimSpace(rawURL)
	if u == "" || m.openURL == nil {
		return
	}
	if err := m.openURL(u); err != nil {
		m.toaster.Show(m.tr("打开浏览器失败", "Failed to open browser"), err.Error(), ui.ToastError)
	}
}

func (m *Model) clearPreviewBitmapCache() {
	m.cachedPreviewBitmap = gfx.Bitmap{}
	m.cachedPreviewPath = ""
	m.cachedPreviewModTime = time.Time{}
	m.cachedPreviewSize = 0
}

func (m *Model) reloadPreviewBitmap(force bool) {
	it := m.selectedItem()
	if it == nil {
		m.clearPreviewBitmapCache()
		return
	}
	p := it.PreviewImage()
	st, err := os.Stat(p)
	if err != nil || st.IsDir() {
		m.clearPreviewBitmapCache()
		return
	}
	if !force &&
		m.cachedPreviewPath == p &&
		m.cachedPreviewModTime.Equal(st.ModTime()) &&
		m.cachedPreviewSize == st.Size() &&
		m.cachedPreviewBitmap.Width > 0 {
		return
	}
	m.nextBitmapID++
	bm, err := loadPreviewBitmapFile(p, m.nextBitmapID)
	if err != nil {
		m.clearPreviewBitmapCache()
		return
	}
	m.cachedPreviewBitmap = bm
	m.cachedPreviewPath = p
	m.cachedPreviewModTime = st.ModTime()
	m.cachedPreviewSize = st.Size()
}

func (m *Model) generateDefaultPreview() {
	it := m.selectedItem()
	if it == nil {
		return
	}
	if err := workshop.GenerateDefaultPreview(it.PreviewImage(), m.editTitle); err != nil {
		m.toaster.Show(m.tr("生成预览图失败", "Failed to generate preview"), err.Error(), ui.ToastError)
		return
	}
	m.reloadPreviewBitmap(true)
	m.revalidateCurrent()
	m.toaster.Show(m.tr("已生成 512x512 预览图", "Generated 512x512 preview"), it.PreviewImage(), ui.ToastSuccess)
}

func (m *Model) importPreview() {
	it := m.selectedItem()
	if it == nil {
		return
	}
	src := strings.Trim(strings.TrimSpace(m.previewSrcPath), `"`)
	if src == "" {
		m.toaster.Show(m.tr("请输入图片路径", "Enter an image path"), m.tr("支持 PNG 或 JPEG 格式。", "PNG or JPEG is supported."), ui.ToastError)
		return
	}
	if _, err := os.Stat(src); err != nil {
		m.toaster.Show(m.tr("文件不存在", "File not found"), src, ui.ToastError)
		return
	}
	if err := workshop.ConvertToPreview(src, it.PreviewImage()); err != nil {
		m.toaster.Show(m.tr("转换预览图失败", "Failed to convert preview"), err.Error(), ui.ToastError)
		return
	}
	m.showPreviewModal = false
	m.previewSrcPath = ""
	m.reloadPreviewBitmap(true)
	m.revalidateCurrent()
	m.toaster.Show(m.tr("预览图已导入并裁剪为 512x512", "Preview imported (512x512)"), filepath.Base(src), ui.ToastSuccess)
}

func (m *Model) createNewMod() {
	folder := strings.TrimSpace(m.newFolder)
	if folder == "" {
		m.toaster.Show(m.tr("创建失败", "Create failed"), m.tr("文件夹名不能为空。", "Folder name is required."), ui.ToastError)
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
		m.toaster.Show(m.tr("创建失败", "Create failed"), err.Error(), ui.ToastError)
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
	m.toaster.Show(m.tr("已创建新 Mod", "Created new mod"), it.FolderName, ui.ToastSuccess)
}

func (m *Model) openConfirmUpload() {
	it := m.selectedItem()
	if it == nil || m.isFolderActiveInQueue(it.FolderPath) {
		return
	}
	if !m.saveCurrent() {
		return
	}
	if m.ignoreDirty && !m.saveWorkshopIgnore() {
		return
	}
	if other := m.findDuplicateIDOwner(it.FolderPath, strings.TrimSpace(it.ID)); other != "" {
		m.toaster.Show(
			m.tr("Workshop ID 重复", "Duplicate Workshop ID"),
			m.tr(
				fmt.Sprintf("ID %s 已被 %s 使用，已阻止上传以防覆盖错误工坊物品。", strings.TrimSpace(it.ID), other),
				fmt.Sprintf("ID %s is already used by %s; upload blocked to prevent overwriting the wrong Workshop item.", strings.TrimSpace(it.ID), other),
			),
			ui.ToastError,
		)
		return
	}
	rep := workshop.ValidateWithFilter(it, m.currentFilterOptions())
	m.reports[it.FolderPath] = rep
	m.reloadPreviewBitmap(false)
	m.rebuildDerivedCache()
	if !rep.Valid() {
		m.toaster.Show(m.tr("无法上传", "Cannot upload"), m.tr(fmt.Sprintf("请先修复 %d 个校验问题。", len(rep.Issues)), fmt.Sprintf("Fix %d validation issue(s) first.", len(rep.Issues))), ui.ToastError)
		return
	}
	m.showConfirmModal = true
}

func (m *Model) startUpload() {
	it := m.selectedItem()
	if it == nil || m.isFolderActiveInQueue(it.FolderPath) {
		return
	}
	// Snapshot everything on the window thread before enqueueing the job.
	job := m.newUploadJob(it, m.editChangeNote, m.currentFilterOptions(), m.currentWorkshopI18n())
	m.showConfirmModal = false
	m.lastUploadErr = ""
	m.enqueueUploadJobs([]*uploadJob{job}, false)
}

// OnWake applies background upload queue and sync snapshots on the window thread.
func (m *Model) OnWake() bool {
	m.mu.Lock()
	events := m.pendingEvents
	m.pendingEvents = nil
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
				m.toaster.Show(m.tr("版本核对完成", "Sync check complete"), m.tr(
					fmt.Sprintf("发现 %d 个 Mod 有未推送改动。", outOfSync),
					fmt.Sprintf("%d mod(s) have unpushed changes.", outOfSync),
				), ui.ToastWarning)
			} else {
				m.toaster.Show(m.tr("版本核对完成", "Sync check complete"), m.tr(
					fmt.Sprintf("已核对 %d 个 Mod。", len(syncSnap.reports)),
					fmt.Sprintf("Checked %d mod(s).", len(syncSnap.reports)),
				), ui.ToastSuccess)
			}
		}
	}

	if len(events) > 0 {
		changed = true
		for _, ev := range events {
			job := m.findUploadJob(ev.jobID)
			applyCreatedID := func() {
				if !ev.createdNew || ev.newID == "" {
					return
				}
				if targetItem := m.findItemByPath(ev.folderPath); targetItem != nil {
					targetItem.ID = ev.newID
				}
				if m.loadedFolder == ev.folderPath {
					m.editID = ev.newID
					m.rebuildDerivedCache()
				}
				if job != nil {
					job.workshopID = ev.newID
					job.createdNew = true
					job.item.ID = ev.newID
				}
				m.rebuildSidebarSyncCache()
			}

			switch ev.kind {
			case eventJobStarted:
				if job != nil {
					job.status = jobUploading
					job.startedAt = ev.ts
					job.statusText = ev.statusText
				}
				m.uploading = true
				m.uploadingFolder = ev.folderName
				m.uploadStatus = ev.statusText
				m.uploadProcessed = 0
				m.uploadTotal = 0

			case eventJobCreatedID:
				applyCreatedID()
				if job != nil {
					job.statusText = ev.statusText
					job.needsEULA = job.needsEULA || ev.needsEULA
				}
				m.uploading = true
				m.uploadingFolder = ev.folderName
				m.uploadStatus = ev.statusText

			case eventJobProgress:
				applyCreatedID()
				if job != nil {
					job.status = jobUploading
					job.statusText = ev.statusText
					job.processed = ev.processed
					job.total = ev.total
					if ev.excludedCount > 0 {
						job.excludedCount = ev.excludedCount
					}
				}
				m.uploading = true
				m.uploadingFolder = ev.folderName
				m.uploadStatus = ev.statusText
				m.uploadProcessed = ev.processed
				m.uploadTotal = ev.total

			case eventJobDone:
				applyCreatedID()
				if job != nil {
					job.status = ev.status
					job.statusText = ev.statusText
					job.processed = ev.processed
					job.total = ev.total
					job.resultURL = ev.resultURL
					job.errMsg = ev.errMsg
					job.needsEULA = job.needsEULA || ev.needsEULA
					job.finishedAt = ev.ts
					if ev.excludedCount > 0 {
						job.excludedCount = ev.excludedCount
					}
				}
				sameSelection := m.loadedFolder == ev.folderPath
				switch ev.status {
				case jobSucceeded:
					m.activeRunSucceeded = append(m.activeRunSucceeded, ev.folderPath)
					m.uploadStatus = ev.statusText
					m.uploadProcessed = ev.processed
					m.uploadTotal = ev.total
					if sameSelection {
						m.lastUploadURL = ev.resultURL
						m.lastUploadErr = ""
						m.rebuildDerivedCache()
					}
					if !m.activeRunBatch {
						if ev.needsEULA {
							m.toaster.Show(m.tr("上传成功（需同意协议）", "Uploaded (EULA required)"), ev.folderName+": "+m.tr("请在 Steam 中接受创意工坊法律协议。", "Please accept the Steam Workshop Subscriber Agreement in Steam."), ui.ToastWarning)
						} else {
							m.toaster.Show(m.tr("上传成功", "Upload succeeded"), ev.folderName+" · "+ev.resultURL, ui.ToastSuccess)
						}
					}
				case jobFailed:
					m.activeRunFailed++
					m.uploadStatus = m.tr("上传失败", "Upload failed")
					if sameSelection {
						m.lastUploadErr = ev.errMsg
					}
					if !m.activeRunBatch {
						m.toaster.Show(m.tr("上传失败", "Upload failed"), ev.folderName+": "+ev.errMsg, ui.ToastError)
					}
				case jobCancelled:
					m.activeRunCancelled++
					m.uploadStatus = m.tr("已取消", "Cancelled")
					if !m.activeRunBatch {
						m.toaster.Show(m.tr("上传已取消", "Upload cancelled"), ev.folderName, ui.ToastWarning)
					}
				}

			case eventWorkerStopped:
				if !m.hasActiveUploadJobs() {
					m.uploading = false
					m.uploadingFolder = ""
				}
				if m.activeRunBatch {
					msg := m.tr(
						fmt.Sprintf("成功 %d 个，失败 %d 个，取消 %d 个。", len(m.activeRunSucceeded), m.activeRunFailed, m.activeRunCancelled),
						fmt.Sprintf("Succeeded: %d, failed: %d, cancelled: %d.", len(m.activeRunSucceeded), m.activeRunFailed, m.activeRunCancelled),
					)
					kind := ui.ToastSuccess
					if m.activeRunFailed > 0 {
						kind = ui.ToastError
					} else if m.activeRunCancelled > 0 {
						kind = ui.ToastWarning
					}
					m.toaster.Show(m.tr("批量上传完成", "Batch upload complete"), msg, kind)
				}
				if len(m.activeRunSucceeded) == 1 {
					m.StartSyncCheck(m.activeRunSucceeded[0], false)
				} else if len(m.activeRunSucceeded) > 1 {
					m.startSyncCheckFolders(m.activeRunSucceeded, false)
				}
				m.activeRunBatch = false
				m.activeRunSucceeded = nil
				m.activeRunFailed = 0
				m.activeRunCancelled = 0
			}
		}
		m.rebuildQueueCache()
	}

	return changed
}
