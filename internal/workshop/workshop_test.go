package workshop

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"pzmodtools/internal/uilang"
)

func TestWorkshopTxtRoundTrip(t *testing.T) {
	dir := t.TempDir()
	modDir := filepath.Join(dir, "MyMod")
	orig := &Item{
		FolderPath:  modDir,
		FolderName:  "MyMod",
		ID:          "1000000004",
		Title:       "MP Bugs Fix",
		Description: "Line 1\nLine 2\nLine 3",
		Tags:        []string{"Build 42", "Multiplayer", "QoL"},
		Visibility:  "friendsOnly",
	}
	if err := WriteWorkshopTxt(orig); err != nil {
		t.Fatalf("WriteWorkshopTxt: %v", err)
	}
	got, err := ReadWorkshopTxt(modDir)
	if err != nil {
		t.Fatalf("ReadWorkshopTxt: %v", err)
	}
	if got.ID != orig.ID || got.Title != orig.Title || got.Description != orig.Description || got.Visibility != orig.Visibility {
		t.Fatalf("round-trip mismatch:\ngot:  %+v\nwant: %+v", got, orig)
	}
	if !reflect.DeepEqual(got.Tags, orig.Tags) {
		t.Fatalf("tags mismatch: got %v, want %v", got.Tags, orig.Tags)
	}
}

func TestSubmitDescription(t *testing.T) {
	it := &Item{
		ID:          "1234567890",
		Description: "Awesome mod.",
		ModIDs:      []string{"ModA", "ModB"},
		MapFolders:  []string{"CoolMap"},
	}
	want := "Awesome mod.\n\nWorkshop ID: 1234567890\nMod ID: ModA\nMod ID: ModB\nMap Folder: CoolMap"
	if got := it.SubmitDescription(); got != want {
		t.Fatalf("SubmitDescription:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestScaffoldNewModAndValidate(t *testing.T) {
	dir := t.TempDir()
	it, err := ScaffoldNewMod(ScaffoldOptions{
		WorkshopDir: dir,
		FolderName:  "TestScaffold",
		ModID:       "TestScaffoldID",
		Title:       "Test Scaffold Mod",
		Author:      "Tester",
		Description: "Hello B42",
		Tags:        []string{"Build 42", "QoL"},
		Visibility:  "private",
	})
	if err != nil {
		t.Fatalf("ScaffoldNewMod: %v", err)
	}
	report := Validate(it)
	if !report.Valid() {
		t.Fatalf("expected valid scaffold, got issues: %v", report.Issues)
	}
	if report.PreviewWidth != 512 || report.PreviewHeight != 512 {
		t.Fatalf("unexpected preview size %dx%d", report.PreviewWidth, report.PreviewHeight)
	}
	if !reflect.DeepEqual(report.ModIDs, []string{"TestScaffoldID"}) {
		t.Fatalf("unexpected mod IDs: %v", report.ModIDs)
	}
}

func TestValidateRules(t *testing.T) {
	dir := t.TempDir()
	it, err := ScaffoldNewMod(ScaffoldOptions{
		WorkshopDir: dir,
		FolderName:  "RuleMod",
		ModID:       "RuleMod",
		Title:       "Rule Mod",
	})
	if err != nil {
		t.Fatal(err)
	}

	// pyramid.zip should be allowed.
	pyramid := filepath.Join(it.ContentFolder(), "mods", "RuleMod", "42", "media", "maps", "TestMap")
	if err := os.MkdirAll(pyramid, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pyramid, "map.info"), []byte("lots=Muldraugh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pyramid, "worldmap.pyramid.zip"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep := Validate(it)
	if !rep.Valid() {
		t.Fatalf("expected pyramid.zip & map.info to pass, got: %v", rep.Issues)
	}
	if !rep.HasMap || !reflect.DeepEqual(rep.MapFolders, []string{"TestMap"}) {
		t.Fatalf("expected TestMap discovered, got HasMap=%v MapFolders=%v", rep.HasMap, rep.MapFolders)
	}

	// Forbidden file extensions must fail.
	badExe := filepath.Join(it.ContentFolder(), "mods", "RuleMod", "42", "bad.exe")
	badZip := filepath.Join(it.ContentFolder(), "mods", "RuleMod", "42", "archive.zip")
	_ = os.WriteFile(badExe, []byte("x"), 0o644)
	_ = os.WriteFile(badZip, []byte("x"), 0o644)
	// Loose file in Contents/ must fail.
	_ = os.WriteFile(filepath.Join(it.ContentFolder(), "readme.txt"), []byte("x"), 0o644)
	// Wrong folder in Contents/ must fail.
	_ = os.MkdirAll(filepath.Join(it.ContentFolder(), "extras"), 0o755)
	// Wrong preview dimensions must fail.
	badImg := image.NewRGBA(image.Rect(0, 0, 100, 100))
	badImg.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	f, _ := os.Create(it.PreviewImage())
	_ = png.Encode(f, badImg)
	_ = f.Close()

	rep = Validate(it)
	codes := map[string]bool{}
	for _, iss := range rep.Issues {
		codes[iss.Code] = true
	}
	for _, want := range []string{"FileTypeNotAllowed", "FileNotAllowedInContents", "FolderNotAllowedInContents", "PreviewDimensions"} {
		if !codes[want] {
			t.Errorf("expected issue code %s, got %v", want, rep.Issues)
		}
	}
}

func TestValidateCommonModInfo(t *testing.T) {
	dir := t.TempDir()
	modDir := filepath.Join(dir, "CommonOnly")
	if err := os.MkdirAll(filepath.Join(modDir, "Contents", "mods", "CommonOnly", "common"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modDir, "Contents", "mods", "CommonOnly", "common", "mod.info"), []byte("id=CommonModID\nname=Common\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	it := &Item{FolderPath: modDir, FolderName: "CommonOnly"}
	if err := GenerateDefaultPreview(it.PreviewImage(), "Common"); err != nil {
		t.Fatal(err)
	}
	rep := Validate(it)
	if !rep.Valid() {
		t.Fatalf("expected valid common/mod.info mod, got %v", rep.Issues)
	}
	if !reflect.DeepEqual(rep.ModIDs, []string{"CommonModID"}) {
		t.Fatalf("unexpected mod IDs: %v", rep.ModIDs)
	}
}

func TestConvertToPreview(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "wide.png")
	dst := filepath.Join(dir, "preview.png")
	img := image.NewRGBA(image.Rect(0, 0, 800, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 800; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 128, A: 255})
		}
	}
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	if err := ConvertToPreview(src, dst); err != nil {
		t.Fatalf("ConvertToPreview: %v", err)
	}
	outFile, err := os.Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer outFile.Close()
	cfg, err := png.DecodeConfig(outFile)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != 512 || cfg.Height != 512 {
		t.Fatalf("expected 512x512, got %dx%d", cfg.Width, cfg.Height)
	}
	info, _ := os.Stat(dst)
	if info.Size() > MaxPreviewBytes {
		t.Fatalf("preview exceeds max bytes: %d", info.Size())
	}
}

func TestScanWorkshopDirSkipsDotDirs(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, ".cursor"), 0o755)
	_ = os.MkdirAll(filepath.Join(dir, "BetaMod"), 0o755)
	_ = os.MkdirAll(filepath.Join(dir, "alphaMod"), 0o755)
	items, err := ScanWorkshopDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].FolderName != "alphaMod" || items[1].FolderName != "BetaMod" {
		t.Fatalf("unexpected scan result: %+v", items)
	}
	if !strings.HasSuffix(items[0].FolderPath, "alphaMod") {
		t.Fatalf("unexpected path: %s", items[0].FolderPath)
	}
}

