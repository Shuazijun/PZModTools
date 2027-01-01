package workshop

import (
	"bufio"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	"pzmodtools/internal/uilang"
)

const (
	MaxPreviewBytes     int64 = 1024000
	MaxTitleBytes             = 128
	MaxDescriptionBytes       = 8000
)

// ValidationIssue describes a single rule violation matching SteamWorkshopItem.validateContents().
type ValidationIssue struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Path    string `json:"path,omitempty"`
}

func (v ValidationIssue) String() string {
	if v.Path != "" {
		return fmt.Sprintf("[%s] %s (%s)", v.Code, v.Message, v.Path)
	}
	return fmt.Sprintf("[%s] %s", v.Code, v.Message)
}

// ValidationReport holds all validation findings and discovered mod/map metadata.
type ValidationReport struct {
	Issues        []ValidationIssue `json:"issues"`
	ModIDs        []string          `json:"modIds"`
	MapFolders    []string          `json:"mapFolders"`
	HasMod        bool              `json:"hasMod"`
	HasMap        bool              `json:"hasMap"`
	PreviewWidth  int               `json:"previewWidth"`
	PreviewHeight int               `json:"previewHeight"`
	PreviewBytes  int64             `json:"previewBytes"`
}

func (r *ValidationReport) Valid() bool {
	return r != nil && len(r.Issues) == 0
}

func (r *ValidationReport) add(code, message, path string) {
	r.Issues = append(r.Issues, ValidationIssue{
		Code:    code,
		Message: message,
		Path:    path,
	})
}

var forbiddenExts = []string{".exe", ".dll", ".bat", ".app", ".dylib", ".sh", ".so", ".zip"}

// Validate checks item against the exact rules from SteamWorkshopItem.validateContents()
// using DefaultFilterOptions() and populates item.ModIDs, item.MapFolders, item.HasMod, item.HasMap.
func Validate(item *Item) *ValidationReport {
	return ValidateWithFilter(item, DefaultFilterOptions())
}

// ValidateWithFilter validates item while skipping files and directories excluded by opts.
func ValidateWithFilter(item *Item, opts FilterOptions) *ValidationReport {
	report := &ValidationReport{}
	item.ModIDs = nil
	item.MapFolders = nil
	item.HasMod = false
	item.HasMap = false

	contentDir := item.ContentFolder()
	info, err := os.Stat(contentDir)
	if err != nil || !info.IsDir() {
		report.add("MissingContents", uilang.Pick("缺少 Contents/ 目录", "Missing Contents/ directory"), contentDir)
		return report
	}

	cf, err := NewContentFilter(item, opts)
	if err != nil {
		report.add("IOError", uilang.Pick("读取过滤规则失败: ", "Failed to read filter rules: ")+err.Error(), item.FolderPath)
		cf, _ = NewContentFilter(nil, FilterOptions{Disabled: true})
	}

	// Validate preview.png
	validatePreview(item.PreviewImage(), report)

	// Validate Contents/ top level
	entries, err := os.ReadDir(contentDir)
	if err != nil {
		report.add("IOError", uilang.Pick("无法读取 Contents/ 目录: ", "Failed to read Contents/ directory: ")+err.Error(), contentDir)
		return report
	}
	includedTop := 0
	for _, e := range entries {
		rel := e.Name()
		if cf.Enabled() && !cf.ShouldInclude(rel, e.IsDir()) && (!e.IsDir() || !cf.HasNegationUnder(rel)) {
			continue
		}
		includedTop++
		full := filepath.Join(contentDir, e.Name())
		if !e.IsDir() {
			report.add("FileNotAllowedInContents", uilang.Pick("Contents/ 下不允许直接放置文件", "Files are not allowed directly under Contents/"), full)
			continue
		}
		switch e.Name() {
		case "buildings", "creative":
			// Allowed with no extra structure rules in SteamWorkshopItem.
		case "mods":
			validateModsFolder(full, cf, report)
		default:
			report.add("FolderNotAllowedInContents", uilang.Pick("Contents/ 下只允许 buildings/、creative/、mods/ 子目录", "Only buildings/, creative/, and mods/ subdirectories are allowed under Contents/"), full)
		}
	}
	if includedTop == 0 {
		report.add("EmptyContentsFolder", uilang.Pick("Contents/ 目录为空", "Contents/ directory is empty"), contentDir)
	}

	// Recursive forbidden file type check across Contents/
	validateFileTypes(contentDir, cf, report)

	item.ModIDs = report.ModIDs
	item.MapFolders = report.MapFolders
	item.HasMod = report.HasMod
	item.HasMap = report.HasMap

	validateSteamLimits(item, report)
	return report
}

