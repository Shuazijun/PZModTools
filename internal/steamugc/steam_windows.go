//go:build windows

package steamugc

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"syscall"
	"time"
	"unsafe"

	"pzmodtools/internal/uilang"
	"pzmodtools/internal/workshop"
)

// Win64 #pragma pack(push, 8) layouts matching Steamworks SDK headers.
type createItemResult struct {
	Result              int32
	_                   int32
	PublishedFileID     uint64
	NeedsLegalAgreement bool
	_                   [7]byte
}

type submitItemUpdateResult struct {
	Result              int32
	NeedsLegalAgreement bool
	_                   [3]byte
	PublishedFileID     uint64
}

type steamParamStringArray struct {
	Strings    **byte
	NumStrings int32
	_          int32
}

type windowsClient struct {
	dll *syscall.LazyDLL

	procInitFlat        *syscall.LazyProc
	procShutdown        *syscall.LazyProc
	procRunCallbacks    *syscall.LazyProc
	procSteamUGCv021    *syscall.LazyProc
	procSteamUtilsv010  *syscall.LazyProc
	procIsAPICallDone   *syscall.LazyProc
	procGetAPICallRes   *syscall.LazyProc
	procGetAPICallFail  *syscall.LazyProc
	procCreateItem      *syscall.LazyProc
	procStartItemUpdate *syscall.LazyProc
	procSetItemLanguage *syscall.LazyProc
	procSetItemTitle    *syscall.LazyProc
	procSetItemDesc     *syscall.LazyProc
	procSetItemVis      *syscall.LazyProc
	procSetItemTags     *syscall.LazyProc
	procSetItemContent  *syscall.LazyProc
	procSetItemPreview  *syscall.LazyProc
	procSubmitUpdate    *syscall.LazyProc
	procGetProgress     *syscall.LazyProc

	ugc    uintptr
	utils  uintptr
	closed bool
}

