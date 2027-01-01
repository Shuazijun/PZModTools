//go:build windows

package steamugc

import (
	"testing"
	"unsafe"
)

func TestSteamworksStructLayouts(t *testing.T) {
	var cr createItemResult
	if unsafe.Sizeof(cr) != 24 {
		t.Fatalf("createItemResult size = %d, want 24", unsafe.Sizeof(cr))
	}
	if unsafe.Offsetof(cr.Result) != 0 || unsafe.Offsetof(cr.PublishedFileID) != 8 || unsafe.Offsetof(cr.NeedsLegalAgreement) != 16 {
		t.Fatalf("createItemResult offsets unexpected: Result=%d ID=%d Legal=%d",
			unsafe.Offsetof(cr.Result), unsafe.Offsetof(cr.PublishedFileID), unsafe.Offsetof(cr.NeedsLegalAgreement))
	}

	var sr submitItemUpdateResult
	if unsafe.Sizeof(sr) != 16 {
		t.Fatalf("submitItemUpdateResult size = %d, want 16", unsafe.Sizeof(sr))
	}
	if unsafe.Offsetof(sr.Result) != 0 || unsafe.Offsetof(sr.NeedsLegalAgreement) != 4 || unsafe.Offsetof(sr.PublishedFileID) != 8 {
		t.Fatalf("submitItemUpdateResult offsets unexpected: Result=%d Legal=%d ID=%d",
			unsafe.Offsetof(sr.Result), unsafe.Offsetof(sr.NeedsLegalAgreement), unsafe.Offsetof(sr.PublishedFileID))
	}

	var sa steamParamStringArray
	if unsafe.Sizeof(sa) != 16 {
		t.Fatalf("steamParamStringArray size = %d, want 16", unsafe.Sizeof(sa))
	}
	if unsafe.Offsetof(sa.Strings) != 0 || unsafe.Offsetof(sa.NumStrings) != 8 {
		t.Fatalf("steamParamStringArray offsets unexpected: Strings=%d NumStrings=%d",
			unsafe.Offsetof(sa.Strings), unsafe.Offsetof(sa.NumStrings))
	}
}