func validateSteamLimits(item *Item, report *ValidationReport) {
	if len(item.Title) > MaxTitleBytes {
		report.add("TitleTooLong", uilang.Pick(
			fmt.Sprintf("标题超过 Steam 官方 UTF-8 上限（%d > %d 字节）", len(item.Title), MaxTitleBytes),
			fmt.Sprintf("Title exceeds Steam UTF-8 limit (%d > %d bytes)", len(item.Title), MaxTitleBytes),
		), item.WorkshopTxtPath())
	}
	submitDesc := item.SubmitDescription()
	if len(submitDesc) > MaxDescriptionBytes {
		report.add("DescriptionTooLong", uilang.Pick(
			fmt.Sprintf("提交描述超过 Steam 官方 UTF-8 上限（%d > %d 字节，含自动附加 ID）", len(submitDesc), MaxDescriptionBytes),
			fmt.Sprintf("Submit description exceeds Steam UTF-8 limit (%d > %d bytes, including appended IDs)", len(submitDesc), MaxDescriptionBytes),
		), item.WorkshopTxtPath())
	}
	if i18n, exists, err := ReadWorkshopI18n(item.FolderPath); err == nil && exists && i18n != nil {
		i18nPath := WorkshopI18nPath(item.FolderPath)
		for _, lang := range i18n.OrderedLanguages() {
			loc := i18n.Translations[lang]
			if len(loc.Title) > MaxTitleBytes {
				report.add("LocalizedTitleTooLong", uilang.Pick(
					fmt.Sprintf("多语言标题 [%s] 超过 Steam UTF-8 上限（%d > %d 字节）", lang, len(loc.Title), MaxTitleBytes),
					fmt.Sprintf("Localized title [%s] exceeds Steam UTF-8 limit (%d > %d bytes)", lang, len(loc.Title), MaxTitleBytes),
				), i18nPath)
			}
			if strings.TrimSpace(loc.Description) != "" {
				locDesc := item.SubmitDescriptionFor(loc.Description)
				if len(locDesc) > MaxDescriptionBytes {
					report.add("LocalizedDescriptionTooLong", uilang.Pick(
						fmt.Sprintf("多语言提交描述 [%s] 超过 Steam UTF-8 上限（%d > %d 字节，含自动附加 ID）", lang, len(locDesc), MaxDescriptionBytes),
						fmt.Sprintf("Localized submit description [%s] exceeds Steam UTF-8 limit (%d > %d bytes, including appended IDs)", lang, len(locDesc), MaxDescriptionBytes),
					), i18nPath)
				}
			}
		}
	}
}

