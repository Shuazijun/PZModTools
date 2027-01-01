package gui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pzmodtools/internal/steamugc"
	"pzmodtools/internal/uilang"
	"pzmodtools/internal/workshop"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
)

func openTestDriver(t *testing.T, m *Model) *app.Driver {
	t.Helper()
	inv := new(app.Invalidator)
	m.SetInvalidator(inv)
	page := ui.NewPage(ui.PageConfig{
		View:        m.Page,
		Theme:       &m.theme,
		Invalidator: inv,
	})
	m.page = page
	cfg := app.Config{
		Title:       "PZModTools Test",
		Width:       1140,
		Height:      780,
		Invalidator: inv,
		OnWake:      func() { m.OnWake() },
	}
	page.Init(cfg.Tree)
	attached := ui.Host{
		Tree: cfg.Tree, Paint: cfg.Paint, TextInput: cfg.TextInput,
		OnScroll: cfg.OnScroll, OnKey: cfg.OnKey, OnShortcut: cfg.OnShortcut, OnPointer: cfg.OnPointer,
		OnFileDrop: cfg.OnFileDrop,
	}
	page.Attach(&attached)
	cfg.Tree, cfg.Paint, cfg.TextInput = attached.Tree, attached.Paint, attached.TextInput
	cfg.OnScroll, cfg.OnKey, cfg.OnShortcut, cfg.OnPointer = attached.OnScroll, attached.OnKey, attached.OnShortcut, attached.OnPointer
	cfg.OnFileDrop = attached.OnFileDrop
	d, err := app.NewDriver(cfg, nil)
	if err != nil {
		t.Fatalf("NewDriver: %v", err)
	}
	t.Cleanup(func() {
		page.Close()
		d.Close()
	})
	return d
}

func clickLabel(t *testing.T, d *app.Driver, label string) {
	t.Helper()
	snap := d.Snapshot()
	for _, h := range snap.Hits {
		if h.Label == label {
			x := h.Bounds.X + h.Bounds.Width/2
			y := h.Bounds.Y + h.Bounds.Height/2
			if err := d.Click(x, y); err != nil {
				t.Fatalf("Click %q: %v", label, err)
			}
			return
		}
	}
	t.Fatalf("hit %q not found among %d hits", label, len(snap.Hits))
}

