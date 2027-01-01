package workshop

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const AppID = uint32(108600)

// DefaultAllowedTags mirrors Project Zomboid Build 42's media/WorkshopTags.txt.
var DefaultAllowedTags = []string{
	"Build 40",
	"Build 41",
	"Build 42",
	"Animals",
	"Audio",
	"Balance",
	"Building",
	"Clothing/Armor",
	"Farming",
	"Food",
	"Framework",
	"Hardmode",
	"Interface",
	"Items",
	"Language/Translation",
	"Literature",
	"Map",
	"Military",
	"Misc",
	"Models",
	"Multiplayer",
	"Pop Culture",
	"Realistic",
	"Silly/Fun",
	"Skills",
	"Textures",
	"Traits",
	"Vehicles",
	"QoL",
	"WIP",
	"Weapons",
}

// DefaultWorkshopDir returns %USERPROFILE%\Zomboid\Workshop (or ~/Zomboid/Workshop).
func DefaultWorkshopDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(".", "Workshop")
	}
	return filepath.Join(home, "Zomboid", "Workshop")
}

// DetectGameDir tries to locate the Project Zomboid installation directory.
func DetectGameDir() string {
	if env := strings.TrimSpace(os.Getenv("PZ_GAME_DIR")); env != "" && dirExists(env) {
		return env
	}

	candidates := []string{
		`C:\Program Files (x86)\Steam\steamapps\common\ProjectZomboid`,
		`C:\Program Files\Steam\steamapps\common\ProjectZomboid`,
		`D:\SteamLibrary\steamapps\common\ProjectZomboid`,
		`E:\SteamLibrary\steamapps\common\ProjectZomboid`,
		`F:\SteamLibrary\steamapps\common\ProjectZomboid`,
	}
	for _, c := range candidates {
		if dirExists(c) {
			return c
		}
	}

	vdfCandidates := []string{
		`C:\Program Files (x86)\Steam\steamapps\libraryfolders.vdf`,
		`C:\Program Files\Steam\steamapps\libraryfolders.vdf`,
	}
	for _, vdf := range vdfCandidates {
		for _, lib := range parseSteamLibraryPaths(vdf) {
			p := filepath.Join(lib, "steamapps", "common", "ProjectZomboid")
			if dirExists(p) {
				return p
			}
		}
	}
	return ""
}

// DetectSteamDLL returns the first existing steam_api64.dll candidate path.
func DetectSteamDLL(explicit, gameDir string) string {
	if p := strings.TrimSpace(explicit); p != "" && fileExists(p) {
		return p
	}
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), "steam_api64.dll")
		if fileExists(p) {
			return p
		}
	}
	if gameDir != "" {
		p := filepath.Join(gameDir, "steam_api64.dll")
		if fileExists(p) {
			return p
		}
	}
	if detected := DetectGameDir(); detected != "" {
		p := filepath.Join(detected, "steam_api64.dll")
		if fileExists(p) {
			return p
		}
	}
	return ""
}

// DetectSteamWorkshopDir locates <SteamLibrary>\steamapps\workshop for Project Zomboid (AppID 108600).
func DetectSteamWorkshopDir(gameDir string) string {
	if env := strings.TrimSpace(os.Getenv("PZ_STEAM_WORKSHOP_DIR")); env != "" && dirExists(env) {
		return env
	}
	hasWorkshopData := func(wsDir string) bool {
		if wsDir == "" {
			return false
		}
		if dirExists(filepath.Join(wsDir, "content", "108600")) {
			return true
		}
		return fileExists(filepath.Join(wsDir, "appworkshop_108600.acf"))
	}

	if gameDir != "" {
		derived := filepath.Join(filepath.Dir(filepath.Dir(gameDir)), "workshop")
		if hasWorkshopData(derived) {
			return derived
		}
	}

	candidates := []string{
		`C:\Program Files (x86)\Steam\steamapps\workshop`,
		`C:\Program Files\Steam\steamapps\workshop`,
		`D:\SteamLibrary\steamapps\workshop`,
		`E:\SteamLibrary\steamapps\workshop`,
		`F:\SteamLibrary\steamapps\workshop`,
	}
	for _, c := range candidates {
		if hasWorkshopData(c) {
			return c
		}
	}

	vdfCandidates := []string{
		`C:\Program Files (x86)\Steam\steamapps\libraryfolders.vdf`,
		`C:\Program Files\Steam\steamapps\libraryfolders.vdf`,
	}
	for _, vdf := range vdfCandidates {
		for _, lib := range parseSteamLibraryPaths(vdf) {
			p := filepath.Join(lib, "steamapps", "workshop")
			if hasWorkshopData(p) {
				return p
			}
		}
	}
	return ""
}

// LoadAllowedTags reads <gameDir>\media\WorkshopTags.txt or falls back to DefaultAllowedTags.
func LoadAllowedTags(gameDir string) []string {
	if gameDir != "" {
		path := filepath.Join(gameDir, "media", "WorkshopTags.txt")
		if tags, err := readTagsFile(path); err == nil && len(tags) > 0 {
			return tags
		}
	}
	out := make([]string, len(DefaultAllowedTags))
	copy(out, DefaultAllowedTags)
	return out
}

func readTagsFile(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var tags []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line != "" {
			tags = append(tags, line)
		}
	}
	return tags, sc.Err()
}

var vdfPathRe = regexp.MustCompile(`"path"\s+"([^"]+)"`)

func parseSteamLibraryPaths(vdfPath string) []string {
	data, err := os.ReadFile(vdfPath)
	if err != nil {
		return nil
	}
	matches := vdfPathRe.FindAllStringSubmatch(string(data), -1)
	paths := make([]string, 0, len(matches))
	for _, m := range matches {
		p := strings.ReplaceAll(m[1], `\\`, `\`)
		if p != "" {
			paths = append(paths, p)
		}
	}
	return paths
}

func dirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}
