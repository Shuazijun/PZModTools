package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"

	"pzmodtools/internal/steamugc"
	"pzmodtools/internal/workshop"
)

type jsonResponse struct {
	OK      bool   `json:"ok"`
	Command string `json:"command"`
	Data    any    `json:"data,omitempty"`
	Error   string `json:"error,omitempty"`
}

func emitJSON(w io.Writer, ok bool, command string, data any, errMsg string) {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(jsonResponse{
		OK:      ok,
		Command: command,
		Data:    data,
		Error:   errMsg,
	})
}

func failOut(stdout, stderr io.Writer, asJSON bool, command string, code int, msg string) int {
	if asJSON {
		emitJSON(stdout, false, command, nil, msg)
	} else {
		fmt.Fprintln(stderr, msg)
	}
	return code
}

// Run executes CLI subcommands. Returns process exit code.
func Run(args []string, stdout, stderr io.Writer, openPub func(dll string) (steamugc.Publisher, error)) int {
	if len(args) == 0 {
		printUsage(stdout)
		return 0
	}
	if openPub == nil {
		openPub = steamugc.OpenClient
	}

	cmd := args[0]
	rest := args[1:]
	switch cmd {
	case "list":
		return cmdList(rest, stdout, stderr)
	case "info":
		return cmdInfo(rest, stdout, stderr)
	case "new":
		return cmdNew(rest, stdout, stderr)
	case "validate":
		return cmdValidate(rest, stdout, stderr)
	case "set":
		return cmdSet(rest, stdout, stderr)
	case "preview":
		return cmdPreview(rest, stdout, stderr)
	case "publish":
		return cmdPublish(rest, stdout, stderr, openPub)
	case "tags":
		return cmdTags(rest, stdout, stderr)
	case "sync":
		return cmdSync(rest, stdout, stderr)
	case "help", "-h", "--help":
		printUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "未知子命令: %s\n\n", cmd)
		printUsage(stderr)
		return 2
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "PZModTools - Project Zomboid 创意工坊独立管理工具（GUI + CLI + MCP 三模式）")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "用法:")
	fmt.Fprintln(w, "  PZModTools                    启动桌面 GUI 模式")
	fmt.Fprintln(w, "  PZModTools gui                启动桌面 GUI 模式")
	fmt.Fprintln(w, "  PZModTools mcp                启动 MCP stdio 服务（供 AI 客户端调用）")
	fmt.Fprintln(w, "  PZModTools list [flags]       列出 Workshop 目录下所有 Mod 及校验状态")
	fmt.Fprintln(w, "  PZModTools info <dir> [flags] 查看指定 Mod 完整元数据与校验结果")
	fmt.Fprintln(w, "  PZModTools new [flags]        创建新的 Build 42 Mod 工程骨架")
	fmt.Fprintln(w, "  PZModTools validate <dir>     按游戏原版规则校验 Mod")
	fmt.Fprintln(w, "  PZModTools set <dir> [flags]  修改 workshop.txt 字段")
	fmt.Fprintln(w, "  PZModTools preview <dir>      生成默认 512x512 预览图或从图片转换")
	fmt.Fprintln(w, "  PZModTools publish <dir>      校验并上传/更新到 Steam 创意工坊")
	fmt.Fprintln(w, "  PZModTools sync [dir] [flags] 核对本地 Mod 与 Steam 工坊在线版本/缓存差异")
	fmt.Fprintln(w, "  PZModTools tags [flags]       列出允许的创意工坊标签")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "说明: 所有 CLI 子命令均支持 --json 输出统一结构 {\"ok\", \"command\", \"data\", \"error\"}。")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "示例:")
	fmt.Fprintln(w, "  PZModTools info MyMod --json")
	fmt.Fprintln(w, "  PZModTools new --folder MyMod --id MyModID --title \"我的 Mod\" --tags \"Build 42;QoL\" --json")
	fmt.Fprintln(w, "  PZModTools set MyMod --desc-file desc.txt --tags-add \"Multiplayer\" --tags-remove \"WIP\" --json")
	fmt.Fprintln(w, "  PZModTools preview MyMod --generate --json")
	fmt.Fprintln(w, "  PZModTools publish MyMod --dry-run --json")
	fmt.Fprintln(w, "  PZModTools publish MyMod --create-if-missing --changelog-file notes.txt --json")
}

