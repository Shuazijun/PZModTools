package workshop

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"pzmodtools/internal/uilang"
)

// IgnoreFileName is the ignore file name compatible with ZBetterWorkshopUpload.
const IgnoreFileName = ".workshopignore"

// EnvExcludePatterns allows extra semicolon-separated exclude patterns via environment variable.
const EnvExcludePatterns = "PZ_EXCLUDE_PATTERNS"

// DefaultExcludePatterns mirrors ZBetterWorkshopUpload defaults and also excludes .workshopignore.
var DefaultExcludePatterns = []string{
	IgnoreFileName,
	".DS_Store",
	".git*",
	".gradle",
	".idea",
	".vscode",
	"*.log",
	"*.tmp",
	"*.swp",
	"Thumbs.db",
	"tmp",
}

// SampleWorkshopIgnore is a ready-to-use .workshopignore template for the GUI editor.
const SampleWorkshopIgnore = `# 每行一条规则，支持 * / ? / ** 通配符、目录规则（末尾加 /）和 ! 反选
# 工具默认已自动排除: .workshopignore、.DS_Store、.git*、.gradle、.idea、.vscode、*.log、*.tmp、*.swp、Thumbs.db、tmp

# 常见开发/构建残留
*.bak
*.orig
*.zip
*.psd
*.aseprite
__pycache__/
node_modules/

# 文档或本地笔记
docs/
TODO.md
README.md

// 反选示例（保留某个必须上传的文件）
# !important.log
`

// SampleWorkshopIgnoreEN is the English .workshopignore template for the GUI editor.
const SampleWorkshopIgnoreEN = `# One rule per line; supports * / ? / ** globs, trailing / for directories, and ! negations
# Excluded by default: .workshopignore, .DS_Store, .git*, .gradle, .idea, .vscode, *.log, *.tmp, *.swp, Thumbs.db, tmp

# Common dev/build clutter
*.bak
*.orig
*.zip
*.psd
*.aseprite
__pycache__/
node_modules/

# Docs or local notes
docs/
TODO.md
README.md

# Negation example (keep a required file)
# !important.log
`

// SampleWorkshopIgnoreFor returns the localized .workshopignore template for lang.
func SampleWorkshopIgnoreFor(lang uilang.Lang) string {
	if lang == uilang.EN {
		return SampleWorkshopIgnoreEN
	}
	return SampleWorkshopIgnore
}

// FilterOptions controls automatic exclusion of development/junk files under Contents/.
type FilterOptions struct {
	Disabled      bool     `json:"disabled,omitempty"`
	SkipDefaults  bool     `json:"skipDefaults,omitempty"`
	ExtraPatterns []string `json:"extraPatterns,omitempty"`
}

// DefaultFilterOptions returns enabled filtering with defaults plus optional PZ_EXCLUDE_PATTERNS.
func DefaultFilterOptions() FilterOptions {
	opts := FilterOptions{}
	if raw := strings.TrimSpace(os.Getenv(EnvExcludePatterns)); raw != "" {
		for _, p := range strings.Split(raw, ";") {
			p = strings.TrimSpace(p)
			if p != "" {
				opts.ExtraPatterns = append(opts.ExtraPatterns, p)
			}
		}
	}
	return opts
}

// FilterPlan summarizes the result of applying ContentFilter to an item's Contents/ directory.
type FilterPlan struct {
	Enabled        bool     `json:"enabled"`
	IncludedFiles  []string `json:"includedFiles"`
	ExcludedFiles  []string `json:"excludedFiles"`
	IgnoreFiles    []string `json:"ignoreFiles"`
	ActivePatterns []string `json:"activePatterns"`
}

type ignoreRule struct {
	baseDir  string // slash-separated path relative to Contents/ ("" for root/global/default)
	raw      string
	negate   bool
	dirOnly  bool
	anchored bool
	regex    *regexp.Regexp
}

// ContentFilter evaluates ignore rules against slash-separated paths relative to Contents/.
type ContentFilter struct {
	enabled        bool
	rules          []ignoreRule
	ignoreFiles    []string
	activePatterns []string
}

