package workshop

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func createTestMod(t *testing.T, wsDir, name string) *Item {
	t.Helper()
	modDir := filepath.Join(wsDir, name)
	sub := filepath.Join(modDir, "Contents", "mods", name, "42")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "mod.info"), []byte("id="+name+"\nname="+name+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 256, 256))
	for y := 0; y < 256; y++ {
		for x := 0; x < 256; x++ {
			img.Set(x, y, color.RGBA{R: 40, G: 120, B: 80, A: 255})
		}
	}
	f, err := os.Create(filepath.Join(modDir, "preview.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	it := &Item{
		FolderPath:  modDir,
		FolderName:  name,
		Title:       name,
		Description: "Base description",
		Tags:        []string{"Build 42"},
		Visibility:  "private",
	}
	if err := WriteWorkshopTxt(it); err != nil {
		t.Fatal(err)
	}
	return it
}

func writeRel(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestContentFilterDefaultsAndIgnoreHierarchy(t *testing.T) {
	wsDir := t.TempDir()
	it := createTestMod(t, wsDir, "FilterMod")

	// Global ignore rule.
	writeRel(t, wsDir, ".workshopignore", "# global comment\n*.bak\n")
	// Mod root ignore rule (with UTF-8 BOM, CRLF, wildcard, dir-only, **, negation).
	writeRel(t, it.FolderPath, ".workshopignore", "\uFEFF# mod rules\r\n*.psd\r\ndocs/\r\n**/cache/*.bin\r\n!important.log\r\n")
	// Nested ignore rule inside Contents/mods/FilterMod.
	writeRel(t, it.ContentFolder(), "mods/FilterMod/.workshopignore", "secret.txt\n")

	// Populate files.
	writeRel(t, it.ContentFolder(), ".DS_Store", "x")
	writeRel(t, it.ContentFolder(), "Thumbs.db", "x")
	writeRel(t, it.ContentFolder(), "mods/FilterMod/.git/config", "x")
	writeRel(t, it.ContentFolder(), "mods/FilterMod/.idea/workspace.xml", "x")
	writeRel(t, it.ContentFolder(), "mods/FilterMod/debug.log", "x")
	writeRel(t, it.ContentFolder(), "mods/FilterMod/important.log", "keep")
	writeRel(t, it.ContentFolder(), "mods/FilterMod/notes.bak", "x")
	writeRel(t, it.ContentFolder(), "mods/FilterMod/art.psd", "x")
	writeRel(t, it.ContentFolder(), "mods/FilterMod/secret.txt", "x")
	writeRel(t, it.ContentFolder(), "mods/FilterMod/docs/manual.md", "x")
	writeRel(t, it.ContentFolder(), "mods/FilterMod/a/b/cache/data.bin", "x")
	writeRel(t, it.ContentFolder(), "mods/FilterMod/tmp/scratch.txt", "x")
	writeRel(t, it.ContentFolder(), "mods/FilterMod/42/keep.lua", "return true")

	cf, err := NewContentFilter(it, FilterOptions{ExtraPatterns: []string{"*.custom"}})
	if err != nil {
		t.Fatal(err)
	}
	writeRel(t, it.ContentFolder(), "mods/FilterMod/temp.custom", "x")

	plan, err := cf.ScanContents(it.ContentFolder())
	if err != nil {
		t.Fatal(err)
	}

	if !plan.Enabled {
		t.Fatalf("expected filter enabled")
	}
	if len(plan.IgnoreFiles) != 3 {
		t.Fatalf("expected 3 ignore files loaded, got %v", plan.IgnoreFiles)
	}

	wantIncluded := []string{
		"mods/FilterMod/42/keep.lua",
		"mods/FilterMod/42/mod.info",
		"mods/FilterMod/important.log",
	}
	if !slices.Equal(plan.IncludedFiles, wantIncluded) {
		t.Fatalf("included mismatch:\ngot:  %v\nwant: %v", plan.IncludedFiles, wantIncluded)
	}

	for _, mustExclude := range []string{
		".DS_Store",
		"Thumbs.db",
		"mods/FilterMod/.git/",
		"mods/FilterMod/.idea/",
		"mods/FilterMod/.workshopignore",
		"mods/FilterMod/a/b/cache/data.bin",
		"mods/FilterMod/art.psd",
		"mods/FilterMod/debug.log",
		"mods/FilterMod/docs/",
		"mods/FilterMod/notes.bak",
		"mods/FilterMod/secret.txt",
		"mods/FilterMod/temp.custom",
		"mods/FilterMod/tmp/",
	} {
		if !slices.Contains(plan.ExcludedFiles, mustExclude) {
			t.Errorf("expected %q in excluded list %v", mustExclude, plan.ExcludedFiles)
		}
	}
}

func TestPrepareFilteredUploadDirZeroCopyAndStaging(t *testing.T) {
	wsDir := t.TempDir()
	it := createTestMod(t, wsDir, "StageMod")

	// Clean mod -> zero copy, returns original Contents/ dir.
	dir, plan, cleanup, err := PrepareFilteredUploadDir(it, DefaultFilterOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if dir != it.ContentFolder() {
		t.Fatalf("expected zero-copy dir %q, got %q", it.ContentFolder(), dir)
	}
	if len(plan.ExcludedFiles) != 0 {
		t.Fatalf("expected 0 excluded files, got %v", plan.ExcludedFiles)
	}

	// Add junk file -> copies only included files to temp staging dir.
	writeRel(t, it.ContentFolder(), "mods/StageMod/debug.log", "junk")
	writeRel(t, it.ContentFolder(), "mods/StageMod/42/main.lua", "print('ok')")

	stageDir, plan2, cleanup2, err := PrepareFilteredUploadDir(it, DefaultFilterOptions())
	if err != nil {
		t.Fatal(err)
	}
	if stageDir == it.ContentFolder() {
		t.Fatalf("expected temp staging dir, got original %q", stageDir)
	}
	if len(plan2.ExcludedFiles) != 1 || plan2.ExcludedFiles[0] != "mods/StageMod/debug.log" {
		t.Fatalf("unexpected excluded files: %v", plan2.ExcludedFiles)
	}
	if fileExists(filepath.Join(stageDir, "mods", "StageMod", "debug.log")) {
		t.Fatalf("excluded debug.log leaked into staging dir")
	}
	if !fileExists(filepath.Join(stageDir, "mods", "StageMod", "42", "main.lua")) {
		t.Fatalf("expected main.lua in staging dir")
	}

	// Cleanup removes temp dir without touching original Contents/.
	cleanup2()
	if dirExists(stageDir) {
		t.Fatalf("expected temp staging dir %q to be deleted", stageDir)
	}
	if !fileExists(filepath.Join(it.ContentFolder(), "mods", "StageMod", "debug.log")) {
		t.Fatalf("original debug.log should remain intact")
	}
}

func TestValidateWithFilterSkipsIgnoredForbiddenFiles(t *testing.T) {
	wsDir := t.TempDir()
	it := createTestMod(t, wsDir, "ValMod")
	writeRel(t, it.FolderPath, ".workshopignore", "*.zip\n")
	writeRel(t, it.ContentFolder(), ".DS_Store", "x")
	writeRel(t, it.ContentFolder(), "mods/ValMod/backup.zip", "x")

	// With default filter enabled -> clean.
	rep := Validate(it)
	if !rep.Valid() {
		t.Fatalf("expected valid with filter enabled, got %v", rep.Issues)
	}

	// With filter disabled -> catches .DS_Store and backup.zip.
	repNoFilter := ValidateWithFilter(it, FilterOptions{Disabled: true})
	if repNoFilter.Valid() {
		t.Fatalf("expected validation errors when filter disabled")
	}
	if len(repNoFilter.Issues) < 2 {
		t.Fatalf("expected at least 2 issues, got %v", repNoFilter.Issues)
	}
}

func TestReadWriteModWorkshopIgnore(t *testing.T) {
	dir := t.TempDir()
	text, exists, err := ReadModWorkshopIgnore(dir)
	if err != nil || exists || text != "" {
		t.Fatalf("expected missing file, got text=%q exists=%v err=%v", text, exists, err)
	}

	if err := WriteModWorkshopIgnore(dir, "*.bak\r\ndocs/\r\n"); err != nil {
		t.Fatal(err)
	}
	text, exists, err = ReadModWorkshopIgnore(dir)
	if err != nil || !exists {
		t.Fatalf("expected existing file, got exists=%v err=%v", exists, err)
	}
	if text != "*.bak\ndocs/\n" {
		t.Fatalf("unexpected normalized content %q", text)
	}

	// Writing empty content deletes the file.
	if err := WriteModWorkshopIgnore(dir, "   \n"); err != nil {
		t.Fatal(err)
	}
	_, exists, err = ReadModWorkshopIgnore(dir)
	if err != nil || exists {
		t.Fatalf("expected deleted file, got exists=%v err=%v", exists, err)
	}
}

func TestExpandDescriptionIncludes(t *testing.T) {
	dir := t.TempDir()
	writeRel(t, dir, "desc/intro.txt", "\uFEFFLine A\r\nLine B\r\n")
	writeRel(t, dir, "desc/single.txt", "Single")

	raw := strings.Join([]string{
		"Header",
		`@include("desc/intro.txt")`,
		`@include('desc/single.txt')`,
		`@include("../outside.txt")`,
		`@include("C:/Windows/win.ini")`,
		`@include("missing.txt")`,
		"Footer",
	}, "\n")

	got := ExpandDescriptionIncludes(raw, dir)
	want := strings.Join([]string{
		"Header",
		"Line A",
		"Line B",
		"Single",
		`@include("../outside.txt")`,
		`@include("C:/Windows/win.ini")`,
		`@include("missing.txt")`,
		"Footer",
	}, "\n")
	if got != want {
		t.Fatalf("include expansion mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}

	// Also verify Item.SubmitDescription invokes expansion.
	it := &Item{
		FolderPath:  dir,
		ID:          "12345",
		Description: "@include(\"desc/single.txt\")",
		ModIDs:      []string{"MyMod"},
	}
	sub := it.SubmitDescription()
	if !strings.HasPrefix(sub, "Single\n\nWorkshop ID: 12345") {
		t.Fatalf("unexpected SubmitDescription: %q", sub)
	}
}

func TestCheckSyncIgnoresExcludedLocalFiles(t *testing.T) {
	wsDir := t.TempDir()
	steamWS := t.TempDir()
	it := createTestMod(t, wsDir, "SyncFilterMod")
	it.ID = "777888999"
	if err := WriteWorkshopTxt(it); err != nil {
		t.Fatal(err)
	}

	// Copy only clean file into Steam cache.
	cacheDir := filepath.Join(steamWS, "content", "108600", it.ID)
	writeRel(t, cacheDir, "mods/SyncFilterMod/42/mod.info", "id=SyncFilterMod\nname=SyncFilterMod\n")
	// Add ignored junk file only in local staging.
	writeRel(t, it.ContentFolder(), "mods/SyncFilterMod/debug.log", "local log")
	writeRel(t, it.ContentFolder(), ".DS_Store", "mac junk")

	rep := CheckSync(context.Background(), it, SyncOptions{
		SteamWorkshopDir: steamWS,
		SkipOnline:       true,
		Filter:           DefaultFilterOptions(),
	})
	if rep.Status != SyncUpToDate {
		t.Fatalf("expected synced ignoring junk files, got %s (%s) added=%v", rep.Status, rep.Summary, rep.AddedFiles)
	}

	// With filter disabled -> junk files appear as added diffs.
	repUnfiltered := CheckSync(context.Background(), it, SyncOptions{
		SteamWorkshopDir: steamWS,
		SkipOnline:       true,
		Filter:           FilterOptions{Disabled: true},
	})
	if repUnfiltered.Status != SyncOutOfSync || len(repUnfiltered.AddedFiles) != 2 {
		t.Fatalf("expected out_of_sync with 2 added files, got %s added=%v", repUnfiltered.Status, repUnfiltered.AddedFiles)
	}
}
