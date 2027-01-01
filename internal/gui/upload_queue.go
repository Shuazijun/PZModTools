package gui

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"pzmodtools/internal/steamugc"
	"pzmodtools/internal/uilang"
	"pzmodtools/internal/workshop"

	"github.com/vivaui/viva/ui"
)

type activeView int

const (
	viewEditor activeView = iota
	viewUploads
)

type uploadJobStatus int

const (
	jobQueued uploadJobStatus = iota
	jobUploading
	jobSucceeded
	jobFailed
	jobCancelled
)

type uploadJob struct {
	id            int
	folderPath    string
	folderName    string
	title         string
	workshopID    string
	createdNew    bool
	status        uploadJobStatus
	statusText    string
	processed     uint64
	total         uint64
	resultURL     string
	errMsg        string
	needsEULA     bool
	excludedCount int
	langCount     int
	startedAt     time.Time
	finishedAt    time.Time

	// Immutable snapshot payload kept for safe retry.
	item       workshop.Item
	changeNote string
	filterOpts workshop.FilterOptions
	i18n       *workshop.WorkshopI18n

	// Cached display strings rebuilt off the paint hot path.
	cachedBadge        string
	cachedBadgeVariant ui.ButtonVariant
	cachedMeta         string
	cachedProgressText string
	cachedDuration     string
}

type uploadJobPayload struct {
	jobID      int
	item       workshop.Item
	changeNote string
	filterOpts workshop.FilterOptions
	i18n       *workshop.WorkshopI18n
}

type uploadEventKind int

const (
	eventJobStarted uploadEventKind = iota
	eventJobCreatedID
	eventJobProgress
	eventJobDone
	eventWorkerStopped
)

type uploadEvent struct {
	kind          uploadEventKind
	jobID         int
	folderPath    string
	folderName    string
	status        uploadJobStatus
	statusText    string
	processed     uint64
	total         uint64
	newID         string
	createdNew    bool
	resultURL     string
	errMsg        string
	needsEULA     bool
	excludedCount int
	ts            time.Time
}

type queueSummaryCache struct {
	total           int
	queued          int
	uploading       int
	succeeded       int
	failed          int
	cancelled       int
	doneCount       int
	overallFrac     float32
	navBadge        string
	navBadgeVariant ui.ButtonVariant
	navStatusText   string
	summaryText     string
	selectedCount   int
	selectedBadge   string
}

func cloneWorkshopItem(it *workshop.Item) workshop.Item {
	cp := *it
	cp.Tags = append([]string(nil), it.Tags...)
	cp.ModIDs = append([]string(nil), it.ModIDs...)
	cp.MapFolders = append([]string(nil), it.MapFolders...)
	return cp
}

func (m *Model) findUploadJob(jobID int) *uploadJob {
	for _, j := range m.uploadJobs {
		if j.id == jobID {
			return j
		}
	}
	return nil
}

func (m *Model) isFolderActiveInQueue(folderPath string) bool {
	for _, j := range m.uploadJobs {
		if j.folderPath == folderPath && (j.status == jobQueued || j.status == jobUploading) {
			return true
		}
	}
	return false
}

func (m *Model) hasActiveUploadJobs() bool {
	for _, j := range m.uploadJobs {
		if j.status == jobQueued || j.status == jobUploading {
			return true
		}
	}
	return false
}

func (m *Model) toggleBatchSelect(folderPath string, on bool) {
	if m.batchSelected == nil {
		m.batchSelected = make(map[string]bool)
	}
	if on {
		m.batchSelected[folderPath] = true
	} else {
		delete(m.batchSelected, folderPath)
	}
	m.rebuildQueueCache()
}

