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
	"pzmodtools/internal/uilang"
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

func extractUILangFlag(args []string) ([]string, error) {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			out = append(out, args[i:]...)
			break
		}
		var raw string
		hasVal := false
		if a == "--ui-lang" {
			if i+1 >= len(args) {
				return nil, fmt.Errorf("%s", uilang.Pick("错误: --ui-lang 缺少参数（支持 zh|en）", "Error: --ui-lang requires a value (zh|en)"))
			}
			i++
			raw = args[i]
			hasVal = true
		} else if strings.HasPrefix(a, "--ui-lang=") {
			raw = strings.TrimPrefix(a, "--ui-lang=")
			hasVal = true
		}
		if hasVal {
			l, ok := uilang.Normalize(raw)
			if !ok {
				return nil, fmt.Errorf(uilang.Pick("错误: 无效的 --ui-lang 值 %q（支持 zh|en）", "Error: invalid --ui-lang value %q (expected zh|en)"), raw)
			}
			uilang.Set(l)
			continue
		}
		out = append(out, a)
	}
	return out, nil
}

func hasJSONFlag(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == "--json" || a == "--json=true" {
			return true
		}
	}
	return false
}

// Run executes CLI subcommands. Returns process exit code.
func Run(args []string, stdout, stderr io.Writer, openPub func(dll string) (steamugc.Publisher, error)) int {
	filtered, err := extractUILangFlag(args)
	if err != nil {
		return failOut(stdout, stderr, hasJSONFlag(args), "cli", 2, err.Error())
	}
	args = filtered
	if len(args) == 0 {
		printUsage(stdout)
		return 0
	}
	if openPub == nil {
		openPub = steamugc.OpenIsolatedClient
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
		fmt.Fprintf(stderr, uilang.Pick("未知子命令: %s\n\n", "Unknown subcommand: %s\n\n"), cmd)
		printUsage(stderr)
		return 2
	}
}

