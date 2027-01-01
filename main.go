package main

import (
	"fmt"
	"os"

	"pzmodtools/internal/cli"
	"pzmodtools/internal/gui"
	"pzmodtools/internal/mcp"
)

func main() {
	args := os.Args[1:]
	if len(args) == 0 || args[0] == "gui" {
		opts := gui.Options{
			WorkshopDir:      os.Getenv("PZ_WORKSHOP_DIR"),
			GameDir:          os.Getenv("PZ_GAME_DIR"),
			SteamDLL:         os.Getenv("PZ_STEAM_DLL"),
			SteamWorkshopDir: os.Getenv("PZ_STEAM_WORKSHOP_DIR"),
		}
		if err := gui.Run(opts); err != nil {
			fmt.Fprintf(os.Stderr, "启动 GUI 失败: %v\n", err)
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
			fmt.Fprintf(os.Stderr, "MCP 服务异常: %v\n", err)
			os.Exit(1)
		}
		return
	}
	attachConsoleForCLI()
	os.Exit(cli.Run(args, os.Stdout, os.Stderr, nil))
}