func (m *Model) selectBatchOutOfSync() {
	if m.batchSelected == nil {
		m.batchSelected = make(map[string]bool)
	} else {
		clear(m.batchSelected)
	}
	count := 0
	hasAnySyncReport := false
	for _, it := range m.items {
		rep := m.reports[it.FolderPath]
		if rep == nil || !rep.Valid() {
			continue
		}
		if m.findDuplicateIDOwner(it.FolderPath, it.ID) != "" {
			continue
		}
		srep := m.syncReports[it.FolderPath]
		if srep != nil {
			hasAnySyncReport = true
		}
		isOut := srep != nil && (srep.Status == workshop.SyncOutOfSync || srep.Status == workshop.SyncUnpublished)
		isNew := strings.TrimSpace(it.ID) == ""
		if isOut || isNew {
			m.batchSelected[it.FolderPath] = true
			count++
		}
	}
	m.rebuildQueueCache()
	if count == 0 && !hasAnySyncReport {
		m.toaster.Show(
			m.tr("尚未核对工坊版本", "Sync check not run"),
			m.tr("请先点击顶栏“核对工坊版本”，再自动勾选待推送 Mod。", "Click \"Check Sync\" in the top bar first to auto-select out-of-sync mods."),
			ui.ToastInfo,
		)
	} else if count == 0 {
		m.toaster.Show(
			m.tr("无待推送 Mod", "No out-of-sync mods"),
			m.tr("当前没有通过校验且待推送或未发布的 Mod。", "No valid out-of-sync or unpublished mods found."),
			ui.ToastInfo,
		)
	}
}

func (m *Model) selectBatchValid() {
	if m.batchSelected == nil {
		m.batchSelected = make(map[string]bool)
	} else {
		clear(m.batchSelected)
	}
	for _, it := range m.items {
		rep := m.reports[it.FolderPath]
		if rep == nil || !rep.Valid() {
			continue
		}
		if m.findDuplicateIDOwner(it.FolderPath, it.ID) != "" {
			continue
		}
		m.batchSelected[it.FolderPath] = true
	}
	m.rebuildQueueCache()
}

func (m *Model) clearBatchSelection() {
	if m.batchSelected != nil {
		clear(m.batchSelected)
	}
	m.rebuildQueueCache()
}

func (m *Model) openBatchConfirmModal() {
	var selected []*workshop.Item
	for _, it := range m.items {
		if m.batchSelected[it.FolderPath] {
			selected = append(selected, it)
		}
	}
	if len(selected) == 0 {
		return
	}

	// Flush pending edits if the currently loaded editor item is part of this batch.
	for _, it := range selected {
		if it.FolderPath == m.loadedFolder {
			if m.dirty || m.i18nDirty {
				if !m.saveCurrent() {
					return
				}
			}
			if m.ignoreDirty {
				if !m.saveWorkshopIgnore() {
					return
				}
			}
			break
		}
	}

	opts := m.currentFilterOptions()
	var invalidNames []string
	var dupMsgs []string
	var alreadyQueuedNames []string
	seenIDs := make(map[string]string, len(selected))

	for _, it := range selected {
		if m.isFolderActiveInQueue(it.FolderPath) {
			alreadyQueuedNames = append(alreadyQueuedNames, it.FolderName)
		}
		id := strings.TrimSpace(it.ID)
		if id != "" {
			if other := m.findDuplicateIDOwner(it.FolderPath, id); other != "" {
				dupMsgs = append(dupMsgs, fmt.Sprintf("%s <-> %s (ID=%s)", it.FolderName, other, id))
			} else if prev, exists := seenIDs[id]; exists {
				dupMsgs = append(dupMsgs, fmt.Sprintf("%s <-> %s (ID=%s)", it.FolderName, prev, id))
			} else {
				seenIDs[id] = it.FolderName
			}
		}
		rep := workshop.ValidateWithFilter(it, opts)
		m.reports[it.FolderPath] = rep
		if !rep.Valid() {
			invalidNames = append(invalidNames, fmt.Sprintf("%s (%d)", it.FolderName, len(rep.Issues)))
		}
	}
	m.rebuildDerivedCache()

	if len(alreadyQueuedNames) > 0 {
		m.toaster.Show(
			m.tr("部分 Mod 已在上传队列中", "Already in upload queue"),
			strings.Join(alreadyQueuedNames, ", "),
			ui.ToastWarning,
		)
		return
	}

	if len(dupMsgs) > 0 {
		m.toaster.Show(
			m.tr("Workshop ID 重复，已阻止批量上传", "Duplicate Workshop ID — batch upload blocked"),
			strings.Join(dupMsgs, "; "),
			ui.ToastError,
		)
		return
	}
	if len(invalidNames) > 0 {
		m.toaster.Show(
			m.tr("存在未通过校验的 Mod", "Selected mods failed validation"),
			m.tr("请先修复以下 Mod：", "Fix these mods first: ")+strings.Join(invalidNames, ", "),
			ui.ToastError,
		)
		return
	}

	m.batchPreflightItems = selected
	m.showBatchConfirmModal = true
}