// OpenClient loads steam_api64.dll and initializes Steamworks for AppID 108600.
// Call Close() when the upload operation completes so Steam does not keep showing
// Project Zomboid as running while the user is idle.
func OpenClient(steamDLLPath string) (Publisher, error) {
	dllPath := workshop.DetectSteamDLL(steamDLLPath, "")
	if dllPath == "" {
		return nil, fmt.Errorf("%s", uilang.Pick(
			"未找到 steam_api64.dll；请指定 --steam-dll 或设置 PZ_GAME_DIR 环境变量",
			"steam_api64.dll not found; pass --steam-dll or set PZ_GAME_DIR",
		))
	}

	_ = os.Setenv("SteamAppId", strconv.FormatUint(uint64(AppID), 10))
	_ = os.Setenv("SteamGameId", strconv.FormatUint(uint64(AppID), 10))

	dll := syscall.NewLazyDLL(dllPath)
	if err := dll.Load(); err != nil {
		return nil, fmt.Errorf(uilang.Pick("加载 %s 失败: %w", "failed to load %s: %w"), dllPath, err)
	}

	c := &windowsClient{
		dll:                 dll,
		procInitFlat:        dll.NewProc("SteamAPI_InitFlat"),
		procShutdown:        dll.NewProc("SteamAPI_Shutdown"),
		procRunCallbacks:    dll.NewProc("SteamAPI_RunCallbacks"),
		procSteamUGCv021:    dll.NewProc("SteamAPI_SteamUGC_v021"),
		procSteamUtilsv010:  dll.NewProc("SteamAPI_SteamUtils_v010"),
		procIsAPICallDone:   dll.NewProc("SteamAPI_ISteamUtils_IsAPICallCompleted"),
		procGetAPICallRes:   dll.NewProc("SteamAPI_ISteamUtils_GetAPICallResult"),
		procGetAPICallFail:  dll.NewProc("SteamAPI_ISteamUtils_GetAPICallFailureReason"),
		procCreateItem:      dll.NewProc("SteamAPI_ISteamUGC_CreateItem"),
		procStartItemUpdate: dll.NewProc("SteamAPI_ISteamUGC_StartItemUpdate"),
		procSetItemLanguage: dll.NewProc("SteamAPI_ISteamUGC_SetItemUpdateLanguage"),
		procSetItemTitle:    dll.NewProc("SteamAPI_ISteamUGC_SetItemTitle"),
		procSetItemDesc:     dll.NewProc("SteamAPI_ISteamUGC_SetItemDescription"),
		procSetItemVis:      dll.NewProc("SteamAPI_ISteamUGC_SetItemVisibility"),
		procSetItemTags:     dll.NewProc("SteamAPI_ISteamUGC_SetItemTags"),
		procSetItemContent:  dll.NewProc("SteamAPI_ISteamUGC_SetItemContent"),
		procSetItemPreview:  dll.NewProc("SteamAPI_ISteamUGC_SetItemPreview"),
		procSubmitUpdate:    dll.NewProc("SteamAPI_ISteamUGC_SubmitItemUpdate"),
		procGetProgress:     dll.NewProc("SteamAPI_ISteamUGC_GetItemUpdateProgress"),
	}

	var errMsg [1024]byte
	r1, _, callErr := c.procInitFlat.Call(uintptr(unsafe.Pointer(&errMsg[0])))
	if int32(r1) != 0 {
		msg := cStringToGo(errMsg[:])
		if msg == "" && callErr != syscall.Errno(0) {
			msg = callErr.Error()
		}
		return nil, fmt.Errorf(uilang.Pick(
			"SteamAPI_InitFlat 失败 (code=%d): %s（请确保 Steam 客户端已启动并登录，且账号拥有 Project Zomboid）",
			"SteamAPI_InitFlat failed (code=%d): %s (ensure Steam is running, logged in, and owns Project Zomboid)",
		), int32(r1), msg)
	}

	ugc, _, _ := c.procSteamUGCv021.Call()
	utils, _, _ := c.procSteamUtilsv010.Call()
	if ugc == 0 || utils == 0 {
		c.procShutdown.Call()
		return nil, fmt.Errorf(uilang.Pick(
			"获取 Steamworks 接口失败 (ugc=0x%x, utils=0x%x)",
			"failed to acquire Steamworks interfaces (ugc=0x%x, utils=0x%x)",
		), ugc, utils)
	}
	c.ugc = ugc
	c.utils = utils
	return c, nil
}

func (c *windowsClient) Close() error {
	if c.closed {
		return nil
	}
	c.closed = true
	c.procShutdown.Call()
	return nil
}

func (c *windowsClient) CreateItem(ctx context.Context) (uint64, bool, error) {
	handle, _, _ := c.procCreateItem.Call(c.ugc, uintptr(AppID), uintptr(workshopFileTypeCommunity))
	if uint64(handle) == 0 {
		return 0, false, fmt.Errorf("%s", uilang.Pick("SteamAPI_ISteamUGC_CreateItem 返回空句柄", "SteamAPI_ISteamUGC_CreateItem returned null handle"))
	}

	var res createItemResult
	if err := c.waitAPICall(ctx, uint64(handle), callbackCreateItemResult, unsafe.Pointer(&res), int32(unsafe.Sizeof(res)), nil); err != nil {
		return 0, false, err
	}
	if res.Result != 1 {
		return 0, res.NeedsLegalAgreement, fmt.Errorf(uilang.Pick(
			"创建工坊物品失败: %s (code=%d)",
			"failed to create Workshop item: %s (code=%d)",
		), EResultName(res.Result), res.Result)
	}
	return res.PublishedFileID, res.NeedsLegalAgreement, nil
}

