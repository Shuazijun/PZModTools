package steamugc

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"

	"pzmodtools/internal/uilang"
)

// RunWorkerStdio serves Steamworks UGC operations over newline-delimited JSON
// until a "close" request arrives or r reaches EOF.
func RunWorkerStdio(r io.Reader, w io.Writer, openPub func(string) (Publisher, error)) error {
	if openPub == nil {
		openPub = OpenClient
	}

	var writeMu sync.Mutex
	enc := json.NewEncoder(w)
	send := func(msg workerMessage) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return enc.Encode(msg)
	}

	var pub Publisher
	closePub := func() {
		if pub != nil {
			_ = pub.Close()
			pub = nil
		}
	}
	defer closePub()

	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var req workerRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			if sendErr := send(workerMessage{
				Type:  workerMsgResult,
				OK:    false,
				Error: "invalid request JSON: " + err.Error(),
			}); sendErr != nil {
				return sendErr
			}
			continue
		}

		switch req.Op {
		case workerOpInit:
			if strings.TrimSpace(req.UILang) != "" {
				if lang, ok := uilang.Normalize(req.UILang); ok {
					uilang.Set(lang)
				}
			}
			closePub()
			opened, err := openPub(req.SteamDLL)
			if err != nil {
				if sendErr := send(workerMessage{
					Type:  workerMsgResult,
					OK:    false,
					Error: err.Error(),
				}); sendErr != nil {
					return sendErr
				}
				continue
			}
			pub = opened
			if sendErr := send(workerMessage{Type: workerMsgResult, OK: true}); sendErr != nil {
				return sendErr
			}

		case workerOpCreateItem:
			if pub == nil {
				if sendErr := send(workerMessage{
					Type:  workerMsgResult,
					OK:    false,
					Error: uilang.Pick("Steamworks 子进程尚未初始化", "Steamworks worker is not initialized"),
				}); sendErr != nil {
					return sendErr
				}
				continue
			}
			pubID, needsLegal, err := pub.CreateItem(context.Background())
			if err != nil {
				if sendErr := send(workerMessage{
					Type:  workerMsgResult,
					OK:    false,
					Error: err.Error(),
				}); sendErr != nil {
					return sendErr
				}
				continue
			}
			if sendErr := send(workerMessage{
				Type:            workerMsgResult,
				OK:              true,
				PublishedFileID: pubID,
				NeedsLegal:      needsLegal,
			}); sendErr != nil {
				return sendErr
			}

		case workerOpSubmitUpdate:
			if pub == nil {
				if sendErr := send(workerMessage{
					Type:  workerMsgResult,
					OK:    false,
					Error: uilang.Pick("Steamworks 子进程尚未初始化", "Steamworks worker is not initialized"),
				}); sendErr != nil {
					return sendErr
				}
				continue
			}
			if req.Request == nil {
				if sendErr := send(workerMessage{
					Type:  workerMsgResult,
					OK:    false,
					Error: uilang.Pick("缺少上传请求参数", "Missing upload request payload"),
				}); sendErr != nil {
					return sendErr
				}
				continue
			}
			res, err := pub.SubmitUpdate(context.Background(), *req.Request, func(p UploadProgress) {
				pc := p
				_ = send(workerMessage{
					Type:     workerMsgProgress,
					Progress: &pc,
				})
			})
			if err != nil {
				if sendErr := send(workerMessage{
					Type:  workerMsgResult,
					OK:    false,
					Error: err.Error(),
				}); sendErr != nil {
					return sendErr
				}
				continue
			}
			resCopy := res
			if sendErr := send(workerMessage{
				Type:   workerMsgResult,
				OK:     true,
				Result: &resCopy,
			}); sendErr != nil {
				return sendErr
			}

		case workerOpClose:
			closePub()
			_ = send(workerMessage{Type: workerMsgResult, OK: true})
			return nil

		default:
			if sendErr := send(workerMessage{
				Type:  workerMsgResult,
				OK:    false,
				Error: fmt.Sprintf("unknown worker op: %q", req.Op),
			}); sendErr != nil {
				return sendErr
			}
		}
	}

	return sc.Err()
}