func validatePreview(path string, report *ValidationReport) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		report.add("PreviewNotFound", uilang.Pick("缺少 preview.png 预览图", "Missing preview.png image"), path)
		return
	}
	report.PreviewBytes = info.Size()
	if info.Size() > MaxPreviewBytes {
		report.add("PreviewFileSize", uilang.Pick(
			fmt.Sprintf("preview.png 体积超出限制（%d > %d 字节）", info.Size(), MaxPreviewBytes),
			fmt.Sprintf("preview.png exceeds size limit (%d > %d bytes)", info.Size(), MaxPreviewBytes),
		), path)
	}

	f, err := os.Open(path)
	if err != nil {
		report.add("PreviewFormat", uilang.Pick("无法读取 preview.png: ", "Failed to read preview.png: ")+err.Error(), path)
		return
	}
	defer f.Close()

	cfg, err := png.DecodeConfig(f)
	if err != nil {
		report.add("PreviewFormat", uilang.Pick("preview.png 不是有效的 PNG 图片: ", "preview.png is not a valid PNG image: ")+err.Error(), path)
		return
	}
	report.PreviewWidth = cfg.Width
	report.PreviewHeight = cfg.Height
	if cfg.Width != cfg.Height || (cfg.Width != 256 && cfg.Width != 512) {
		report.add("PreviewDimensions", uilang.Pick(
			fmt.Sprintf("preview.png 尺寸必须为 256x256 或 512x512（当前 %dx%d）", cfg.Width, cfg.Height),
			fmt.Sprintf("preview.png must be 256x256 or 512x512 (got %dx%d)", cfg.Width, cfg.Height),
		), path)
	}
}

func validateModsFolder(dir string, cf *ContentFilter, report *ValidationReport) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		report.add("IOError", uilang.Pick("无法读取 mods/ 目录: ", "Failed to read mods/ directory: ")+err.Error(), dir)
		return
	}
	atLeastOneMod := false
	for _, e := range entries {
		rel := "mods/" + e.Name()
		if cf != nil && cf.Enabled() && !cf.ShouldInclude(rel, e.IsDir()) && (!e.IsDir() || !cf.HasNegationUnder(rel)) {
			continue
		}
		full := filepath.Join(dir, e.Name())
		if !e.IsDir() {
			report.add("FileNotAllowedInMods", uilang.Pick("Contents/mods/ 下不允许直接放置文件", "Files are not allowed directly under Contents/mods/"), full)
			continue
		}
		validateModFolder(full, report)
		atLeastOneMod = true
	}
	if !atLeastOneMod {
		report.add("EmptyModsFolder", uilang.Pick("Contents/mods/ 目录为空", "Contents/mods/ directory is empty"), dir)
		return
	}
	report.HasMod = true
}

func validateModFolder(dir string, report *ValidationReport) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		report.add("IOError", uilang.Pick("无法读取 Mod 目录: ", "Failed to read mod directory: ")+err.Error(), dir)
		return
	}
	foundModInfo := false
	for _, e := range entries {
		if !e.IsDir() {
			// Legacy / B41 root mod.info check: still parsed if present, but B42 requires common/ or version dir.
			continue
		}
		name := e.Name()
		if name == "common" || isVersionDirName(name) {
			subDir := filepath.Join(dir, name)
			mediaDir := filepath.Join(subDir, "media")
			if dirExists(mediaDir) {
				validateMediaFolder(mediaDir, report)
			}
			modInfo := filepath.Join(subDir, "mod.info")
			if fileExists(modInfo) {
				if validateModDotInfo(modInfo, report) {
					foundModInfo = true
				}
			}
		}
	}

	if !foundModInfo {
		// Check root mod.info to give a clearer hint for legacy/B41 mods.
		rootInfo := filepath.Join(dir, "mod.info")
		if fileExists(rootInfo) {
			report.add("MissingModDotInfo", uilang.Pick(
				"Build 42 要求在 common/mod.info 或版本目录（如 42/mod.info）中提供 mod.info（仅发现根目录 mod.info）",
				"Build 42 requires mod.info in common/mod.info or a version folder (e.g. 42/mod.info); only root mod.info was found",
			), rootInfo)
		} else {
			report.add("MissingModDotInfo", uilang.Pick(
				"缺少 common/mod.info 或版本目录（如 42/mod.info）",
				"Missing common/mod.info or version folder (e.g. 42/mod.info)",
			), dir)
		}
	}
}

