package gui

import (
	"pzmodtools/internal/uilang"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

// Run launches the PZModTools Viva desktop window.
func Run(opts Options) error {
	opts.AutoSync = true
	m := NewModel(opts)
	inv := new(app.Invalidator)
	m.SetInvalidator(inv)

	bg := m.theme.Background
	pageCfg := ui.PageConfig{
		View:        m.Page,
		Theme:       &m.theme,
		Invalidator: inv,
	}
	appCfg := app.Config{
		Title:               uilang.Pick("PZModTools - Project Zomboid 创意工坊工具", "PZModTools - Project Zomboid Workshop Manager"),
		Class:               "PZModTools.App",
		TaskbarRelaunchName: "PZModTools",
		Icon:                loadWindowIcon(),
		Width:               1140,
		Height:              780,
		MinWidth:            860,
		MinHeight:           560,
		ClearColor:          app.Color{Red: float64(bg.Red), Green: float64(bg.Green), Blue: float64(bg.Blue), Alpha: 1},
		Invalidator:         inv,
		OnWake:              func() { m.OnWake() },
	}
	return desktop.Run(appCfg, pageCfg)
}