func TestValidateSteamByteLimitsAndBilingual(t *testing.T) {
	orig := uilang.Current()
	t.Cleanup(func() { uilang.Set(orig) })

	wsDir := t.TempDir()
	it, err := ScaffoldNewMod(ScaffoldOptions{
		WorkshopDir: wsDir,
		FolderName:  "LimitMod",
		ModID:       "LimitMod",
		Title:       strings.Repeat("中", 45), // 135 UTF-8 bytes > 128
		Description: strings.Repeat("a", MaxDescriptionBytes+10),
		Tags:        []string{"Build 42"},
		Visibility:  "private",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteWorkshopI18n(it.FolderPath, &WorkshopI18n{
		DefaultLanguage: "english",
		Translations: map[string]LocalizedText{
			"schinese": {
				Title:       strings.Repeat("测", 50),   // 150 UTF-8 bytes > 128
				Description: strings.Repeat("文", 2700), // 8100 UTF-8 bytes > 8000
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	uilang.Set(uilang.ZH)
	repZH := Validate(it)
	codes := map[string]string{}
	for _, iss := range repZH.Issues {
		codes[iss.Code] = iss.Message
	}
	for _, want := range []string{"TitleTooLong", "DescriptionTooLong", "LocalizedTitleTooLong", "LocalizedDescriptionTooLong"} {
		msg, ok := codes[want]
		if !ok {
			t.Fatalf("missing issue %s in %+v", want, repZH.Issues)
		}
		if !strings.Contains(msg, "字节") {
			t.Errorf("expected Chinese message for %s, got %q", want, msg)
		}
	}

	uilang.Set(uilang.EN)
	repEN := Validate(it)
	for _, iss := range repEN.Issues {
		if iss.Code == "TitleTooLong" && !strings.Contains(iss.Message, "bytes") {
			t.Errorf("expected English message for TitleTooLong, got %q", iss.Message)
		}
	}
}