func resolveModFolder(workshopDir, nameOrPath string) string {
	if filepath.IsAbs(nameOrPath) {
		return nameOrPath
	}
	if _, err := os.Stat(nameOrPath); err == nil && (strings.ContainsAny(nameOrPath, `/\`) || nameOrPath == ".") {
		abs, err := filepath.Abs(nameOrPath)
		if err == nil {
			return abs
		}
	}
	return filepath.Join(workshopDir, nameOrPath)
}

func cmdList(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	workshopDir := fs.String("workshop-dir", workshop.DefaultWorkshopDir(), "Workshop 根目录")
	asJSON := fs.Bool("json", false, "以 JSON 格式输出")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	items, err := workshop.ScanWorkshopDir(*workshopDir)
	if err != nil {
		return failOut(stdout, stderr, *asJSON, "list", 1, "扫描目录失败: "+err.Error())
	}

	type listEntry struct {
		Folder     string   `json:"folder"`
		FolderPath string   `json:"folderPath"`
		ID         string   `json:"id"`
		Title      string   `json:"title"`
		Visibility string   `json:"visibility"`
		Tags       []string `json:"tags"`
		Valid      bool     `json:"valid"`
		Issues     int      `json:"issues"`
		ModIDs     []string `json:"modIds"`
		MapFolders []string `json:"mapFolders"`
	}

	entries := make([]listEntry, 0, len(items))
	for _, it := range items {
		rep := workshop.Validate(it)
		entries = append(entries, listEntry{
			Folder:     it.FolderName,
			FolderPath: it.FolderPath,
			ID:         it.ID,
			Title:      it.Title,
			Visibility: it.Visibility,
			Tags:       nonNilStrings(it.Tags),
			Valid:      rep.Valid(),
			Issues:     len(rep.Issues),
			ModIDs:     nonNilStrings(rep.ModIDs),
			MapFolders: nonNilStrings(rep.MapFolders),
		})
	}

	if *asJSON {
		emitJSON(stdout, true, "list", map[string]any{
			"workshopDir": *workshopDir,
			"count":       len(entries),
			"items":       entries,
		}, "")
		return 0
	}

	if len(entries) == 0 {
		fmt.Fprintf(stdout, "未在 %s 中找到任何 Mod。\n", *workshopDir)
		return 0
	}

	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "FOLDER\tWORKSHOP_ID\tVISIBILITY\tSTATUS\tTITLE")
	for _, e := range entries {
		id := e.ID
		if id == "" {
			id = "<new>"
		}
		status := "OK"
		if !e.Valid {
			status = fmt.Sprintf("FAIL(%d)", e.Issues)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", e.Folder, id, e.Visibility, status, e.Title)
	}
	_ = tw.Flush()
	return 0
}

func cmdInfo(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("info", flag.ContinueOnError)
	fs.SetOutput(stderr)
	workshopDir := fs.String("workshop-dir", workshop.DefaultWorkshopDir(), "Workshop 根目录")
	gameDir := fs.String("game-dir", workshop.DetectGameDir(), "Project Zomboid 安装目录")
	steamDLL := fs.String("steam-dll", "", "steam_api64.dll 路径（默认自动检测）")
	noFilter := fs.Bool("no-filter", false, "禁用自动文件过滤（含默认规则与 .workshopignore）")
	exclude := fs.String("exclude", "", "附加排除规则（分号分隔，例如 \"*.bak;docs/\"）")
	asJSON := fs.Bool("json", false, "以 JSON 格式输出")
	target, parseErr := parseTargetAndFlags(fs, args)
	if parseErr != nil {
		return 2
	}
	if target == "" {
		return failOut(stdout, stderr, *asJSON, "info", 2, "用法: PZModTools info <folder> [--workshop-dir DIR] [--game-dir DIR] [--no-filter] [--exclude PATS] [--json]")
	}

	folder := resolveModFolder(*workshopDir, target)
	it, err := workshop.ReadWorkshopTxt(folder)
	if err != nil {
		return failOut(stdout, stderr, *asJSON, "info", 1, "读取 workshop.txt 失败: "+err.Error())
	}
	if _, err := os.Stat(it.FolderPath); err != nil {
		return failOut(stdout, stderr, *asJSON, "info", 1, "目录不存在: "+it.FolderPath)
	}

	filterOpts := buildFilterOptions(*noFilter, *exclude)
	rep := workshop.ValidateWithFilter(it, filterOpts)
	filterPlan := scanFilterPlan(it, filterOpts)
	i18n, _, _ := workshop.ReadWorkshopI18n(it.FolderPath)
	if i18n == nil {
		i18n = workshop.NewWorkshopI18n()
	}
	dll := workshop.DetectSteamDLL(*steamDLL, *gameDir)
	data := map[string]any{
		"folder":            it.FolderName,
		"folderPath":        it.FolderPath,
		"id":                it.ID,
		"title":             it.Title,
		"description":       it.Description,
		"visibility":        it.Visibility,
		"tags":              nonNilStrings(it.Tags),
		"modIds":            nonNilStrings(rep.ModIDs),
		"mapFolders":        nonNilStrings(rep.MapFolders),
		"previewWidth":      rep.PreviewWidth,
		"previewHeight":     rep.PreviewHeight,
		"previewBytes":      rep.PreviewBytes,
		"valid":             rep.Valid(),
		"issues":            rep.Issues,
		"submitDescription": it.SubmitDescription(),
		"workshopUrl":       it.WorkshopURL(),
		"steamDll":          dll,
		"filterEnabled":     filterPlan.Enabled,
		"includedFileCount": len(filterPlan.IncludedFiles),
		"excludedFileCount": len(filterPlan.ExcludedFiles),
		"excludedFiles":     nonNilStrings(filterPlan.ExcludedFiles),
		"ignoreFiles":       nonNilStrings(filterPlan.IgnoreFiles),
		"defaultLanguage":   i18n.DefaultLanguage,
		"translations":      i18n.Translations,
	}
	if *asJSON {
		emitJSON(stdout, true, "info", data, "")
		return 0
	}

	fmt.Fprintf(stdout, "Folder:      %s\n", it.FolderName)
	fmt.Fprintf(stdout, "Path:        %s\n", it.FolderPath)
	fmt.Fprintf(stdout, "Workshop ID: %s\n", emptyOr(it.ID, "<new>"))
	fmt.Fprintf(stdout, "Title:       %s\n", it.Title)
	fmt.Fprintf(stdout, "Visibility:  %s\n", it.Visibility)
	fmt.Fprintf(stdout, "Tags:        %s\n", strings.Join(it.Tags, "; "))
	fmt.Fprintf(stdout, "Mod IDs:     %s\n", strings.Join(rep.ModIDs, ", "))
	if len(rep.MapFolders) > 0 {
		fmt.Fprintf(stdout, "Map Folders: %s\n", strings.Join(rep.MapFolders, ", "))
	}
	fmt.Fprintf(stdout, "Preview:     %dx%d (%d bytes)\n", rep.PreviewWidth, rep.PreviewHeight, rep.PreviewBytes)
	fmt.Fprintf(stdout, "Valid:       %v (%d issues)\n", rep.Valid(), len(rep.Issues))
	fmt.Fprintf(stdout, "Filter:      enabled=%v (include %d, exclude %d)\n", filterPlan.Enabled, len(filterPlan.IncludedFiles), len(filterPlan.ExcludedFiles))
	fmt.Fprintf(stdout, "SteamDLL:    %s\n", dll)
	if it.WorkshopURL() != "" {
		fmt.Fprintf(stdout, "URL:         %s\n", it.WorkshopURL())
	}
	return 0
}

func cmdNew(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	fs.SetOutput(stderr)
	workshopDir := fs.String("workshop-dir", workshop.DefaultWorkshopDir(), "Workshop 根目录")
	folder := fs.String("folder", "", "Mod 文件夹名称（必填）")
	modID := fs.String("id", "", "mod.info 中的 id（默认同文件夹名）")
	title := fs.String("title", "", "工坊显示标题（默认同文件夹名）")
	author := fs.String("author", "", "作者名")
	desc := fs.String("desc", "", "简介")
	descFile := fs.String("desc-file", "", "从 UTF-8 文件读取简介（优先于 --desc）")
	versionMin := fs.String("version-min", "42.0.0", "最低游戏版本")
	tags := fs.String("tags", "Build 42", "标签，用 ; 分隔")
	visibility := fs.String("visibility", "private", "可见性: public|friendsOnly|private|unlisted")
	preview := fs.String("preview", "", "可选预览图路径（将自动居中裁剪并缩放到 512x512 PNG）")
	asJSON := fs.Bool("json", false, "以 JSON 格式输出")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	if strings.TrimSpace(*folder) == "" {
		return failOut(stdout, stderr, *asJSON, "new", 2, "错误: 必须指定 --folder")
	}

	description := *desc
	if strings.TrimSpace(*descFile) != "" {
		raw, err := os.ReadFile(*descFile)
		if err != nil {
			return failOut(stdout, stderr, *asJSON, "new", 1, "读取 --desc-file 失败: "+err.Error())
		}
		description = strings.TrimPrefix(string(raw), "\uFEFF")
	}

	it, err := workshop.ScaffoldNewMod(workshop.ScaffoldOptions{
		WorkshopDir:    *workshopDir,
		FolderName:     *folder,
		ModID:          *modID,
		Title:          *title,
		Author:         *author,
		Description:    description,
		VersionMin:     *versionMin,
		Tags:           splitTags(*tags),
		Visibility:     *visibility,
		PreviewSrcPath: *preview,
	})
	if err != nil {
		return failOut(stdout, stderr, *asJSON, "new", 1, "创建 Mod 失败: "+err.Error())
	}

	rep := workshop.Validate(it)
	if *asJSON {
		emitJSON(stdout, true, "new", map[string]any{
			"folder":        it.FolderName,
			"folderPath":    it.FolderPath,
			"workshopTxt":   it.WorkshopTxtPath(),
			"previewPath":   it.PreviewImage(),
			"previewWidth":  rep.PreviewWidth,
			"previewHeight": rep.PreviewHeight,
			"previewBytes":  rep.PreviewBytes,
			"modIds":        nonNilStrings(rep.ModIDs),
			"valid":         rep.Valid(),
			"issues":        rep.Issues,
		}, "")
		return 0
	}

	fmt.Fprintf(stdout, "已创建 Mod: %s\n", it.FolderPath)
	fmt.Fprintf(stdout, "  Mod ID: %s\n", strings.Join(rep.ModIDs, ", "))
	fmt.Fprintf(stdout, "  预览图: %s (%dx%d, %d bytes)\n", it.PreviewImage(), rep.PreviewWidth, rep.PreviewHeight, rep.PreviewBytes)
	fmt.Fprintf(stdout, "  校验结果: valid=%v\n", rep.Valid())
	return 0
}

func cmdValidate(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	workshopDir := fs.String("workshop-dir", workshop.DefaultWorkshopDir(), "Workshop 根目录")
	noFilter := fs.Bool("no-filter", false, "禁用自动文件过滤（含默认规则与 .workshopignore）")
	exclude := fs.String("exclude", "", "附加排除规则（分号分隔，例如 \"*.bak;docs/\"）")
	asJSON := fs.Bool("json", false, "以 JSON 格式输出")
	target, parseErr := parseTargetAndFlags(fs, args)
	if parseErr != nil {
		return 2
	}
	if target == "" {
		return failOut(stdout, stderr, *asJSON, "validate", 2, "用法: PZModTools validate <folder> [--workshop-dir DIR] [--no-filter] [--exclude PATS] [--json]")
	}

	folder := resolveModFolder(*workshopDir, target)
	it, err := workshop.ReadWorkshopTxt(folder)
	if err != nil {
		return failOut(stdout, stderr, *asJSON, "validate", 1, "读取 workshop.txt 失败: "+err.Error())
	}
	filterOpts := buildFilterOptions(*noFilter, *exclude)
	rep := workshop.ValidateWithFilter(it, filterOpts)
	filterPlan := scanFilterPlan(it, filterOpts)

	if *asJSON {
		emitJSON(stdout, rep.Valid(), "validate", map[string]any{
			"folder":            it.FolderName,
			"folderPath":        it.FolderPath,
			"modIds":            nonNilStrings(rep.ModIDs),
			"mapFolders":        nonNilStrings(rep.MapFolders),
			"previewWidth":      rep.PreviewWidth,
			"previewHeight":     rep.PreviewHeight,
			"previewBytes":      rep.PreviewBytes,
			"valid":             rep.Valid(),
			"issues":            rep.Issues,
			"filterEnabled":     filterPlan.Enabled,
			"includedFileCount": len(filterPlan.IncludedFiles),
			"excludedFileCount": len(filterPlan.ExcludedFiles),
			"excludedFiles":     nonNilStrings(filterPlan.ExcludedFiles),
			"ignoreFiles":       nonNilStrings(filterPlan.IgnoreFiles),
		}, "")
		if rep.Valid() {
			return 0
		}
		return 1
	}

	fmt.Fprintf(stdout, "校验目标: %s\n", it.FolderPath)
	if len(rep.ModIDs) > 0 {
		fmt.Fprintf(stdout, "Mod ID: %s\n", strings.Join(rep.ModIDs, ", "))
	}
	if len(rep.MapFolders) > 0 {
		fmt.Fprintf(stdout, "Map Folder: %s\n", strings.Join(rep.MapFolders, ", "))
	}
	if rep.PreviewWidth > 0 {
		fmt.Fprintf(stdout, "Preview: %dx%d (%d bytes)\n", rep.PreviewWidth, rep.PreviewHeight, rep.PreviewBytes)
	}
	fmt.Fprintf(stdout, "Filter: enabled=%v (include %d, exclude %d)\n", filterPlan.Enabled, len(filterPlan.IncludedFiles), len(filterPlan.ExcludedFiles))
	if rep.Valid() {
		fmt.Fprintln(stdout, "结果: 校验通过（0 个问题）")
		return 0
	}
	fmt.Fprintf(stdout, "结果: 发现 %d 个问题:\n", len(rep.Issues))
	for _, iss := range rep.Issues {
		fmt.Fprintf(stdout, "  - %s\n", iss.String())
	}
	return 1
}

func cmdSet(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("set", flag.ContinueOnError)
	fs.SetOutput(stderr)
	workshopDir := fs.String("workshop-dir", workshop.DefaultWorkshopDir(), "Workshop 根目录")
	title := fs.String("title", "", "新标题")
	desc := fs.String("desc", "", "新简介")
	descFile := fs.String("desc-file", "", "从 UTF-8 文件读取新简介（优先于 --desc）")
	vis := fs.String("visibility", "", "可见性: public|friendsOnly|private|unlisted")
	tags := fs.String("tags", "", "替换全部标签，用 ; 分隔")
	tagsAdd := fs.String("tags-add", "", "追加标签，用 ; 分隔")
	tagsRemove := fs.String("tags-remove", "", "移除标签，用 ; 分隔")
	id := fs.String("id", "", "Workshop ID")
	defaultLang := fs.String("default-lang", "", "设置主语言代码（如 english、schinese）")
	targetLang := fs.String("lang", "", "写入指定语言的翻译标题/简介（保存到 workshop_i18n.json）")
	removeLang := fs.String("remove-lang", "", "从 workshop_i18n.json 移除指定语言翻译")
	asJSON := fs.Bool("json", false, "以 JSON 格式输出")
	target, parseErr := parseTargetAndFlags(fs, args)
	if parseErr != nil {
		return 2
	}
	if target == "" {
		return failOut(stdout, stderr, *asJSON, "set", 2, "用法: PZModTools set <folder> [--title ...] [--desc ...|--desc-file ...] [--visibility ...] [--tags ...|--tags-add ...|--tags-remove ...] [--id ...] [--default-lang ...] [--lang ...] [--remove-lang ...] [--json]")
	}

	setFlags := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { setFlags[f.Name] = true })

	folder := resolveModFolder(*workshopDir, target)
	it, err := workshop.ReadWorkshopTxt(folder)
	if err != nil {
		return failOut(stdout, stderr, *asJSON, "set", 1, "读取 workshop.txt 失败: "+err.Error())
	}

	i18n, _, err := workshop.ReadWorkshopI18n(it.FolderPath)
	if err != nil {
		return failOut(stdout, stderr, *asJSON, "set", 1, "读取 workshop_i18n.json 失败: "+err.Error())
	}
	if i18n == nil {
		i18n = workshop.NewWorkshopI18n()
	}
	i18nChanged := false

	if setFlags["default-lang"] && strings.TrimSpace(*defaultLang) != "" {
		norm, err := workshop.NormalizeSteamLanguage(*defaultLang)
		if err != nil {
			return failOut(stdout, stderr, *asJSON, "set", 2, "错误: "+err.Error())
		}
		i18n.DefaultLanguage = norm
		i18nChanged = true
	}
	if setFlags["remove-lang"] && strings.TrimSpace(*removeLang) != "" {
		norm, err := workshop.NormalizeSteamLanguage(*removeLang)
		if err != nil {
			return failOut(stdout, stderr, *asJSON, "set", 2, "错误: "+err.Error())
		}
		delete(i18n.Translations, norm)
		i18nChanged = true
	}

	hasTargetLang := setFlags["lang"] && strings.TrimSpace(*targetLang) != ""
	if hasTargetLang {
		norm, err := workshop.NormalizeSteamLanguage(*targetLang)
		if err != nil {
			return failOut(stdout, stderr, *asJSON, "set", 2, "错误: "+err.Error())
		}
		cur := i18n.Translations[norm]
		if setFlags["title"] {
			cur.Title = *title
		}
		if setFlags["desc-file"] && strings.TrimSpace(*descFile) != "" {
			raw, err := os.ReadFile(*descFile)
			if err != nil {
				return failOut(stdout, stderr, *asJSON, "set", 1, "读取 --desc-file 失败: "+err.Error())
			}
			cur.Description = strings.TrimPrefix(string(raw), "\uFEFF")
		} else if setFlags["desc"] {
			cur.Description = *desc
		}
		i18n.Translations[norm] = cur
		i18nChanged = true
	} else {
		if setFlags["title"] {
			it.Title = *title
		}
		if setFlags["desc-file"] && strings.TrimSpace(*descFile) != "" {
			raw, err := os.ReadFile(*descFile)
			if err != nil {
				return failOut(stdout, stderr, *asJSON, "set", 1, "读取 --desc-file 失败: "+err.Error())
			}
			it.Description = strings.TrimPrefix(string(raw), "\uFEFF")
		} else if setFlags["desc"] {
			it.Description = *desc
		}
	}
	if setFlags["visibility"] {
		norm, err := workshop.NormalizeVisibility(*vis)
		if err != nil {
			return failOut(stdout, stderr, *asJSON, "set", 2, "错误: "+err.Error())
		}
		it.Visibility = norm
	}
	if setFlags["tags"] {
		it.Tags = splitTags(*tags)
	}
	if setFlags["tags-add"] {
		it.Tags = addUniqueTags(it.Tags, splitTags(*tagsAdd))
	}
	if setFlags["tags-remove"] {
		it.Tags = removeTags(it.Tags, splitTags(*tagsRemove))
	}
	if setFlags["id"] {
		v := strings.TrimSpace(*id)
		if v != "" && !workshop.IsValidSteamID(v) {
			return failOut(stdout, stderr, *asJSON, "set", 2, fmt.Sprintf("错误: 无效的 Workshop ID %q", v))
		}
		it.ID = v
	}

	if err := workshop.WriteWorkshopTxt(it); err != nil {
		return failOut(stdout, stderr, *asJSON, "set", 1, "写入 workshop.txt 失败: "+err.Error())
	}
	if i18nChanged {
		if err := workshop.WriteWorkshopI18n(it.FolderPath, i18n); err != nil {
			return failOut(stdout, stderr, *asJSON, "set", 1, "写入 workshop_i18n.json 失败: "+err.Error())
		}
	}

	if *asJSON {
		emitJSON(stdout, true, "set", map[string]any{
			"folder":          it.FolderName,
			"workshopTxt":     it.WorkshopTxtPath(),
			"id":              it.ID,
			"title":           it.Title,
			"description":     it.Description,
			"visibility":      it.Visibility,
			"tags":            nonNilStrings(it.Tags),
			"defaultLanguage": i18n.DefaultLanguage,
			"translations":    i18n.Translations,
		}, "")
		return 0
	}
	fmt.Fprintf(stdout, "已更新 %s\n", it.WorkshopTxtPath())
	return 0
}

func cmdPreview(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("preview", flag.ContinueOnError)
	fs.SetOutput(stderr)
	workshopDir := fs.String("workshop-dir", workshop.DefaultWorkshopDir(), "Workshop 根目录")
	generate := fs.Bool("generate", false, "生成默认 512x512 preview.png")
	fromPath := fs.String("from", "", "从指定 PNG/JPEG 图片居中裁剪并缩放到 512x512 PNG")
	asJSON := fs.Bool("json", false, "以 JSON 格式输出")
	target, parseErr := parseTargetAndFlags(fs, args)
	if parseErr != nil {
		return 2
	}
	if target == "" {
		return failOut(stdout, stderr, *asJSON, "preview", 2, "用法: PZModTools preview <folder> (--generate | --from PATH) [--workshop-dir DIR] [--json]")
	}
	if !*generate && strings.TrimSpace(*fromPath) == "" {
		return failOut(stdout, stderr, *asJSON, "preview", 2, "错误: 必须指定 --generate 或 --from PATH")
	}

	folder := resolveModFolder(*workshopDir, target)
	it, err := workshop.ReadWorkshopTxt(folder)
	if err != nil {
		return failOut(stdout, stderr, *asJSON, "preview", 1, "读取 workshop.txt 失败: "+err.Error())
	}

	if strings.TrimSpace(*fromPath) != "" {
		if err := workshop.ConvertToPreview(*fromPath, it.PreviewImage()); err != nil {
			return failOut(stdout, stderr, *asJSON, "preview", 1, "转换预览图失败: "+err.Error())
		}
	} else {
		if err := workshop.GenerateDefaultPreview(it.PreviewImage(), it.Title); err != nil {
			return failOut(stdout, stderr, *asJSON, "preview", 1, "生成预览图失败: "+err.Error())
		}
	}

	rep := workshop.Validate(it)
	if *asJSON {
		emitJSON(stdout, true, "preview", map[string]any{
			"folder":        it.FolderName,
			"previewPath":   it.PreviewImage(),
			"previewWidth":  rep.PreviewWidth,
			"previewHeight": rep.PreviewHeight,
			"previewBytes":  rep.PreviewBytes,
			"valid":         rep.Valid(),
			"issues":        rep.Issues,
		}, "")
		return 0
	}
	fmt.Fprintf(stdout, "已更新预览图: %s (%dx%d, %d bytes)\n", it.PreviewImage(), rep.PreviewWidth, rep.PreviewHeight, rep.PreviewBytes)
	return 0
}

func cmdPublish(args []string, stdout, stderr io.Writer, openPub func(dll string) (steamugc.Publisher, error)) int {
	fs := flag.NewFlagSet("publish", flag.ContinueOnError)
	fs.SetOutput(stderr)
	workshopDir := fs.String("workshop-dir", workshop.DefaultWorkshopDir(), "Workshop 根目录")
	gameDir := fs.String("game-dir", workshop.DetectGameDir(), "Project Zomboid 安装目录")
	steamDLL := fs.String("steam-dll", "", "steam_api64.dll 路径（默认自动检测）")
	changelog := fs.String("changelog", "", "更新日志 (Change Note)")
	changelogFile := fs.String("changelog-file", "", "从 UTF-8 文件读取更新日志（优先于 --changelog）")
	createIfMissing := fs.Bool("create-if-missing", false, "当 workshop.txt 中无 ID 时自动创建新创意工坊物品")
	noFilter := fs.Bool("no-filter", false, "禁用自动文件过滤（含默认规则与 .workshopignore）")
	exclude := fs.String("exclude", "", "附加排除规则（分号分隔，例如 \"*.bak;docs/\"）")
	skipI18n := fs.Bool("skip-i18n", false, "仅推送主语言，跳过 workshop_i18n.json 中的附加语言")
	i18nOnly := fs.Bool("i18n-only", false, "仅推送多语言标题/简介元数据，不重传 Contents/ 与预览图")
	dryRun := fs.Bool("dry-run", false, "仅预检并打印将要提交的参数，不连接 Steam")
	asJSON := fs.Bool("json", false, "以 JSON 格式输出（进度输出至 stderr，stdout 仅输出 JSON）")
	target, parseErr := parseTargetAndFlags(fs, args)
	if parseErr != nil {
		return 2
	}
	if target == "" {
		return failOut(stdout, stderr, *asJSON, "publish", 2, "用法: PZModTools publish <folder> [--changelog TEXT|--changelog-file PATH] [--create-if-missing] [--no-filter] [--exclude PATS] [--skip-i18n] [--i18n-only] [--dry-run] [--json]")
	}

	note := *changelog
	if strings.TrimSpace(*changelogFile) != "" {
		raw, err := os.ReadFile(*changelogFile)
		if err != nil {
			return failOut(stdout, stderr, *asJSON, "publish", 1, "读取 --changelog-file 失败: "+err.Error())
		}
		note = strings.TrimPrefix(string(raw), "\uFEFF")
	}

	folder := resolveModFolder(*workshopDir, target)
	it, err := workshop.ReadWorkshopTxt(folder)
	if err != nil {
		return failOut(stdout, stderr, *asJSON, "publish", 1, "读取 workshop.txt 失败: "+err.Error())
	}
	i18n, _, err := workshop.ReadWorkshopI18n(it.FolderPath)
	if err != nil {
		return failOut(stdout, stderr, *asJSON, "publish", 1, "读取 workshop_i18n.json 失败: "+err.Error())
	}
	if i18n == nil {
		i18n = workshop.NewWorkshopI18n()
	}
	var plannedLangs []string
	if !*i18nOnly {
		plannedLangs = append(plannedLangs, i18n.DefaultLanguage)
	}
	if !*skipI18n {
		plannedLangs = append(plannedLangs, i18n.OrderedLanguages()...)
	}

	filterOpts := buildFilterOptions(*noFilter, *exclude)
	rep := workshop.ValidateWithFilter(it, filterOpts)
	filterPlan := scanFilterPlan(it, filterOpts)
	if !*i18nOnly && !rep.Valid() {
		if *asJSON {
			emitJSON(stdout, false, "publish", map[string]any{
				"folder":            it.FolderName,
				"valid":             false,
				"issues":            rep.Issues,
				"filterEnabled":     filterPlan.Enabled,
				"includedFileCount": len(filterPlan.IncludedFiles),
				"excludedFileCount": len(filterPlan.ExcludedFiles),
				"excludedFiles":     nonNilStrings(filterPlan.ExcludedFiles),
				"ignoreFiles":       nonNilStrings(filterPlan.IgnoreFiles),
			}, fmt.Sprintf("校验未通过（%d 个问题），已中止上传", len(rep.Issues)))
			return 1
		}
		fmt.Fprintf(stderr, "校验未通过，中止上传（%d 个问题）:\n", len(rep.Issues))
		for _, iss := range rep.Issues {
			fmt.Fprintf(stderr, "  - %s\n", iss.String())
		}
		return 1
	}

	vis := workshop.VisibilityToInt(it.Visibility)
	// Match SteamWorkshop.java safeguard for Mod Template.
	if it.Title == "Mod Template" {
		vis = 2
	}

	if *dryRun {
		dll := workshop.DetectSteamDLL(*steamDLL, *gameDir)
		if *asJSON {
			emitJSON(stdout, true, "publish", map[string]any{
				"dryRun":            true,
				"folder":            it.FolderName,
				"folderPath":        it.FolderPath,
				"workshopId":        it.ID,
				"willCreateNew":     it.ID == "",
				"title":             it.Title,
				"visibility":        it.Visibility,
				"visibilityCode":    vis,
				"tags":              nonNilStrings(it.Tags),
				"contentDir":        it.ContentFolder(),
				"preview":           it.PreviewImage(),
				"previewWidth":      rep.PreviewWidth,
				"previewHeight":     rep.PreviewHeight,
				"previewBytes":      rep.PreviewBytes,
				"changeNote":        note,
				"steamDll":          dll,
				"submitDescription": it.SubmitDescription(),
				"filterEnabled":     filterPlan.Enabled,
				"includedFileCount": len(filterPlan.IncludedFiles),
				"excludedFileCount": len(filterPlan.ExcludedFiles),
				"excludedFiles":     nonNilStrings(filterPlan.ExcludedFiles),
				"ignoreFiles":       nonNilStrings(filterPlan.IgnoreFiles),
				"defaultLanguage":   i18n.DefaultLanguage,
				"translations":      i18n.Translations,
				"pushedLanguages":   nonNilStrings(plannedLangs),
				"i18nOnly":          *i18nOnly,
			}, "")
			return 0
		}

		idDisplay := emptyOr(it.ID, "<NEW>")
		fmt.Fprintln(stdout, "=== DRY RUN（未连接 Steam）===")
		fmt.Fprintf(stdout, "Folder:      %s\n", it.FolderPath)
		fmt.Fprintf(stdout, "Workshop ID: %s\n", idDisplay)
		fmt.Fprintf(stdout, "Title:       %s\n", it.Title)
		fmt.Fprintf(stdout, "Visibility:  %s (%d)\n", it.Visibility, vis)
		fmt.Fprintf(stdout, "Tags:        %s\n", strings.Join(it.Tags, "; "))
		fmt.Fprintf(stdout, "ContentDir:  %s\n", it.ContentFolder())
		fmt.Fprintf(stdout, "Filter:      enabled=%v (include %d, exclude %d)\n", filterPlan.Enabled, len(filterPlan.IncludedFiles), len(filterPlan.ExcludedFiles))
		fmt.Fprintf(stdout, "Preview:     %s (%dx%d, %d bytes)\n", it.PreviewImage(), rep.PreviewWidth, rep.PreviewHeight, rep.PreviewBytes)
		fmt.Fprintf(stdout, "ChangeNote:  %s\n", note)
		fmt.Fprintf(stdout, "SteamDLL:    %s\n", dll)
		fmt.Fprintln(stdout, "--- SubmitDescription ---")
		fmt.Fprintln(stdout, it.SubmitDescription())
		return 0
	}

	if *i18nOnly && it.ID == "" {
		return failOut(stdout, stderr, *asJSON, "publish", 1, "错误: --i18n-only 要求 workshop.txt 已绑定 Workshop ID")
	}
	if it.ID == "" && !*createIfMissing {
		return failOut(stdout, stderr, *asJSON, "publish", 1, "错误: workshop.txt 尚未绑定 Workshop ID；请先设置 ID 或添加 --create-if-missing")
	}

	dllPath := *steamDLL
	if dllPath == "" && *gameDir != "" {
		dllPath = workshop.DetectSteamDLL("", *gameDir)
	}
	pub, err := openPub(dllPath)
	if err != nil {
		return failOut(stdout, stderr, *asJSON, "publish", 1, "连接 Steamworks 失败: "+err.Error())
	}
	defer func() { _ = pub.Close() }()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	logOut := stdout
	if *asJSON {
		logOut = stderr
	}

	createdNew := false
	var pubID uint64
	if it.ID == "" {
		fmt.Fprintln(logOut, "正在创建新的 Steam 创意工坊物品...")
		newID, needsLegal, err := pub.CreateItem(ctx)
		if err != nil {
			return failOut(stdout, stderr, *asJSON, "publish", 1, "创建失败: "+err.Error())
		}
		if needsLegal {
			fmt.Fprintln(logOut, "提示: 你的 Steam 账号可能需要先在网页/客户端接受创意工坊法律协议。")
		}
		it.ID = strconv.FormatUint(newID, 10)
		pubID = newID
		createdNew = true
		if err := workshop.WriteWorkshopTxt(it); err != nil {
			fmt.Fprintf(stderr, "警告: 写回 workshop.txt 失败（新 ID=%s）: %v\n", it.ID, err)
		} else {
			fmt.Fprintf(logOut, "已创建并写回 Workshop ID: %s\n", it.ID)
		}
	} else {
		pubID, err = workshop.ParseSteamID(it.ID)
		if err != nil {
			return failOut(stdout, stderr, *asJSON, "publish", 1, "错误: "+err.Error())
		}
	}

	stagedPlan := filterPlan
	var res steamugc.UploadResult
	pushedLangs := []string{}
	needsLegal := false

	if !*i18nOnly {
		uploadDir, plan, cleanup, err := workshop.PrepareFilteredUploadDir(it, filterOpts)
		if err != nil {
			return failOut(stdout, stderr, *asJSON, "publish", 1, "准备过滤上传目录失败: "+err.Error())
		}
		defer cleanup()
		stagedPlan = plan
		if stagedPlan != nil && len(stagedPlan.ExcludedFiles) > 0 {
			fmt.Fprintf(logOut, "已自动过滤 %d 项残留文件（临时目录: %s）\n", len(stagedPlan.ExcludedFiles), uploadDir)
		}

		req := steamugc.UploadRequest{
			PublishedFileID: pubID,
			Language:        i18n.DefaultLanguage,
			Title:           it.Title,
			Description:     it.SubmitDescription(),
			Visibility:      vis,
			Tags:            it.Tags,
			ContentDir:      uploadDir,
			PreviewFile:     it.PreviewImage(),
			ChangeNote:      note,
		}

		lastStatus := uint32(9999)
		res, err = pub.SubmitUpdate(ctx, req, func(p steamugc.UploadProgress) {
			if *asJSON {
				if p.Status != lastStatus {
					fmt.Fprintf(stderr, "[%s] %d/%d bytes\n", p.StatusText, p.Processed, p.Total)
					lastStatus = p.Status
				}
				return
			}
			if p.Total > 0 {
				pct := float64(p.Processed) * 100 / float64(p.Total)
				fmt.Fprintf(stdout, "\r[%s] %.1f%% (%d/%d bytes)   ", p.StatusText, pct, p.Processed, p.Total)
				lastStatus = p.Status
			} else if p.Status != lastStatus {
				fmt.Fprintf(stdout, "\n[%s]", p.StatusText)
				lastStatus = p.Status
			}
		})
		if !*asJSON {
			fmt.Fprintln(stdout)
		}
		if err != nil {
			return failOut(stdout, stderr, *asJSON, "publish", 1, "上传失败: "+err.Error())
		}
		pubID = res.PublishedFileID
		needsLegal = res.NeedsLegalAgreement
		pushedLangs = append(pushedLangs, i18n.DefaultLanguage)
	}

	if !*skipI18n {
		extraLangs := i18n.OrderedLanguages()
		for idx, lang := range extraLangs {
			fmt.Fprintf(logOut, "正在推送多语言元数据 [%s] (%d/%d)...\n", lang, idx+1, len(extraLangs))
			loc := i18n.Translations[lang]
			locTitle := loc.Title
			if strings.TrimSpace(locTitle) == "" {
				locTitle = it.Title
			}
			locDesc := it.SubmitDescription()
			if strings.TrimSpace(loc.Description) != "" {
				locDesc = it.SubmitDescriptionFor(loc.Description)
			}
			locRes, locErr := pub.SubmitUpdate(ctx, steamugc.UploadRequest{
				PublishedFileID: pubID,
				Language:        lang,
				MetadataOnly:    true,
				Title:           locTitle,
				Description:     locDesc,
			}, nil)
			if locErr != nil {
				return failOut(stdout, stderr, *asJSON, "publish", 1, fmt.Sprintf("推送语言 %s 失败: %v", lang, locErr))
			}
			needsLegal = needsLegal || locRes.NeedsLegalAgreement
			pushedLangs = append(pushedLangs, lang)
		}
	}

	res.PublishedFileID = pubID
	res.NeedsLegalAgreement = needsLegal
	res.CreatedNew = createdNew
	url := fmt.Sprintf("https://steamcommunity.com/sharedfiles/filedetails/?id=%d", res.PublishedFileID)
	if *asJSON {
		emitJSON(stdout, true, "publish", map[string]any{
			"dryRun":              false,
			"folder":              it.FolderName,
			"workshopId":          strconv.FormatUint(res.PublishedFileID, 10),
			"createdNew":          res.CreatedNew,
			"needsLegalAgreement": res.NeedsLegalAgreement,
			"workshopUrl":         url,
			"filterEnabled":       stagedPlan.Enabled,
			"includedFileCount":   len(stagedPlan.IncludedFiles),
			"excludedFileCount":   len(stagedPlan.ExcludedFiles),
			"excludedFiles":       nonNilStrings(stagedPlan.ExcludedFiles),
			"ignoreFiles":         nonNilStrings(stagedPlan.IgnoreFiles),
			"defaultLanguage":     i18n.DefaultLanguage,
			"pushedLanguages":     nonNilStrings(pushedLangs),
			"i18nOnly":            *i18nOnly,
		}, "")
		return 0
	}

	fmt.Fprintf(stdout, "上传成功! Workshop ID: %d\n", res.PublishedFileID)
	fmt.Fprintf(stdout, "链接: %s\n", url)
	if res.NeedsLegalAgreement {
		fmt.Fprintln(stdout, "提示: 你需要在 Steam 中同意创意工坊法律协议后物品才会对他人可见。")
	}
	return 0
}

func cmdTags(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("tags", flag.ContinueOnError)
	fs.SetOutput(stderr)
	gameDir := fs.String("game-dir", workshop.DetectGameDir(), "Project Zomboid 安装目录")
	asJSON := fs.Bool("json", false, "以 JSON 格式输出")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	tags := workshop.LoadAllowedTags(*gameDir)
	if *asJSON {
		emitJSON(stdout, true, "tags", map[string]any{
			"count": len(tags),
			"tags":  tags,
		}, "")
		return 0
	}
	for _, t := range tags {
		fmt.Fprintln(stdout, t)
	}
	return 0
}

func cmdSync(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("sync", flag.ContinueOnError)
	fs.SetOutput(stderr)
	workshopDir := fs.String("workshop-dir", workshop.DefaultWorkshopDir(), "Workshop 根目录")
	gameDir := fs.String("game-dir", workshop.DetectGameDir(), "Project Zomboid 安装目录")
	steamWSDir := fs.String("steam-workshop-dir", "", "Steam 下载缓存 workshop 目录（默认自动检测）")
	offline := fs.Bool("offline", false, "仅比对本地 Steam 订阅缓存，不访问 Steam Web API")
	noFilter := fs.Bool("no-filter", false, "禁用自动文件过滤（含默认规则与 .workshopignore）")
	exclude := fs.String("exclude", "", "附加排除规则（分号分隔，例如 \"*.bak;docs/\"）")
	asJSON := fs.Bool("json", false, "以 JSON 格式输出")
	target, parseErr := parseTargetAndFlags(fs, args)
	if parseErr != nil {
		return 2
	}

	var items []*workshop.Item
	if target != "" {
		folder := resolveModFolder(*workshopDir, target)
		it, err := workshop.ReadWorkshopTxt(folder)
		if err != nil {
			return failOut(stdout, stderr, *asJSON, "sync", 1, "读取 workshop.txt 失败: "+err.Error())
		}
		if _, err := os.Stat(it.FolderPath); err != nil {
			return failOut(stdout, stderr, *asJSON, "sync", 1, "目录不存在: "+it.FolderPath)
		}
		items = []*workshop.Item{it}
	} else {
		scanned, err := workshop.ScanWorkshopDir(*workshopDir)
		if err != nil {
			return failOut(stdout, stderr, *asJSON, "sync", 1, "扫描目录失败: "+err.Error())
		}
		items = scanned
	}

	resolvedSteamWS := strings.TrimSpace(*steamWSDir)
	if resolvedSteamWS == "" {
		resolvedSteamWS = workshop.DetectSteamWorkshopDir(*gameDir)
	}
	repsMap := workshop.CheckSyncBatch(context.Background(), items, workshop.SyncOptions{
		GameDir:          *gameDir,
		SteamWorkshopDir: resolvedSteamWS,
		SkipOnline:       *offline,
		Filter:           buildFilterOptions(*noFilter, *exclude),
	})

	reps := make([]*workshop.SyncReport, 0, len(items))
	outOfSync := 0
	for _, it := range items {
		r := repsMap[it.FolderPath]
		if r == nil {
			continue
		}
		if r.Status == workshop.SyncOutOfSync {
			outOfSync++
		}
		reps = append(reps, r)
	}

	if *asJSON {
		emitJSON(stdout, true, "sync", map[string]any{
			"workshopDir":      *workshopDir,
			"steamWorkshopDir": resolvedSteamWS,
			"count":            len(reps),
			"outOfSync":        outOfSync,
			"items":            reps,
		}, "")
		return 0
	}

	if len(reps) == 0 {
		fmt.Fprintln(stdout, "未找到可核对的 Mod。")
		return 0
	}
	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "FOLDER\tWORKSHOP_ID\tSTATUS\tDIFF\tSUMMARY")
	for _, r := range reps {
		id := emptyOr(r.WorkshopID, "-")
		diff := "-"
		if r.HasLocalCache {
			diff = fmt.Sprintf("+%d/~%d/-%d", len(r.AddedFiles), len(r.ModifiedFiles), len(r.DeletedFiles))
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", r.FolderName, id, r.Status, diff, r.Summary)
	}
	_ = tw.Flush()
	return 0
}

// parseTargetAndFlags allows both `cmd <target> --flag val` and `cmd --flag val <target>`.
func parseTargetAndFlags(fs *flag.FlagSet, args []string) (string, error) {
	if err := fs.Parse(args); err != nil {
		return "", err
	}
	if fs.NArg() == 0 {
		return "", nil
	}
	target := fs.Arg(0)
	if fs.NArg() > 1 {
		if err := fs.Parse(fs.Args()[1:]); err != nil {
			return "", err
		}
	}
	return target, nil
}

func splitTags(raw string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ';' || r == ',' }) {
		t := strings.TrimSpace(part)
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

func addUniqueTags(base, additions []string) []string {
	out := append([]string(nil), base...)
	for _, add := range additions {
		exists := false
		for _, cur := range out {
			if strings.EqualFold(cur, add) {
				exists = true
				break
			}
		}
		if !exists {
			out = append(out, add)
		}
	}
	return out
}

func removeTags(base, removals []string) []string {
	if len(removals) == 0 {
		return base
	}
	out := make([]string, 0, len(base))
	for _, cur := range base {
		drop := false
		for _, rem := range removals {
			if strings.EqualFold(cur, rem) {
				drop = true
				break
			}
		}
		if !drop {
			out = append(out, cur)
		}
	}
	return out
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func emptyOr(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

func buildFilterOptions(noFilter bool, extra string) workshop.FilterOptions {
	opts := workshop.DefaultFilterOptions()
	opts.Disabled = noFilter
	for _, part := range strings.Split(extra, ";") {
		p := strings.TrimSpace(part)
		if p != "" {
			opts.ExtraPatterns = append(opts.ExtraPatterns, p)
		}
	}
	return opts
}

func scanFilterPlan(it *workshop.Item, opts workshop.FilterOptions) *workshop.FilterPlan {
	cf, err := workshop.NewContentFilter(it, opts)
	if err != nil {
		return &workshop.FilterPlan{
			Enabled:        !opts.Disabled,
			IncludedFiles:  []string{},
			ExcludedFiles:  []string{},
			IgnoreFiles:    []string{},
			ActivePatterns: []string{},
		}
	}
	plan, err := cf.ScanContents(it.ContentFolder())
	if err != nil {
		return &workshop.FilterPlan{
			Enabled:        !opts.Disabled,
			IncludedFiles:  []string{},
			ExcludedFiles:  []string{},
			IgnoreFiles:    cf.IgnoreFiles(),
			ActivePatterns: cf.ActivePatterns(),
		}
	}
	return plan
}
