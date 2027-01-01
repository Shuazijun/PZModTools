package uilang

import "testing"

func TestNormalize(t *testing.T) {
	cases := map[string]struct {
		want Lang
		ok   bool
	}{
		"zh":       {ZH, true},
		"ZH-CN":    {ZH, true},
		"zh_cn":    {ZH, true},
		"zh-TW":    {ZH, true},
		"schinese": {ZH, true},
		"en":       {EN, true},
		"en_US":    {EN, true},
		"en-GB":    {EN, true},
		"english":  {EN, true},
		"fr":       {"", false},
		"":         {"", false},
	}
	for in, tc := range cases {
		got, ok := Normalize(in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("Normalize(%q) = (%q, %v), want (%q, %v)", in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestSetCurrentPick(t *testing.T) {
	orig := Current()
	t.Cleanup(func() { Set(orig) })

	Set(ZH)
	if !IsZH() || IsEN() || Pick("中文", "English") != "中文" {
		t.Fatalf("expected ZH behavior")
	}
	Set(EN)
	if !IsEN() || IsZH() || Pick("中文", "English") != "English" {
		t.Fatalf("expected EN behavior")
	}
	if PickFor(ZH, "甲", "A") != "甲" || PickFor(EN, "甲", "A") != "A" {
		t.Fatalf("PickFor mismatch")
	}
}

func TestDetectEnvOverride(t *testing.T) {
	t.Setenv("PZMODTOOLS_LANG", "en")
	if got := Detect(); got != EN {
		t.Fatalf("Detect() = %q, want en", got)
	}
	t.Setenv("PZMODTOOLS_LANG", "zh-CN")
	if got := Detect(); got != ZH {
		t.Fatalf("Detect() = %q, want zh", got)
	}

	// Clear PZMODTOOLS_LANG and verify POSIX LANG fallback only when no saved preference exists.
	t.Setenv("PZMODTOOLS_LANG", "")
	if _, hasPref := LoadPreference(); !hasPref {
		t.Setenv("LC_ALL", "")
		t.Setenv("LC_MESSAGES", "")
		t.Setenv("LANG", "zh_CN.UTF-8")
		if got := Detect(); got != ZH {
			t.Fatalf("Detect() with LANG=zh_CN.UTF-8 = %q, want zh", got)
		}
		t.Setenv("LANG", "en_US.UTF-8")
		if got := Detect(); got != EN {
			t.Fatalf("Detect() with LANG=en_US.UTF-8 = %q, want en", got)
		}
	}
}
