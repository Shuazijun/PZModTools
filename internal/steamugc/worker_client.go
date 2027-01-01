package steamugc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"pzmodtools/internal/uilang"
)

const (
	workerTempPrefix = "pzmodtools-steamworker-"
	workerTempSuffix = ".exe"
)

type workerLaunchSpec struct {
	exePath     string
	args        []string
	env         []string
	tempExePath string
}

// HasEmbeddedWorker reports whether this build embeds a standalone Steamworks worker binary.
func HasEmbeddedWorker() bool {
	return len(embeddedWorkerExe) > 0
}

// OpenIsolatedClient starts a hidden isolated child process for Steamworks UGC calls
// so the parent process never loads steam_api64.dll directly. When built with the
// embed_steamworker tag, the embedded worker executable is extracted on demand and
// automatically deleted when Close() finishes or the call is cancelled.
func OpenIsolatedClient(steamDLLPath string) (Publisher, error) {
	tmpDir := os.TempDir()
	cleanupStaleWorkers(tmpDir)

	var spec workerLaunchSpec
	if len(embeddedWorkerExe) > 0 {
		exePath, err := extractEmbeddedWorker(tmpDir, embeddedWorkerExe)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", uilang.Pick("释放 Steam 上传子进程失败", "Failed to extract Steam upload worker"), err)
		}
		spec = workerLaunchSpec{
			exePath:     exePath,
			tempExePath: exePath,
		}
	} else {
		selfPath, err := os.Executable()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", uilang.Pick("定位当前可执行文件失败", "Failed to locate current executable"), err)
		}
		spec = workerLaunchSpec{
			exePath: selfPath,
			args:    []string{"steam-worker"},
		}
	}

	return openIsolatedClient(spec, steamDLLPath)
}

func extractEmbeddedWorker(dir string, data []byte) (string, error) {
	f, err := os.CreateTemp(dir, workerTempPrefix+"*"+workerTempSuffix)
	if err != nil {
		return "", err
	}
	path := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", err
	}
	_ = f.Chmod(0o700)
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}

func cleanupStaleWorkers(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, workerTempPrefix) && strings.HasSuffix(name, workerTempSuffix) {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}

func removeFileWithRetry(path string, attempts int, delay time.Duration) error {
	if path == "" {
		return nil
	}
	var lastErr error
	for i := 0; i < attempts; i++ {
		err := os.Remove(path)
		if err == nil || errors.Is(err, os.ErrNotExist) {
			return nil
		}
		lastErr = err
		if i+1 < attempts {
			time.Sleep(delay)
		}
	}
	return lastErr
}

type isolatedClient struct {
	mu          sync.Mutex
	cmd         *exec.Cmd
	stdin       io.WriteCloser
	stdout      *bufio.Scanner
	enc         *json.Encoder
	tempExePath string
	waitDone    chan struct{}
	waitErr     error
	closed      bool
}

func openIsolatedClient(spec workerLaunchSpec, steamDLLPath string) (*isolatedClient, error) {
	cmd := exec.Command(spec.exePath, spec.args...)
	if len(spec.env) > 0 {
		cmd.Env = spec.env
	}
	configureHiddenProc(cmd)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		_ = removeFileWithRetry(spec.tempExePath, 5, 25*time.Millisecond)
		return nil, fmt.Errorf("%s: %w", uilang.Pick("创建子进程 stdin 管道失败", "Failed to create worker stdin pipe"), err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		_ = removeFileWithRetry(spec.tempExePath, 5, 25*time.Millisecond)
		return nil, fmt.Errorf("%s: %w", uilang.Pick("创建子进程 stdout 管道失败", "Failed to create worker stdout pipe"), err)
	}
	cmd.Stderr = io.Discard

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		_ = removeFileWithRetry(spec.tempExePath, 5, 25*time.Millisecond)
		return nil, fmt.Errorf("%s: %w", uilang.Pick("启动 Steam 上传子进程失败", "Failed to start Steam upload worker"), err)
	}

	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	c := &isolatedClient{
		cmd:         cmd,
		stdin:       stdin,
		stdout:      sc,
		enc:         json.NewEncoder(stdin),
		tempExePath: spec.tempExePath,
		waitDone:    make(chan struct{}),
	}
	go func() {
		c.waitErr = cmd.Wait()
		close(c.waitDone)
	}()

	msg, err := c.roundTripLocked(context.Background(), workerRequest{
		Op:       workerOpInit,
		SteamDLL: steamDLLPath,
		UILang:   string(uilang.Current()),
	}, nil)
	if err != nil {
		_ = c.closeLocked()
		return nil, err
	}
	if !msg.OK {
		_ = c.closeLocked()
		return nil, errors.New(msg.Error)
	}
	return c, nil
}