// NewContentFilter builds a ContentFilter by loading rules in priority order:
// defaults -> <WorkshopDir>\.workshopignore -> <ModFolder>\.workshopignore -> ExtraPatterns
// -> nested .workshopignore files under Contents/ (sorted by depth ascending).
// Later matching rules override earlier ones (last match wins for ! negation).
func NewContentFilter(item *Item, opts FilterOptions) (*ContentFilter, error) {
	cf := &ContentFilter{
		enabled:        !opts.Disabled,
		ignoreFiles:    []string{},
		activePatterns: []string{},
	}
	if opts.Disabled {
		return cf, nil
	}

	if !opts.SkipDefaults {
		for _, pat := range DefaultExcludePatterns {
			cf.addPattern("", pat)
		}
	}

	if item != nil && strings.TrimSpace(item.FolderPath) != "" {
		modAbs, err := filepath.Abs(item.FolderPath)
		if err != nil {
			modAbs = item.FolderPath
		}
		// Global <WorkshopDir>\.workshopignore (parent directory of mod folder).
		parentDir := filepath.Dir(modAbs)
		if parentDir != modAbs {
			globalIgnore := filepath.Join(parentDir, IgnoreFileName)
			if err := cf.loadIgnoreFile(globalIgnore, ""); err != nil {
				return nil, err
			}
		}
		// Mod root <ModFolder>\.workshopignore.
		modIgnore := filepath.Join(modAbs, IgnoreFileName)
		if err := cf.loadIgnoreFile(modIgnore, ""); err != nil {
			return nil, err
		}
	}

	for _, pat := range opts.ExtraPatterns {
		cf.addPattern("", pat)
	}

	// Discover nested .workshopignore files under Contents/ sorted by depth ascending.
	if item != nil && strings.TrimSpace(item.FolderPath) != "" {
		contentDir := item.ContentFolder()
		if dirExists(contentDir) {
			type nestedFile struct {
				fullPath string
				baseRel  string
				depth    int
			}
			var nested []nestedFile
			_ = filepath.WalkDir(contentDir, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				if d.IsDir() {
					return nil
				}
				if !strings.EqualFold(d.Name(), IgnoreFileName) {
					return nil
				}
				relDir, relErr := filepath.Rel(contentDir, filepath.Dir(path))
				if relErr != nil {
					return nil
				}
				baseRel := filepath.ToSlash(relDir)
				if baseRel == "." {
					baseRel = ""
				}
				depth := 0
				if baseRel != "" {
					depth = strings.Count(baseRel, "/") + 1
				}
				nested = append(nested, nestedFile{
					fullPath: path,
					baseRel:  baseRel,
					depth:    depth,
				})
				return nil
			})
			sort.Slice(nested, func(i, j int) bool {
				if nested[i].depth != nested[j].depth {
					return nested[i].depth < nested[j].depth
				}
				return nested[i].fullPath < nested[j].fullPath
			})
			for _, nf := range nested {
				if nf.baseRel != "" && !cf.ShouldInclude(nf.baseRel, true) {
					continue
				}
				if err := cf.loadIgnoreFile(nf.fullPath, nf.baseRel); err != nil {
					return nil, err
				}
			}
		}
	}

	return cf, nil
}

// Enabled reports whether filtering is active.
func (cf *ContentFilter) Enabled() bool {
	return cf != nil && cf.enabled
}

// IgnoreFiles returns absolute paths of all loaded .workshopignore files.
func (cf *ContentFilter) IgnoreFiles() []string {
	if cf == nil {
		return []string{}
	}
	return append([]string(nil), cf.ignoreFiles...)
}

// ActivePatterns returns all loaded non-comment rule strings in evaluation order.
func (cf *ContentFilter) ActivePatterns() []string {
	if cf == nil {
		return []string{}
	}
	return append([]string(nil), cf.activePatterns...)
}

func (cf *ContentFilter) loadIgnoreFile(path, baseDir string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	cf.ignoreFiles = append(cf.ignoreFiles, path)
	text := strings.TrimPrefix(string(data), "\uFEFF")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	for _, line := range strings.Split(text, "\n") {
		cf.addPattern(baseDir, line)
	}
	return nil
}

func (cf *ContentFilter) addPattern(baseDir, rawLine string) {
	line := strings.TrimSpace(rawLine)
	if line == "" || strings.HasPrefix(line, "#") {
		return
	}
	r, ok := compileIgnoreRule(baseDir, line)
	if !ok {
		return
	}
	cf.rules = append(cf.rules, r)
	cf.activePatterns = append(cf.activePatterns, line)
}

