package workshop

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ScaffoldOptions defines parameters for creating a new Build 42 Workshop mod skeleton.
type ScaffoldOptions struct {
	WorkshopDir    string
	FolderName     string
	ModID          string
	Title          string
	Author         string
	Description    string
	VersionMin     string
	Tags           []string
	Visibility     string
	PreviewSrcPath string
}

// ScaffoldNewMod creates a standard Build 42 Project Zomboid Workshop mod directory
// that passes SteamWorkshopItem.validateContents() out of the box.
func ScaffoldNewMod(opts ScaffoldOptions) (*Item, error) {
	workshopDir := strings.TrimSpace(opts.WorkshopDir)
	if workshopDir == "" {
		workshopDir = DefaultWorkshopDir()
	}
	folderName := strings.TrimSpace(opts.FolderName)
	if folderName == "" {
		return nil, fmt.Errorf("folder name is required")
	}
	if strings.ContainsAny(folderName, `/\:*?"<>|`) {
		return nil, fmt.Errorf("folder name %q contains invalid characters", folderName)
	}
	modID := strings.TrimSpace(opts.ModID)
	if modID == "" {
		modID = folderName
	}
	if strings.ContainsAny(modID, `/\:*?"<>|`) {
		return nil, fmt.Errorf("mod ID %q contains invalid characters", modID)
	}
	title := strings.TrimSpace(opts.Title)
	if title == "" {
		title = folderName
	}
	versionMin := strings.TrimSpace(opts.VersionMin)
	if versionMin == "" {
		versionMin = "42.0.0"
	}
	visibility := strings.TrimSpace(opts.Visibility)
	if visibility == "" {
		visibility = "private"
	}
	normVis, err := NormalizeVisibility(visibility)
	if err != nil {
		return nil, err
	}
	tags := opts.Tags
	if len(tags) == 0 {
		tags = []string{"Build 42"}
	}

	rootDir := filepath.Join(workshopDir, folderName)
	if _, err := os.Stat(rootDir); err == nil {
		return nil, fmt.Errorf("mod folder already exists: %s", rootDir)
	}

	modRoot := filepath.Join(rootDir, "Contents", "mods", modID)
	dirs := []string{
		filepath.Join(modRoot, "42", "media", "lua", "client"),
		filepath.Join(modRoot, "42", "media", "lua", "server"),
		filepath.Join(modRoot, "42", "media", "lua", "shared"),
		filepath.Join(modRoot, "common"),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}

	var modInfo strings.Builder
	modInfo.WriteString("name=" + title + "\n")
	modInfo.WriteString("id=" + modID + "\n")
	modInfo.WriteString("description=" + strings.ReplaceAll(opts.Description, "\n", " ") + "\n")
	modInfo.WriteString("modversion=1.0.0\n")
	modInfo.WriteString("versionMin=" + versionMin + "\n")
	if author := strings.TrimSpace(opts.Author); author != "" {
		modInfo.WriteString("author=" + author + "\n")
	}
	modInfo.WriteString("tags=" + strings.Join(tags, ";") + "\n")
	if err := os.WriteFile(filepath.Join(modRoot, "42", "mod.info"), []byte(modInfo.String()), 0o644); err != nil {
		return nil, err
	}

	item := &Item{
		FolderPath:  rootDir,
		FolderName:  folderName,
		ID:          "",
		Title:       title,
		Description: opts.Description,
		Tags:        tags,
		Visibility:  normVis,
	}
	if err := WriteWorkshopTxt(item); err != nil {
		return nil, err
	}

	if src := strings.TrimSpace(opts.PreviewSrcPath); src != "" {
		if err := ConvertToPreview(src, item.PreviewImage()); err != nil {
			return nil, err
		}
	} else {
		if err := GenerateDefaultPreview(item.PreviewImage(), title); err != nil {
			return nil, err
		}
	}

	_ = Validate(item)
	return item, nil
}
