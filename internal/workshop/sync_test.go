package workshop

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pzmodtools/internal/uilang"
)

func writeTestFile(t *testing.T, path, content string, modTime time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if !modTime.IsZero() {
		if err := os.Chtimes(path, modTime, modTime); err != nil {
			t.Fatal(err)
		}
	}
}

func TestParseAppWorkshopACF(t *testing.T) {
	acf := `"AppWorkshop"
{
	"appid"		"108600"
	"WorkshopItemsInstalled"
	{
		"1000000001"
		{
			"size"		"437376"
			"timeupdated"		"1798620387"
			"manifest"		"123456789"
		}
		"1000000002"
		{
			"size"		"1195628"
			"timeupdated"		"1798640478"
			"manifest"		"987654321"
		}
	}
}
`
	p := filepath.Join(t.TempDir(), "appworkshop_108600.acf")
	if err := os.WriteFile(p, []byte(acf), 0o644); err != nil {
		t.Fatal(err)
	}
	items, err := ParseAppWorkshopACF(p)
	if err != nil {
		t.Fatalf("ParseAppWorkshopACF failed: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items))
	}
	m := items["1000000001"]
	if m.Size != 437376 || m.TimeUpdated != 1798620387 || m.Manifest != "123456789" {
		t.Fatalf("unexpected meta: %+v", m)
	}
}

func TestFetchOnlineDetailsFlexTypes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"response": {
				"publishedfiledetails": [
					{
						"publishedfileid": "1000000001",
						"result": 1,
						"title": "SampleMod",
						"description": "Desc\r\nWorkshop ID: 1000000001",
						"time_created": "1700000000",
						"time_updated": 1798620387,
						"file_size": "437376",
						"visibility": "0",
						"tags": [{"tag": "Build 42"}, {"tag": "QOL"}]
					},
					{
						"publishedfileid": "1000000003",
						"result": 9
					}
				]
			}
		}`))
	}))
	defer srv.Close()

	got, err := fetchOnlineDetailsFromURL(context.Background(), srv.URL, srv.Client(), []string{"1000000001", "1000000003", "1000000001"})
	if err != nil {
		t.Fatalf("fetchOnlineDetailsFromURL failed: %v", err)
	}
	d1 := got["1000000001"]
	if d1 == nil || d1.Result != 1 || d1.TimeUpdated != 1798620387 || d1.FileSize != 437376 || d1.TimeCreated != 1700000000 {
		t.Fatalf("unexpected d1: %+v", d1)
	}
	if len(d1.Tags) != 2 || d1.Tags[1] != "QOL" {
		t.Fatalf("unexpected tags: %+v", d1.Tags)
	}
	d2 := got["1000000003"]
	if d2 == nil || d2.Result != 9 {
		t.Fatalf("unexpected d2: %+v", d2)
	}
}

func TestCheckSyncBatchStatuses(t *testing.T) {
	wsDir := t.TempDir()
	steamWSDir := t.TempDir()
	baseTime := time.Unix(1798600000, 0)

	// 1. Exact match (with tag case difference QoL vs QOL -> no false diff).
	syncedItem, err := ScaffoldNewMod(ScaffoldOptions{
		WorkshopDir: wsDir,
		FolderName:  "SyncedMod",
		ModID:       "SyncedMod",
		Title:       "Synced Mod",
		Description: "Same desc",
		Tags:        []string{"Build 42", "QoL"},
		Visibility:  "public",
	})
	if err != nil {
		t.Fatal(err)
	}
	syncedItem.ID = "1001"
	if err := WriteWorkshopTxt(syncedItem); err != nil {
		t.Fatal(err)
	}
	val1 := Validate(syncedItem)
	syncedItem.ModIDs = val1.ModIDs
	copyTree(t, syncedItem.ContentFolder(), filepath.Join(steamWSDir, "content", "108600", "1001"))

	// 2. Out of sync (added, modified, deleted files).
	dirtyItem, err := ScaffoldNewMod(ScaffoldOptions{
		WorkshopDir: wsDir,
		FolderName:  "DirtyMod",
		ModID:       "DirtyMod",
		Title:       "Dirty Mod",
		Description: "Local desc",
		Tags:        []string{"Build 42"},
		Visibility:  "public",
	})
	if err != nil {
		t.Fatal(err)
	}
	dirtyItem.ID = "1002"
	if err := WriteWorkshopTxt(dirtyItem); err != nil {
		t.Fatal(err)
	}
	copyTree(t, dirtyItem.ContentFolder(), filepath.Join(steamWSDir, "content", "108600", "1002"))
	writeTestFile(t, filepath.Join(dirtyItem.ContentFolder(), "mods", "DirtyMod", "42", "media", "lua", "client", "new.lua"), "-- new", baseTime)
	writeTestFile(t, filepath.Join(dirtyItem.ContentFolder(), "mods", "DirtyMod", "42", "mod.info"), "name=Dirty Mod Updated\nid=DirtyMod\n", baseTime)
	writeTestFile(t, filepath.Join(steamWSDir, "content", "108600", "1002", "mods", "DirtyMod", "42", "old.txt"), "old", baseTime)

	// 3. Cache stale.
	staleItem, err := ScaffoldNewMod(ScaffoldOptions{
		WorkshopDir: wsDir,
		FolderName:  "StaleMod",
		ModID:       "StaleMod",
		Title:       "Stale Mod",
		Description: "Stale",
		Tags:        []string{"Build 42"},
	})
	if err != nil {
		t.Fatal(err)
	}
	staleItem.ID = "1003"
	copyTree(t, staleItem.ContentFolder(), filepath.Join(steamWSDir, "content", "108600", "1003"))

	// 4. Unsubscribed, local mtime newer.
	unsubNewer, err := ScaffoldNewMod(ScaffoldOptions{
		WorkshopDir: wsDir,
		FolderName:  "UnsubNewer",
		ModID:       "UnsubNewer",
		Title:       "Unsub Newer",
		Description: "Desc",
		Tags:        []string{"Build 42"},
	})
	if err != nil {
		t.Fatal(err)
	}
	unsubNewer.ID = "1004"
	writeTestFile(t, filepath.Join(unsubNewer.ContentFolder(), "mods", "UnsubNewer", "42", "extra.lua"), "-- newer", time.Unix(1798700000, 0))

	// 5. Private and unsubscribed -> unverified.
	privItem := &Item{FolderPath: filepath.Join(wsDir, "PrivateMod"), FolderName: "PrivateMod", ID: "1005", Title: "Private"}

	// 6. Unpublished.
	unpubItem := &Item{FolderPath: filepath.Join(wsDir, "NewMod"), FolderName: "NewMod", Title: "New"}

	// Write ACF with cache timestamp for 1003 older than online.
	acf := `"AppWorkshop"
{
	"WorkshopItemsInstalled"
	{
		"1001"
		{
			"size"		"100"
			"timeupdated"		"1798600000"
		}
		"1003"
		{
			"size"		"100"
			"timeupdated"		"1798500000"
		}
	}
}
`
	if err := os.WriteFile(filepath.Join(steamWSDir, "appworkshop_108600.acf"), []byte(acf), 0o644); err != nil {
		t.Fatal(err)
	}

	fetcher := func(ctx context.Context, ids []string) (map[string]*OnlineItemDetails, error) {
		return map[string]*OnlineItemDetails{
			"1001": {
				PublishedFileID: "1001",
				Result:          1,
				Title:           "Synced Mod",
				Description:     syncedItem.SubmitDescription(),
				TimeUpdated:     1798600000,
				Tags:            []string{"Build 42", "QOL"},
			},
			"1002": {
				PublishedFileID: "1002",
				Result:          1,
				Title:           "Dirty Mod Old Title",
				Description:     "Old desc",
				TimeUpdated:     1798600000,
				Tags:            []string{"Build 42", "QoL"},
			},
			"1003": {
				PublishedFileID: "1003",
				Result:          1,
				Title:           "Stale Mod",
				TimeUpdated:     1798600000,
			},
			"1004": {
				PublishedFileID: "1004",
				Result:          1,
				Title:           "Unsub Newer",
				Description:     "Desc\n\nWorkshop ID: 1004\nMod ID: UnsubNewer",
				TimeUpdated:     1798600000,
				Tags:            []string{"Build 42"},
			},
			"1005": {
				PublishedFileID: "1005",
				Result:          9,
			},
		}, nil
	}

	reps := CheckSyncBatch(context.Background(), []*Item{syncedItem, dirtyItem, staleItem, unsubNewer, privItem, unpubItem}, SyncOptions{
		SteamWorkshopDir: steamWSDir,
		OnlineFetcher:    fetcher,
	})

	if r := reps[syncedItem.FolderPath]; r.Status != SyncUpToDate || r.TagsChanged || r.DescriptionChanged || r.TitleChanged {
		t.Fatalf("expected SyncUpToDate without meta diff, got %+v", r)
	}
	if r := reps[dirtyItem.FolderPath]; r.Status != SyncOutOfSync || len(r.AddedFiles) != 1 || len(r.ModifiedFiles) != 1 || len(r.DeletedFiles) != 1 || !r.TitleChanged || !r.DescriptionChanged || !r.TagsChanged {
		t.Fatalf("unexpected dirty report: %+v", r)
	}
	if r := reps[staleItem.FolderPath]; r.Status != SyncCacheStale || !r.CacheStale {
		t.Fatalf("expected SyncCacheStale, got %+v", r)
	}
	if r := reps[unsubNewer.FolderPath]; r.Status != SyncOutOfSync {
		t.Fatalf("expected unsubNewer SyncOutOfSync, got %+v", r)
	}
	if r := reps[privItem.FolderPath]; r.Status != SyncUnverified || !r.OnlinePrivate {
		t.Fatalf("expected privItem SyncUnverified+OnlinePrivate, got %+v", r)
	}
	if r := reps[unpubItem.FolderPath]; r.Status != SyncUnpublished {
		t.Fatalf("expected unpubItem SyncUnpublished, got %+v", r)
	}

	// Verify bilingual summary output.
	origLang := uilang.Current()
	t.Cleanup(func() { uilang.Set(origLang) })
	uilang.Set(uilang.EN)
	enRep := buildSyncReport(unpubItem, "", nil, nil, "", DefaultFilterOptions(), baseTime.Unix())
	if !strings.Contains(enRep.Summary, "Workshop ID") {
		t.Errorf("expected English summary, got %q", enRep.Summary)
	}
	uilang.Set(uilang.ZH)
	zhRep := buildSyncReport(unpubItem, "", nil, nil, "", DefaultFilterOptions(), baseTime.Unix())
	if !strings.Contains(zhRep.Summary, "尚未绑定") {
		t.Errorf("expected Chinese summary, got %q", zhRep.Summary)
	}

	// Verify FormatSummary renders independently of uilang.Current().
	dirty := reps[dirtyItem.FolderPath]
	uilang.Set(uilang.ZH)
	enFormatted := dirty.FormatSummary(uilang.EN)
	if !strings.Contains(enFormatted, "Unpushed changes:") || strings.Contains(enFormatted, "有未推送改动") {
		t.Errorf("expected English FormatSummary while active lang is ZH, got %q", enFormatted)
	}
	uilang.Set(uilang.EN)
	zhFormatted := dirty.FormatSummary(uilang.ZH)
	if !strings.Contains(zhFormatted, "有未推送改动：") || strings.Contains(zhFormatted, "Unpushed changes") {
		t.Errorf("expected Chinese FormatSummary while active lang is EN, got %q", zhFormatted)
	}
}

func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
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
	})
	if err != nil {
		t.Fatal(err)
	}
}