func (m *Model) startBatchUpload() {
	if len(m.batchPreflightItems) == 0 {
		m.showBatchConfirmModal = false
		return
	}
	items := m.batchPreflightItems
	m.batchPreflightItems = nil
	m.showBatchConfirmModal = false

	filterOpts := m.currentFilterOptions()
	note := m.batchChangeNote
	jobs := make([]*uploadJob, 0, len(items))
	for _, it := range items {
		var i18nSnap *workshop.WorkshopI18n
		if it.FolderPath == m.loadedFolder {
			i18nSnap = m.currentWorkshopI18n().Clone()
		} else if loaded, _, err := workshop.ReadWorkshopI18n(it.FolderPath); err == nil && loaded != nil {
			i18nSnap = loaded.Clone()
		} else {
			i18nSnap = &workshop.WorkshopI18n{
				DefaultLanguage: "english",
				Translations:    map[string]workshop.LocalizedText{},
			}
		}
		jobs = append(jobs, m.newUploadJob(it, note, filterOpts, i18nSnap))
	}

	m.activeView = viewUploads
	m.enqueueUploadJobs(jobs, true)
}

func (m *Model) newUploadJob(it *workshop.Item, changeNote string, filterOpts workshop.FilterOptions, i18n *workshop.WorkshopI18n) *uploadJob {
	m.nextJobID++
	cp := cloneWorkshopItem(it)
	var i18nCopy *workshop.WorkshopI18n
	if i18n != nil {
		i18nCopy = i18n.Clone()
	} else {
		i18nCopy = &workshop.WorkshopI18n{
			DefaultLanguage: "english",
			Translations:    map[string]workshop.LocalizedText{},
		}
	}
	langCount := 1 + len(i18nCopy.OrderedLanguages())
	return &uploadJob{
		id:         m.nextJobID,
		folderPath: cp.FolderPath,
		folderName: cp.FolderName,
		title:      cp.Title,
		workshopID: strings.TrimSpace(cp.ID),
		status:     jobQueued,
		statusText: m.tr("排队等待中...", "Queued..."),
		langCount:  langCount,
		item:       cp,
		changeNote: changeNote,
		filterOpts: filterOpts,
		i18n:       i18nCopy,
	}
}

func (m *Model) enqueueUploadJobs(jobs []*uploadJob, batchMode bool) {
	if len(jobs) == 0 {
		return
	}
	m.uploadJobs = append(m.uploadJobs, jobs...)

	payloads := make([]*uploadJobPayload, len(jobs))
	for i, j := range jobs {
		var i18nCopy *workshop.WorkshopI18n
		if j.i18n != nil {
			i18nCopy = j.i18n.Clone()
		}
		payloads[i] = &uploadJobPayload{
			jobID:      j.id,
			item:       cloneWorkshopItem(&j.item),
			changeNote: j.changeNote,
			filterOpts: j.filterOpts,
			i18n:       i18nCopy,
		}
	}

	dllPath := m.steamDLL
	if dllPath == "" && m.gameDir != "" {
		dllPath = workshop.DetectSteamDLL("", m.gameDir)
	}
	openPub := m.openPublisher

	m.mu.Lock()
	m.queuedPayloads = append(m.queuedPayloads, payloads...)
	shouldStart := !m.workerRunning
	var ctx context.Context
	if shouldStart {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(context.Background())
		m.workerRunning = true
		m.stopRequested = false
		m.cancelWorker = cancel
	}
	m.mu.Unlock()

	if shouldStart {
		m.activeRunBatch = batchMode || len(jobs) > 1
		m.activeRunSucceeded = nil
		m.activeRunFailed = 0
		m.activeRunCancelled = 0
		m.uploading = true
		m.uploadingFolder = jobs[0].folderName
		m.uploadStatus = m.tr("正在准备上传内容...", "Preparing upload...")
		m.uploadProcessed = 0
		m.uploadTotal = 0
		go m.runUploadQueueWorker(ctx, dllPath, openPub)
	} else {
		m.activeRunBatch = m.activeRunBatch || batchMode || len(jobs) > 1
		m.uploading = true
		if !batchMode {
			m.toaster.Show(
				m.tr("已加入上传队列", "Added to upload queue"),
				jobs[0].folderName,
				ui.ToastInfo,
			)
		}
	}

	m.rebuildQueueCache()
}

