package workshop

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"pzmodtools/internal/uilang"
)

// I18nFileName stores optional multi-language Steam Workshop titles/descriptions
// alongside workshop.txt (outside Contents/, never uploaded as mod files).
const I18nFileName = "workshop_i18n.json"

// SteamLanguage represents an official Steam API language code and display label.
type SteamLanguage struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

// SteamLanguages lists all 31 official Steam full-platform supported API language codes.
var SteamLanguages = []SteamLanguage{
	{Code: "english", Label: "English (英语)"},
	{Code: "schinese", Label: "简体中文 (schinese)"},
	{Code: "tchinese", Label: "繁體中文 (tchinese)"},
	{Code: "japanese", Label: "日本語 (japanese)"},
	{Code: "koreana", Label: "한국어 (koreana)"},
	{Code: "russian", Label: "Русский (russian)"},
	{Code: "german", Label: "Deutsch (german)"},
	{Code: "french", Label: "Français (french)"},
	{Code: "spanish", Label: "Español - Spain (spanish)"},
	{Code: "latam", Label: "Español - LatAm (latam)"},
	{Code: "brazilian", Label: "Português - Brasil (brazilian)"},
	{Code: "portuguese", Label: "Português (portuguese)"},
	{Code: "polish", Label: "Polski (polish)"},
	{Code: "italian", Label: "Italiano (italian)"},
	{Code: "turkish", Label: "Türkçe (turkish)"},
	{Code: "ukrainian", Label: "Українська (ukrainian)"},
	{Code: "thai", Label: "ไทย (thai)"},
	{Code: "vietnamese", Label: "Tiếng Việt (vietnamese)"},
	{Code: "arabic", Label: "العربية (arabic)"},
	{Code: "bulgarian", Label: "Български (bulgarian)"},
	{Code: "czech", Label: "Čeština (czech)"},
	{Code: "danish", Label: "Dansk (danish)"},
	{Code: "dutch", Label: "Nederlands (dutch)"},
	{Code: "finnish", Label: "Suomi (finnish)"},
	{Code: "greek", Label: "Ελληνικά (greek)"},
	{Code: "hungarian", Label: "Magyar (hungarian)"},
	{Code: "indonesian", Label: "Bahasa Indonesia (indonesian)"},
	{Code: "malay", Label: "Bahasa Melayu (malay)"},
	{Code: "norwegian", Label: "Norsk (norwegian)"},
	{Code: "romanian", Label: "Română (romanian)"},
	{Code: "swedish", Label: "Svenska (swedish)"},
}

var steamLangAliases = map[string]string{
	"en":     "english",
	"zh":     "schinese",
	"zh-cn":  "schinese",
	"zh_cn":  "schinese",
	"cn":     "schinese",
	"zh-tw":  "tchinese",
	"zh_tw":  "tchinese",
	"zh-hk":  "tchinese",
	"tw":     "tchinese",
	"ja":     "japanese",
	"jp":     "japanese",
	"korean": "koreana",
	"ko":     "koreana",
	"kr":     "koreana",
	"ru":     "russian",
	"de":     "german",
	"fr":     "french",
	"es":     "spanish",
	"es-419": "latam",
	"pt-br":  "brazilian",
	"pt_br":  "brazilian",
	"pt":     "portuguese",
	"pl":     "polish",
	"it":     "italian",
	"tr":     "turkish",
	"uk":     "ukrainian",
	"ua":     "ukrainian",
	"th":     "thai",
	"vi":     "vietnamese",
	"vn":     "vietnamese",
	"ar":     "arabic",
	"bg":     "bulgarian",
	"cs":     "czech",
	"da":     "danish",
	"nl":     "dutch",
	"fi":     "finnish",
	"el":     "greek",
	"hu":     "hungarian",
	"id":     "indonesian",
	"ms":     "malay",
	"no":     "norwegian",
	"ro":     "romanian",
	"sv":     "swedish",
}

// SteamLanguageCodes returns the ordered list of official Steam API language codes.
func SteamLanguageCodes() []string {
	out := make([]string, len(SteamLanguages))
	for i, l := range SteamLanguages {
		out[i] = l.Code
	}
	return out
}

// SteamLanguageLabel returns the human-readable label for a Steam API language code.
func SteamLanguageLabel(code string) string {
	norm := strings.ToLower(strings.TrimSpace(code))
	if norm == "english" {
		return uilang.Pick("English (英语)", "English")
	}
	for _, l := range SteamLanguages {
		if l.Code == norm {
			return l.Label
		}
	}
	return code
}

// NormalizeSteamLanguage validates and normalizes a Steam API language code or common alias.
func NormalizeSteamLanguage(code string) (string, error) {
	norm := strings.ToLower(strings.TrimSpace(code))
	if norm == "" {
		return "", fmt.Errorf("empty Steam language code")
	}
	if mapped, ok := steamLangAliases[norm]; ok {
		return mapped, nil
	}
	for _, l := range SteamLanguages {
		if l.Code == norm {
			return l.Code, nil
		}
	}
	return "", fmt.Errorf("unsupported Steam language code %q (supported: %s)", code, strings.Join(SteamLanguageCodes(), ", "))
}