func printUsage(w io.Writer) {
	if uilang.IsEN() {
		fmt.Fprintln(w, "PZModTools - Standalone Project Zomboid Steam Workshop Manager (GUI + CLI + MCP)")
		fmt.Fprintln(w)
		fmt.Fprintln(w, "Usage:")
		fmt.Fprintln(w, "  PZModTools                    Launch desktop GUI mode")
		fmt.Fprintln(w, "  PZModTools gui                Launch desktop GUI mode")
		fmt.Fprintln(w, "  PZModTools mcp                Launch MCP stdio server (for AI clients)")
		fmt.Fprintln(w, "  PZModTools list [flags]       List all mods in Workshop dir and validation status")
		fmt.Fprintln(w, "  PZModTools info <dir> [flags] Show full metadata and validation report for a mod")
		fmt.Fprintln(w, "  PZModTools new [flags]        Scaffold a new Build 42 mod skeleton")
		fmt.Fprintln(w, "  PZModTools validate <dir>     Validate a mod against game rules & Steam limits")
		fmt.Fprintln(w, "  PZModTools set <dir> [flags]  Update workshop.txt / workshop_i18n.json fields")
		fmt.Fprintln(w, "  PZModTools preview <dir>      Generate default 512x512 preview or convert image")
		fmt.Fprintln(w, "  PZModTools publish <dir>      Validate and publish/update on Steam Workshop")
		fmt.Fprintln(w, "  PZModTools sync [dir] [flags] Diff local mods against Steam Workshop online/cache")
		fmt.Fprintln(w, "  PZModTools tags [flags]       List allowed Workshop tags")
		fmt.Fprintln(w)
		fmt.Fprintln(w, "Global options:")
		fmt.Fprintln(w, "  --ui-lang zh|en               Override UI/CLI display language (or set PZMODTOOLS_LANG)")
		fmt.Fprintln(w, "  --json                        Emit uniform JSON envelope {\"ok\", \"command\", \"data\", \"error\"}")
		fmt.Fprintln(w)
		fmt.Fprintln(w, "Examples:")
		fmt.Fprintln(w, "  PZModTools info MyMod --json")
		fmt.Fprintln(w, "  PZModTools new --folder MyMod --id MyModID --title \"My Mod\" --tags \"Build 42;QoL\" --json")
		fmt.Fprintln(w, "  PZModTools set MyMod --desc-file desc.txt --tags-add \"Multiplayer\" --tags-remove \"WIP\" --json")
		fmt.Fprintln(w, "  PZModTools preview MyMod --generate --json")
		fmt.Fprintln(w, "  PZModTools publish MyMod --dry-run --json")
		fmt.Fprintln(w, "  PZModTools publish MyMod --create-if-missing --changelog-file notes.txt --json")
		return
	}
	fmt.Fprintln(w, "PZModTools - Project Zomboid 创意工坊独立管理工具（GUI + CLI + MCP 三模式）")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "用法:")
	fmt.Fprintln(w, "  PZModTools                    启动桌面 GUI 模式")
	fmt.Fprintln(w, "  PZModTools gui                启动桌面 GUI 模式")
	fmt.Fprintln(w, "  PZModTools mcp                启动 MCP stdio 服务（供 AI 客户端调用）")
	fmt.Fprintln(w, "  PZModTools list [flags]       列出 Workshop 目录下所有 Mod 及校验状态")
	fmt.Fprintln(w, "  PZModTools info <dir> [flags] 查看指定 Mod 完整元数据与校验结果")
	fmt.Fprintln(w, "  PZModTools new [flags]        创建新的 Build 42 Mod 工程骨架")
	fmt.Fprintln(w, "  PZModTools validate <dir>     按游戏原版规则及 Steam 上限校验 Mod")
	fmt.Fprintln(w, "  PZModTools set <dir> [flags]  修改 workshop.txt / workshop_i18n.json 字段")
	fmt.Fprintln(w, "  PZModTools preview <dir>      生成默认 512x512 预览图或从图片转换")
	fmt.Fprintln(w, "  PZModTools publish <dir>      校验并上传/更新到 Steam 创意工坊")
	fmt.Fprintln(w, "  PZModTools sync [dir] [flags] 核对本地 Mod 与 Steam 工坊在线版本/缓存差异")
	fmt.Fprintln(w, "  PZModTools tags [flags]       列出允许的创意工坊标签")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "全局选项:")
	fmt.Fprintln(w, "  --ui-lang zh|en               切换 CLI/界面显示语言（也可设置环境变量 PZMODTOOLS_LANG）")
	fmt.Fprintln(w, "  --json                        以统一 JSON 结构输出 {\"ok\", \"command\", \"data\", \"error\"}")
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
	workshopDir := fs.String("workshop-dir", workshop.DefaultWorkshopDir(), uilang.Pick("Workshop 根目录", "Workshop root directory"))
	asJSON := fs.Bool("json", false, uilang.Pick("以 JSON 格式输出", "Output in JSON format"))
	if err := fs.Parse(args); err != nil {
		return 2
	}

	items, err := workshop.ScanWorkshopDir(*workshopDir)
	if err != nil {
		return failOut(stdout, stderr, *asJSON, "list", 1, uilang.Pick("扫描目录失败: ", "Failed to scan directory: ")+err.Error())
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
		fmt.Fprintf(stdout, uilang.Pick("未在 %s 中找到任何 Mod。\n", "No mods found in %s.\n"), *workshopDir)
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
	workshopDir := fs.String("workshop-dir", workshop.DefaultWorkshopDir(), uilang.Pick("Workshop 根目录", "Workshop root directory"))
	gameDir := fs.String("game-dir", workshop.DetectGameDir(), uilang.Pick("Project Zomboid 安装目录", "Project Zomboid installation directory"))
	steamDLL := fs.String("steam-dll", "", uilang.Pick("steam_api64.dll 路径（默认自动检测）", "Path to steam_api64.dll (auto-detected by default)"))
	noFilter := fs.Bool("no-filter", false, uilang.Pick("禁用自动文件过滤（含默认规则与 .workshopignore）", "Disable automatic file filtering (defaults and .workshopignore)"))
	exclude := fs.String("exclude", "", uilang.Pick("附加排除规则（分号分隔，例如 \"*.bak;docs/\"）", "Extra exclude patterns (semicolon-separated, e.g. \"*.bak;docs/\")"))
	asJSON := fs.Bool("json", false, uilang.Pick("以 JSON 格式输出", "Output in JSON format"))
	target, parseErr := parseTargetAndFlags(fs, args)
	if parseErr != nil {
		return 2
	}
	if target == "" {
		return failOut(stdout, stderr, *asJSON, "info", 2, uilang.Pick("用法: PZModTools info <folder> [--workshop-dir DIR] [--game-dir DIR] [--no-filter] [--exclude PATS] [--json]", "Usage: PZModTools info <folder> [--workshop-dir DIR] [--game-dir DIR] [--no-filter] [--exclude PATS] [--json]"))
	}

	folder := resolveModFolder(*workshopDir, target)
	it, err := workshop.ReadWorkshopTxt(folder)
	if err != nil {
		return failOut(stdout, stderr, *asJSON, "info", 1, uilang.Pick("读取 workshop.txt 失败: ", "Failed to read workshop.txt: ")+err.Error())
	}
	if _, err := os.Stat(it.FolderPath); err != nil {
		return failOut(stdout, stderr, *asJSON, "info", 1, uilang.Pick("目录不存在: ", "Directory not found: ")+it.FolderPath)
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

	fmt.Fprintf(stdout, uilang.Pick("文件夹:      %s\n", "Folder:      %s\n"), it.FolderName)
	fmt.Fprintf(stdout, uilang.Pick("路径:        %s\n", "Path:        %s\n"), it.FolderPath)
	fmt.Fprintf(stdout, "Workshop ID: %s\n", emptyOr(it.ID, "<new>"))
	fmt.Fprintf(stdout, uilang.Pick("标题:        %s\n", "Title:       %s\n"), it.Title)
	fmt.Fprintf(stdout, uilang.Pick("可见性:      %s\n", "Visibility:  %s\n"), it.Visibility)
	fmt.Fprintf(stdout, uilang.Pick("标签:        %s\n", "Tags:        %s\n"), strings.Join(it.Tags, "; "))
	fmt.Fprintf(stdout, "Mod IDs:     %s\n", strings.Join(rep.ModIDs, ", "))
	if len(rep.MapFolders) > 0 {
		fmt.Fprintf(stdout, uilang.Pick("地图目录:    %s\n", "Map Folders: %s\n"), strings.Join(rep.MapFolders, ", "))
	}
	fmt.Fprintf(stdout, uilang.Pick("预览图:      %dx%d (%d 字节)\n", "Preview:     %dx%d (%d bytes)\n"), rep.PreviewWidth, rep.PreviewHeight, rep.PreviewBytes)
	fmt.Fprintf(stdout, uilang.Pick("校验通过:    %v (%d 个问题)\n", "Valid:       %v (%d issues)\n"), rep.Valid(), len(rep.Issues))
	fmt.Fprintf(stdout, uilang.Pick("文件过滤:    enabled=%v (包含 %d, 排除 %d)\n", "Filter:      enabled=%v (include %d, exclude %d)\n"), filterPlan.Enabled, len(filterPlan.IncludedFiles), len(filterPlan.ExcludedFiles))
	fmt.Fprintf(stdout, "SteamDLL:    %s\n", dll)
	if it.WorkshopURL() != "" {
		fmt.Fprintf(stdout, "URL:         %s\n", it.WorkshopURL())
	}
	return 0
}

func cmdNew(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	fs.SetOutput(stderr)
	workshopDir := fs.String("workshop-dir", workshop.DefaultWorkshopDir(), uilang.Pick("Workshop 根目录", "Workshop root directory"))
	folder := fs.String("folder", "", uilang.Pick("Mod 文件夹名称（必填）", "Mod folder name (required)"))
	modID := fs.String("id", "", uilang.Pick("mod.info 中的 id（默认同文件夹名）", "mod.info id field (defaults to folder name)"))
	title := fs.String("title", "", uilang.Pick("工坊显示标题（默认同文件夹名）", "Workshop display title (defaults to folder name)"))
	author := fs.String("author", "", uilang.Pick("作者名", "Author name"))
	desc := fs.String("desc", "", uilang.Pick("简介", "Description"))
	descFile := fs.String("desc-file", "", uilang.Pick("从 UTF-8 文件读取简介（优先于 --desc）", "Read description from UTF-8 file (overrides --desc)"))
	versionMin := fs.String("version-min", "42.0.0", uilang.Pick("最低游戏版本", "Minimum game version"))
	tags := fs.String("tags", "Build 42", uilang.Pick("标签，用 ; 分隔", "Tags separated by ';'"))
	visibility := fs.String("visibility", "private", uilang.Pick("可见性: public|friendsOnly|private|unlisted", "Visibility: public|friendsOnly|private|unlisted"))
	preview := fs.String("preview", "", uilang.Pick("可选预览图路径（将自动居中裁剪并缩放到 512x512 PNG）", "Optional preview image path (center-cropped and resized to 512x512 PNG)"))
	asJSON := fs.Bool("json", false, uilang.Pick("以 JSON 格式输出", "Output in JSON format"))
	if err := fs.Parse(args); err != nil {
		return 2
	}

	if strings.TrimSpace(*folder) == "" {
		return failOut(stdout, stderr, *asJSON, "new", 2, uilang.Pick("错误: 必须指定 --folder", "Error: --folder is required"))
	}

	description := *desc
	if strings.TrimSpace(*descFile) != "" {
		raw, err := os.ReadFile(*descFile)
		if err != nil {
			return failOut(stdout, stderr, *asJSON, "new", 1, uilang.Pick("读取 --desc-file 失败: ", "Failed to read --desc-file: ")+err.Error())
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
		return failOut(stdout, stderr, *asJSON, "new", 1, uilang.Pick("创建 Mod 失败: ", "Failed to create mod: ")+err.Error())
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

	fmt.Fprintf(stdout, uilang.Pick("已创建 Mod: %s\n", "Created mod: %s\n"), it.FolderPath)
	fmt.Fprintf(stdout, "  Mod ID: %s\n", strings.Join(rep.ModIDs, ", "))
	fmt.Fprintf(stdout, uilang.Pick("  预览图: %s (%dx%d, %d 字节)\n", "  Preview: %s (%dx%d, %d bytes)\n"), it.PreviewImage(), rep.PreviewWidth, rep.PreviewHeight, rep.PreviewBytes)
	fmt.Fprintf(stdout, uilang.Pick("  校验结果: valid=%v\n", "  Validation: valid=%v\n"), rep.Valid())
	return 0
}

func cmdValidate(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	workshopDir := fs.String("workshop-dir", workshop.DefaultWorkshopDir(), uilang.Pick("Workshop 根目录", "Workshop root directory"))
	noFilter := fs.Bool("no-filter", false, uilang.Pick("禁用自动文件过滤（含默认规则与 .workshopignore）", "Disable automatic file filtering (defaults and .workshopignore)"))
	exclude := fs.String("exclude", "", uilang.Pick("附加排除规则（分号分隔，例如 \"*.bak;docs/\"）", "Extra exclude patterns (semicolon-separated, e.g. \"*.bak;docs/\")"))
	asJSON := fs.Bool("json", false, uilang.Pick("以 JSON 格式输出", "Output in JSON format"))
	target, parseErr := parseTargetAndFlags(fs, args)
	if parseErr != nil {
		return 2
	}
	if target == "" {
		return failOut(stdout, stderr, *asJSON, "validate", 2, uilang.Pick("用法: PZModTools validate <folder> [--workshop-dir DIR] [--no-filter] [--exclude PATS] [--json]", "Usage: PZModTools validate <folder> [--workshop-dir DIR] [--no-filter] [--exclude PATS] [--json]"))
	}

	folder := resolveModFolder(*workshopDir, target)
	it, err := workshop.ReadWorkshopTxt(folder)
	if err != nil {
		return failOut(stdout, stderr, *asJSON, "validate", 1, uilang.Pick("读取 workshop.txt 失败: ", "Failed to read workshop.txt: ")+err.Error())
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

	fmt.Fprintf(stdout, uilang.Pick("校验目标: %s\n", "Target: %s\n"), it.FolderPath)
	if len(rep.ModIDs) > 0 {
		fmt.Fprintf(stdout, "Mod ID: %s\n", strings.Join(rep.ModIDs, ", "))
	}
	if len(rep.MapFolders) > 0 {
		fmt.Fprintf(stdout, "Map Folder: %s\n", strings.Join(rep.MapFolders, ", "))
	}
	if rep.PreviewWidth > 0 {
		fmt.Fprintf(stdout, uilang.Pick("预览图: %dx%d (%d 字节)\n", "Preview: %dx%d (%d bytes)\n"), rep.PreviewWidth, rep.PreviewHeight, rep.PreviewBytes)
	}
	fmt.Fprintf(stdout, uilang.Pick("文件过滤: enabled=%v (包含 %d, 排除 %d)\n", "Filter: enabled=%v (include %d, exclude %d)\n"), filterPlan.Enabled, len(filterPlan.IncludedFiles), len(filterPlan.ExcludedFiles))
	if rep.Valid() {
		fmt.Fprintln(stdout, uilang.Pick("结果: 校验通过（0 个问题）", "Result: PASS (0 issues)"))
		return 0
	}
	fmt.Fprintf(stdout, uilang.Pick("结果: 发现 %d 个问题:\n", "Result: found %d issue(s):\n"), len(rep.Issues))
	for _, iss := range rep.Issues {
		fmt.Fprintf(stdout, "  - %s\n", iss.String())
	}
	return 1
}

func cmdSet(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("set", flag.ContinueOnError)
	fs.SetOutput(stderr)
	workshopDir := fs.String("workshop-dir", workshop.DefaultWorkshopDir(), uilang.Pick("Workshop 根目录", "Workshop root directory"))
	title := fs.String("title", "", uilang.Pick("新标题", "New title"))
	desc := fs.String("desc", "", uilang.Pick("新简介", "New description"))
	descFile := fs.String("desc-file", "", uilang.Pick("从 UTF-8 文件读取新简介（优先于 --desc）", "Read new description from UTF-8 file (overrides --desc)"))
	vis := fs.String("visibility", "", uilang.Pick("可见性: public|friendsOnly|private|unlisted", "Visibility: public|friendsOnly|private|unlisted"))
	tags := fs.String("tags", "", uilang.Pick("替换全部标签，用 ; 分隔", "Replace all tags, separated by ';'"))
	tagsAdd := fs.String("tags-add", "", uilang.Pick("追加标签，用 ; 分隔", "Append tags, separated by ';'"))
	tagsRemove := fs.String("tags-remove", "", uilang.Pick("移除标签，用 ; 分隔", "Remove tags, separated by ';'"))
	id := fs.String("id", "", "Workshop ID")
	defaultLang := fs.String("default-lang", "", uilang.Pick("设置主语言代码（如 english、schinese）", "Set default Steam API language code (e.g. english, schinese)"))
	targetLang := fs.String("lang", "", uilang.Pick("写入指定语言的翻译标题/简介（保存到 workshop_i18n.json）", "Write localized title/description for language (saved to workshop_i18n.json)"))
	removeLang := fs.String("remove-lang", "", uilang.Pick("从 workshop_i18n.json 移除指定语言翻译", "Remove localized entry from workshop_i18n.json"))
	asJSON := fs.Bool("json", false, uilang.Pick("以 JSON 格式输出", "Output in JSON format"))
	target, parseErr := parseTargetAndFlags(fs, args)
	if parseErr != nil {
		return 2
	}
	if target == "" {
		return failOut(stdout, stderr, *asJSON, "set", 2, uilang.Pick("用法: PZModTools set <folder> [--title ...] [--desc ...|--desc-file ...] [--visibility ...] [--tags ...|--tags-add ...|--tags-remove ...] [--id ...] [--default-lang ...] [--lang ...] [--remove-lang ...] [--json]", "Usage: PZModTools set <folder> [--title ...] [--desc ...|--desc-file ...] [--visibility ...] [--tags ...|--tags-add ...|--tags-remove ...] [--id ...] [--default-lang ...] [--lang ...] [--remove-lang ...] [--json]"))
	}

	setFlags := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { setFlags[f.Name] = true })

	folder := resolveModFolder(*workshopDir, target)
	it, err := workshop.ReadWorkshopTxt(folder)
	if err != nil {
		return failOut(stdout, stderr, *asJSON, "set", 1, uilang.Pick("读取 workshop.txt 失败: ", "Failed to read workshop.txt: ")+err.Error())
	}

	i18n, _, err := workshop.ReadWorkshopI18n(it.FolderPath)
	if err != nil {
		return failOut(stdout, stderr, *asJSON, "set", 1, uilang.Pick("读取 workshop_i18n.json 失败: ", "Failed to read workshop_i18n.json: ")+err.Error())
	}
	if i18n == nil {
		i18n = workshop.NewWorkshopI18n()
	}
	i18nChanged := false

	errPrefix := uilang.Pick("错误: ", "Error: ")
	if setFlags["default-lang"] && strings.TrimSpace(*defaultLang) != "" {
		norm, err := workshop.NormalizeSteamLanguage(*defaultLang)
		if err != nil {
			return failOut(stdout, stderr, *asJSON, "set", 2, errPrefix+err.Error())
		}
		i18n.DefaultLanguage = norm
		i18nChanged = true
	}
	if setFlags["remove-lang"] && strings.TrimSpace(*removeLang) != "" {
		norm, err := workshop.NormalizeSteamLanguage(*removeLang)
		if err != nil {
			return failOut(stdout, stderr, *asJSON, "set", 2, errPrefix+err.Error())
		}
		delete(i18n.Translations, norm)
		i18nChanged = true
	}

	hasTargetLang := setFlags["lang"] && strings.TrimSpace(*targetLang) != ""
	if hasTargetLang {
		norm, err := workshop.NormalizeSteamLanguage(*targetLang)
		if err != nil {
			return failOut(stdout, stderr, *asJSON, "set", 2, errPrefix+err.Error())
		}
		cur := i18n.Translations[norm]
		if setFlags["title"] {
			cur.Title = *title
		}
		if setFlags["desc-file"] && strings.TrimSpace(*descFile) != "" {
			raw, err := os.ReadFile(*descFile)
			if err != nil {
				return failOut(stdout, stderr, *asJSON, "set", 1, uilang.Pick("读取 --desc-file 失败: ", "Failed to read --desc-file: ")+err.Error())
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
				return failOut(stdout, stderr, *asJSON, "set", 1, uilang.Pick("读取 --desc-file 失败: ", "Failed to read --desc-file: ")+err.Error())
			}
			it.Description = strings.TrimPrefix(string(raw), "\uFEFF")
		} else if setFlags["desc"] {
			it.Description = *desc
		}
	}
	if setFlags["visibility"] {
		norm, err := workshop.NormalizeVisibility(*vis)
		if err != nil {
			return failOut(stdout, stderr, *asJSON, "set", 2, errPrefix+err.Error())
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
			return failOut(stdout, stderr, *asJSON, "set", 2, fmt.Sprintf(uilang.Pick("错误: 无效的 Workshop ID %q", "Error: invalid Workshop ID %q"), v))
		}
		it.ID = v
	}

	if err := workshop.WriteWorkshopTxt(it); err != nil {
		return failOut(stdout, stderr, *asJSON, "set", 1, uilang.Pick("写入 workshop.txt 失败: ", "Failed to write workshop.txt: ")+err.Error())
	}
	if i18nChanged {
		if err := workshop.WriteWorkshopI18n(it.FolderPath, i18n); err != nil {
			return failOut(stdout, stderr, *asJSON, "set", 1, uilang.Pick("写入 workshop_i18n.json 失败: ", "Failed to write workshop_i18n.json: ")+err.Error())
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
	fmt.Fprintf(stdout, uilang.Pick("已更新 %s\n", "Updated %s\n"), it.WorkshopTxtPath())
	return 0
}

func cmdPreview(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("preview", flag.ContinueOnError)
	fs.SetOutput(stderr)
	workshopDir := fs.String("workshop-dir", workshop.DefaultWorkshopDir(), uilang.Pick("Workshop 根目录", "Workshop root directory"))
	generate := fs.Bool("generate", false, uilang.Pick("生成默认 512x512 preview.png", "Generate default 512x512 preview.png"))
	fromPath := fs.String("from", "", uilang.Pick("从指定 PNG/JPEG 图片居中裁剪并缩放到 512x512 PNG", "Center-crop and resize a PNG/JPEG image to 512x512 PNG"))
	asJSON := fs.Bool("json", false, uilang.Pick("以 JSON 格式输出", "Output in JSON format"))
	target, parseErr := parseTargetAndFlags(fs, args)
	if parseErr != nil {
		return 2
	}
	if target == "" {
		return failOut(stdout, stderr, *asJSON, "preview", 2, uilang.Pick("用法: PZModTools preview <folder> (--generate | --from PATH) [--workshop-dir DIR] [--json]", "Usage: PZModTools preview <folder> (--generate | --from PATH) [--workshop-dir DIR] [--json]"))
	}
	if !*generate && strings.TrimSpace(*fromPath) == "" {
		return failOut(stdout, stderr, *asJSON, "preview", 2, uilang.Pick("错误: 必须指定 --generate 或 --from PATH", "Error: specify --generate or --from PATH"))
	}

	folder := resolveModFolder(*workshopDir, target)
	it, err := workshop.ReadWorkshopTxt(folder)
	if err != nil {
		return failOut(stdout, stderr, *asJSON, "preview", 1, uilang.Pick("读取 workshop.txt 失败: ", "Failed to read workshop.txt: ")+err.Error())
	}

	if strings.TrimSpace(*fromPath) != "" {
		if err := workshop.ConvertToPreview(*fromPath, it.PreviewImage()); err != nil {
			return failOut(stdout, stderr, *asJSON, "preview", 1, uilang.Pick("转换预览图失败: ", "Failed to convert preview image: ")+err.Error())
		}
	} else {
		if err := workshop.GenerateDefaultPreview(it.PreviewImage(), it.Title); err != nil {
			return failOut(stdout, stderr, *asJSON, "preview", 1, uilang.Pick("生成预览图失败: ", "Failed to generate preview image: ")+err.Error())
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
	fmt.Fprintf(stdout, uilang.Pick("已更新预览图: %s (%dx%d, %d 字节)\n", "Updated preview: %s (%dx%d, %d bytes)\n"), it.PreviewImage(), rep.PreviewWidth, rep.PreviewHeight, rep.PreviewBytes)
	return 0
}

func cmdPublish(args []string, stdout, stderr io.Writer, openPub func(dll string) (steamugc.Publisher, error)) int {
	fs := flag.NewFlagSet("publish", flag.ContinueOnError)
	fs.SetOutput(stderr)
	workshopDir := fs.String("workshop-dir", workshop.DefaultWorkshopDir(), uilang.Pick("Workshop 根目录", "Workshop root directory"))
	gameDir := fs.String("game-dir", workshop.DetectGameDir(), uilang.Pick("Project Zomboid 安装目录", "Project Zomboid installation directory"))
	steamDLL := fs.String("steam-dll", "", uilang.Pick("steam_api64.dll 路径（默认自动检测）", "Path to steam_api64.dll (auto-detected by default)"))
	changelog := fs.String("changelog", "", uilang.Pick("更新日志 (Change Note)", "Update change note"))
	changelogFile := fs.String("changelog-file", "", uilang.Pick("从 UTF-8 文件读取更新日志（优先于 --changelog）", "Read change note from UTF-8 file (overrides --changelog)"))
	createIfMissing := fs.Bool("create-if-missing", false, uilang.Pick("当 workshop.txt 中无 ID 时自动创建新创意工坊物品", "Create a new Workshop item when workshop.txt has no ID"))
	noFilter := fs.Bool("no-filter", false, uilang.Pick("禁用自动文件过滤（含默认规则与 .workshopignore）", "Disable automatic file filtering (defaults and .workshopignore)"))
	exclude := fs.String("exclude", "", uilang.Pick("附加排除规则（分号分隔，例如 \"*.bak;docs/\"）", "Extra exclude patterns (semicolon-separated, e.g. \"*.bak;docs/\")"))
	skipI18n := fs.Bool("skip-i18n", false, uilang.Pick("仅推送主语言，跳过 workshop_i18n.json 中的附加语言", "Skip extra languages in workshop_i18n.json and push default language only"))
	i18nOnly := fs.Bool("i18n-only", false, uilang.Pick("仅推送多语言标题/简介元数据，不重传 Contents/ 与预览图", "Push localized titles/descriptions only without re-uploading Contents/ or preview"))
	dryRun := fs.Bool("dry-run", false, uilang.Pick("仅预检并打印将要提交的参数，不连接 Steam", "Validate and preview submission payload without connecting to Steam"))
	asJSON := fs.Bool("json", false, uilang.Pick("以 JSON 格式输出（进度输出至 stderr，stdout 仅输出 JSON）", "Output in JSON format (progress routed to stderr)"))
	target, parseErr := parseTargetAndFlags(fs, args)
	if parseErr != nil {
		return 2
	}
	if target == "" {
		return failOut(stdout, stderr, *asJSON, "publish", 2, uilang.Pick("用法: PZModTools publish <folder> [--changelog TEXT|--changelog-file PATH] [--create-if-missing] [--no-filter] [--exclude PATS] [--skip-i18n] [--i18n-only] [--dry-run] [--json]", "Usage: PZModTools publish <folder> [--changelog TEXT|--changelog-file PATH] [--create-if-missing] [--no-filter] [--exclude PATS] [--skip-i18n] [--i18n-only] [--dry-run] [--json]"))
	}

	note := *changelog
	if strings.TrimSpace(*changelogFile) != "" {
		raw, err := os.ReadFile(*changelogFile)
		if err != nil {
			return failOut(stdout, stderr, *asJSON, "publish", 1, uilang.Pick("读取 --changelog-file 失败: ", "Failed to read --changelog-file: ")+err.Error())
		}
		note = strings.TrimPrefix(string(raw), "\uFEFF")
	}

	folder := resolveModFolder(*workshopDir, target)
	it, err := workshop.ReadWorkshopTxt(folder)
	if err != nil {
		return failOut(stdout, stderr, *asJSON, "publish", 1, uilang.Pick("读取 workshop.txt 失败: ", "Failed to read workshop.txt: ")+err.Error())
	}
	i18n, _, err := workshop.ReadWorkshopI18n(it.FolderPath)
	if err != nil {
		return failOut(stdout, stderr, *asJSON, "publish", 1, uilang.Pick("读取 workshop_i18n.json 失败: ", "Failed to read workshop_i18n.json: ")+err.Error())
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
			}, fmt.Sprintf(uilang.Pick("校验未通过（%d 个问题），已中止上传", "Validation failed (%d issue(s)); upload aborted"), len(rep.Issues)))
			return 1
		}
		fmt.Fprintf(stderr, uilang.Pick("校验未通过，中止上传（%d 个问题）:\n", "Validation failed; upload aborted (%d issue(s)):\n"), len(rep.Issues))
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
		fmt.Fprintln(stdout, uilang.Pick("=== DRY RUN（未连接 Steam）===", "=== DRY RUN (Steam not contacted) ==="))
		fmt.Fprintf(stdout, "Folder:      %s\n", it.FolderPath)
		fmt.Fprintf(stdout, "Workshop ID: %s\n", idDisplay)
		fmt.Fprintf(stdout, "Title:       %s\n", it.Title)
		fmt.Fprintf(stdout, "Visibility:  %s (%d)\n", it.Visibility, vis)
		fmt.Fprintf(stdout, "Tags:        %s\n", strings.Join(it.Tags, "; "))
		fmt.Fprintf(stdout, "ContentDir:  %s\n", it.ContentFolder())
		fmt.Fprintf(stdout, uilang.Pick("Filter:      enabled=%v (包含 %d, 排除 %d)\n", "Filter:      enabled=%v (include %d, exclude %d)\n"), filterPlan.Enabled, len(filterPlan.IncludedFiles), len(filterPlan.ExcludedFiles))
		fmt.Fprintf(stdout, uilang.Pick("Preview:     %s (%dx%d, %d 字节)\n", "Preview:     %s (%dx%d, %d bytes)\n"), it.PreviewImage(), rep.PreviewWidth, rep.PreviewHeight, rep.PreviewBytes)
		fmt.Fprintf(stdout, "ChangeNote:  %s\n", note)
		fmt.Fprintf(stdout, "SteamDLL:    %s\n", dll)
		fmt.Fprintln(stdout, "--- SubmitDescription ---")
		fmt.Fprintln(stdout, it.SubmitDescription())
		return 0
	}

	if *i18nOnly && it.ID == "" {
		return failOut(stdout, stderr, *asJSON, "publish", 1, uilang.Pick("错误: --i18n-only 要求 workshop.txt 已绑定 Workshop ID", "Error: --i18n-only requires a Workshop ID in workshop.txt"))
	}
	if it.ID == "" && !*createIfMissing {
		return failOut(stdout, stderr, *asJSON, "publish", 1, uilang.Pick("错误: workshop.txt 尚未绑定 Workshop ID；请先设置 ID 或添加 --create-if-missing", "Error: workshop.txt has no Workshop ID; set an ID or pass --create-if-missing"))
	}

	dllPath := *steamDLL
	if dllPath == "" && *gameDir != "" {
		dllPath = workshop.DetectSteamDLL("", *gameDir)
	}
	pub, err := openPub(dllPath)
	if err != nil {
		return failOut(stdout, stderr, *asJSON, "publish", 1, uilang.Pick("连接 Steamworks 失败: ", "Failed to connect to Steamworks: ")+err.Error())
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
		fmt.Fprintln(logOut, uilang.Pick("正在创建新的 Steam 创意工坊物品...", "Creating new Steam Workshop item..."))
		newID, needsLegal, err := pub.CreateItem(ctx)
		if err != nil {
			return failOut(stdout, stderr, *asJSON, "publish", 1, uilang.Pick("创建失败: ", "Create failed: ")+err.Error())
		}
		if needsLegal {
			fmt.Fprintln(logOut, uilang.Pick("提示: 你的 Steam 账号可能需要先在网页/客户端接受创意工坊法律协议。", "Note: your Steam account may need to accept the Steam Workshop Legal Agreement."))
		}
		it.ID = strconv.FormatUint(newID, 10)
		pubID = newID
		createdNew = true
		if err := workshop.WriteWorkshopTxt(it); err != nil {
			fmt.Fprintf(stderr, uilang.Pick("警告: 写回 workshop.txt 失败（新 ID=%s）: %v\n", "Warning: failed to write workshop.txt (new ID=%s): %v\n"), it.ID, err)
		} else {
			fmt.Fprintf(logOut, uilang.Pick("已创建并写回 Workshop ID: %s\n", "Created and saved Workshop ID: %s\n"), it.ID)
		}
	} else {
		pubID, err = workshop.ParseSteamID(it.ID)
		if err != nil {
			return failOut(stdout, stderr, *asJSON, "publish", 1, uilang.Pick("错误: ", "Error: ")+err.Error())
		}
	}

	stagedPlan := filterPlan
	var res steamugc.UploadResult
	pushedLangs := []string{}
	needsLegal := false

	if !*i18nOnly {
		uploadDir, plan, cleanup, err := workshop.PrepareFilteredUploadDir(it, filterOpts)
		if err != nil {
			return failOut(stdout, stderr, *asJSON, "publish", 1, uilang.Pick("准备过滤上传目录失败: ", "Failed to prepare filtered staging directory: ")+err.Error())
		}
		defer cleanup()
		stagedPlan = plan
		if stagedPlan != nil && len(stagedPlan.ExcludedFiles) > 0 {
			fmt.Fprintf(logOut, uilang.Pick("已自动过滤 %d 项残留文件（临时目录: %s）\n", "Automatically filtered %d clutter file(s) (staging dir: %s)\n"), len(stagedPlan.ExcludedFiles), uploadDir)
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
			return failOut(stdout, stderr, *asJSON, "publish", 1, uilang.Pick("上传失败: ", "Upload failed: ")+err.Error())
		}
		pubID = res.PublishedFileID
		needsLegal = res.NeedsLegalAgreement
		pushedLangs = append(pushedLangs, i18n.DefaultLanguage)
	}

	if !*skipI18n {
		extraLangs := i18n.OrderedLanguages()
		for idx, lang := range extraLangs {
			fmt.Fprintf(logOut, uilang.Pick("正在推送多语言元数据 [%s] (%d/%d)...\n", "Pushing localized metadata [%s] (%d/%d)...\n"), lang, idx+1, len(extraLangs))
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
				return failOut(stdout, stderr, *asJSON, "publish", 1, fmt.Sprintf(uilang.Pick("推送语言 %s 失败: %v", "Failed to push language %s: %v"), lang, locErr))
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

	fmt.Fprintf(stdout, uilang.Pick("上传成功! Workshop ID: %d\n", "Upload succeeded! Workshop ID: %d\n"), res.PublishedFileID)
	fmt.Fprintf(stdout, uilang.Pick("链接: %s\n", "URL: %s\n"), url)
	if res.NeedsLegalAgreement {
		fmt.Fprintln(stdout, uilang.Pick("提示: 你需要在 Steam 中同意创意工坊法律协议后物品才会对他人可见。", "Note: accept the Steam Workshop Legal Agreement before the item becomes visible to others."))
	}
	return 0
}

func cmdTags(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("tags", flag.ContinueOnError)
	fs.SetOutput(stderr)
	gameDir := fs.String("game-dir", workshop.DetectGameDir(), uilang.Pick("Project Zomboid 安装目录", "Project Zomboid installation directory"))
	asJSON := fs.Bool("json", false, uilang.Pick("以 JSON 格式输出", "Output in JSON format"))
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
	workshopDir := fs.String("workshop-dir", workshop.DefaultWorkshopDir(), uilang.Pick("Workshop 根目录", "Workshop root directory"))
	gameDir := fs.String("game-dir", workshop.DetectGameDir(), uilang.Pick("Project Zomboid 安装目录", "Project Zomboid installation directory"))
	steamWSDir := fs.String("steam-workshop-dir", "", uilang.Pick("Steam 下载缓存 workshop 目录（默认自动检测）", "Steam workshop cache directory (auto-detected by default)"))
	offline := fs.Bool("offline", false, uilang.Pick("仅比对本地 Steam 订阅缓存，不访问 Steam Web API", "Compare only against local Steam cache without calling Steam Web API"))
	noFilter := fs.Bool("no-filter", false, uilang.Pick("禁用自动文件过滤（含默认规则与 .workshopignore）", "Disable automatic file filtering (defaults and .workshopignore)"))
	exclude := fs.String("exclude", "", uilang.Pick("附加排除规则（分号分隔，例如 \"*.bak;docs/\"）", "Extra exclude patterns (semicolon-separated, e.g. \"*.bak;docs/\")"))
	asJSON := fs.Bool("json", false, uilang.Pick("以 JSON 格式输出", "Output in JSON format"))
	target, parseErr := parseTargetAndFlags(fs, args)
	if parseErr != nil {
		return 2
	}

	var items []*workshop.Item
	if target != "" {
		folder := resolveModFolder(*workshopDir, target)
		it, err := workshop.ReadWorkshopTxt(folder)
		if err != nil {
			return failOut(stdout, stderr, *asJSON, "sync", 1, uilang.Pick("读取 workshop.txt 失败: ", "Failed to read workshop.txt: ")+err.Error())
		}
		if _, err := os.Stat(it.FolderPath); err != nil {
			return failOut(stdout, stderr, *asJSON, "sync", 1, uilang.Pick("目录不存在: ", "Directory not found: ")+it.FolderPath)
		}
		items = []*workshop.Item{it}
	} else {
		scanned, err := workshop.ScanWorkshopDir(*workshopDir)
		if err != nil {
			return failOut(stdout, stderr, *asJSON, "sync", 1, uilang.Pick("扫描目录失败: ", "Failed to scan directory: ")+err.Error())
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
		fmt.Fprintln(stdout, uilang.Pick("未找到可核对的 Mod。", "No mods found to sync."))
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