func (m *Model) emitUploadEvent(ev uploadEvent) {
	if ev.ts.IsZero() {
		ev.ts = time.Now()
	}
	m.mu.Lock()
	if ev.kind == eventJobProgress && len(m.pendingEvents) > 0 {
		last := &m.pendingEvents[len(m.pendingEvents)-1]
		if last.kind == eventJobProgress && last.jobID == ev.jobID {
			*last = ev
			m.mu.Unlock()
			if m.invalidator != nil {
				m.invalidator.Invalidate()
			}
			return
		}
	}
	m.pendingEvents = append(m.pendingEvents, ev)
	m.mu.Unlock()
	if m.invalidator != nil {
		m.invalidator.Invalidate()
	}
}

func (m *Model) runUploadQueueWorker(ctx context.Context, dllPath string, openPub func(string) (steamugc.Publisher, error)) {
	pub, err := openPub(dllPath)
	if err != nil {
		msg := uilang.Pick("连接 Steamworks 失败: ", "Failed to connect to Steamworks: ") + err.Error()
		m.mu.Lock()
		remaining := m.queuedPayloads
		m.queuedPayloads = nil
		m.workerRunning = false
		m.cancelWorker = nil
		m.stopRequested = false
		now := time.Now()
		for _, p := range remaining {
			m.pendingEvents = append(m.pendingEvents, uploadEvent{
				kind:       eventJobDone,
				jobID:      p.jobID,
				folderPath: p.item.FolderPath,
				folderName: p.item.FolderName,
				status:     jobFailed,
				statusText: uilang.Pick("上传失败", "Upload failed"),
				errMsg:     msg,
				ts:         now,
			})
		}
		m.pendingEvents = append(m.pendingEvents, uploadEvent{kind: eventWorkerStopped, ts: now})
		m.mu.Unlock()
		if m.invalidator != nil {
			m.invalidator.Invalidate()
		}
		return
	}
	defer func() { _ = pub.Close() }()

	for {
		m.mu.Lock()
		if len(m.queuedPayloads) == 0 {
			m.workerRunning = false
			m.cancelWorker = nil
			m.stopRequested = false
			m.pendingEvents = append(m.pendingEvents, uploadEvent{kind: eventWorkerStopped, ts: time.Now()})
			m.mu.Unlock()
			if m.invalidator != nil {
				m.invalidator.Invalidate()
			}
			return
		}
		payload := m.queuedPayloads[0]
		m.queuedPayloads = m.queuedPayloads[1:]
		stopped := m.stopRequested || ctx.Err() != nil
		m.mu.Unlock()

		if stopped {
			m.emitUploadEvent(uploadEvent{
				kind:       eventJobDone,
				jobID:      payload.jobID,
				folderPath: payload.item.FolderPath,
				folderName: payload.item.FolderName,
				status:     jobCancelled,
				statusText: uilang.Pick("已取消", "Cancelled"),
			})
			continue
		}

		m.executeUploadJob(ctx, pub, payload)
	}
}