func (c *isolatedClient) CreateItem(ctx context.Context) (uint64, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	msg, err := c.roundTripLocked(ctx, workerRequest{Op: workerOpCreateItem}, nil)
	if err != nil {
		return 0, false, err
	}
	if !msg.OK {
		return 0, false, errors.New(msg.Error)
	}
	return msg.PublishedFileID, msg.NeedsLegal, nil
}

func (c *isolatedClient) SubmitUpdate(ctx context.Context, req UploadRequest, onProgress func(UploadProgress)) (UploadResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	reqCopy := req
	msg, err := c.roundTripLocked(ctx, workerRequest{
		Op:      workerOpSubmitUpdate,
		Request: &reqCopy,
	}, onProgress)
	if err != nil {
		return UploadResult{}, err
	}
	if !msg.OK {
		return UploadResult{}, errors.New(msg.Error)
	}
	if msg.Result == nil {
		return UploadResult{}, errors.New(uilang.Pick("Steam 上传子进程返回空结果", "Steam upload worker returned empty result"))
	}
	return *msg.Result, nil
}

func (c *isolatedClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closeLocked()
}

func (c *isolatedClient) roundTripLocked(ctx context.Context, req workerRequest, onProgress func(UploadProgress)) (workerMessage, error) {
	if c.closed {
		return workerMessage{}, errors.New(uilang.Pick("Steam 上传子进程已关闭", "Steam upload worker is already closed"))
	}
	if err := ctx.Err(); err != nil {
		_ = c.closeLocked()
		return workerMessage{}, err
	}

	callDone := make(chan struct{})
	watcherDone := make(chan struct{})
	go func() {
		defer close(watcherDone)
		select {
		case <-ctx.Done():
			if c.cmd.Process != nil {
				_ = c.cmd.Process.Kill()
			}
		case <-callDone:
		}
	}()
	defer func() {
		close(callDone)
		<-watcherDone
	}()

	if err := c.enc.Encode(req); err != nil {
		_ = c.closeLocked()
		if ctxErr := ctx.Err(); ctxErr != nil {
			return workerMessage{}, ctxErr
		}
		return workerMessage{}, fmt.Errorf("%s: %w", uilang.Pick("写入 Steam 上传子进程失败", "Failed to send command to Steam upload worker"), err)
	}

	for c.stdout.Scan() {
		line := strings.TrimSpace(c.stdout.Text())
		if line == "" {
			continue
		}
		var msg workerMessage
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			_ = c.closeLocked()
			return workerMessage{}, fmt.Errorf("%s: %w", uilang.Pick("解析 Steam 上传子进程响应失败", "Failed to decode response from Steam upload worker"), err)
		}
		switch msg.Type {
		case workerMsgProgress:
			if onProgress != nil && msg.Progress != nil {
				onProgress(*msg.Progress)
			}
		case workerMsgResult:
			return msg, nil
		}
	}

	scanErr := c.stdout.Err()
	_ = c.closeLocked()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return workerMessage{}, ctxErr
	}
	if scanErr != nil {
		return workerMessage{}, fmt.Errorf("%s: %w", uilang.Pick("读取 Steam 上传子进程失败", "Failed to read response from Steam upload worker"), scanErr)
	}
	return workerMessage{}, errors.New(uilang.Pick(
		"Steam 上传子进程意外退出（可能已在 Steam 中点击停止）",
		"Steam upload worker exited unexpectedly (it may have been stopped in Steam)",
	))
}

func (c *isolatedClient) closeLocked() error {
	if c.closed {
		return nil
	}
	c.closed = true

	if c.stdin != nil {
		_ = c.enc.Encode(workerRequest{Op: workerOpClose})
		_ = c.stdin.Close()
	}

	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	select {
	case <-c.waitDone:
	case <-timer.C:
		if c.cmd != nil && c.cmd.Process != nil {
			_ = c.cmd.Process.Kill()
		}
		<-c.waitDone
	}

	if c.tempExePath != "" {
		return removeFileWithRetry(c.tempExePath, 20, 50*time.Millisecond)
	}
	return nil
}