func compileIgnoreRule(baseDir, raw string) (ignoreRule, bool) {
	pat := raw
	negate := false
	if strings.HasPrefix(pat, "!") {
		negate = true
		pat = strings.TrimSpace(pat[1:])
	} else if strings.HasPrefix(pat, `\#`) || strings.HasPrefix(pat, `\!`) {
		pat = pat[1:]
	}
	if pat == "" {
		return ignoreRule{}, false
	}

	pat = strings.ReplaceAll(pat, "\\", "/")
	dirOnly := false
	if strings.HasSuffix(pat, "/") {
		dirOnly = true
		pat = strings.TrimRight(pat, "/")
	}
	if pat == "" {
		return ignoreRule{}, false
	}

	anchored := false
	if strings.HasPrefix(pat, "/") {
		anchored = true
		pat = strings.TrimLeft(pat, "/")
	} else if strings.Contains(pat, "/") {
		anchored = true
	}
	if pat == "" {
		return ignoreRule{}, false
	}

	re, err := globToRegexp(pat, anchored)
	if err != nil {
		return ignoreRule{}, false
	}

	base := strings.Trim(strings.ReplaceAll(baseDir, "\\", "/"), "/")
	return ignoreRule{
		baseDir:  base,
		raw:      raw,
		negate:   negate,
		dirOnly:  dirOnly,
		anchored: anchored,
		regex:    re,
	}, true
}