func (m *Model) executeUploadJob(ctx context.Context, pub steamugc.Publisher, payload *uploadJobPayload) {
	item := payload.item
	createdNew := false
	needsEULA := false
	excludedCount := 0

	emit := func(ev uploadEvent) {
		ev.jobID = payload.jobID
		ev.folderPath = item.FolderPath
		ev.folderName = item.FolderName
		if ev.excludedCount == 0 {
			ev.excludedCount = excludedCount
		}
		if createdNew && ev.newID != "" {
			ev.createdNew = true
		}
		m.emitUploadEvent(ev)
	}

	emit(uploadEvent{
		kind:       eventJobStarted,
		status:     jobUploading,
		statusText: uilang.Pick("正在准备上传内容...", "Preparing upload..."),
	})

	var pubID uint64
	var err error
	if strings.TrimSpace(item.ID) == "" {
		emit(uploadEvent{
			kind:       eventJobProgress,
			status:     jobUploading,
			statusText: uilang.Pick("正在创建新创意工坊物品...", "Creating new Workshop item..."),
		})
		var newID uint64
		var needsLegal bool
		newID, needsLegal, err = pub.CreateItem(ctx)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, context.Canceled) {
				emit(uploadEvent{
					kind:       eventJobDone,
					status:     jobCancelled,
					statusText: uilang.Pick("已取消", "Cancelled"),
				})
				return
			}
			emit(uploadEvent{
				kind:       eventJobDone,
				status:     jobFailed,
				statusText: uilang.Pick("创建失败", "Create failed"),
				errMsg:     uilang.Pick("创建失败: ", "Create failed: ") + err.Error(),
				needsEULA:  needsLegal,
			})
			return
		}
		item.ID = strconv.FormatUint(newID, 10)
		pubID = newID
		createdNew = true
		needsEULA = needsLegal
		_ = workshop.WriteWorkshopTxt(&item)
		emit(uploadEvent{
			kind:       eventJobCreatedID,
			status:     jobUploading,
			statusText: uilang.Pick("已获取 Workshop ID: ", "Assigned Workshop ID: ") + item.ID,
			newID:      item.ID,
			createdNew: true,
			needsEULA:  needsLegal,
		})
	} else {
		pubID, err = workshop.ParseSteamID(item.ID)
		if err != nil {
			emit(uploadEvent{
				kind:       eventJobDone,
				status:     jobFailed,
				statusText: uilang.Pick("上传失败", "Upload failed"),
				errMsg:     err.Error(),
			})
			return
		}
	}

	if ctx.Err() != nil {
		ev := uploadEvent{
			kind:       eventJobDone,
			status:     jobCancelled,
			statusText: uilang.Pick("已取消", "Cancelled"),
		}
		if createdNew {
			ev.newID = item.ID
		}
		emit(ev)
		return
	}

	vis := workshop.VisibilityToInt(item.Visibility)
	if item.Title == "Mod Template" {
		vis = 2
	}

	uploadDir, plan, cleanup, err := workshop.PrepareFilteredUploadDir(&item, payload.filterOpts)
	if err != nil {
		ev := uploadEvent{
			kind:       eventJobDone,
			status:     jobFailed,
			statusText: uilang.Pick("上传失败", "Upload failed"),
			errMsg:     uilang.Pick("过滤上传文件失败: ", "Failed to filter upload files: ") + err.Error(),
		}
		if createdNew {
			ev.newID = item.ID
		}
		emit(ev)
		return
	}
	defer cleanup()
	if plan != nil && len(plan.ExcludedFiles) > 0 {
		excludedCount = len(plan.ExcludedFiles)
		ev := uploadEvent{
			kind:   eventJobProgress,
			status: jobUploading,
			statusText: uilang.Pick(
				fmt.Sprintf("已过滤 %d 项残留文件，正在上传...", excludedCount),
				fmt.Sprintf("Filtered %d item(s), uploading...", excludedCount),
			),
			excludedCount: excludedCount,
		}
		if createdNew {
			ev.newID = item.ID
		}
		emit(ev)
	}

	defaultLang := "english"
	if payload.i18n != nil && strings.TrimSpace(payload.i18n.DefaultLanguage) != "" {
		defaultLang = payload.i18n.DefaultLanguage
	}
	req := steamugc.UploadRequest{
		PublishedFileID: pubID,
		Language:        defaultLang,
		Title:           item.Title,
		Description:     item.SubmitDescription(),
		Visibility:      vis,
		Tags:            item.Tags,
		ContentDir:      uploadDir,
		PreviewFile:     item.PreviewImage(),
		ChangeNote:      payload.changeNote,
	}

	res, err := pub.SubmitUpdate(ctx, req, func(p steamugc.UploadProgress) {
		ev := uploadEvent{
			kind:       eventJobProgress,
			status:     jobUploading,
			statusText: p.StatusText,
			processed:  p.Processed,
			total:      p.Total,
		}
		if createdNew {
			ev.newID = item.ID
		}
		emit(ev)
	})
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			ev := uploadEvent{
				kind:       eventJobDone,
				status:     jobCancelled,
				statusText: uilang.Pick("已取消", "Cancelled"),
				needsEULA:  needsEULA || res.NeedsLegalAgreement,
			}
			if createdNew {
				ev.newID = item.ID
			}
			emit(ev)
			return
		}
		ev := uploadEvent{
			kind:       eventJobDone,
			status:     jobFailed,
			statusText: uilang.Pick("上传失败", "Upload failed"),
			errMsg:     err.Error(),
			needsEULA:  needsEULA || res.NeedsLegalAgreement,
		}
		if createdNew {
			ev.newID = item.ID
		}
		emit(ev)
		return
	}

	finalID := strconv.FormatUint(res.PublishedFileID, 10)
	needsEULA = needsEULA || res.NeedsLegalAgreement

	extraLangs := payload.i18n.OrderedLanguages()
	for idx, lang := range extraLangs {
		if ctx.Err() != nil {
			ev := uploadEvent{
				kind:       eventJobDone,
				status:     jobCancelled,
				statusText: uilang.Pick("已取消", "Cancelled"),
				needsEULA:  needsEULA,
			}
			if createdNew {
				ev.newID = finalID
			}
			emit(ev)
			return
		}
		ev := uploadEvent{
			kind:   eventJobProgress,
			status: jobUploading,
			statusText: uilang.Pick(
				fmt.Sprintf("正在推送多语言元数据 [%s] (%d/%d)...", lang, idx+1, len(extraLangs)),
				fmt.Sprintf("Pushing localized metadata [%s] (%d/%d)...", lang, idx+1, len(extraLangs)),
			),
			processed: 100,
			total:     100,
		}
		if createdNew {
			ev.newID = finalID
		}
		emit(ev)
		loc := payload.i18n.Translations[lang]
		locTitle := loc.Title
		if strings.TrimSpace(locTitle) == "" {
			locTitle = item.Title
		}
		locDesc := item.SubmitDescription()
		if strings.TrimSpace(loc.Description) != "" {
			locDesc = item.SubmitDescriptionFor(loc.Description)
		}
		locRes, locErr := pub.SubmitUpdate(ctx, steamugc.UploadRequest{
			PublishedFileID: res.PublishedFileID,
			Language:        lang,
			MetadataOnly:    true,
			Title:           locTitle,
			Description:     locDesc,
		}, nil)
		if locErr != nil {
			if ctx.Err() != nil || errors.Is(locErr, context.Canceled) {
				ev := uploadEvent{
					kind:       eventJobDone,
					status:     jobCancelled,
					statusText: uilang.Pick("已取消", "Cancelled"),
					needsEULA:  needsEULA || locRes.NeedsLegalAgreement,
				}
				if createdNew {
					ev.newID = finalID
				}
				emit(ev)
				return
			}
			ev := uploadEvent{
				kind:       eventJobDone,
				status:     jobFailed,
				statusText: uilang.Pick("多语言推送失败", "i18n push failed"),
				errMsg: uilang.Pick(
					fmt.Sprintf("主内容已上传，但推送语言 %s 失败: %v", lang, locErr),
					fmt.Sprintf("Primary content uploaded, but pushing language %s failed: %v", lang, locErr),
				),
				needsEULA: needsEULA || locRes.NeedsLegalAgreement,
			}
			if createdNew {
				ev.newID = finalID
			}
			emit(ev)
			return
		}
		needsEULA = needsEULA || locRes.NeedsLegalAgreement
	}

	ev := uploadEvent{
		kind:       eventJobDone,
		status:     jobSucceeded,
		statusText: uilang.Pick("上传完成", "Upload complete"),
		processed:  100,
		total:      100,
		resultURL:  "https://steamcommunity.com/sharedfiles/filedetails/?id=" + finalID,
		needsEULA:  needsEULA,
	}
	if createdNew {
		ev.newID = finalID
	}
	emit(ev)
}