func (c *windowsClient) SubmitUpdate(ctx context.Context, req UploadRequest, onProgress func(UploadProgress)) (UploadResult, error) {
	if req.PublishedFileID == 0 {
		return UploadResult{}, fmt.Errorf("%s", uilang.Pick("PublishedFileID 不能为空", "PublishedFileID is required"))
	}
	updateHandle, _, _ := c.procStartItemUpdate.Call(c.ugc, uintptr(AppID), uintptr(req.PublishedFileID))
	if uint64(updateHandle) == 0 {
		return UploadResult{}, fmt.Errorf("%s", uilang.Pick("SteamAPI_ISteamUGC_StartItemUpdate 返回空句柄", "SteamAPI_ISteamUGC_StartItemUpdate returned null handle"))
	}

	if req.Language != "" {
		langBytes := toCStr(req.Language)
		r1, _, _ := c.procSetItemLanguage.Call(c.ugc, updateHandle, uintptr(unsafe.Pointer(&langBytes[0])))
		runtime.KeepAlive(langBytes)
		if byte(r1) == 0 {
			return UploadResult{}, fmt.Errorf(uilang.Pick("SetItemUpdateLanguage 失败: %s", "SetItemUpdateLanguage failed: %s"), req.Language)
		}
	}

	titleBytes := toCStr(req.Title)
	if r1, _, _ := c.procSetItemTitle.Call(c.ugc, updateHandle, uintptr(unsafe.Pointer(&titleBytes[0]))); byte(r1) == 0 {
		return UploadResult{}, fmt.Errorf("%s", uilang.Pick("SetItemTitle 失败", "SetItemTitle failed"))
	}

	descBytes := toCStr(req.Description)
	if r1, _, _ := c.procSetItemDesc.Call(c.ugc, updateHandle, uintptr(unsafe.Pointer(&descBytes[0]))); byte(r1) == 0 {
		return UploadResult{}, fmt.Errorf("%s", uilang.Pick("SetItemDescription 失败", "SetItemDescription failed"))
	}
	runtime.KeepAlive(titleBytes)
	runtime.KeepAlive(descBytes)

	var contentBytes, previewBytes []byte
	if !req.MetadataOnly {
		if r1, _, _ := c.procSetItemVis.Call(c.ugc, updateHandle, uintptr(req.Visibility)); byte(r1) == 0 {
			return UploadResult{}, fmt.Errorf("%s", uilang.Pick("SetItemVisibility 失败", "SetItemVisibility failed"))
		}

		// Set tags while keeping backing C-string slices and pointer array pinned.
		tagBuffers := make([][]byte, len(req.Tags))
		tagPtrs := make([]*byte, len(req.Tags))
		for i, tag := range req.Tags {
			tagBuffers[i] = toCStr(tag)
			tagPtrs[i] = &tagBuffers[i][0]
		}
		var tagArr steamParamStringArray
		if len(tagPtrs) > 0 {
			tagArr.Strings = &tagPtrs[0]
			tagArr.NumStrings = int32(len(tagPtrs))
		}
		_, _, _ = c.procSetItemTags.Call(c.ugc, updateHandle, uintptr(unsafe.Pointer(&tagArr)), 0)
		runtime.KeepAlive(tagBuffers)
		runtime.KeepAlive(tagPtrs)

		if req.ContentDir != "" {
			contentBytes = toCStr(req.ContentDir)
			if r1, _, _ := c.procSetItemContent.Call(c.ugc, updateHandle, uintptr(unsafe.Pointer(&contentBytes[0]))); byte(r1) == 0 {
				return UploadResult{}, fmt.Errorf(uilang.Pick("SetItemContent 失败: %s", "SetItemContent failed: %s"), req.ContentDir)
			}
		}

		if req.PreviewFile != "" {
			previewBytes = toCStr(req.PreviewFile)
			if r1, _, _ := c.procSetItemPreview.Call(c.ugc, updateHandle, uintptr(unsafe.Pointer(&previewBytes[0]))); byte(r1) == 0 {
				return UploadResult{}, fmt.Errorf(uilang.Pick("SetItemPreview 失败: %s", "SetItemPreview failed: %s"), req.PreviewFile)
			}
		}
	}

	noteBytes := toCStr(req.ChangeNote)
	apiCall, _, _ := c.procSubmitUpdate.Call(c.ugc, updateHandle, uintptr(unsafe.Pointer(&noteBytes[0])))
	runtime.KeepAlive(contentBytes)
	runtime.KeepAlive(previewBytes)
	runtime.KeepAlive(noteBytes)
	if uint64(apiCall) == 0 {
		return UploadResult{}, fmt.Errorf("%s", uilang.Pick("SteamAPI_ISteamUGC_SubmitItemUpdate 返回空句柄", "SteamAPI_ISteamUGC_SubmitItemUpdate returned null handle"))
	}

	var res submitItemUpdateResult
	pollProgress := func() {
		if onProgress == nil {
			return
		}
		var processed, total uint64
		status, _, _ := c.procGetProgress.Call(c.ugc, updateHandle, uintptr(unsafe.Pointer(&processed)), uintptr(unsafe.Pointer(&total)))
		st := uint32(status)
		onProgress(UploadProgress{
			Status:     st,
			StatusText: UpdateStatusName(st),
			Processed:  processed,
			Total:      total,
		})
	}

	if err := c.waitAPICall(ctx, uint64(apiCall), callbackSubmitItemUpdateResult, unsafe.Pointer(&res), int32(unsafe.Sizeof(res)), pollProgress); err != nil {
		return UploadResult{}, err
	}
	if res.Result != 1 {
		return UploadResult{
			PublishedFileID:     req.PublishedFileID,
			NeedsLegalAgreement: res.NeedsLegalAgreement,
		}, fmt.Errorf(uilang.Pick(
			"提交工坊更新失败 (ID=%d): %s (code=%d)",
			"failed to submit Workshop update (ID=%d): %s (code=%d)",
		), req.PublishedFileID, EResultName(res.Result), res.Result)
	}
	id := res.PublishedFileID
	if id == 0 {
		id = req.PublishedFileID
	}
	return UploadResult{
		PublishedFileID:     id,
		NeedsLegalAgreement: res.NeedsLegalAgreement,
	}, nil
}