func globToRegexp(pat string, anchored bool) (*regexp.Regexp, error) {
	var b strings.Builder
	if runtime.GOOS == "windows" {
		b.WriteString("(?i)")
	}
	if anchored {
		b.WriteString("^")
	} else {
		b.WriteString("(?:^|/)")
	}

	for i := 0; i < len(pat); i++ {
		c := pat[i]
		switch c {
		case '*':
			if i+1 < len(pat) && pat[i+1] == '*' {
				i++
				if i+1 < len(pat) && pat[i+1] == '/' {
					i++
					b.WriteString("(?:.*/)?")
				} else {
					b.WriteString(".*")
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}

func normalizeRelSlash(relSlash string) string {
	s := strings.ReplaceAll(relSlash, "\\", "/")
	s = strings.Trim(s, "/")
	if s == "." {
		return ""
	}
	return s
}

func relativeToBase(relSlash, baseDir string) (string, bool) {
	if baseDir == "" {
		return relSlash, true
	}
	if strings.EqualFold(relSlash, baseDir) && runtime.GOOS == "windows" {
		return "", false
	}
	if relSlash == baseDir {
		return "", false
	}
	prefix := baseDir + "/"
	if runtime.GOOS == "windows" {
		if len(relSlash) > len(prefix) && strings.EqualFold(relSlash[:len(prefix)], prefix) {
			return relSlash[len(prefix):], true
		}
		return "", false
	}
	if strings.HasPrefix(relSlash, prefix) {
		return relSlash[len(prefix):], true
	}
	return "", false
}

func (r ignoreRule) matchesSingle(localRel string, isDir bool) bool {
	if r.dirOnly && !isDir {
		return false
	}
	return r.regex.MatchString(localRel)
}

func (r ignoreRule) matchesOrAncestor(localRel string, isDir bool) bool {
	if r.matchesSingle(localRel, isDir) {
		return true
	}
	if r.negate {
		return false
	}
	// Check proper ancestor directories against this exclusion rule.
	idx := strings.IndexByte(localRel, '/')
	for idx >= 0 {
		anc := localRel[:idx]
		if r.matchesSingle(anc, true) {
			return true
		}
		next := strings.IndexByte(localRel[idx+1:], '/')
		if next < 0 {
			break
		}
		idx += 1 + next
	}
	return false
}

// ShouldInclude reports whether relSlash (relative to Contents/) should be kept.
func (cf *ContentFilter) ShouldInclude(relSlash string, isDir bool) bool {
	if cf == nil || !cf.enabled {
		return true
	}
	rel := normalizeRelSlash(relSlash)
	if rel == "" {
		return true
	}
	excluded := false
	for _, r := range cf.rules {
		localRel, ok := relativeToBase(rel, r.baseDir)
		if !ok {
			continue
		}
		if r.negate {
			if r.matchesSingle(localRel, isDir) {
				excluded = false
			}
		} else {
			if r.matchesOrAncestor(localRel, isDir) {
				excluded = true
			}
		}
	}
	return !excluded
}

// HasNegationUnder reports whether any negation rule could re-include a descendant of dirRelSlash.
func (cf *ContentFilter) HasNegationUnder(dirRelSlash string) bool {
	if cf == nil || !cf.enabled {
		return false
	}
	dirRel := normalizeRelSlash(dirRelSlash)
	if dirRel == "" {
		return false
	}

	// Find the index of the last exclusion rule matching dirRel (or an ancestor).
	lastExclIdx := -1
	for i, r := range cf.rules {
		if r.negate {
			continue
		}
		localRel, ok := relativeToBase(dirRel, r.baseDir)
		if !ok {
			continue
		}
		if r.matchesOrAncestor(localRel, true) {
			lastExclIdx = i
		}
	}
	if lastExclIdx < 0 {
		return false
	}

	for i := lastExclIdx + 1; i < len(cf.rules); i++ {
		if cf.rules[i].negate {
			return true
		}
	}
	return false
}

// ScanContents walks contentDir and returns included/excluded paths relative to contentDir.
func (cf *ContentFilter) ScanContents(contentDir string) (*FilterPlan, error) {
	plan := &FilterPlan{
		Enabled:        cf != nil && cf.enabled,
		IncludedFiles:  []string{},
		ExcludedFiles:  []string{},
		IgnoreFiles:    []string{},
		ActivePatterns: []string{},
	}
	if cf != nil {
		plan.IgnoreFiles = append(plan.IgnoreFiles, cf.ignoreFiles...)
		plan.ActivePatterns = append(plan.ActivePatterns, cf.activePatterns...)
	}

	info, err := os.Stat(contentDir)
	if err != nil {
		return plan, err
	}
	if !info.IsDir() {
		return plan, fmt.Errorf("%s is not a directory", contentDir)
	}

	cf.scanDir(contentDir, "", &plan.IncludedFiles, &plan.ExcludedFiles)

	sort.Strings(plan.IncludedFiles)
	sort.Strings(plan.ExcludedFiles)
	return plan, nil
}

// scanDir recursively partitions contentDir into included/excluded relative slash paths.
// Returns true if at least one file under relDir was included. When an excluded directory
// ends up containing zero included files (even after checking later negation rules),
// it is collapsed into a single "relDir/" entry.
func (cf *ContentFilter) scanDir(contentDir, relDir string, included, excluded *[]string) bool {
	absDir := contentDir
	if relDir != "" {
		absDir = filepath.Join(contentDir, filepath.FromSlash(relDir))
	}
	entries, err := os.ReadDir(absDir)
	if err != nil {
		return false
	}

	anyIncluded := false
	for _, e := range entries {
		name := e.Name()
		slashRel := name
		if relDir != "" {
			slashRel = relDir + "/" + name
		}
		if e.IsDir() {
			if cf != nil && cf.enabled && !cf.ShouldInclude(slashRel, true) {
				if !cf.HasNegationUnder(slashRel) {
					*excluded = append(*excluded, slashRel+"/")
					continue
				}
				var subExcluded []string
				subIncluded := cf.scanDir(contentDir, slashRel, included, &subExcluded)
				if subIncluded {
					anyIncluded = true
					*excluded = append(*excluded, subExcluded...)
				} else {
					*excluded = append(*excluded, slashRel+"/")
				}
				continue
			}
			if cf.scanDir(contentDir, slashRel, included, excluded) {
				anyIncluded = true
			}
			continue
		}

		if cf != nil && cf.enabled && !cf.ShouldInclude(slashRel, false) {
			*excluded = append(*excluded, slashRel)
			continue
		}
		*included = append(*included, slashRel)
		anyIncluded = true
	}
	return anyIncluded
}

// PrepareFilteredUploadDir builds a temporary staging directory containing only included files
// when filtering is enabled and at least one file/directory is excluded.
// If filtering is disabled or nothing is excluded, it returns item.ContentFolder() directly
// with a no-op cleanup function (zero copy). The original Contents/ directory is never modified.
func PrepareFilteredUploadDir(item *Item, opts FilterOptions) (string, *FilterPlan, func(), error) {
	noop := func() {}
	if item == nil {
		return "", nil, noop, fmt.Errorf("nil workshop item")
	}
	contentDir := item.ContentFolder()
	cf, err := NewContentFilter(item, opts)
	if err != nil {
		return "", nil, noop, err
	}
	plan, err := cf.ScanContents(contentDir)
	if err != nil {
		return "", plan, noop, err
	}
	if !plan.Enabled || len(plan.ExcludedFiles) == 0 {
		return contentDir, plan, noop, nil
	}

	stageDir, err := os.MkdirTemp("", "pzmodtools-upload-*")
	if err != nil {
		return "", plan, noop, fmt.Errorf("create temp upload dir: %w", err)
	}
	cleanup := func() {
		_ = os.RemoveAll(stageDir)
	}

	for _, relSlash := range plan.IncludedFiles {
		src := filepath.Join(contentDir, filepath.FromSlash(relSlash))
		dst := filepath.Join(stageDir, filepath.FromSlash(relSlash))
		if err := copyFilePreserveMode(src, dst); err != nil {
			cleanup()
			return "", plan, noop, fmt.Errorf("stage %s: %w", relSlash, err)
		}
	}
	return stageDir, plan, cleanup, nil
}

func copyFilePreserveMode(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	mode := info.Mode().Perm()
	if mode == 0 {
		mode = 0o644
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// ReadModWorkshopIgnore reads <modFolder>\.workshopignore.
// Returns ("", false, nil) if the file does not exist.
func ReadModWorkshopIgnore(modFolder string) (string, bool, error) {
	if strings.TrimSpace(modFolder) == "" {
		return "", false, nil
	}
	p := filepath.Join(modFolder, IgnoreFileName)
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return "", false, nil
		}
		return "", false, err
	}
	text := strings.TrimPrefix(string(data), "\uFEFF")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	return text, true, nil
}

// WriteModWorkshopIgnore writes <modFolder>\.workshopignore with normalized LF newlines.
// If trimmed content is empty, the file is removed if present.
func WriteModWorkshopIgnore(modFolder, content string) error {
	if strings.TrimSpace(modFolder) == "" {
		return fmt.Errorf("empty mod folder path")
	}
	p := filepath.Join(modFolder, IgnoreFileName)
	text := strings.ReplaceAll(content, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	if strings.TrimSpace(text) == "" {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return os.WriteFile(p, []byte(text), 0o644)
}

var includeDirectiveRE = regexp.MustCompile(`^@include\(\s*["']([^"']+)["']\s*\)$`)

// ExpandDescriptionIncludes expands @include("relative/file.txt") lines relative to modFolder.
// Absolute paths, parent traversal (..), and missing/unreadable files are safely left unchanged.
func ExpandDescriptionIncludes(desc, modFolder string) string {
	if desc == "" || strings.TrimSpace(modFolder) == "" || !strings.Contains(desc, "@include(") {
		return desc
	}
	absMod, err := filepath.Abs(modFolder)
	if err != nil {
		return desc
	}

	normalized := strings.ReplaceAll(desc, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	lines := strings.Split(normalized, "\n")
	out := make([]string, 0, len(lines))

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		m := includeDirectiveRE.FindStringSubmatch(trimmed)
		if len(m) != 2 {
			out = append(out, line)
			continue
		}
		relRaw := strings.TrimSpace(m[1])
		if isUnsafeIncludePath(relRaw) {
			out = append(out, line)
			continue
		}
		target := filepath.Join(absMod, filepath.FromSlash(strings.ReplaceAll(relRaw, "\\", "/")))
		absTarget, err := filepath.Abs(target)
		if err != nil {
			out = append(out, line)
			continue
		}
		relCheck, err := filepath.Rel(absMod, absTarget)
		if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(os.PathSeparator)) {
			out = append(out, line)
			continue
		}
		info, err := os.Stat(absTarget)
		if err != nil || info.IsDir() {
			out = append(out, line)
			continue
		}
		data, err := os.ReadFile(absTarget)
		if err != nil {
			out = append(out, line)
			continue
		}
		inc := strings.TrimPrefix(string(data), "\uFEFF")
		inc = strings.ReplaceAll(inc, "\r\n", "\n")
		inc = strings.ReplaceAll(inc, "\r", "\n")
		inc = strings.TrimSuffix(inc, "\n")
		out = append(out, inc)
	}
	return strings.Join(out, "\n")
}

func isUnsafeIncludePath(p string) bool {
	if p == "" {
		return true
	}
	if filepath.IsAbs(p) || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "\\") {
		return true
	}
	if len(p) >= 2 && p[1] == ':' {
		return true
	}
	slash := strings.ReplaceAll(p, "\\", "/")
	for _, seg := range strings.Split(slash, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}