func (m *Model) stopUploadQueue() {
	m.mu.Lock()
	running := m.workerRunning
	m.stopRequested = true
	cancel := m.cancelWorker
	m.mu.Unlock()
	if !running {
		return
	}
	if cancel != nil {
		cancel()
	}
	m.toaster.Show(
		m.tr("已请求停止上传队列", "Stop requested"),
		m.tr("正在中止当前任务并取消排队中的其余 Mod。", "Aborting active task and cancelling remaining queued mods."),
		ui.ToastInfo,
	)
}

func (m *Model) cloneJobForRetry(old *uploadJob) *uploadJob {
	item := cloneWorkshopItem(&old.item)
	// Always prefer the latest known Workshop ID so retrying after CreateItem never creates a duplicate item.
	if live := m.findItemByPath(old.folderPath); live != nil && strings.TrimSpace(live.ID) != "" {
		item.ID = strings.TrimSpace(live.ID)
	}
	return m.newUploadJob(&item, old.changeNote, old.filterOpts, old.i18n)
}

func (m *Model) retryFailedUploads() {
	var retryJobs []*uploadJob
	kept := make([]*uploadJob, 0, len(m.uploadJobs))
	for _, j := range m.uploadJobs {
		if j.status == jobFailed || j.status == jobCancelled {
			retryJobs = append(retryJobs, m.cloneJobForRetry(j))
			continue
		}
		kept = append(kept, j)
	}
	if len(retryJobs) == 0 {
		return
	}
	m.uploadJobs = kept
	m.enqueueUploadJobs(retryJobs, len(retryJobs) > 1)
}

