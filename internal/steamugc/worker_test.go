package steamugc

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type stubWorkerPublisher struct {
	createFn func(ctx context.Context) (uint64, bool, error)
	submitFn func(ctx context.Context, req UploadRequest, onProgress func(UploadProgress)) (UploadResult, error)
	closed   bool
}

func (s *stubWorkerPublisher) CreateItem(ctx context.Context) (uint64, bool, error) {
	if s.createFn != nil {
		return s.createFn(ctx)
	}
	return 1234567890, false, nil
}

func (s *stubWorkerPublisher) SubmitUpdate(ctx context.Context, req UploadRequest, onProgress func(UploadProgress)) (UploadResult, error) {
	if s.submitFn != nil {
		return s.submitFn(ctx, req, onProgress)
	}
	if onProgress != nil {
		onProgress(UploadProgress{Status: UpdateStatusUploadingContent, StatusText: "uploading", Processed: 50, Total: 100})
		onProgress(UploadProgress{Status: UpdateStatusCommittingChanges, StatusText: "committing", Processed: 100, Total: 100})
	}
	return UploadResult{PublishedFileID: req.PublishedFileID, NeedsLegalAgreement: false}, nil
}

func (s *stubWorkerPublisher) Close() error {
	s.closed = true
	return nil
}

func TestHelperSteamWorkerProcess(t *testing.T) {
	mode := os.Getenv("GO_WANT_STEAM_WORKER_HELPER")
	if mode == "" {
		return
	}

	err := RunWorkerStdio(os.Stdin, os.Stdout, func(dllPath string) (Publisher, error) {
		return &stubWorkerPublisher{
			submitFn: func(ctx context.Context, req UploadRequest, onProgress func(UploadProgress)) (UploadResult, error) {
				if mode == "block" {
					if onProgress != nil {
						onProgress(UploadProgress{Status: UpdateStatusUploadingContent, StatusText: "blocked", Processed: 10, Total: 100})
					}
					time.Sleep(30 * time.Second)
				}
				if onProgress != nil {
					onProgress(UploadProgress{Status: UpdateStatusUploadingContent, StatusText: "half", Processed: 50, Total: 100})
					onProgress(UploadProgress{Status: UpdateStatusCommittingChanges, StatusText: "done", Processed: 100, Total: 100})
				}
				return UploadResult{PublishedFileID: req.PublishedFileID, NeedsLegalAgreement: false}, nil
			},
		}, nil
	})
	if err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func TestRunWorkerStdioLifecycle(t *testing.T) {
	clientR, serverW := io.Pipe()
	serverR, clientW := io.Pipe()

	stub := &stubWorkerPublisher{
		createFn: func(ctx context.Context) (uint64, bool, error) {
			return 987654321, true, nil
		},
		submitFn: func(ctx context.Context, req UploadRequest, onProgress func(UploadProgress)) (UploadResult, error) {
			if req.Title == "fail" {
				return UploadResult{}, errors.New("simulated failure")
			}
			onProgress(UploadProgress{Status: UpdateStatusUploadingContent, StatusText: "50%", Processed: 50, Total: 100})
			return UploadResult{PublishedFileID: req.PublishedFileID, NeedsLegalAgreement: false}, nil
		},
	}

	serverDone := make(chan error, 1)
	go func() {
		serverDone <- RunWorkerStdio(serverR, serverW, func(dll string) (Publisher, error) {
			if dll != "mock.dll" {
				return nil, errors.New("unexpected dll: " + dll)
			}
			return stub, nil
		})
		_ = serverW.Close()
	}()

	enc := json.NewEncoder(clientW)
	dec := json.NewDecoder(clientR)

	readMsg := func() workerMessage {
		t.Helper()
		var msg workerMessage
		if err := dec.Decode(&msg); err != nil {
			t.Fatalf("decode worker message: %v", err)
		}
		return msg
	}

	// Create before init must fail cleanly.
	if err := enc.Encode(workerRequest{Op: workerOpCreateItem}); err != nil {
		t.Fatalf("encode create before init: %v", err)
	}
	if msg := readMsg(); msg.OK || msg.Error == "" {
		t.Fatalf("expected uninitialized error, got %+v", msg)
	}

	// Init succeeds.
	if err := enc.Encode(workerRequest{Op: workerOpInit, SteamDLL: "mock.dll", UILang: "en"}); err != nil {
		t.Fatalf("encode init: %v", err)
	}
	if msg := readMsg(); !msg.OK {
		t.Fatalf("expected init ok, got %+v", msg)
	}

	// CreateItem returns stub values.
	if err := enc.Encode(workerRequest{Op: workerOpCreateItem}); err != nil {
		t.Fatalf("encode create: %v", err)
	}
	if msg := readMsg(); !msg.OK || msg.PublishedFileID != 987654321 || !msg.NeedsLegal {
		t.Fatalf("unexpected create response: %+v", msg)
	}

	// SubmitUpdate streams progress then result.
	if err := enc.Encode(workerRequest{
		Op:      workerOpSubmitUpdate,
		Request: &UploadRequest{PublishedFileID: 987654321, Title: "ok"},
	}); err != nil {
		t.Fatalf("encode submit: %v", err)
	}
	prog := readMsg()
	if prog.Type != workerMsgProgress || prog.Progress == nil || prog.Progress.Processed != 50 {
		t.Fatalf("unexpected progress message: %+v", prog)
	}
	res := readMsg()
	if res.Type != workerMsgResult || !res.OK || res.Result == nil || res.Result.PublishedFileID != 987654321 {
		t.Fatalf("unexpected submit result: %+v", res)
	}

	// SubmitUpdate error propagates cleanly.
	if err := enc.Encode(workerRequest{
		Op:      workerOpSubmitUpdate,
		Request: &UploadRequest{PublishedFileID: 987654321, Title: "fail"},
	}); err != nil {
		t.Fatalf("encode failing submit: %v", err)
	}
	failMsg := readMsg()
	if failMsg.OK || !strings.Contains(failMsg.Error, "simulated failure") {
		t.Fatalf("expected simulated failure, got %+v", failMsg)
	}

	// Close shuts down publisher and returns nil.
	if err := enc.Encode(workerRequest{Op: workerOpClose}); err != nil {
		t.Fatalf("encode close: %v", err)
	}
	if msg := readMsg(); !msg.OK {
		t.Fatalf("expected close ok, got %+v", msg)
	}
	_ = clientW.Close()

	if err := <-serverDone; err != nil {
		t.Fatalf("server returned error: %v", err)
	}
	if !stub.closed {
		t.Fatalf("expected stub publisher Close() to be called")
	}
}

func copySelfAsTempWorker(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatalf("read test executable: %v", err)
	}
	path, err := extractEmbeddedWorker(t.TempDir(), data)
	if err != nil {
		t.Fatalf("extractEmbeddedWorker: %v", err)
	}
	return path
}

