package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pzmodtools/internal/steamugc"
	"pzmodtools/internal/workshop"
)

func TestMCPStdioLifecycle(t *testing.T) {
	wsDir := t.TempDir()
	steamWSDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(steamWSDir, "content", "108600", "3955556666"), 0o755); err != nil {
		t.Fatal(err)
	}
	fake := &steamugc.FakePublisher{NextCreatedID: 3955556666}
	srv := &Server{
		WorkshopDir:      wsDir,
		SteamWorkshopDir: steamWSDir,
		OnlineFetcher: func(ctx context.Context, ids []string) (map[string]*workshop.OnlineItemDetails, error) {
			return map[string]*workshop.OnlineItemDetails{}, nil
		},
		OpenPublisher: func(string) (steamugc.Publisher, error) { return fake, nil },
	}

	requests := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1.0"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"pz_workshop_new","arguments":{"folder":"AIMod","mod_id":"AIModID","title":"AI Mod","tags":["Build 42"]}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"pz_workshop_set","arguments":{"folder":"AIMod","description":"Created by AI","tags_add":["QoL","Multiplayer"]}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"pz_workshop_info","arguments":{"folder":"AIMod"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"pz_workshop_preview","arguments":{"folder":"AIMod","generate":true}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"pz_workshop_validate","arguments":{"folder":"AIMod"}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"pz_workshop_publish","arguments":{"folder":"AIMod","dry_run":true,"changelog":"dry"}}}`,
		`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"pz_workshop_publish","arguments":{"folder":"AIMod","create_if_missing":true,"changelog":"v1.0"}}}`,
		`{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"pz_workshop_tags","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"pz_workshop_sync","arguments":{"folder":"AIMod"}}}`,
	}

	var out bytes.Buffer
	if err := srv.Serve(strings.NewReader(strings.Join(requests, "\n")+"\n"), &out); err != nil {
		t.Fatalf("Serve failed: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 11 {
		t.Fatalf("expected 11 responses (notification skipped), got %d:\n%s", len(lines), out.String())
	}

	// Verify initialize
	var initResp struct {
		Result struct {
			ProtocolVersion string `json:"protocolVersion"`
			ServerInfo      struct {
				Name string `json:"name"`
			} `json:"serverInfo"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &initResp); err != nil {
		t.Fatal(err)
	}
	if initResp.Result.ProtocolVersion != "2024-11-05" || initResp.Result.ServerInfo.Name != "pzmodtools" {
		t.Fatalf("unexpected initialize resp: %+v", initResp)
	}

	// Verify tools/list has all 9 tools
	var listResp struct {
		Result struct {
			Tools []toolDef `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Result.Tools) != 9 {
		t.Fatalf("expected 9 tools, got %d", len(listResp.Result.Tools))
	}

	// Verify tool calls succeeded (isError == false)
	for i := 2; i < len(lines); i++ {
		var r struct {
			Result toolCallResult `json:"result"`
			Error  *rpcError      `json:"error"`
		}
		if err := json.Unmarshal([]byte(lines[i]), &r); err != nil {
			t.Fatalf("line %d invalid JSON: %v", i, err)
		}
		if r.Error != nil {
			t.Fatalf("line %d rpc error: %+v", i, r.Error)
		}
		if r.Result.IsError {
			t.Fatalf("line %d tool error: %+v", i, r.Result.Content)
		}
	}

	// Verify dry_run did not create; real mock publish created and saved ID.
	if fake.CreateCalls != 1 || len(fake.SubmittedReqs) != 1 || !fake.Closed {
		t.Fatalf("unexpected fake state: create=%d submits=%d closed=%v", fake.CreateCalls, len(fake.SubmittedReqs), fake.Closed)
	}
	it, err := workshop.ReadWorkshopTxt(wsDir + "/AIMod")
	if err != nil || it.ID != "3955556666" || it.Description != "Created by AI" {
		t.Fatalf("unexpected saved item: %+v err=%v", it, err)
	}
	if strings.Join(it.Tags, ";") != "Build 42;QoL;Multiplayer" {
		t.Fatalf("unexpected tags: %v", it.Tags)
	}

	// Verify workshop_ignore write + filtered validate & publish dry_run / no_filter.
	zipPath := filepath.Join(wsDir, "AIMod", "Contents", "mods", "AIModID", "temp.zip")
	if err := os.WriteFile(zipPath, []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	filterReqs := []string{
		`{"jsonrpc":"2.0","id":20,"method":"tools/call","params":{"name":"pz_workshop_set","arguments":{"folder":"AIMod","workshop_ignore":"*.zip\n"}}}`,
		`{"jsonrpc":"2.0","id":21,"method":"tools/call","params":{"name":"pz_workshop_validate","arguments":{"folder":"AIMod"}}}`,
		`{"jsonrpc":"2.0","id":22,"method":"tools/call","params":{"name":"pz_workshop_publish","arguments":{"folder":"AIMod","dry_run":true}}}`,
		`{"jsonrpc":"2.0","id":23,"method":"tools/call","params":{"name":"pz_workshop_validate","arguments":{"folder":"AIMod","no_filter":true}}}`,
	}
	out.Reset()
	if err := srv.Serve(strings.NewReader(strings.Join(filterReqs, "\n")+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	flines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(flines) != 4 {
		t.Fatalf("expected 4 filter responses, got %d", len(flines))
	}
	for i := 0; i < 3; i++ {
		var r struct {
			Result toolCallResult `json:"result"`
		}
		if err := json.Unmarshal([]byte(flines[i]), &r); err != nil {
			t.Fatal(err)
		}
		if r.Result.IsError {
			t.Fatalf("filter line %d unexpected error: %+v", i, r.Result.Content)
		}
	}
	var last struct {
		Result toolCallResult `json:"result"`
	}
	if err := json.Unmarshal([]byte(flines[3]), &last); err != nil {
		t.Fatal(err)
	}
	if !last.Result.IsError {
		t.Fatalf("expected no_filter validation to fail on temp.zip")
	}

	// Verify multi-language translations via pz_workshop_set + pz_workshop_publish (i18n_only).
	prevSubmits := len(fake.SubmittedReqs)
	i18nReqs := []string{
		`{"jsonrpc":"2.0","id":30,"method":"tools/call","params":{"name":"pz_workshop_set","arguments":{"folder":"AIMod","default_language":"english","translations":{"schinese":{"title":"AI 模组","description":"[b]中文介绍[/b]"}}}}}`,
		`{"jsonrpc":"2.0","id":31,"method":"tools/call","params":{"name":"pz_workshop_publish","arguments":{"folder":"AIMod","i18n_only":true}}}`,
	}
	out.Reset()
	if err := srv.Serve(strings.NewReader(strings.Join(i18nReqs, "\n")+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	ilines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(ilines) != 2 {
		t.Fatalf("expected 2 i18n responses, got %d", len(ilines))
	}
	for i := 0; i < 2; i++ {
		var r struct {
			Result toolCallResult `json:"result"`
		}
		if err := json.Unmarshal([]byte(ilines[i]), &r); err != nil {
			t.Fatal(err)
		}
		if r.Result.IsError {
			t.Fatalf("i18n line %d unexpected error: %+v", i, r.Result.Content)
		}
	}
	if len(fake.SubmittedReqs) != prevSubmits+1 {
		t.Fatalf("expected 1 metadata-only submit, got %d", len(fake.SubmittedReqs)-prevSubmits)
	}
	req := fake.SubmittedReqs[len(fake.SubmittedReqs)-1]
	if req.Language != "schinese" || !req.MetadataOnly || req.Title != "AI 模组" {
		t.Fatalf("unexpected MCP i18n submit: %+v", req)
	}
}
