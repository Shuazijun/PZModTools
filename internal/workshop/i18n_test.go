package workshop

import (
	"slices"
	"testing"
)

func TestNormalizeSteamLanguage(t *testing.T) {
	if len(SteamLanguages) != 31 {
		t.Fatalf("len(SteamLanguages) = %d, want 31", len(SteamLanguages))
	}
	cases := map[string]string{
		"english":  "english",
		"EN":       "english",
		"zh":       "schinese",
		"zh-CN":    "schinese",
		"zh_cn":    "schinese",
		"schinese": "schinese",
		"zh-TW":    "tchinese",
		"tchinese": "tchinese",
		"ja":       "japanese",
		"jp":       "japanese",
		"korean":   "koreana",
		"ko":       "koreana",
		"kr":       "koreana",
		"koreana":  "koreana",
		"es-419":   "latam",
		"nl":       "dutch",
		"pt-br":    "brazilian",
		"ru":       "russian",
	}
	for in, want := range cases {
		got, err := NormalizeSteamLanguage(in)
		if err != nil || got != want {
			t.Errorf("NormalizeSteamLanguage(%q) = (%q, %v), want (%q, nil)", in, got, err, want)
		}
	}
	if _, err := NormalizeSteamLanguage("klingon"); err == nil {
		t.Errorf("expected error for unsupported language")
	}
}

func TestReadWriteWorkshopI18n(t *testing.T) {
	dir := t.TempDir()

	// Missing file -> defaults.
	data, exists, err := ReadWorkshopI18n(dir)
	if err != nil || exists || data.DefaultLanguage != "english" || len(data.Translations) != 0 {
		t.Fatalf("unexpected missing read: data=%+v exists=%v err=%v", data, exists, err)
	}

	// Write translations with aliases and CRLF normalization.
	in := &WorkshopI18n{
		DefaultLanguage: "en",
		Translations: map[string]LocalizedText{
			"zh-CN": {Title: "中文标题", Description: "第一行\r\n第二行"},
			"ja":    {Title: "日本語", Description: "説明"},
			"fr":    {Title: "   ", Description: "   "}, // dropped as empty
		},
	}
	if err := WriteWorkshopI18n(dir, in); err != nil {
		t.Fatal(err)
	}

	got, exists, err := ReadWorkshopI18n(dir)
	if err != nil || !exists {
		t.Fatalf("expected existing file, got exists=%v err=%v", exists, err)
	}
	if got.DefaultLanguage != "english" {
		t.Fatalf("DefaultLanguage = %q, want english", got.DefaultLanguage)
	}
	wantOrder := []string{"japanese", "schinese"}
	if !slices.Equal(got.OrderedLanguages(), wantOrder) {
		t.Fatalf("OrderedLanguages() = %v, want %v", got.OrderedLanguages(), wantOrder)
	}
	if got.Translations["schinese"].Description != "第一行\n第二行" {
		t.Fatalf("unexpected normalized desc: %q", got.Translations["schinese"].Description)
	}

	// Resetting to default English with no translations deletes the file.
	if err := WriteWorkshopI18n(dir, NewWorkshopI18n()); err != nil {
		t.Fatal(err)
	}
	_, exists, err = ReadWorkshopI18n(dir)
	if err != nil || exists {
		t.Fatalf("expected deleted file, got exists=%v err=%v", exists, err)
	}
}
