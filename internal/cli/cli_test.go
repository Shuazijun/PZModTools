package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pzmodtools/internal/steamugc"
	"pzmodtools/internal/uilang"
	"pzmodtools/internal/workshop"
)

func decodeResp(t *testing.T, raw []byte) (jsonResponse, map[string]any) {
	t.Helper()
	var resp jsonResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("invalid JSON response: %v\nraw:\n%s", err, string(raw))
	}
	data, _ := resp.Data.(map[string]any)
	return resp, data
}

func TestCLIFullLifecycleJSON(t *testing.T) {
	wsDir := t.TempDir()
	fake := &steamugc.FakePublisher{NextCreatedID: 3800001234}
	openFake := func(dll string) (steamugc.Publisher, error) { return fake, nil }

	var out, errBuf bytes.Buffer

	// 1. new --json
	code := Run([]string{"new", "--workshop-dir", wsDir, "--folder", "DemoMod", "--id", "DemoModID", "--title", "Demo Mod", "--tags", "Build 42;QoL", "--json"}, &out, &errBuf, openFake)
	if code != 0 {
		t.Fatalf("new failed (%d): %s %s", code, out.String(), errBuf.String())
	}
	resp, data := decodeResp(t, out.Bytes())
	if !resp.OK || resp.Command != "new" || data["valid"] != true {
		t.Fatalf("unexpected new json: %+v", resp)
	}

	// 2. list --json
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"list", "--workshop-dir", wsDir, "--json"}, &out, &errBuf, openFake)
	if code != 0 {
		t.Fatalf("list failed (%d): %s", code, errBuf.String())
	}
	resp, data = decodeResp(t, out.Bytes())
	if !resp.OK || data["count"] != float64(1) {
		t.Fatalf("unexpected list json: %+v", resp)
	}

	// 3. set with --desc-file, --tags-add, --tags-remove
	descFile := filepath.Join(t.TempDir(), "desc.txt")
	if err := os.WriteFile(descFile, []byte("Line A\nLine B"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"set", "DemoMod", "--workshop-dir", wsDir, "--title", "Demo Mod v2", "--desc-file", descFile, "--tags-add", "Multiplayer", "--tags-remove", "QoL", "--visibility", "unlisted", "--json"}, &out, &errBuf, openFake)
	if code != 0 {
		t.Fatalf("set failed (%d): %s %s", code, out.String(), errBuf.String())
	}
	resp, data = decodeResp(t, out.Bytes())
	if !resp.OK || data["description"] != "Line A\nLine B" || data["visibility"] != "unlisted" {
		t.Fatalf("unexpected set json: %+v", resp)
	}

	// 4. info --json
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"info", "DemoMod", "--workshop-dir", wsDir, "--json"}, &out, &errBuf, openFake)
	if code != 0 {
		t.Fatalf("info failed (%d): %s", code, out.String())
	}
	resp, data = decodeResp(t, out.Bytes())
	if !resp.OK || data["title"] != "Demo Mod v2" || data["valid"] != true {
		t.Fatalf("unexpected info json: %+v", resp)
	}

	// 5. preview --generate --json
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"preview", "DemoMod", "--workshop-dir", wsDir, "--generate", "--json"}, &out, &errBuf, openFake)
	if code != 0 {
		t.Fatalf("preview failed (%d): %s %s", code, out.String(), errBuf.String())
	}
	resp, data = decodeResp(t, out.Bytes())
	if !resp.OK || data["previewWidth"] != float64(512) {
		t.Fatalf("unexpected preview json: %+v", resp)
	}

	// 6. validate --json
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"validate", "DemoMod", "--workshop-dir", wsDir, "--json"}, &out, &errBuf, openFake)
	if code != 0 {
		t.Fatalf("validate failed (%d): %s", code, out.String())
	}
	resp, data = decodeResp(t, out.Bytes())
	if !resp.OK || data["valid"] != true {
		t.Fatalf("unexpected validate json: %+v", resp)
	}

	// 7. tags --json
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"tags", "--json"}, &out, &errBuf, openFake)
	if code != 0 {
		t.Fatalf("tags failed (%d): %s", code, out.String())
	}
	resp, data = decodeResp(t, out.Bytes())
	if !resp.OK || data["count"].(float64) < 10 {
		t.Fatalf("unexpected tags json: %+v", resp)
	}

	// 8. publish --dry-run --json
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"publish", "DemoMod", "--workshop-dir", wsDir, "--dry-run", "--changelog", "Initial", "--json"}, &out, &errBuf, openFake)
	if code != 0 {
		t.Fatalf("dry-run failed (%d): %s %s", code, out.String(), errBuf.String())
	}
	resp, data = decodeResp(t, out.Bytes())
	if !resp.OK || data["dryRun"] != true || data["willCreateNew"] != true {
		t.Fatalf("unexpected dry-run json: %+v", resp)
	}
	if fake.CreateCalls != 0 {
		t.Fatalf("dry-run should not call Steam")
	}

	// 9. publish --create-if-missing --changelog-file --json
	noteFile := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(noteFile, []byte("Release v1.0"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"publish", "DemoMod", "--workshop-dir", wsDir, "--create-if-missing", "--changelog-file", noteFile, "--json"}, &out, &errBuf, openFake)
	if code != 0 {
		t.Fatalf("publish failed (%d): %s %s", code, out.String(), errBuf.String())
	}
	resp, data = decodeResp(t, out.Bytes())
	if !resp.OK || data["workshopId"] != "3800001234" || data["createdNew"] != true {
		t.Fatalf("unexpected publish json: %+v", resp)
	}
	if !strings.Contains(errBuf.String(), "3800001234") {
		t.Fatalf("expected progress/info routed to stderr in json mode, got stderr=%q", errBuf.String())
	}
	if fake.SubmittedReqs[0].ChangeNote != "Release v1.0" {
		t.Fatalf("unexpected changelog: %q", fake.SubmittedReqs[0].ChangeNote)
	}

	// Verify workshop.txt on disk
	it, err := workshop.ReadWorkshopTxt(filepath.Join(wsDir, "DemoMod"))
	if err != nil || it.ID != "3800001234" || it.Visibility != "unlisted" {
		t.Fatalf("unexpected saved item: %+v err=%v", it, err)
	}
	if strings.Join(it.Tags, ";") != "Build 42;Multiplayer" {
		t.Fatalf("unexpected tags after add/remove: %v", it.Tags)
	}

	// 10. sync --offline --json against temp Steam cache
	steamWSDir := t.TempDir()
	cacheDir := filepath.Join(steamWSDir, "content", "108600", "3800001234")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"sync", "DemoMod", "--workshop-dir", wsDir, "--steam-workshop-dir", steamWSDir, "--offline", "--json"}, &out, &errBuf, openFake)
	if code != 0 {
		t.Fatalf("sync failed (%d): %s %s", code, out.String(), errBuf.String())
	}
	resp, data = decodeResp(t, out.Bytes())
	if !resp.OK || resp.Command != "sync" || data["count"] != float64(1) || data["outOfSync"] != float64(1) {
		t.Fatalf("unexpected sync json: %+v", resp)
	}

	// 11. Filter flags (--exclude / --no-filter) on validate and publish --dry-run
	junkPath := filepath.Join(wsDir, "DemoMod", "Contents", "mods", "DemoModID", "extra.bak")
	if err := os.WriteFile(junkPath, []byte("bak"), 0o644); err != nil {
		t.Fatal(err)
	}
	zipPath := filepath.Join(wsDir, "DemoMod", "Contents", "mods", "DemoModID", "archive.zip")
	if err := os.WriteFile(zipPath, []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"validate", "DemoMod", "--workshop-dir", wsDir, "--exclude", "*.bak;*.zip", "--json"}, &out, &errBuf, openFake)
	if code != 0 {
		t.Fatalf("validate with --exclude failed (%d): %s %s", code, out.String(), errBuf.String())
	}
	resp, data = decodeResp(t, out.Bytes())
	if !resp.OK || data["filterEnabled"] != true || data["excludedFileCount"] != float64(2) {
		t.Fatalf("unexpected validate filter json: %+v", resp)
	}

	out.Reset()
	errBuf.Reset()
	code = Run([]string{"publish", "DemoMod", "--workshop-dir", wsDir, "--dry-run", "--exclude", "*.bak;*.zip", "--json"}, &out, &errBuf, openFake)
	if code != 0 {
		t.Fatalf("publish dry-run with --exclude failed (%d): %s %s", code, out.String(), errBuf.String())
	}
	resp, data = decodeResp(t, out.Bytes())
	if !resp.OK || data["filterEnabled"] != true || data["excludedFileCount"] != float64(2) {
		t.Fatalf("unexpected publish dry-run filter json: %+v", resp)
	}

	out.Reset()
	errBuf.Reset()
	code = Run([]string{"validate", "DemoMod", "--workshop-dir", wsDir, "--no-filter", "--json"}, &out, &errBuf, openFake)
	if code == 0 {
		t.Fatalf("expected validate --no-filter to fail due to archive.zip")
	}
	resp, data = decodeResp(t, out.Bytes())
	if resp.OK || data["filterEnabled"] != false {
		t.Fatalf("unexpected validate --no-filter json: %+v", resp)
	}

	// 12. Multi-language set/info/publish/--i18n-only/--remove-lang
	if err := os.Remove(zipPath); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"set", "DemoMod", "--workshop-dir", wsDir, "--default-lang", "english", "--lang", "zh-CN", "--title", "演示模组", "--desc", "[b]中文简介[/b]", "--json"}, &out, &errBuf, openFake)
	if code != 0 {
		t.Fatalf("set --lang failed (%d): %s %s", code, out.String(), errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"info", "DemoMod", "--workshop-dir", wsDir, "--json"}, &out, &errBuf, openFake)
	if code != 0 {
		t.Fatalf("info i18n failed (%d): %s", code, out.String())
	}
	resp, data = decodeResp(t, out.Bytes())
	if data["defaultLanguage"] != "english" {
		t.Fatalf("expected defaultLanguage=english, got %+v", data)
	}
	trans, _ := data["translations"].(map[string]any)
	if _, ok := trans["schinese"]; !ok {
		t.Fatalf("expected schinese translation in info, got %+v", trans)
	}

	// Full publish pushes english + schinese.
	prevSubmits := len(fake.SubmittedReqs)
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"publish", "DemoMod", "--workshop-dir", wsDir, "--json"}, &out, &errBuf, openFake)
	if code != 0 {
		t.Fatalf("publish i18n failed (%d): %s %s", code, out.String(), errBuf.String())
	}
	if len(fake.SubmittedReqs) != prevSubmits+2 {
		t.Fatalf("expected 2 new SubmitUpdate calls, got %d", len(fake.SubmittedReqs)-prevSubmits)
	}
	locReq := fake.SubmittedReqs[len(fake.SubmittedReqs)-1]
	if locReq.Language != "schinese" || !locReq.MetadataOnly || locReq.Title != "演示模组" {
		t.Fatalf("unexpected localized request: %+v", locReq)
	}

	// --i18n-only pushes only schinese (MetadataOnly).
	prevSubmits = len(fake.SubmittedReqs)
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"publish", "DemoMod", "--workshop-dir", wsDir, "--i18n-only", "--json"}, &out, &errBuf, openFake)
	if code != 0 {
		t.Fatalf("publish --i18n-only failed (%d): %s %s", code, out.String(), errBuf.String())
	}
	if len(fake.SubmittedReqs) != prevSubmits+1 {
		t.Fatalf("expected 1 SubmitUpdate call for --i18n-only, got %d", len(fake.SubmittedReqs)-prevSubmits)
	}

	// --remove-lang clears schinese.
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"set", "DemoMod", "--workshop-dir", wsDir, "--remove-lang", "schinese", "--json"}, &out, &errBuf, openFake)
	if code != 0 {
		t.Fatalf("set --remove-lang failed (%d): %s %s", code, out.String(), errBuf.String())
	}
	if _, exists, _ := workshop.ReadWorkshopI18n(filepath.Join(wsDir, "DemoMod")); exists {
		t.Fatalf("expected workshop_i18n.json deleted after removing last translation")
	}
}

