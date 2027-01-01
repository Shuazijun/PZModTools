package steamugc

import (
	"context"
	"fmt"

	"pzmodtools/internal/uilang"
)

const (
	AppID = uint32(108600)

	// Steamworks callback IDs from isteamugc.h
	callbackCreateItemResult       = 3403
	callbackSubmitItemUpdateResult = 3404

	// EWorkshopFileType Community = 0
	workshopFileTypeCommunity = 0

	// EItemUpdateStatus
	UpdateStatusInvalid              uint32 = 0
	UpdateStatusPreparingConfig      uint32 = 1
	UpdateStatusPreparingContent     uint32 = 2
	UpdateStatusUploadingContent     uint32 = 3
	UpdateStatusUploadingPreviewFile uint32 = 4
	UpdateStatusCommittingChanges    uint32 = 5
)

// UploadRequest contains all fields required for SubmitItemUpdate.
type UploadRequest struct {
	PublishedFileID uint64
	Language        string
	MetadataOnly    bool
	Title           string
	Description     string
	Visibility      int
	Tags            []string
	ContentDir      string
	PreviewFile     string
	ChangeNote      string
}

// UploadProgress reports Steamworks item upload progress.
type UploadProgress struct {
	Status     uint32
	StatusText string
	Processed  uint64
	Total      uint64
}

// UploadResult is returned after SubmitItemUpdate completes.
type UploadResult struct {
	PublishedFileID     uint64
	NeedsLegalAgreement bool
	CreatedNew          bool
}

// Publisher abstracts Steamworks ISteamUGC operations so CLI/GUI remain testable without Steam.
type Publisher interface {
	CreateItem(ctx context.Context) (publishedFileID uint64, needsLegal bool, err error)
	SubmitUpdate(ctx context.Context, req UploadRequest, onProgress func(UploadProgress)) (UploadResult, error)
	Close() error
}

// UpdateStatusName returns a readable label for EItemUpdateStatus values.
func UpdateStatusName(status uint32) string {
	switch status {
	case UpdateStatusInvalid:
		return uilang.Pick("等待响应...", "Waiting for Steam...")
	case UpdateStatusPreparingConfig:
		return uilang.Pick("正在准备配置...", "Preparing config...")
	case UpdateStatusPreparingContent:
		return uilang.Pick("正在扫描上传内容...", "Preparing content...")
	case UpdateStatusUploadingContent:
		return uilang.Pick("正在上传 Mod 内容...", "Uploading mod content...")
	case UpdateStatusUploadingPreviewFile:
		return uilang.Pick("正在上传预览图...", "Uploading preview image...")
	case UpdateStatusCommittingChanges:
		return uilang.Pick("正在提交变更...", "Committing changes...")
	default:
		return uilang.Pick(fmt.Sprintf("状态 %d", status), fmt.Sprintf("Status %d", status))
	}
}

// EResultName maps common Steamworks EResult codes to human-readable descriptions.
func EResultName(code int32) string {
	switch code {
	case 1:
		return "OK"
	case 2:
		return "Fail"
	case 3:
		return "NoConnection"
	case 5:
		return "InvalidPassword"
	case 8:
		return "InvalidParam"
	case 9:
		return "FileNotFound"
	case 15:
		return "AccessDenied"
	case 16:
		return "Timeout"
	case 17:
		return "Banned"
	case 20:
		return "ServiceUnavailable"
	case 21:
		return "NotLoggedOn"
	case 24:
		return "InsufficientPrivilege"
	case 25:
		return "LimitExceeded"
	case 27:
		return "Expired"
	case 29:
		return "DuplicateName"
	case 44:
		return "LockingFailed"
	case 63:
		return "AccountLogonDenied"
	case 84:
		return "RateLimitExceeded"
	default:
		return fmt.Sprintf("EResult(%d)", code)
	}
}