// LocalizedText stores a localized Workshop title and description.
type LocalizedText struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

// WorkshopI18n stores the default language for workshop.txt plus extra localized translations.
type WorkshopI18n struct {
	DefaultLanguage string                   `json:"defaultLanguage"`
	Translations    map[string]LocalizedText `json:"translations"`
}

// NewWorkshopI18n returns an initialized WorkshopI18n defaulting to "english".
func NewWorkshopI18n() *WorkshopI18n {
	return &WorkshopI18n{
		DefaultLanguage: "english",
		Translations:    map[string]LocalizedText{},
	}
}

// WorkshopI18nPath returns <modFolder>\workshop_i18n.json.
func WorkshopI18nPath(modFolder string) string {
	return filepath.Join(modFolder, I18nFileName)
}

// ReadWorkshopI18n loads <modFolder>\workshop_i18n.json.
// When the file does not exist, it returns default ("english", empty map), false, nil.
func ReadWorkshopI18n(modFolder string) (*WorkshopI18n, bool, error) {
	if strings.TrimSpace(modFolder) == "" {
		return NewWorkshopI18n(), false, nil
	}
	data, err := os.ReadFile(WorkshopI18nPath(modFolder))
	if err != nil {
		if os.IsNotExist(err) {
			return NewWorkshopI18n(), false, nil
		}
		return nil, false, err
	}
	raw := strings.TrimPrefix(string(data), "\uFEFF")
	var parsed WorkshopI18n
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil, true, fmt.Errorf("parse %s: %w", I18nFileName, err)
	}
	cleaned, err := normalizeWorkshopI18n(&parsed)
	if err != nil {
		return nil, true, err
	}
	return cleaned, true, nil
}

// WriteWorkshopI18n validates and writes <modFolder>\workshop_i18n.json.
// If DefaultLanguage is empty/"english" and there are no non-empty translations,
// the file is deleted if present to keep clean single-language mods uncluttered.
func WriteWorkshopI18n(modFolder string, data *WorkshopI18n) error {
	if strings.TrimSpace(modFolder) == "" {
		return fmt.Errorf("empty mod folder path")
	}
	p := WorkshopI18nPath(modFolder)
	if data == nil {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	cleaned, err := normalizeWorkshopI18n(data)
	if err != nil {
		return err
	}
	if cleaned.DefaultLanguage == "english" && len(cleaned.Translations) == 0 {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	raw, err := json.MarshalIndent(cleaned, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return os.WriteFile(p, raw, 0o644)
}

func normalizeWorkshopI18n(in *WorkshopI18n) (*WorkshopI18n, error) {
	out := NewWorkshopI18n()
	if in == nil {
		return out, nil
	}
	if strings.TrimSpace(in.DefaultLanguage) != "" {
		norm, err := NormalizeSteamLanguage(in.DefaultLanguage)
		if err != nil {
			return nil, fmt.Errorf("defaultLanguage: %w", err)
		}
		out.DefaultLanguage = norm
	}
	for k, v := range in.Translations {
		norm, err := NormalizeSteamLanguage(k)
		if err != nil {
			return nil, fmt.Errorf("translations[%q]: %w", k, err)
		}
		title := strings.TrimSpace(v.Title)
		desc := strings.ReplaceAll(v.Description, "\r\n", "\n")
		desc = strings.ReplaceAll(desc, "\r", "\n")
		if title == "" && strings.TrimSpace(desc) == "" {
			continue
		}
		out.Translations[norm] = LocalizedText{
			Title:       v.Title,
			Description: desc,
		}
	}
	return out, nil
}

// OrderedLanguages returns sorted extra translation language codes excluding DefaultLanguage.
func (w *WorkshopI18n) OrderedLanguages() []string {
	if w == nil || len(w.Translations) == 0 {
		return []string{}
	}
	def := w.DefaultLanguage
	if def == "" {
		def = "english"
	}
	var out []string
	for code, txt := range w.Translations {
		if code == def {
			continue
		}
		if strings.TrimSpace(txt.Title) == "" && strings.TrimSpace(txt.Description) == "" {
			continue
		}
		out = append(out, code)
	}
	sort.Strings(out)
	return out
}

// Clone returns a deep copy suitable for passing into background goroutines.
func (w *WorkshopI18n) Clone() *WorkshopI18n {
	out := NewWorkshopI18n()
	if w == nil {
		return out
	}
	if strings.TrimSpace(w.DefaultLanguage) != "" {
		out.DefaultLanguage = w.DefaultLanguage
	}
	for k, v := range w.Translations {
		out.Translations[k] = v
	}
	return out
}