func TestIsolatedClientSubprocessAndAutoDelete(t *testing.T) {
	tempExe := copySelfAsTempWorker(t)
	if _, err := os.Stat(tempExe); err != nil {
		t.Fatalf("expected temp worker exe to exist before start: %v", err)
	}

	client, err := openIsolatedClient(workerLaunchSpec{
		exePath:     tempExe,
		args:        []string{"-test.run=^TestHelperSteamWorkerProcess$"},
		env:         append(os.Environ(), "GO_WANT_STEAM_WORKER_HELPER=1"),
		tempExePath: tempExe,
	}, "fake.dll")
	if err != nil {
		t.Fatalf("openIsolatedClient: %v", err)
	}

	pubID, needsLegal, err := client.CreateItem(context.Background())
	if err != nil {
		_ = client.Close()
		t.Fatalf("CreateItem: %v", err)
	}
	if pubID != 1234567890 || needsLegal {
		_ = client.Close()
		t.Fatalf("unexpected CreateItem result: id=%d needsLegal=%v", pubID, needsLegal)
	}

	var gotProgress []uint64
	res, err := client.SubmitUpdate(context.Background(), UploadRequest{
		PublishedFileID: pubID,
		Title:           "Test Mod",
	}, func(p UploadProgress) {
		gotProgress = append(gotProgress, p.Processed)
	})
	if err != nil {
		_ = client.Close()
		t.Fatalf("SubmitUpdate: %v", err)
	}
	if res.PublishedFileID != pubID {
		_ = client.Close()
		t.Fatalf("unexpected SubmitUpdate result: %+v", res)
	}
	if len(gotProgress) != 2 || gotProgress[0] != 50 || gotProgress[1] != 100 {
		_ = client.Close()
		t.Fatalf("unexpected progress updates: %v", gotProgress)
	}

	if err := client.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	// Idempotent second Close.
	if err := client.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if _, err := os.Stat(tempExe); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected temp worker exe to be auto-deleted after Close, stat err=%v", err)
	}
}

func TestIsolatedClientCancelKillsAndDeletesTempExe(t *testing.T) {
	tempExe := copySelfAsTempWorker(t)
	client, err := openIsolatedClient(workerLaunchSpec{
		exePath:     tempExe,
		args:        []string{"-test.run=^TestHelperSteamWorkerProcess$"},
		env:         append(os.Environ(), "GO_WANT_STEAM_WORKER_HELPER=block"),
		tempExePath: tempExe,
	}, "fake.dll")
	if err != nil {
		t.Fatalf("openIsolatedClient: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	start := time.Now()
	_, err = client.SubmitUpdate(ctx, UploadRequest{
		PublishedFileID: 1234567890,
		Title:           "Blocked Mod",
	}, func(p UploadProgress) {
		cancel()
	})
	elapsed := time.Since(start)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("cancellation took too long: %v", elapsed)
	}
	if _, err := os.Stat(tempExe); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected temp worker exe to be auto-deleted after cancel, stat err=%v", err)
	}
}

func TestCleanupStaleWorkers(t *testing.T) {
	dir := t.TempDir()
	stale1 := filepath.Join(dir, workerTempPrefix+"stale1"+workerTempSuffix)
	stale2 := filepath.Join(dir, workerTempPrefix+"stale2"+workerTempSuffix)
	keep := filepath.Join(dir, "other.exe")
	subDir := filepath.Join(dir, workerTempPrefix+"dir"+workerTempSuffix)

	for _, p := range []string{stale1, stale2, keep} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
	}
	if err := os.Mkdir(subDir, 0o700); err != nil {
		t.Fatalf("mkdir %s: %v", subDir, err)
	}

	cleanupStaleWorkers(dir)

	for _, p := range []string{stale1, stale2} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected stale worker %s to be deleted, err=%v", p, err)
		}
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("expected unrelated file %s to remain, err=%v", keep, err)
	}
	if _, err := os.Stat(subDir); err != nil {
		t.Fatalf("expected directory %s to remain, err=%v", subDir, err)
	}
}