func TestCLIBilingual(t *testing.T) {
	orig := uilang.Current()
	t.Cleanup(func() { uilang.Set(orig) })

	wsDir := t.TempDir()
	emptyWS := t.TempDir()
	var out, errBuf bytes.Buffer

	// Invalid --ui-lang returns code 2 (and JSON envelope with --json).
	code := Run([]string{"--ui-lang", "invalid", "help"}, &out, &errBuf, nil)
	if code != 2 {
		t.Fatalf("expected exit 2 for invalid --ui-lang, got %d", code)
	}
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"--ui-lang", "invalid", "list", "--json"}, &out, &errBuf, nil)
	if code != 2 {
		t.Fatalf("expected exit 2 for invalid --ui-lang --json, got %d", code)
	}
	resp, _ := decodeResp(t, out.Bytes())
	if resp.OK || resp.Error == "" {
		t.Fatalf("expected JSON error envelope for invalid --ui-lang, got %+v", resp)
	}

	// Help in EN and ZH.
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"help", "--ui-lang", "en"}, &out, &errBuf, nil); code != 0 {
		t.Fatalf("help en failed: %d %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "Standalone Project Zomboid Steam Workshop Manager") {
		t.Fatalf("expected English help text, got:\n%s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"help", "--ui-lang=zh"}, &out, &errBuf, nil); code != 0 {
		t.Fatalf("help zh failed: %d %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "创意工坊独立管理工具") {
		t.Fatalf("expected Chinese help text, got:\n%s", out.String())
	}

	// List on empty dir in EN and ZH.
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"list", "--workshop-dir", emptyWS, "--ui-lang", "en"}, &out, &errBuf, nil); code != 0 {
		t.Fatalf("list en failed: %d %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "No mods found") {
		t.Fatalf("expected English empty list text, got:\n%s", out.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"list", "--workshop-dir", emptyWS, "--ui-lang", "zh"}, &out, &errBuf, nil); code != 0 {
		t.Fatalf("list zh failed: %d %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "未在") {
		t.Fatalf("expected Chinese empty list text, got:\n%s", out.String())
	}

	// Scaffold one mod for validate / info / sync checks.
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"new", "--workshop-dir", wsDir, "--folder", "LangMod", "--id", "LangModID", "--title", "Lang Mod", "--tags", "Build 42", "--ui-lang", "en"}, &out, &errBuf, nil); code != 0 {
		t.Fatalf("new en failed: %d %s %s", code, out.String(), errBuf.String())
	}
	if !strings.Contains(out.String(), "Created mod:") {
		t.Fatalf("expected English new text, got:\n%s", out.String())
	}

	// Validate EN / ZH.
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"validate", "LangMod", "--workshop-dir", wsDir, "--ui-lang", "en"}, &out, &errBuf, nil); code != 0 {
		t.Fatalf("validate en failed: %d %s", code, out.String())
	}
	if !strings.Contains(out.String(), "Result: PASS") {
		t.Fatalf("expected English validate text, got:\n%s", out.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"validate", "LangMod", "--workshop-dir", wsDir, "--ui-lang", "zh"}, &out, &errBuf, nil); code != 0 {
		t.Fatalf("validate zh failed: %d %s", code, out.String())
	}
	if !strings.Contains(out.String(), "校验通过") {
		t.Fatalf("expected Chinese validate text, got:\n%s", out.String())
	}

	// Info EN / ZH.
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"info", "LangMod", "--workshop-dir", wsDir, "--ui-lang", "en"}, &out, &errBuf, nil); code != 0 {
		t.Fatalf("info en failed: %d %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "Valid:") || !strings.Contains(out.String(), "Folder:") {
		t.Fatalf("expected English info text, got:\n%s", out.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"info", "LangMod", "--workshop-dir", wsDir, "--ui-lang", "zh"}, &out, &errBuf, nil); code != 0 {
		t.Fatalf("info zh failed: %d %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "校验通过:") || !strings.Contains(out.String(), "文件夹:") {
		t.Fatalf("expected Chinese info text, got:\n%s", out.String())
	}

	// Sync EN / ZH (empty dir).
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"sync", "--workshop-dir", emptyWS, "--offline", "--ui-lang", "en"}, &out, &errBuf, nil); code != 0 {
		t.Fatalf("sync en failed: %d %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "No mods found to sync.") {
		t.Fatalf("expected English sync text, got:\n%s", out.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"sync", "--workshop-dir", emptyWS, "--offline", "--ui-lang", "zh"}, &out, &errBuf, nil); code != 0 {
		t.Fatalf("sync zh failed: %d %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "未找到可核对的 Mod") {
		t.Fatalf("expected Chinese sync text, got:\n%s", out.String())
	}
}