func isVersionDirName(name string) bool {
	if name == "" {
		return false
	}
	// Matches "41", "42", "42.0", "42.18", etc.
	parts := strings.Split(name, ".")
	if len(parts) > 3 {
		return false
	}
	for _, p := range parts {
		if p == "" {
			return false
		}
		for i := 0; i < len(p); i++ {
			if p[i] < '0' || p[i] > '9' {
				return false
			}
		}
	}
	return true
}

func validateModDotInfo(path string, report *ValidationReport) bool {
	f, err := os.Open(path)
	if err != nil {
		report.add("MissingModDotInfo", uilang.Pick("无法打开 mod.info: ", "Failed to open mod.info: ")+err.Error(), path)
		return false
	}
	defer f.Close()

	var modID string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimPrefix(sc.Text(), "\uFEFF")
		if strings.HasPrefix(line, "id=") {
			modID = strings.TrimSpace(strings.TrimPrefix(line, "id="))
			break
		}
	}
	if err := sc.Err(); err != nil {
		report.add("IOError", uilang.Pick("读取 mod.info 失败: ", "Failed to read mod.info: ")+err.Error(), path)
		return false
	}
	if modID == "" {
		report.add("InvalidModDotInfo", uilang.Pick("mod.info 中缺少有效的 id= 字段", "Missing valid id= field in mod.info"), path)
		return false
	}
	if !containsString(report.ModIDs, modID) {
		report.ModIDs = append(report.ModIDs, modID)
	}
	return true
}

func validateMediaFolder(dir string, report *ValidationReport) {
	mapsDir := filepath.Join(dir, "maps")
	if !dirExists(mapsDir) {
		return
	}
	entries, err := os.ReadDir(mapsDir)
	if err != nil {
		report.add("IOError", uilang.Pick("无法读取 maps/ 目录: ", "Failed to read maps/ directory: ")+err.Error(), mapsDir)
		return
	}
	atLeastOneMap := false
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		mapDir := filepath.Join(mapsDir, e.Name())
		mapInfo := filepath.Join(mapDir, "map.info")
		if !fileExists(mapInfo) {
			report.add("MissingMapDotInfo", uilang.Pick("地图目录缺少 map.info", "Map directory is missing map.info"), mapDir)
		} else if !containsString(report.MapFolders, e.Name()) {
			report.MapFolders = append(report.MapFolders, e.Name())
		}
		atLeastOneMap = true
	}
	if atLeastOneMap {
		report.HasMap = true
	}
}

func validateFileTypes(root string, cf *ContentFilter, report *ValidationReport) {
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			report.add("IOError", uilang.Pick("遍历目录失败: ", "Failed to walk directory: ")+err.Error(), path)
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr == nil {
			slashRel := filepath.ToSlash(rel)
			if slashRel != "." && cf != nil && cf.Enabled() {
				if d.IsDir() {
					if !cf.ShouldInclude(slashRel, true) && !cf.HasNegationUnder(slashRel) {
						return filepath.SkipDir
					}
					return nil
				}
				if !cf.ShouldInclude(slashRel, false) {
					return nil
				}
			}
		}
		if d.IsDir() {
			return nil
		}
		name := d.Name()
		lower := strings.ToLower(name)
		if strings.HasSuffix(lower, "pyramid.zip") {
			return nil
		}
		for _, ext := range forbiddenExts {
			if strings.HasSuffix(name, ext) {
				report.add("FileTypeNotAllowed", uilang.Pick(
					fmt.Sprintf("禁止包含 %s 类型文件", ext),
					fmt.Sprintf("Forbidden file type %s is not allowed", ext),
				), path)
				break
			}
		}
		return nil
	})
	if err != nil {
		report.add("IOError", uilang.Pick("检查文件类型失败: ", "Failed to check file types: ")+err.Error(), root)
	}
}

func containsString(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}
