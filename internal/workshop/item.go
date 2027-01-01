package workshop

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Item mirrors zombie.core.znet.SteamWorkshopItem.
type Item struct {
	FolderPath  string   `json:"folderPath"`
	FolderName  string   `json:"folderName"`
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	Visibility  string   `json:"visibility"`
	ModIDs      []string `json:"modIds"`
	MapFolders  []string `json:"mapFolders"`
	HasMod      bool     `json:"hasMod"`
	HasMap      bool     `json:"hasMap"`
}

func (it *Item) ContentFolder() string {
	return filepath.Join(it.FolderPath, "Contents")
}

func (it *Item) PreviewImage() string {
	return filepath.Join(it.FolderPath, "preview.png")
}

func (it *Item) WorkshopTxtPath() string {
	return filepath.Join(it.FolderPath, "workshop.txt")
}

func (it *Item) WorkshopURL() string {
	if !IsValidSteamID(it.ID) {
		return ""
	}
	return "https://steamcommunity.com/sharedfiles/filedetails/?id=" + strings.TrimSpace(it.ID)
}

// VisibilityOptions maps combo/choice indices to Steam visibility strings.
var VisibilityOptions = []string{"public", "friendsOnly", "private", "unlisted"}

func VisibilityToInt(v string) int {
	switch v {
	case "public":
		return 0
	case "friendsOnly":
		return 1
	case "private":
		return 2
	case "unlisted":
		return 3
	default:
		return 0
	}
}

func IntToVisibility(i int) string {
	switch i {
	case 0:
		return "public"
	case 1:
		return "friendsOnly"
	case 2:
		return "private"
	case 3:
		return "unlisted"
	default:
		return "public"
	}
}

// NormalizeVisibility validates a visibility string (case-insensitive) and returns the canonical form.
func NormalizeVisibility(v string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "public", "0":
		return "public", nil
	case "friendsonly", "friends", "1":
		return "friendsOnly", nil
	case "private", "2":
		return "private", nil
	case "unlisted", "3":
		return "unlisted", nil
	default:
		return "", fmt.Errorf("invalid visibility %q (want public, friendsOnly, private, or unlisted)", v)
	}
}

// IsValidSteamID matches SteamUtils.isValidSteamID semantics for Workshop PublishedFileId.
func IsValidSteamID(id string) bool {
	id = strings.TrimSpace(id)
	if id == "" {
		return false
	}
	for i := 0; i < len(id); i++ {
		if id[i] < '0' || id[i] > '9' {
			return false
		}
	}
	v, err := strconv.ParseUint(id, 10, 64)
	return err == nil && v > 0
}

// ParseSteamID parses a validated Workshop PublishedFileId.
func ParseSteamID(id string) (uint64, error) {
	id = strings.TrimSpace(id)
	if !IsValidSteamID(id) {
		return 0, fmt.Errorf("invalid Steam Workshop ID %q", id)
	}
	return strconv.ParseUint(id, 10, 64)
}

