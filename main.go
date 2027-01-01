package main

import (
	"fmt"
	"os"
	"strings"

	"pzmodtools/internal/cli"
	"pzmodtools/internal/gui"
	"pzmodtools/internal/mcp"
	"pzmodtools/internal/steamugc"
	"pzmodtools/internal/uilang"
)

func main() {
	uilang.Set(uilang.Detect())
	args, lang, found, err := stripUILangFlag(os.Args[1:])
	if err != nil {
		attachConsoleForCLI()
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(2)
	}
	if found {
		uilang.Set(lang)
	}

	if len(args) == 0 || args[0] == "gui" {
		opts := gui.Options{
			WorkshopDir:      os.Getenv("PZ_WORKSHOP_DIR"),
			GameDir:          os.Getenv("PZ_GAME_DIR"),
			SteamDLL:         os.Getenv("PZ_STEAM_DLL"),
			SteamWorkshopDir: os.Getenv("PZ_STEAM_WORKSHOP_DIR"),
			UILang:           string(uilang.Current()),
		}
		if err := gui.Run(opts); err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", uilang.Pick("启动 GUI 失败", "Failed to start GUI"), err)
			os.Exit(1)
		}
		return
	}
	if args[0] == "mcp" {
		srv := &mcp.Server{
			WorkshopDir:      os.Getenv("PZ_WORKSHOP_DIR"),
			GameDir:          os.Getenv("PZ_GAME_DIR"),
			SteamDLL:         os.Getenv("PZ_STEAM_DLL"),
			SteamWorkshopDir: os.Getenv("PZ_STEAM_WORKSHOP_DIR"),
		}
		if err := srv.ServeStdio(); err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", uilang.Pick("MCP 服务异常", "MCP server error"), err)
			os.Exit(1)
		}
		return
	}
	if args[0] == "steam-worker" {
		if err := steamugc.RunWorkerStdio(os.Stdin, os.Stdout, steamugc.OpenClient); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			os.Exit(1)
		}
		return
	}
	attachConsoleForCLI()
	os.Exit(cli.Run(args, os.Stdout, os.Stderr, nil))
}

func stripUILangFlag(args []string) ([]string, uilang.Lang, bool, error) {
	out := make([]string, 0, len(args))
	var chosen uilang.Lang
	found := false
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
				return nil, "", false, fmt.Errorf("%s", uilang.Pick("错误: --ui-lang 缺少参数（支持 zh|en）", "Error: --ui-lang requires a value (zh|en)"))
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
				return nil, "", false, fmt.Errorf(uilang.Pick("错误: 无效的 --ui-lang 值 %q（支持 zh|en）", "Error: invalid --ui-lang value %q (expected zh|en)"), raw)
			}
			chosen = l
			found = true
			continue
		}
		out = append(out, a)
	}
	return out, chosen, found, nil
}