func (c *windowsClient) waitAPICall(ctx context.Context, apiCall uint64, callbackID int32, outPtr unsafe.Pointer, outSize int32, onTick func()) error {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for {
		c.procRunCallbacks.Call()
		if onTick != nil {
			onTick()
		}

		var failed byte
		done, _, _ := c.procIsAPICallDone.Call(c.utils, uintptr(apiCall), uintptr(unsafe.Pointer(&failed)))
		if byte(done) != 0 {
			if failed != 0 {
				reason, _, _ := c.procGetAPICallFail.Call(c.utils, uintptr(apiCall))
				return fmt.Errorf(uilang.Pick(
					"Steam API 调用失败 (callback=%d, reason=%d)",
					"Steam API call failed (callback=%d, reason=%d)",
				), callbackID, int32(reason))
			}
			var resFailed byte
			ok, _, _ := c.procGetAPICallRes.Call(c.utils, uintptr(apiCall), uintptr(outPtr), uintptr(outSize), uintptr(callbackID), uintptr(unsafe.Pointer(&resFailed)))
			if byte(ok) == 0 || resFailed != 0 {
				return fmt.Errorf(uilang.Pick(
					"读取 Steam API 调用结果失败 (callback=%d, failed=%d)",
					"failed to read Steam API call result (callback=%d, failed=%d)",
				), callbackID, resFailed)
			}
			return nil
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func toCStr(s string) []byte {
	b := make([]byte, len(s)+1)
	copy(b, s)
	return b
}

func cStringToGo(buf []byte) string {
	for i, c := range buf {
		if c == 0 {
			return string(buf[:i])
		}
	}
	return string(buf)
}