// ReadWorkshopTxt parses <folder>\workshop.txt identically to SteamWorkshopItem.readWorkshopTxt().
// A missing workshop.txt is tolerated and yields an Item with default visibility "public".
func ReadWorkshopTxt(folder string) (*Item, error) {
	abs, err := filepath.Abs(folder)
	if err != nil {
		abs = folder
	}
	item := &Item{
		FolderPath: abs,
		FolderName: filepath.Base(abs),
		Visibility: "public",
	}

	txtPath := item.WorkshopTxtPath()
	f, err := os.Open(txtPath)
	if err != nil {
		if os.IsNotExist(err) {
			return item, nil
		}
		return nil, err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	// Allow very long single-line descriptions.
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var descLines []string
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		// Strip UTF-8 BOM if present on the first line.
		line = strings.TrimPrefix(line, "\uFEFF")
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		switch {
		case strings.HasPrefix(line, "id="):
			id := strings.TrimSpace(strings.TrimPrefix(line, "id="))
			if IsValidSteamID(id) {
				item.ID = id
			} else {
				item.ID = ""
			}
		case strings.HasPrefix(line, "description="):
			descLines = append(descLines, strings.TrimPrefix(line, "description="))
		case strings.HasPrefix(line, "tags="):
			raw := strings.TrimPrefix(line, "tags=")
			for _, t := range strings.Split(raw, ";") {
				t = strings.TrimSpace(t)
				if t != "" {
					item.Tags = append(item.Tags, t)
				}
			}
		case strings.HasPrefix(line, "title="):
			item.Title = strings.TrimPrefix(line, "title=")
		case strings.HasPrefix(line, "visibility="):
			v := strings.TrimSpace(strings.TrimPrefix(line, "visibility="))
			if norm, err := NormalizeVisibility(v); err == nil {
				item.Visibility = norm
			} else {
				item.Visibility = v
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	item.Description = strings.Join(descLines, "\n")
	return item, nil
}

// WriteWorkshopTxt writes <folder>\workshop.txt identically to SteamWorkshopItem.writeWorkshopTxt().
func WriteWorkshopTxt(item *Item) error {
	if item == nil {
		return fmt.Errorf("nil workshop item")
	}
	if err := os.MkdirAll(item.FolderPath, 0o755); err != nil {
		return err
	}

	var b strings.Builder
	b.WriteString("version=1\n")
	id := strings.TrimSpace(item.ID)
	if !IsValidSteamID(id) {
		id = ""
	}
	b.WriteString("id=" + id + "\n")
	b.WriteString("title=" + item.Title + "\n")

	desc := strings.ReplaceAll(item.Description, "\r\n", "\n")
	desc = strings.ReplaceAll(desc, "\r", "\n")
	for _, line := range strings.Split(desc, "\n") {
		b.WriteString("description=" + line + "\n")
	}

	var cleanTags []string
	for _, t := range item.Tags {
		t = strings.TrimSpace(t)
		if t != "" {
			cleanTags = append(cleanTags, t)
		}
	}
	b.WriteString("tags=" + strings.Join(cleanTags, ";") + "\n")

	vis := item.Visibility
	if vis == "" {
		vis = "public"
	}
	b.WriteString("visibility=" + vis + "\n")

	return os.WriteFile(item.WorkshopTxtPath(), []byte(b.String()), 0o644)
}

// SubmitDescription matches SteamWorkshopItem.getSubmitDescription()
// and expands @include("relative/file.txt") directives when FolderPath is set.
func (it *Item) SubmitDescription() string {
	return it.SubmitDescriptionFor(it.Description)
}

// SubmitDescriptionFor expands @include() directives on rawDesc (when FolderPath is set)
// and appends Workshop ID / Mod ID / Map Folder metadata identically to SteamWorkshopItem.
func (it *Item) SubmitDescriptionFor(rawDesc string) string {
	s := rawDesc
	if it.FolderPath != "" {
		s = ExpandDescriptionIncludes(s, it.FolderPath)
	}
	if s != "" {
		s += "\n\n"
	}
	id := it.ID
	if id == "" {
		id = "<pending>"
	}
	s += "Workshop ID: " + id
	for _, modID := range it.ModIDs {
		s += "\nMod ID: " + modID
	}
	for _, mapFolder := range it.MapFolders {
		s += "\nMap Folder: " + mapFolder
	}
	return s
}

// ScanWorkshopDir lists subdirectories under workshopDir (skipping dot-directories)
// and reads each mod's workshop.txt.
func ScanWorkshopDir(workshopDir string) ([]*Item, error) {
	if err := os.MkdirAll(workshopDir, 0o755); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(workshopDir)
	if err != nil {
		return nil, err
	}
	items := make([]*Item, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(workshopDir, name)
		it, err := ReadWorkshopTxt(full)
		if err != nil {
			it = &Item{
				FolderPath: full,
				FolderName: name,
				Visibility: "public",
			}
		}
		items = append(items, it)
	}
	sort.Slice(items, func(i, j int) bool {
		return strings.ToLower(items[i].FolderName) < strings.ToLower(items[j].FolderName)
	})
	return items, nil
}