func TestGUIFlowsHeadless(t *testing.T) {
	wsDir := t.TempDir()
	// 1 valid mod
	_, err := workshop.ScaffoldNewMod(workshop.ScaffoldOptions{
		WorkshopDir: wsDir,
		FolderName:  "AlphaValid",
		ModID:       "AlphaValidID",
		Title:       "Alpha Valid Mod",
		Description: "Valid desc",
		Tags:        []string{"Build 42"},
		Visibility:  "private",
	})
	if err != nil {
		t.Fatal(err)
	}
	// 1 invalid mod (missing Contents)
	if err := os.MkdirAll(filepath.Join(wsDir, "BetaInvalid"), 0o755); err != nil {
		t.Fatal(err)
	}

	fake := &steamugc.FakePublisher{NextCreatedID: 3900007777}
	m := NewModel(Options{
		WorkshopDir:   wsDir,
		OpenPublisher: func(string) (steamugc.Publisher, error) { return fake, nil },
	})
	d := openTestDriver(t, m)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}

	// Verify initial selection
	if m.selectedItem() == nil || m.selectedItem().FolderName != "AlphaValid" {
		t.Fatalf("expected AlphaValid selected, got %v", m.selectedItem())
	}

	// Edit title and save workshop.txt
	m.editTitle = "Alpha Edited Title"
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, d, "保存 workshop.txt")
	saved, err := workshop.ReadWorkshopTxt(filepath.Join(wsDir, "AlphaValid"))
	if err != nil || saved.Title != "Alpha Edited Title" {
		t.Fatalf("expected saved title updated, got %+v err=%v", saved, err)
	}

	// Switch to BetaInvalid via sidebar click
	clickLabel(t, d, "BetaInvalid")
	if m.selectedItem().FolderName != "BetaInvalid" {
		t.Fatalf("expected BetaInvalid selected, got %s", m.selectedItem().FolderName)
	}

	// Create new mod via modal
	clickLabel(t, d, "新建 Mod")
	if !m.showNewModal {
		t.Fatalf("expected new mod modal open")
	}
	m.newFolder = "GammaNew"
	m.newTitle = "Gamma New Mod"
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, d, "创建")
	if m.selectedItem().FolderName != "GammaNew" {
		t.Fatalf("expected GammaNew selected after create, got %s", m.selectedItem().FolderName)
	}

	// Verify upload confirm modal + mock upload worker completes
	clickLabel(t, d, "新建并上传到创意工坊")
	if !m.showConfirmModal {
		t.Fatalf("expected confirm modal open")
	}
	clickLabel(t, d, "确认上传")
	// Drain background worker completion via synchronous wait helper for test determinism.
	done := false
	for i := 0; i < 100; i++ {
		m.OnWake()
		if !m.uploading && m.editID == "3900007777" {
			done = true
			break
		}
		if err := d.Paint(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !done {
		t.Fatalf("upload did not complete in test: uploading=%v id=%q err=%q", m.uploading, m.editID, m.lastUploadErr)
	}
	if m.lastUploadURL != "https://steamcommunity.com/sharedfiles/filedetails/?id=3900007777" {
		t.Fatalf("unexpected upload URL: %q", m.lastUploadURL)
	}

	// Verify dark mode toggle does not crash and repaints cleanly.
	clickLabel(t, d, "深色模式")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	// After upload assigned Workshop ID 3900007777, primary button must read "更新并上传到创意工坊".
	foundUpdateBtn := false
	for _, h := range d.Snapshot().Hits {
		if h.Label == "更新并上传到创意工坊" {
			foundUpdateBtn = true
			break
		}
	}
	if !foundUpdateBtn {
		t.Fatalf("expected primary upload button label %q after ID assignment", "更新并上传到创意工坊")
	}
	_ = gfx.KeyEscape
}

func TestLoadWindowIcon(t *testing.T) {
	icon := loadWindowIcon()
	if icon.Size != 512 {
		t.Fatalf("icon.Size = %d, want 512", icon.Size)
	}
	if len(icon.RGBA) != 512*512*4 {
		t.Fatalf("len(icon.RGBA) = %d, want %d", len(icon.RGBA), 512*512*4)
	}
	// Corners must be transparent so Viva preserves Spiffo's silhouette.
	if icon.RGBA[3] != 0 {
		t.Fatalf("top-left alpha = %d, want 0", icon.RGBA[3])
	}
	centerAlpha := icon.RGBA[(256*512+256)*4+3]
	if centerAlpha == 0 {
		t.Fatalf("center pixel alpha is 0, expected opaque artwork")
	}
	// ResourcePath must point to a persistent .ico file for Viva's Windows taskbar ",0" contract.
	if filepath.Ext(icon.ResourcePath) != ".ico" {
		t.Fatalf("icon.ResourcePath = %q, want .ico extension", icon.ResourcePath)
	}
	icoBytes, err := os.ReadFile(icon.ResourcePath)
	if err != nil {
		t.Fatalf("read persisted icon %q: %v", icon.ResourcePath, err)
	}
	if len(icoBytes) < 6 || icoBytes[0] != 0 || icoBytes[1] != 0 || icoBytes[2] != 1 || icoBytes[3] != 0 {
		t.Fatalf("persisted icon %q has invalid ICO header", icon.ResourcePath)
	}
}

func TestGUISyncCheckAndDiffLayout(t *testing.T) {
	wsDir := t.TempDir()
	steamWSDir := t.TempDir()

	it, err := workshop.ScaffoldNewMod(workshop.ScaffoldOptions{
		WorkshopDir: wsDir,
		FolderName:  "AlphaValid",
		ModID:       "AlphaValidID",
		Title:       "Alpha Valid Mod",
		Description: "Valid desc for sync check.",
		Tags:        []string{"Build 42", "QoL"},
		Visibility:  "public",
	})
	if err != nil {
		t.Fatal(err)
	}
	it.ID = "1000000001"
	if err := workshop.WriteWorkshopTxt(it); err != nil {
		t.Fatal(err)
	}

	// Copy Contents into local Steam cache and then mutate local staging so diff triggers.
	cacheDir := filepath.Join(steamWSDir, "content", "108600", "1000000001")
	if err := filepath.Walk(it.ContentFolder(), func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(it.ContentFolder(), path)
		if err != nil {
			return err
		}
		target := filepath.Join(cacheDir, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	}); err != nil {
		t.Fatal(err)
	}
	extra := filepath.Join(it.ContentFolder(), "mods", "AlphaValidID", "42", "media", "lua", "client", "draw.lua")
	if err := os.MkdirAll(filepath.Dir(extra), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(extra, []byte("-- changed"), 0o644); err != nil {
		t.Fatal(err)
	}

	m := NewModel(Options{
		WorkshopDir:      wsDir,
		SteamWorkshopDir: steamWSDir,
		OnlineFetcher: func(ctx context.Context, ids []string) (map[string]*workshop.OnlineItemDetails, error) {
			return map[string]*workshop.OnlineItemDetails{
				"1000000001": {
					PublishedFileID: "1000000001",
					Result:          1,
					Title:           "Alpha Valid Mod",
					Description:     "Valid desc for sync check.\n\nWorkshop ID: 1000000001\nMod ID: AlphaValidID",
					TimeUpdated:     1798620387,
					Tags:            []string{"Build 42", "QOL"},
				},
			}, nil
		},
	})
	inv := new(app.Invalidator)
	m.SetInvalidator(inv)
	page := ui.NewPage(ui.PageConfig{
		View:        m.Page,
		Theme:       &m.theme,
		Invalidator: inv,
	})
	m.page = page
	cfg := app.Config{
		Title:       "PZModTools Sync Test",
		Width:       1140,
		Height:      780,
		Invalidator: inv,
		OnWake:      func() { m.OnWake() },
	}
	page.Init(cfg.Tree)
	attached := ui.Host{
		Tree: cfg.Tree, Paint: cfg.Paint, TextInput: cfg.TextInput,
		OnScroll: cfg.OnScroll, OnKey: cfg.OnKey, OnShortcut: cfg.OnShortcut, OnPointer: cfg.OnPointer,
		OnFileDrop: cfg.OnFileDrop,
	}
	page.Attach(&attached)
	cfg.Tree, cfg.Paint, cfg.TextInput = attached.Tree, attached.Paint, attached.TextInput
	cfg.OnScroll, cfg.OnKey, cfg.OnShortcut, cfg.OnPointer = attached.OnScroll, attached.OnKey, attached.OnShortcut, attached.OnPointer
	cfg.OnFileDrop = attached.OnFileDrop

	sess, err := headless.Open(cfg, nil, headless.Options{})
	if err != nil {
		t.Fatalf("headless.Open: %v", err)
	}
	defer func() {
		page.Close()
		sess.Close()
	}()

	if err := sess.Driver().Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, sess.Driver(), "核对工坊版本")

	done := false
	for i := 0; i < 100; i++ {
		m.OnWake()
		if !m.syncing && m.cachedSyncStatus == workshop.SyncOutOfSync {
			done = true
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !done {
		t.Fatalf("sync check did not reach SyncOutOfSync: syncing=%v status=%q badge=%q", m.syncing, m.cachedSyncStatus, m.cachedSyncBadge)
	}
	if len(m.cachedSyncDiffs) != 1 || m.cachedSyncDiffs[0].kind != '+' {
		t.Fatalf("expected 1 added diff line, got %+v", m.cachedSyncDiffs)
	}

	for _, mode := range []struct {
		name string
		dark bool
	}{
		{"light", false},
		{"dark", true},
	} {
		t.Run(mode.name, func(t *testing.T) {
			m.darkMode = mode.dark
			if err := sess.Driver().Paint(); err != nil {
				t.Fatalf("Paint: %v", err)
			}
			if err := sess.Expect("layout", "clean"); err != nil {
				t.Errorf("layout check failed: %v\nTREE:\n%s", err, sess.Tree(""))
			}
			if err := sess.Expect("named"); err != nil {
				t.Errorf("named check failed: %v\nTREE:\n%s", err, sess.Tree(""))
			}
		})
	}
}

func TestGUILayoutAndAccessibility(t *testing.T) {
	wsDir := t.TempDir()
	if _, err := workshop.ScaffoldNewMod(workshop.ScaffoldOptions{
		WorkshopDir: wsDir,
		FolderName:  "AlphaValid",
		ModID:       "AlphaValidID",
		Title:       "Alpha Valid Mod",
		Description: "Valid desc for headless layout check.",
		Tags:        []string{"Build 42", "QoL"},
		Visibility:  "private",
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(wsDir, "BetaInvalid"), 0o755); err != nil {
		t.Fatal(err)
	}

	m := NewModel(Options{WorkshopDir: wsDir})
	inv := new(app.Invalidator)
	m.SetInvalidator(inv)
	page := ui.NewPage(ui.PageConfig{
		View:        m.Page,
		Theme:       &m.theme,
		Invalidator: inv,
	})
	m.page = page
	cfg := app.Config{
		Title:       "PZModTools Layout Test",
		Width:       1140,
		Height:      780,
		Invalidator: inv,
		OnWake:      func() { m.OnWake() },
	}
	page.Init(cfg.Tree)
	attached := ui.Host{
		Tree: cfg.Tree, Paint: cfg.Paint, TextInput: cfg.TextInput,
		OnScroll: cfg.OnScroll, OnKey: cfg.OnKey, OnShortcut: cfg.OnShortcut, OnPointer: cfg.OnPointer,
		OnFileDrop: cfg.OnFileDrop,
	}
	page.Attach(&attached)
	cfg.Tree, cfg.Paint, cfg.TextInput = attached.Tree, attached.Paint, attached.TextInput
	cfg.OnScroll, cfg.OnKey, cfg.OnShortcut, cfg.OnPointer = attached.OnScroll, attached.OnKey, attached.OnShortcut, attached.OnPointer
	cfg.OnFileDrop = attached.OnFileDrop

	sess, err := headless.Open(cfg, nil, headless.Options{})
	if err != nil {
		t.Fatalf("headless.Open: %v", err)
	}
	defer func() {
		page.Close()
		sess.Close()
	}()

	for _, mode := range []struct {
		name string
		dark bool
	}{
		{"light", false},
		{"dark", true},
	} {
		t.Run(mode.name, func(t *testing.T) {
			m.darkMode = mode.dark
			if err := sess.Driver().Paint(); err != nil {
				t.Fatalf("Paint: %v", err)
			}
			if err := sess.Expect("layout", "clean"); err != nil {
				t.Errorf("layout check failed: %v\nTREE:\n%s", err, sess.Tree(""))
			}
			if err := sess.Expect("named"); err != nil {
				t.Errorf("named check failed: %v\nTREE:\n%s", err, sess.Tree(""))
			}
		})
	}
}

type capturingPublisher struct {
	inner     *steamugc.FakePublisher
	sawZip    bool
	sawModInf bool
	stagedDir string
}

func (c *capturingPublisher) CreateItem(ctx context.Context) (uint64, bool, error) {
	return c.inner.CreateItem(ctx)
}

func (c *capturingPublisher) SubmitUpdate(ctx context.Context, req steamugc.UploadRequest, onProgress func(steamugc.UploadProgress)) (steamugc.UploadResult, error) {
	c.stagedDir = req.ContentDir
	if _, err := os.Stat(filepath.Join(req.ContentDir, "mods", "FilterGUIMOD", "build.zip")); err == nil {
		c.sawZip = true
	}
	if _, err := os.Stat(filepath.Join(req.ContentDir, "mods", "FilterGUIMOD", "42", "mod.info")); err == nil {
		c.sawModInf = true
	}
	return c.inner.SubmitUpdate(ctx, req, onProgress)
}

func (c *capturingPublisher) Close() error {
	return c.inner.Close()
}

func TestGUIFilterSaveAndStagedUpload(t *testing.T) {
	wsDir := t.TempDir()
	it, err := workshop.ScaffoldNewMod(workshop.ScaffoldOptions{
		WorkshopDir: wsDir,
		FolderName:  "FilterGUIMOD",
		ModID:       "FilterGUIMOD",
		Title:       "Filter GUI Mod",
		Description: "Testing filter card",
		Tags:        []string{"Build 42"},
		Visibility:  "private",
	})
	if err != nil {
		t.Fatal(err)
	}
	it.ID = "3900099999"
	if err := workshop.WriteWorkshopTxt(it); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(it.ContentFolder(), "mods", "FilterGUIMOD", "build.zip"), []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}

	capPub := &capturingPublisher{inner: &steamugc.FakePublisher{}}
	m := NewModel(Options{
		WorkshopDir:   wsDir,
		OpenPublisher: func(string) (steamugc.Publisher, error) { return capPub, nil },
	})
	d := openTestDriver(t, m)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}

	// Initially build.zip causes validation error.
	if m.selectedReport().Valid() {
		t.Fatalf("expected initial validation failure due to build.zip")
	}

	// Save *.zip rule into .workshopignore via GUI button (scroll detail pane until visible).
	m.editIgnoreText = "*.zip\n"
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	foundSave := false
	for i := 0; i < 10; i++ {
		for _, h := range d.Snapshot().Hits {
			if h.Label == "保存 .workshopignore" {
				foundSave = true
				break
			}
		}
		if foundSave {
			break
		}
		if err := d.Scroll(gfx.ScrollEvent{X: 700, Y: 400, DeltaY: 320, Precise: true}); err != nil {
			t.Fatal(err)
		}
		if err := d.Paint(); err != nil {
			t.Fatal(err)
		}
	}
	if !foundSave {
		t.Fatalf("could not scroll to %q", "保存 .workshopignore")
	}
	clickLabel(t, d, "保存 .workshopignore")
	if !m.selectedReport().Valid() {
		t.Fatalf("expected validation to pass after saving .workshopignore, got %v", m.selectedReport().Issues)
	}
	if m.cachedExcludedCount != 1 {
		t.Fatalf("expected 1 excluded item, got %d (%v)", m.cachedExcludedCount, m.cachedExcludedLines)
	}

	// Upload and verify build.zip is excluded from staged dir and temp dir is cleaned up.
	clickLabel(t, d, "更新并上传到创意工坊")
	if !m.showConfirmModal {
		t.Fatalf("expected confirm modal open")
	}
	clickLabel(t, d, "确认上传")
	done := false
	for i := 0; i < 100; i++ {
		m.OnWake()
		if !m.uploading && len(capPub.inner.SubmittedReqs) == 1 {
			done = true
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !done {
		t.Fatalf("upload did not finish: uploading=%v err=%q", m.uploading, m.lastUploadErr)
	}
	if capPub.sawZip || !capPub.sawModInf {
		t.Fatalf("staged dir mismatch: sawZip=%v sawModInf=%v", capPub.sawZip, capPub.sawModInf)
	}
	if capPub.stagedDir == it.ContentFolder() {
		t.Fatalf("expected temporary staging dir, got original Contents dir")
	}
	if _, err := os.Stat(capPub.stagedDir); !os.IsNotExist(err) {
		t.Fatalf("expected temp staging dir %q deleted after upload", capPub.stagedDir)
	}
}

func TestGUIMultiLanguageUpload(t *testing.T) {
	wsDir := t.TempDir()
	it, err := workshop.ScaffoldNewMod(workshop.ScaffoldOptions{
		WorkshopDir: wsDir,
		FolderName:  "MultiLangMod",
		ModID:       "MultiLangMod",
		Title:       "English Title",
		Description: "[b]English[/b] description",
		Tags:        []string{"Build 42"},
		Visibility:  "private",
	})
	if err != nil {
		t.Fatal(err)
	}
	it.ID = "3900088888"
	if err := workshop.WriteWorkshopTxt(it); err != nil {
		t.Fatal(err)
	}

	fake := &steamugc.FakePublisher{}
	m := NewModel(Options{
		WorkshopDir:   wsDir,
		OpenPublisher: func(string) (steamugc.Publisher, error) { return fake, nil },
	})
	d := openTestDriver(t, m)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}

	// Add schinese translation and fill localized title/description.
	m.addTranslationLang("schinese")
	m.editLangTitle = "中文标题"
	m.editLangDesc = "[b]中文[/b] 简介"
	m.flushActiveTranslation()
	if !m.saveCurrent() {
		t.Fatalf("saveCurrent failed")
	}
	if i18n, exists, err := workshop.ReadWorkshopI18n(it.FolderPath); err != nil || !exists || i18n.Translations["schinese"].Title != "中文标题" {
		t.Fatalf("workshop_i18n.json not saved properly: data=%+v exists=%v err=%v", i18n, exists, err)
	}

	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, d, "更新并上传到创意工坊")
	if !m.showConfirmModal {
		t.Fatalf("expected confirm modal open")
	}
	clickLabel(t, d, "确认上传")

	done := false
	for i := 0; i < 100; i++ {
		m.OnWake()
		if !m.uploading && len(fake.SubmittedReqs) == 2 {
			done = true
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !done {
		t.Fatalf("expected 2 SubmitUpdate calls (primary + schinese), got %d (uploading=%v err=%q)", len(fake.SubmittedReqs), m.uploading, m.lastUploadErr)
	}
	if fake.SubmittedReqs[0].Language != "english" || fake.SubmittedReqs[0].MetadataOnly {
		t.Fatalf("unexpected primary req: %+v", fake.SubmittedReqs[0])
	}
	if fake.SubmittedReqs[1].Language != "schinese" || !fake.SubmittedReqs[1].MetadataOnly || fake.SubmittedReqs[1].Title != "中文标题" {
		t.Fatalf("unexpected schinese req: %+v", fake.SubmittedReqs[1])
	}
}

func TestGUILanguageSwitchAndByteLimits(t *testing.T) {
	origLang := uilang.Current()
	t.Cleanup(func() { uilang.Set(origLang) })

	wsDir := t.TempDir()
	it, err := workshop.ScaffoldNewMod(workshop.ScaffoldOptions{
		WorkshopDir: wsDir,
		FolderName:  "I18nUIMod",
		ModID:       "I18nUIMod",
		Title:       "English Mod",
		Description: "[color=red]Hello[/color]\n[hr]",
		Tags:        []string{"Build 42"},
		Visibility:  "private",
	})
	if err != nil {
		t.Fatal(err)
	}
	it.ID = "1000000099"
	if err := workshop.WriteWorkshopTxt(it); err != nil {
		t.Fatal(err)
	}

	m := NewModel(Options{
		WorkshopDir: wsDir,
		UILang:      "zh",
	})
	d := openTestDriver(t, m)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.cachedBBCodeWarn == "" {
		t.Fatalf("expected BBCode warning for [color] and [hr]")
	}

	// Seed a cached sync report baked in ZH before switching to EN.
	syncRep := &workshop.SyncReport{
		FolderName:    it.FolderName,
		WorkshopID:    it.ID,
		Status:        workshop.SyncOutOfSync,
		HasLocalCache: true,
		AddedFiles:    []string{"a.lua"},
		ModifiedFiles: []string{"b.lua"},
	}
	syncRep.Summary = syncRep.FormatSummary(uilang.ZH)
	m.syncReports[it.FolderPath] = syncRep
	m.rebuildDerivedCache()

	// Switch to English via top-bar button and verify English labels + byte warning flags.
	clickLabel(t, d, "EN")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m.cachedSyncSummary, "Unpushed changes:") || !strings.Contains(m.cachedSyncSummary, "added 1") || strings.Contains(m.cachedSyncSummary, "有未推送改动") {
		t.Fatalf("expected English sync summary after switching to EN, got %q", m.cachedSyncSummary)
	}
	foundENBtn := false
	for _, h := range d.Snapshot().Hits {
		if h.Label == "Update & Upload to Workshop" {
			foundENBtn = true
			break
		}
	}
	if !foundENBtn {
		t.Fatalf("expected English upload button after switching to EN")
	}

	// Sample .workshopignore template should match active English UI language.
	m.editIgnoreText = ""
	m.fillSampleWorkshopIgnore()
	if !strings.Contains(m.editIgnoreText, "One rule per line") || strings.Contains(m.editIgnoreText, "每行一条规则") {
		t.Fatalf("expected English .workshopignore template, got %q", m.editIgnoreText)
	}

	// Check UTF-8 byte-limit indicators.
	m.editTitle = "a" + string(make([]byte, workshop.MaxTitleBytes))
	m.editDesc = string(make([]byte, workshop.MaxDescriptionBytes+10))
	m.rebuildDerivedCache()
	if !m.cachedTitleOverLimit || !m.cachedDescOverLimit {
		t.Fatalf("expected over-limit flags: title=%v desc=%v", m.cachedTitleOverLimit, m.cachedDescOverLimit)
	}

	// Switch back to Chinese.
	clickLabel(t, d, "中文")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.uiLang != uilang.ZH {
		t.Fatalf("expected uiLang=ZH after clicking 中文, got %q", m.uiLang)
	}
	if !strings.Contains(m.cachedSyncSummary, "有未推送改动：") || !strings.Contains(m.cachedSyncSummary, "新增 1") {
		t.Fatalf("expected Chinese sync summary after switching back to ZH, got %q", m.cachedSyncSummary)
	}
}

type blockingFakePublisher struct {
	started       chan struct{}
	release       chan struct{}
	nextCreatedID uint64
}

func (b *blockingFakePublisher) CreateItem(ctx context.Context) (uint64, bool, error) {
	if b.started != nil {
		close(b.started)
	}
	if b.release != nil {
		<-b.release
	}
	return b.nextCreatedID, false, nil
}

func (b *blockingFakePublisher) SubmitUpdate(ctx context.Context, req steamugc.UploadRequest, onProgress func(steamugc.UploadProgress)) (steamugc.UploadResult, error) {
	if onProgress != nil {
		onProgress(steamugc.UploadProgress{
			Status:     steamugc.UpdateStatusUploadingContent,
			StatusText: "Uploading...",
			Processed:  50,
			Total:      100,
		})
	}
	if b.started != nil && b.nextCreatedID == 0 {
		close(b.started)
	}
	if b.release != nil && b.nextCreatedID == 0 {
		<-b.release
	}
	return steamugc.UploadResult{PublishedFileID: req.PublishedFileID}, nil
}

func (b *blockingFakePublisher) Close() error { return nil }

func TestGUIUploadSwitchSelectionDoesNotCorruptID(t *testing.T) {
	wsDir := t.TempDir()
	alpha, err := workshop.ScaffoldNewMod(workshop.ScaffoldOptions{
		WorkshopDir: wsDir,
		FolderName:  "ModAlpha",
		ModID:       "ModAlpha",
		Title:       "Mod Alpha",
		Description: "Alpha desc",
		Tags:        []string{"Build 42"},
		Visibility:  "private",
	})
	if err != nil {
		t.Fatal(err)
	}
	alpha.ID = "1000000001"
	if err := workshop.WriteWorkshopTxt(alpha); err != nil {
		t.Fatal(err)
	}
	beta, err := workshop.ScaffoldNewMod(workshop.ScaffoldOptions{
		WorkshopDir: wsDir,
		FolderName:  "ModBeta",
		ModID:       "ModBeta",
		Title:       "Mod Beta",
		Description: "Beta desc",
		Tags:        []string{"Build 42"},
		Visibility:  "private",
	})
	if err != nil {
		t.Fatal(err)
	}
	beta.ID = "1000000002"
	if err := workshop.WriteWorkshopTxt(beta); err != nil {
		t.Fatal(err)
	}

	// 1. Existing-ID update while switching selection from ModAlpha to ModBeta.
	bp := &blockingFakePublisher{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	m := NewModel(Options{
		WorkshopDir:   wsDir,
		OpenPublisher: func(string) (steamugc.Publisher, error) { return bp, nil },
	})
	_ = openTestDriver(t, m)

	alphaIdx, betaIdx := -1, -1
	for i, it := range m.items {
		switch it.FolderName {
		case "ModAlpha":
			alphaIdx = i
		case "ModBeta":
			betaIdx = i
		}
	}
	if alphaIdx < 0 || betaIdx < 0 {
		t.Fatalf("missing test mods: alpha=%d beta=%d", alphaIdx, betaIdx)
	}

	m.selectIndex(alphaIdx, true)
	m.startUpload()
	<-bp.started

	// Switch to ModBeta mid-upload and drain progress snapshot.
	m.selectIndex(betaIdx, false)
	m.OnWake()
	if m.items[betaIdx].ID != "1000000002" || m.editID != "1000000002" {
		t.Fatalf("mid-upload progress corrupted ModBeta ID: item=%q edit=%q", m.items[betaIdx].ID, m.editID)
	}

	close(bp.release)
	for i := 0; i < 100; i++ {
		m.OnWake()
		if !m.uploading {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if m.uploading {
		t.Fatalf("expected upload to complete")
	}
	if m.items[betaIdx].ID != "1000000002" || m.editID != "1000000002" {
		t.Fatalf("completed upload corrupted ModBeta ID: item=%q edit=%q", m.items[betaIdx].ID, m.editID)
	}

	// 2. New-item upload (CreateItem -> 9000000001) while switching selection to ModBeta.
	newMod, err := workshop.ScaffoldNewMod(workshop.ScaffoldOptions{
		WorkshopDir: wsDir,
		FolderName:  "ModNew",
		ModID:       "ModNew",
		Title:       "Mod New",
		Description: "New desc",
		Tags:        []string{"Build 42"},
		Visibility:  "private",
	})
	if err != nil {
		t.Fatal(err)
	}
	bpNew := &blockingFakePublisher{
		started:       make(chan struct{}),
		release:       make(chan struct{}),
		nextCreatedID: 9000000001,
	}
	m.openPublisher = func(string) (steamugc.Publisher, error) { return bpNew, nil }
	m.refresh("ModNew")

	newIdx := -1
	betaIdx = -1
	for i, it := range m.items {
		switch it.FolderName {
		case "ModNew":
			newIdx = i
		case "ModBeta":
			betaIdx = i
		}
	}
	m.selectIndex(newIdx, true)
	m.startUpload()
	<-bpNew.started

	m.selectIndex(betaIdx, false)
	close(bpNew.release)
	for i := 0; i < 100; i++ {
		m.OnWake()
		if !m.uploading {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if m.uploading {
		t.Fatalf("expected new-mod upload to complete")
	}
	if m.items[newIdx].ID != "9000000001" {
		t.Fatalf("expected ModNew ID=9000000001, got %q", m.items[newIdx].ID)
	}
	if m.items[betaIdx].ID != "1000000002" || m.editID != "1000000002" {
		t.Fatalf("new-mod upload corrupted ModBeta ID: item=%q edit=%q", m.items[betaIdx].ID, m.editID)
	}
	if savedNew, err := workshop.ReadWorkshopTxt(newMod.FolderPath); err != nil || savedNew.ID != "9000000001" {
		t.Fatalf("expected ModNew workshop.txt updated to 9000000001, got %+v err=%v", savedNew, err)
	}

	// 3. Duplicate Workshop ID guard prevents saving ModBeta with ModAlpha's ID.
	m.selectIndex(betaIdx, true)
	m.editID = "1000000001"
	if m.saveCurrent() {
		t.Fatalf("expected saveCurrent to reject duplicate Workshop ID")
	}
	savedBeta, err := workshop.ReadWorkshopTxt(beta.FolderPath)
	if err != nil || savedBeta.ID != "1000000002" {
		t.Fatalf("expected ModBeta workshop.txt untouched with ID=1000000002, got %+v err=%v", savedBeta, err)
	}
}

type batchFakePublisher struct {
	openCalls     int
	failFirstID   uint64
	failedOnce    bool
	nextCreatedID uint64
	submittedIDs  []uint64
	gateID        uint64
	gateStarted   chan struct{}
	gateRelease   chan struct{}
}

func (b *batchFakePublisher) CreateItem(ctx context.Context) (uint64, bool, error) {
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	return b.nextCreatedID, false, nil
}

func (b *batchFakePublisher) SubmitUpdate(ctx context.Context, req steamugc.UploadRequest, onProgress func(steamugc.UploadProgress)) (steamugc.UploadResult, error) {
	if b.gateID != 0 && req.PublishedFileID == b.gateID {
		if b.gateStarted != nil {
			close(b.gateStarted)
			b.gateStarted = nil
		}
		if b.gateRelease != nil {
			select {
			case <-b.gateRelease:
			case <-ctx.Done():
				return steamugc.UploadResult{}, ctx.Err()
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return steamugc.UploadResult{}, err
	}
	b.submittedIDs = append(b.submittedIDs, req.PublishedFileID)
	if onProgress != nil {
		onProgress(steamugc.UploadProgress{
			Status:     steamugc.UpdateStatusUploadingContent,
			StatusText: "Uploading content...",
			Processed:  512 * 1024,
			Total:      1024 * 1024,
		})
	}
	if b.failFirstID != 0 && req.PublishedFileID == b.failFirstID && !b.failedOnce {
		b.failedOnce = true
		return steamugc.UploadResult{}, context.DeadlineExceeded
	}
	return steamugc.UploadResult{PublishedFileID: req.PublishedFileID}, nil
}

func (b *batchFakePublisher) Close() error { return nil }

func TestGUIBatchUploadSequentialAndRetry(t *testing.T) {
	origLang := uilang.Current()
	t.Cleanup(func() { uilang.Set(origLang) })

	wsDir := t.TempDir()
	alpha, err := workshop.ScaffoldNewMod(workshop.ScaffoldOptions{
		WorkshopDir: wsDir, FolderName: "BatchAlpha", ModID: "BatchAlpha",
		Title: "Batch Alpha", Description: "Alpha", Tags: []string{"Build 42"}, Visibility: "private",
	})
	if err != nil {
		t.Fatal(err)
	}
	alpha.ID = "1000000011"
	if err := workshop.WriteWorkshopTxt(alpha); err != nil {
		t.Fatal(err)
	}
	beta, err := workshop.ScaffoldNewMod(workshop.ScaffoldOptions{
		WorkshopDir: wsDir, FolderName: "BatchBeta", ModID: "BatchBeta",
		Title: "Batch Beta", Description: "Beta", Tags: []string{"Build 42"}, Visibility: "private",
	})
	if err != nil {
		t.Fatal(err)
	}
	beta.ID = "1000000012"
	if err := workshop.WriteWorkshopTxt(beta); err != nil {
		t.Fatal(err)
	}
	gamma, err := workshop.ScaffoldNewMod(workshop.ScaffoldOptions{
		WorkshopDir: wsDir, FolderName: "BatchGamma", ModID: "BatchGamma",
		Title: "Batch Gamma", Description: "Gamma", Tags: []string{"Build 42"}, Visibility: "private",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Invalid mod (missing Contents/workshop.txt)
	if err := os.MkdirAll(filepath.Join(wsDir, "BatchBroken"), 0o755); err != nil {
		t.Fatal(err)
	}

	bp := &batchFakePublisher{
		failFirstID:   1000000012,
		nextCreatedID: 9000000099,
	}
	m := NewModel(Options{
		WorkshopDir: wsDir,
		UILang:      "zh",
		OpenPublisher: func(string) (steamugc.Publisher, error) {
			bp.openCalls++
			return bp, nil
		},
	})
	d := openTestDriver(t, m)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}

	clickLabel(t, d, "批量上传与进度")
	if m.activeView != viewUploads {
		t.Fatalf("expected activeView=viewUploads after clicking nav button")
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}

	clickLabel(t, d, "勾选全部有效")
	if m.cachedQueue.selectedCount != 3 {
		t.Fatalf("expected 3 valid mods selected, got %d", m.cachedQueue.selectedCount)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}

	clickLabel(t, d, "批量上传选中项")
	if !m.showBatchConfirmModal {
		t.Fatalf("expected batch confirm modal open")
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}

	clickLabel(t, d, "确认批量上传")
	for i := 0; i < 150; i++ {
		m.OnWake()
		if !m.uploading {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if m.uploading {
		t.Fatalf("batch upload did not finish in time")
	}
	if bp.openCalls != 1 {
		t.Fatalf("expected 1 shared Steamworks session, got %d", bp.openCalls)
	}
	if m.cachedQueue.succeeded != 2 || m.cachedQueue.failed != 1 {
		t.Fatalf("unexpected queue counts: %+v", m.cachedQueue)
	}
	savedAlpha, _ := workshop.ReadWorkshopTxt(alpha.FolderPath)
	savedBeta, _ := workshop.ReadWorkshopTxt(beta.FolderPath)
	savedGamma, _ := workshop.ReadWorkshopTxt(gamma.FolderPath)
	if savedAlpha.ID != "1000000011" || savedBeta.ID != "1000000012" || savedGamma.ID != "9000000099" {
		t.Fatalf("ID mismatch after batch: alpha=%q beta=%q gamma=%q", savedAlpha.ID, savedBeta.ID, savedGamma.ID)
	}

	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, d, "重试失败")
	for i := 0; i < 150; i++ {
		m.OnWake()
		if !m.uploading {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if m.uploading {
		t.Fatalf("retry upload did not finish")
	}
	if bp.openCalls != 2 {
		t.Fatalf("expected 2nd Steamworks session for retry, got %d", bp.openCalls)
	}
	if m.cachedQueue.succeeded != 3 || m.cachedQueue.failed != 0 {
		t.Fatalf("expected all 3 succeeded after retry, got %+v", m.cachedQueue)
	}

	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, d, "清空已完成")
	if len(m.uploadJobs) != 0 {
		t.Fatalf("expected empty queue after clear, got %d", len(m.uploadJobs))
	}
}

func TestGUIBatchUploadDuplicateIDBlockedAndCancel(t *testing.T) {
	origLang := uilang.Current()
	t.Cleanup(func() { uilang.Set(origLang) })

	wsDir := t.TempDir()
	a, err := workshop.ScaffoldNewMod(workshop.ScaffoldOptions{
		WorkshopDir: wsDir, FolderName: "DupA", ModID: "DupA",
		Title: "Dup A", Description: "A", Tags: []string{"Build 42"}, Visibility: "private",
	})
	if err != nil {
		t.Fatal(err)
	}
	a.ID = "2000000001"
	if err := workshop.WriteWorkshopTxt(a); err != nil {
		t.Fatal(err)
	}
	b, err := workshop.ScaffoldNewMod(workshop.ScaffoldOptions{
		WorkshopDir: wsDir, FolderName: "DupB", ModID: "DupB",
		Title: "Dup B", Description: "B", Tags: []string{"Build 42"}, Visibility: "private",
	})
	if err != nil {
		t.Fatal(err)
	}
	b.ID = "2000000001"
	if err := workshop.WriteWorkshopTxt(b); err != nil {
		t.Fatal(err)
	}

	m := NewModel(Options{WorkshopDir: wsDir, UILang: "zh"})
	_ = openTestDriver(t, m)
	m.toggleBatchSelect(a.FolderPath, true)
	m.toggleBatchSelect(b.FolderPath, true)
	m.openBatchConfirmModal()
	if m.showBatchConfirmModal {
		t.Fatalf("expected duplicate IDs to block batch confirmation modal")
	}

	// Fix DupB ID and add CancelC, then test Stop Queue cancels remaining jobs mid-batch.
	b.ID = "2000000002"
	if err := workshop.WriteWorkshopTxt(b); err != nil {
		t.Fatal(err)
	}
	c, err := workshop.ScaffoldNewMod(workshop.ScaffoldOptions{
		WorkshopDir: wsDir, FolderName: "CancelC", ModID: "CancelC",
		Title: "Cancel C", Description: "C", Tags: []string{"Build 42"}, Visibility: "private",
	})
	if err != nil {
		t.Fatal(err)
	}
	c.ID = "2000000003"
	if err := workshop.WriteWorkshopTxt(c); err != nil {
		t.Fatal(err)
	}
	bp := &batchFakePublisher{
		gateID:      2000000003,
		gateStarted: make(chan struct{}),
		gateRelease: make(chan struct{}),
	}
	m.openPublisher = func(string) (steamugc.Publisher, error) { return bp, nil }
	m.refresh("")
	m.selectBatchValid()
	m.openBatchConfirmModal()
	if !m.showBatchConfirmModal {
		t.Fatalf("expected batch confirm modal open after fixing duplicate ID")
	}
	m.startBatchUpload()
	<-bp.gateStarted

	m.stopUploadQueue()
	for i := 0; i < 150; i++ {
		m.OnWake()
		if !m.uploading {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if m.uploading {
		t.Fatalf("expected worker stopped after cancel")
	}
	if m.cachedQueue.cancelled != 3 {
		t.Fatalf("expected all 3 jobs cancelled, got %+v", m.cachedQueue)
	}
}

func TestGUIUploadPageLayoutAndAccessibility(t *testing.T) {
	origLang := uilang.Current()
	t.Cleanup(func() { uilang.Set(origLang) })

	wsDir := t.TempDir()
	a, err := workshop.ScaffoldNewMod(workshop.ScaffoldOptions{
		WorkshopDir: wsDir, FolderName: "LayoutModA", ModID: "LayoutModA",
		Title: "Layout Mod A", Description: "A", Tags: []string{"Build 42"}, Visibility: "private",
	})
	if err != nil {
		t.Fatal(err)
	}
	a.ID = "3000000001"
	if err := workshop.WriteWorkshopTxt(a); err != nil {
		t.Fatal(err)
	}
	b, err := workshop.ScaffoldNewMod(workshop.ScaffoldOptions{
		WorkshopDir: wsDir, FolderName: "LayoutModB", ModID: "LayoutModB",
		Title: "Layout Mod B", Description: "B", Tags: []string{"Build 42"}, Visibility: "private",
	})
	if err != nil {
		t.Fatal(err)
	}
	b.ID = "3000000002"
	if err := workshop.WriteWorkshopTxt(b); err != nil {
		t.Fatal(err)
	}

	m := NewModel(Options{WorkshopDir: wsDir, UILang: "zh"})
	inv := new(app.Invalidator)
	m.SetInvalidator(inv)
	page := ui.NewPage(ui.PageConfig{
		View:        m.Page,
		Theme:       &m.theme,
		Invalidator: inv,
	})
	m.page = page
	cfg := app.Config{
		Title:       "PZModTools Upload Page Layout Test",
		Width:       1140,
		Height:      780,
		Invalidator: inv,
		OnWake:      func() { m.OnWake() },
	}
	page.Init(cfg.Tree)
	attached := ui.Host{
		Tree: cfg.Tree, Paint: cfg.Paint, TextInput: cfg.TextInput,
		OnScroll: cfg.OnScroll, OnKey: cfg.OnKey, OnShortcut: cfg.OnShortcut, OnPointer: cfg.OnPointer,
		OnFileDrop: cfg.OnFileDrop,
	}
	page.Attach(&attached)
	cfg.Tree, cfg.Paint, cfg.TextInput = attached.Tree, attached.Paint, attached.TextInput
	cfg.OnScroll, cfg.OnKey, cfg.OnShortcut, cfg.OnPointer = attached.OnScroll, attached.OnKey, attached.OnShortcut, attached.OnPointer
	cfg.OnFileDrop = attached.OnFileDrop

	sess, err := headless.Open(cfg, nil, headless.Options{})
	if err != nil {
		t.Fatalf("headless.Open: %v", err)
	}
	defer func() {
		page.Close()
		sess.Close()
	}()

	m.activeView = viewUploads
	m.toggleBatchSelect(a.FolderPath, true)
	now := time.Now()
	j1 := m.newUploadJob(a, "v1.0", m.currentFilterOptions(), m.currentWorkshopI18n())
	j1.status = jobSucceeded
	j1.startedAt = now.Add(-1200 * time.Millisecond)
	j1.finishedAt = now
	j1.resultURL = "https://steamcommunity.com/sharedfiles/filedetails/?id=3000000001"
	j2 := m.newUploadJob(b, "v1.0", m.currentFilterOptions(), m.currentWorkshopI18n())
	j2.status = jobFailed
	j2.startedAt = now.Add(-500 * time.Millisecond)
	j2.finishedAt = now
	j2.errMsg = "SubmitItemUpdate failed: AccessDenied (code=15, ID=3000000002)"
	j3 := m.newUploadJob(a, "v1.1", m.currentFilterOptions(), m.currentWorkshopI18n())
	j3.status = jobUploading
	j3.statusText = "Uploading mod content..."
	j3.processed = 12 * 1024 * 1024
	j3.total = 48 * 1024 * 1024
	j4 := m.newUploadJob(b, "v1.1", m.currentFilterOptions(), m.currentWorkshopI18n())
	m.uploadJobs = []*uploadJob{j1, j2, j3, j4}
	m.uploading = true
	m.uploadingFolder = a.FolderName
	m.rebuildQueueCache()

	for _, lang := range []uilang.Lang{uilang.ZH, uilang.EN} {
		m.uiLang = lang
		uilang.Set(lang)
		m.rebuildDerivedCache()
		m.rebuildSidebarSyncCache()
		m.rebuildQueueCache()
		for _, mode := range []struct {
			name string
			dark bool
		}{
			{"light", false},
			{"dark", true},
		} {
			t.Run(string(lang)+"_"+mode.name, func(t *testing.T) {
				m.darkMode = mode.dark
				if err := sess.Driver().Paint(); err != nil {
					t.Fatalf("Paint: %v", err)
				}
				if err := sess.Expect("layout", "clean"); err != nil {
					t.Errorf("layout check failed: %v\nTREE:\n%s", err, sess.Tree(""))
				}
				if err := sess.Expect("named"); err != nil {
					t.Errorf("named check failed: %v\nTREE:\n%s", err, sess.Tree(""))
				}
			})
		}
	}
}

func TestGUIEditorEnqueueWhileUploading(t *testing.T) {
	origLang := uilang.Current()
	t.Cleanup(func() { uilang.Set(origLang) })

	wsDir := t.TempDir()
	alpha, err := workshop.ScaffoldNewMod(workshop.ScaffoldOptions{
		WorkshopDir: wsDir, FolderName: "QueueAlpha", ModID: "QueueAlpha",
		Title: "Queue Alpha", Description: "Alpha", Tags: []string{"Build 42"}, Visibility: "private",
	})
	if err != nil {
		t.Fatal(err)
	}
	alpha.ID = "4000000001"
	if err := workshop.WriteWorkshopTxt(alpha); err != nil {
		t.Fatal(err)
	}
	beta, err := workshop.ScaffoldNewMod(workshop.ScaffoldOptions{
		WorkshopDir: wsDir, FolderName: "QueueBeta", ModID: "QueueBeta",
		Title: "Queue Beta", Description: "Beta", Tags: []string{"Build 42"}, Visibility: "private",
	})
	if err != nil {
		t.Fatal(err)
	}
	beta.ID = "4000000002"
	if err := workshop.WriteWorkshopTxt(beta); err != nil {
		t.Fatal(err)
	}

	bp := &batchFakePublisher{
		gateID:      4000000001,
		gateStarted: make(chan struct{}),
		gateRelease: make(chan struct{}),
	}
	m := NewModel(Options{
		WorkshopDir: wsDir,
		UILang:      "zh",
		OpenPublisher: func(string) (steamugc.Publisher, error) {
			bp.openCalls++
			return bp, nil
		},
	})
	d := openTestDriver(t, m)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}

	// Start uploading QueueAlpha from Mod Editor.
	clickLabel(t, d, "QueueAlpha")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, d, "更新并上传到创意工坊")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, d, "确认上传")
	<-bp.gateStarted
	m.OnWake()
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}

	// On QueueAlpha itself, the button must show "已在上传队列中".
	foundAlreadyQueued := false
	for _, h := range d.Snapshot().Hits {
		if h.Label == "已在上传队列中" {
			foundAlreadyQueued = true
			break
		}
	}
	if !foundAlreadyQueued {
		t.Fatalf("expected button %q while QueueAlpha is active in queue", "已在上传队列中")
	}

	// Switch to QueueBeta: button must become "加入上传队列" and append to the active queue.
	clickLabel(t, d, "QueueBeta")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, d, "加入上传队列")
	if !m.showConfirmModal {
		t.Fatalf("expected confirm modal open for QueueBeta")
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, d, "加入队列")

	if len(m.uploadJobs) != 2 || m.uploadJobs[1].status != jobQueued {
		t.Fatalf("expected 2 jobs with QueueBeta queued, got len=%d status=%v", len(m.uploadJobs), m.uploadJobs[1].status)
	}

	close(bp.gateRelease)
	for i := 0; i < 150; i++ {
		m.OnWake()
		if !m.uploading {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if m.uploading {
		t.Fatalf("expected upload queue to finish")
	}
	if bp.openCalls != 1 {
		t.Fatalf("expected 1 shared Steamworks session, got %d", bp.openCalls)
	}
	if m.cachedQueue.succeeded != 2 {
		t.Fatalf("expected 2 succeeded jobs, got %+v", m.cachedQueue)
	}
	if len(bp.submittedIDs) != 2 || bp.submittedIDs[0] != 4000000001 || bp.submittedIDs[1] != 4000000002 {
		t.Fatalf("unexpected submission order: %v", bp.submittedIDs)
	}
	savedAlpha, _ := workshop.ReadWorkshopTxt(alpha.FolderPath)
	savedBeta, _ := workshop.ReadWorkshopTxt(beta.FolderPath)
	if savedAlpha.ID != "4000000001" || savedBeta.ID != "4000000002" {
		t.Fatalf("unexpected saved IDs: alpha=%q beta=%q", savedAlpha.ID, savedBeta.ID)
	}
}

func TestGUIPreviewImageAndClickableWorkshopLinks(t *testing.T) {
	origLang := uilang.Current()
	t.Cleanup(func() { uilang.Set(origLang) })

	wsDir := t.TempDir()
	it, err := workshop.ScaffoldNewMod(workshop.ScaffoldOptions{
		WorkshopDir: wsDir, FolderName: "PreviewLinkMod", ModID: "PreviewLinkMod",
		Title: "Preview Link Mod", Description: "Preview and URL test", Tags: []string{"Build 42"}, Visibility: "private",
	})
	if err != nil {
		t.Fatal(err)
	}
	it.ID = "5000000001"
	if err := workshop.WriteWorkshopTxt(it); err != nil {
		t.Fatal(err)
	}

	var opened []string
	m := NewModel(Options{
		WorkshopDir: wsDir,
		UILang:      "zh",
		OpenURL: func(u string) error {
			opened = append(opened, u)
			return nil
		},
	})
	if m.cachedPreviewBitmap.Width != 512 || m.cachedPreviewBitmap.Height != 512 || len(m.cachedPreviewBitmap.Pix) != 512*512*4 {
		t.Fatalf("expected 512x512 BGRA preview bitmap cached, got %dx%d (%d bytes)", m.cachedPreviewBitmap.Width, m.cachedPreviewBitmap.Height, len(m.cachedPreviewBitmap.Pix))
	}

	inv := new(app.Invalidator)
	m.SetInvalidator(inv)
	page := ui.NewPage(ui.PageConfig{
		View:        m.Page,
		Theme:       &m.theme,
		Invalidator: inv,
	})
	m.page = page
	cfg := app.Config{
		Title:       "PZModTools Preview & Link Test",
		Width:       1140,
		Height:      780,
		Invalidator: inv,
		OnWake:      func() { m.OnWake() },
	}
	page.Init(cfg.Tree)
	attached := ui.Host{
		Tree: cfg.Tree, Paint: cfg.Paint, TextInput: cfg.TextInput,
		OnScroll: cfg.OnScroll, OnKey: cfg.OnKey, OnShortcut: cfg.OnShortcut, OnPointer: cfg.OnPointer,
		OnFileDrop: cfg.OnFileDrop,
	}
	page.Attach(&attached)
	cfg.Tree, cfg.Paint, cfg.TextInput = attached.Tree, attached.Paint, attached.TextInput
	cfg.OnScroll, cfg.OnKey, cfg.OnShortcut, cfg.OnPointer = attached.OnScroll, attached.OnKey, attached.OnShortcut, attached.OnPointer
	cfg.OnFileDrop = attached.OnFileDrop

	sess, err := headless.Open(cfg, nil, headless.Options{})
	if err != nil {
		t.Fatalf("headless.Open: %v", err)
	}
	defer func() {
		page.Close()
		sess.Close()
	}()

	d := sess.Driver()
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if err := sess.Expect("layout", "clean"); err != nil {
		t.Errorf("editor layout check failed: %v\nTREE:\n%s", err, sess.Tree(""))
	}
	if err := sess.Expect("named"); err != nil {
		t.Errorf("editor named check failed: %v\nTREE:\n%s", err, sess.Tree(""))
	}

	wantURL := "https://steamcommunity.com/sharedfiles/filedetails/?id=5000000001"
	clickLabel(t, d, "打开工坊页")
	if len(opened) != 1 || opened[0] != wantURL {
		t.Fatalf("expected header link to open %q, got %v", wantURL, opened)
	}

	// Scroll Editor pane to the Publish card URL link and click it.
	foundURLBtn := false
	for i := 0; i < 12; i++ {
		for _, h := range d.Snapshot().Hits {
			if h.Label == wantURL {
				foundURLBtn = true
				break
			}
		}
		if foundURLBtn {
			break
		}
		if err := d.Scroll(gfx.ScrollEvent{X: 700, Y: 400, DeltaY: 320, Precise: true}); err != nil {
			t.Fatal(err)
		}
		if err := d.Paint(); err != nil {
			t.Fatal(err)
		}
	}
	if !foundURLBtn {
		t.Fatalf("could not find clickable URL %q in Publish card", wantURL)
	}
	clickLabel(t, d, wantURL)
	if len(opened) != 2 || opened[1] != wantURL {
		t.Fatalf("expected publish card link to open %q, got %v", wantURL, opened)
	}

	// Check Upload Queue page clickable URL link & layout across ZH/EN x Light/Dark.
	now := time.Now()
	j1 := m.newUploadJob(it, "v1.0", m.currentFilterOptions(), m.currentWorkshopI18n())
	j1.status = jobSucceeded
	j1.startedAt = now.Add(-1 * time.Second)
	j1.finishedAt = now
	j1.resultURL = wantURL
	j2 := m.newUploadJob(it, "v1.1", m.currentFilterOptions(), m.currentWorkshopI18n())
	j2.status = jobFailed
	j2.startedAt = now.Add(-500 * time.Millisecond)
	j2.finishedAt = now
	j2.errMsg = "SubmitItemUpdate failed: AccessDenied (code=15, ID=5000000001)"
	m.uploadJobs = []*uploadJob{j1, j2}
	m.activeView = viewUploads
	m.rebuildQueueCache()
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, d, wantURL)
	if len(opened) != 3 || opened[2] != wantURL {
		t.Fatalf("expected upload job link to open %q, got %v", wantURL, opened)
	}

	for _, lang := range []uilang.Lang{uilang.ZH, uilang.EN} {
		m.uiLang = lang
		uilang.Set(lang)
		m.rebuildDerivedCache()
		m.rebuildSidebarSyncCache()
		m.rebuildQueueCache()
		for _, mode := range []struct {
			name string
			dark bool
		}{
			{"light", false},
			{"dark", true},
		} {
			t.Run(string(lang)+"_"+mode.name, func(t *testing.T) {
				m.darkMode = mode.dark
				if err := d.Paint(); err != nil {
					t.Fatalf("Paint: %v", err)
				}
				if err := sess.Expect("layout", "clean"); err != nil {
					t.Errorf("upload page layout check failed: %v\nTREE:\n%s", err, sess.Tree(""))
				}
				if err := sess.Expect("named"); err != nil {
					t.Errorf("upload page named check failed: %v\nTREE:\n%s", err, sess.Tree(""))
				}
			})
		}
	}
}
