package steamugc

import (
	"context"
	"sync"
)

// FakePublisher is an in-memory Publisher used in CLI and GUI tests.
type FakePublisher struct {
	mu             sync.Mutex
	NextCreatedID  uint64
	CreateLegal    bool
	CreateErr      error
	SubmitErr      error
	SubmitLegal    bool
	CreateCalls    int
	SubmittedReqs  []UploadRequest
	Closed         bool
	ProgressEvents []UploadProgress
}

func (f *FakePublisher) CreateItem(ctx context.Context) (uint64, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.CreateCalls++
	if f.CreateErr != nil {
		return 0, false, f.CreateErr
	}
	id := f.NextCreatedID
	if id == 0 {
		id = 9990001112
	}
	return id, f.CreateLegal, nil
}

func (f *FakePublisher) SubmitUpdate(ctx context.Context, req UploadRequest, onProgress func(UploadProgress)) (UploadResult, error) {
	f.mu.Lock()
	f.SubmittedReqs = append(f.SubmittedReqs, req)
	events := f.ProgressEvents
	err := f.SubmitErr
	legal := f.SubmitLegal
	f.mu.Unlock()

	if onProgress != nil {
		if len(events) > 0 {
			for _, ev := range events {
				onProgress(ev)
			}
		} else {
			onProgress(UploadProgress{Status: UpdateStatusUploadingContent, StatusText: UpdateStatusName(UpdateStatusUploadingContent), Processed: 50, Total: 100})
			onProgress(UploadProgress{Status: UpdateStatusCommittingChanges, StatusText: UpdateStatusName(UpdateStatusCommittingChanges), Processed: 100, Total: 100})
		}
	}
	if err != nil {
		return UploadResult{}, err
	}
	return UploadResult{
		PublishedFileID:     req.PublishedFileID,
		NeedsLegalAgreement: legal,
	}, nil
}

func (f *FakePublisher) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Closed = true
	return nil
}