func (m *Model) retrySingleJob(jobID int) {
	idx := -1
	for i, j := range m.uploadJobs {
		if j.id == jobID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	old := m.uploadJobs[idx]
	if old.status != jobFailed && old.status != jobCancelled {
		return
	}
	m.uploadJobs = append(m.uploadJobs[:idx], m.uploadJobs[idx+1:]...)
	retryJob := m.cloneJobForRetry(old)
	m.enqueueUploadJobs([]*uploadJob{retryJob}, false)
}

func (m *Model) clearFinishedUploads() {
	kept := make([]*uploadJob, 0, len(m.uploadJobs))
	for _, j := range m.uploadJobs {
		if j.status == jobQueued || j.status == jobUploading {
			kept = append(kept, j)
		}
	}
	m.uploadJobs = kept
	m.rebuildQueueCache()
}

func (m *Model) openJobInEditor(folderPath string) {
	for i, it := range m.items {
		if it.FolderPath == folderPath {
			m.selectIndex(i, false)
			m.activeView = viewEditor
			return
		}
	}
}

func formatUploadBytes(b uint64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.2f GB", float64(b)/float64(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(b)/float64(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(b)/float64(1<<10))
	default:
		return fmt.Sprintf("%d B", b)
	}
}

func formatJobDuration(start, end time.Time) string {
	if start.IsZero() || end.IsZero() || end.Before(start) {
		return ""
	}
	d := end.Sub(start)
	if d < time.Second {
		return fmt.Sprintf("%d ms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1fs", d.Seconds())
}

func (m *Model) rebuildQueueCache() {
	var c queueSummaryCache
	for _, it := range m.items {
		if m.batchSelected[it.FolderPath] {
			c.selectedCount++
		}
	}
	c.selectedBadge = m.tr(
		fmt.Sprintf("已选 %d", c.selectedCount),
		fmt.Sprintf("%d selected", c.selectedCount),
	)

	c.total = len(m.uploadJobs)
	var activeFrac float32
	for _, j := range m.uploadJobs {
		switch j.status {
		case jobQueued:
			c.queued++
			j.cachedBadge = m.tr("排队中", "Queued")
			j.cachedBadgeVariant = ui.ButtonDefault
			j.cachedProgressText = ""
			j.cachedDuration = ""
		case jobUploading:
			c.uploading++
			j.cachedBadge = m.tr("上传中", "Uploading")
			j.cachedBadgeVariant = ui.ButtonInfo
			if j.total > 0 {
				f := float32(j.processed) / float32(j.total)
				if f > 1 {
					f = 1
				}
				activeFrac += f
				if j.total == 100 {
					j.cachedProgressText = fmt.Sprintf("%d%%", j.processed)
				} else {
					j.cachedProgressText = fmt.Sprintf("%s / %s", formatUploadBytes(j.processed), formatUploadBytes(j.total))
				}
			} else {
				j.cachedProgressText = ""
			}
			j.cachedDuration = ""
		case jobSucceeded:
			c.succeeded++
			c.doneCount++
			j.cachedBadge = m.tr("已完成", "Succeeded")
			j.cachedBadgeVariant = ui.ButtonSuccess
			j.cachedProgressText = "100%"
			j.cachedDuration = formatJobDuration(j.startedAt, j.finishedAt)
		case jobFailed:
			c.failed++
			c.doneCount++
			j.cachedBadge = m.tr("失败", "Failed")
			j.cachedBadgeVariant = ui.ButtonDanger
			j.cachedProgressText = ""
			j.cachedDuration = formatJobDuration(j.startedAt, j.finishedAt)
		case jobCancelled:
			c.cancelled++
			c.doneCount++
			j.cachedBadge = m.tr("已取消", "Cancelled")
			j.cachedBadgeVariant = ui.ButtonWarning
			j.cachedProgressText = ""
			j.cachedDuration = formatJobDuration(j.startedAt, j.finishedAt)
		}

		idLabel := j.workshopID
		if idLabel == "" {
			idLabel = m.tr("新建物品", "New item")
		}
		metaParts := []string{}
		if strings.TrimSpace(j.title) != "" {
			metaParts = append(metaParts, j.title)
		}
		metaParts = append(metaParts, "ID: "+idLabel)
		if j.langCount > 1 {
			metaParts = append(metaParts, m.tr(
				fmt.Sprintf("%d 种语言", j.langCount),
				fmt.Sprintf("%d languages", j.langCount),
			))
		}
		if j.excludedCount > 0 {
			metaParts = append(metaParts, m.tr(
				fmt.Sprintf("已过滤 %d 项", j.excludedCount),
				fmt.Sprintf("filtered %d", j.excludedCount),
			))
		}
		j.cachedMeta = strings.Join(metaParts, "  ·  ")
	}

	if c.total > 0 {
		c.overallFrac = (float32(c.doneCount) + activeFrac) / float32(c.total)
		if c.overallFrac > 1 {
			c.overallFrac = 1
		}
		c.summaryText = m.tr(
			fmt.Sprintf("总计 %d  ·  已完成 %d（成功 %d / 失败 %d / 取消 %d）  ·  上传中 %d  ·  排队 %d",
				c.total, c.doneCount, c.succeeded, c.failed, c.cancelled, c.uploading, c.queued),
			fmt.Sprintf("Total %d  ·  Done %d (OK %d / Failed %d / Cancelled %d)  ·  Active %d  ·  Queued %d",
				c.total, c.doneCount, c.succeeded, c.failed, c.cancelled, c.uploading, c.queued),
		)
	}

	switch {
	case c.uploading > 0 || c.queued > 0:
		c.navBadge = fmt.Sprintf("%d/%d", c.doneCount+c.uploading, c.total)
		c.navBadgeVariant = ui.ButtonInfo
		if m.uploadingFolder != "" {
			c.navStatusText = m.tr(
				fmt.Sprintf("正在上传: %s", m.uploadingFolder),
				fmt.Sprintf("Uploading: %s", m.uploadingFolder),
			)
		}
	case c.failed > 0:
		c.navBadge = m.tr(fmt.Sprintf("%d 失败", c.failed), fmt.Sprintf("%d failed", c.failed))
		c.navBadgeVariant = ui.ButtonDanger
	case c.total > 0:
		c.navBadge = fmt.Sprintf("%d/%d", c.succeeded, c.total)
		c.navBadgeVariant = ui.ButtonSuccess
	}

	m.cachedQueue = c
}
