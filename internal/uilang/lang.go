package uilang

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
)

// Lang identifies the UI/CLI display language.
type Lang string

const (
	ZH Lang = "zh"
	EN Lang = "en"
)

const (
	langZH uint32 = 0
	langEN uint32 = 1
)

// Default is ZH so unit tests remain deterministic across OS locales until main.go calls Detect().
var active atomic.Uint32

// Set updates the process-wide UI/CLI language.
func Set(l Lang) {
	if l == EN {
		active.Store(langEN)
		return
	}
	active.Store(langZH)
}

// Current returns the active process-wide UI/CLI language.
func Current() Lang {
	if active.Load() == langEN {
		return EN
	}
	return ZH
}

// IsEN reports whether the active language is English.
func IsEN() bool {
	return active.Load() == langEN
}

// IsZH reports whether the active language is Chinese.
func IsZH() bool {
	return active.Load() == langZH
}

// Pick returns en when Current() is English, otherwise zh.
func Pick(zh, en string) string {
	if active.Load() == langEN {
		return en
	}
	return zh
}

// PickFor returns en when l is English, otherwise zh.
func PickFor(l Lang, zh, en string) string {
	if l == EN {
		return en
	}
	return zh
}

// Normalize parses a user-supplied language identifier into ZH or EN.
func Normalize(raw string) (Lang, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, "_", "-")
	switch s {
	case "zh", "zh-cn", "zh-tw", "zh-hk", "zh-sg", "cn", "schinese", "tchinese", "chinese":
		return ZH, true
	case "en", "en-us", "en-gb", "en-au", "en-ca", "english":
		return EN, true
	default:
		if strings.HasPrefix(s, "zh-") || strings.HasPrefix(s, "zh.") {
			return ZH, true
		}
		if strings.HasPrefix(s, "en-") || strings.HasPrefix(s, "en.") {
			return EN, true
		}
		return "", false
	}
}

// Detect determines the preferred UI/CLI language from env, saved preference,
// POSIX locale vars, and OS UI language.
func Detect() Lang {
	if env := os.Getenv("PZMODTOOLS_LANG"); strings.TrimSpace(env) != "" {
		if l, ok := Normalize(env); ok {
			return l
		}
	}
	if l, ok := LoadPreference(); ok {
		return l
	}
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		v := strings.TrimSpace(os.Getenv(k))
		if v == "" {
			continue
		}
		lv := strings.ToLower(v)
		if strings.HasPrefix(lv, "zh") {
			return ZH
		}
		if strings.HasPrefix(lv, "en") {
			return EN
		}
	}
	return detectOSLang()
}

func preferencePath() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil || base == "" {
		return "", err
	}
	return filepath.Join(base, "PZModTools", "ui_lang.txt"), nil
}

// SavePreference persists the user's GUI language choice (best effort).
func SavePreference(l Lang) error {
	p, err := preferencePath()
	if err != nil || p == "" {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	val := string(ZH)
	if l == EN {
		val = string(EN)
	}
	return os.WriteFile(p, []byte(val+"\n"), 0o644)
}

// LoadPreference reads the persisted GUI language choice, if present and valid.
func LoadPreference() (Lang, bool) {
	p, err := preferencePath()
	if err != nil || p == "" {
		return "", false
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return "", false
	}
	return Normalize(string(data))
}
