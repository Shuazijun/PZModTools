package workshop

import (
	"bufio"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
)

const MaxPreviewBytes int64 = 1024000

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
		report.add("MissingContents", "缺少 Contents/ 目录", contentDir)
		return report
	}

	cf, err := NewContentFilter(item, opts)
	if err != nil {
		report.add("IOError", "读取过滤规则失败: "+err.Error(), item.FolderPath)
		cf, _ = NewContentFilter(nil, FilterOptions{Disabled: true})
	}

	// Validate preview.png
	validatePreview(item.PreviewImage(), report)

	// Validate Contents/ top level
	entries, err := os.ReadDir(contentDir)
	if err != nil {
		report.add("IOError", "无法读取 Contents/ 目录: "+err.Error(), contentDir)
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
			report.add("FileNotAllowedInContents", "Contents/ 下不允许直接放置文件", full)
			continue
		}
		switch e.Name() {
		case "buildings", "creative":
			// Allowed with no extra structure rules in SteamWorkshopItem.
		case "mods":
			validateModsFolder(full, cf, report)
		default:
			report.add("FolderNotAllowedInContents", "Contents/ 下只允许 buildings/、creative/、mods/ 子目录", full)
		}
	}
	if includedTop == 0 {
		report.add("EmptyContentsFolder", "Contents/ 目录为空", contentDir)
	}

	// Recursive forbidden file type check across Contents/
	validateFileTypes(contentDir, cf, report)

	item.ModIDs = report.ModIDs
	item.MapFolders = report.MapFolders
	item.HasMod = report.HasMod
	item.HasMap = report.HasMap
	return report
}

func validatePreview(path string, report *ValidationReport) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		report.add("PreviewNotFound", "缺少 preview.png 预览图", path)
		return
	}
	report.PreviewBytes = info.Size()
	if info.Size() > MaxPreviewBytes {
		report.add("PreviewFileSize", fmt.Sprintf("preview.png 体积超出限制（%d > %d 字节）", info.Size(), MaxPreviewBytes), path)
	}

	f, err := os.Open(path)
	if err != nil {
		report.add("PreviewFormat", "无法读取 preview.png: "+err.Error(), path)
		return
	}
	defer f.Close()

	cfg, err := png.DecodeConfig(f)
	if err != nil {
		report.add("PreviewFormat", "preview.png 不是有效的 PNG 图片: "+err.Error(), path)
		return
	}
	report.PreviewWidth = cfg.Width
	report.PreviewHeight = cfg.Height
	if cfg.Width != cfg.Height || (cfg.Width != 256 && cfg.Width != 512) {
		report.add("PreviewDimensions", fmt.Sprintf("preview.png 尺寸必须为 256x256 或 512x512（当前 %dx%d）", cfg.Width, cfg.Height), path)
	}
}

func validateModsFolder(dir string, cf *ContentFilter, report *ValidationReport) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		report.add("IOError", "无法读取 mods/ 目录: "+err.Error(), dir)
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
			report.add("FileNotAllowedInMods", "Contents/mods/ 下不允许直接放置文件", full)
			continue
		}
		validateModFolder(full, report)
		atLeastOneMod = true
	}
	if !atLeastOneMod {
		report.add("EmptyModsFolder", "Contents/mods/ 目录为空", dir)
		return
	}
	report.HasMod = true
}

func validateModFolder(dir string, report *ValidationReport) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		report.add("IOError", "无法读取 Mod 目录: "+err.Error(), dir)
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
			report.add("MissingModDotInfo", "Build 42 要求在 common/mod.info 或版本目录（如 42/mod.info）中提供 mod.info（仅发现根目录 mod.info）", rootInfo)
		} else {
			report.add("MissingModDotInfo", "缺少 common/mod.info 或版本目录（如 42/mod.info）", dir)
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
		report.add("MissingModDotInfo", "无法打开 mod.info: "+err.Error(), path)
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
		report.add("IOError", "读取 mod.info 失败: "+err.Error(), path)
		return false
	}
	if modID == "" {
		report.add("InvalidModDotInfo", "mod.info 中缺少有效的 id= 字段", path)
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
		report.add("IOError", "无法读取 maps/ 目录: "+err.Error(), mapsDir)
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
			report.add("MissingMapDotInfo", "地图目录缺少 map.info", mapDir)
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
			report.add("IOError", "遍历目录失败: "+err.Error(), path)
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
				report.add("FileTypeNotAllowed", fmt.Sprintf("禁止包含 %s 类型文件", ext), path)
				break
			}
		}
		return nil
	})
	if err != nil {
		report.add("IOError", "检查文件类型失败: "+err.Error(), root)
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
