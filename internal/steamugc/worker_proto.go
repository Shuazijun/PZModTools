package steamugc

const (
	workerOpInit         = "init"
	workerOpCreateItem   = "create_item"
	workerOpSubmitUpdate = "submit_update"
	workerOpClose        = "close"

	workerMsgProgress = "progress"
	workerMsgResult   = "result"
)

type workerRequest struct {
	Op       string         `json:"op"`
	SteamDLL string         `json:"steamDll,omitempty"`
	UILang   string         `json:"uiLang,omitempty"`
	Request  *UploadRequest `json:"request,omitempty"`
}

type workerMessage struct {
	Type            string          `json:"type"`
	OK              bool            `json:"ok,omitempty"`
	Error           string          `json:"error,omitempty"`
	PublishedFileID uint64          `json:"publishedFileId,omitempty"`
	NeedsLegal      bool            `json:"needsLegal,omitempty"`
	Progress        *UploadProgress `json:"progress,omitempty"`
	Result          *UploadResult   `json:"result,omitempty"`
}
