package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"pzmodtools/internal/steamugc"
	"pzmodtools/internal/workshop"
)

const (
	serverName      = "pzmodtools"
	serverVersion   = "1.0.0"
	defaultProtocol = "2024-11-05"
)

// Server implements a pure-Go MCP stdio server (JSON-RPC 2.0) exposing all PZModTools operations.
type Server struct {
	WorkshopDir      string
	GameDir          string
	SteamDLL         string
	SteamWorkshopDir string
	OnlineFetcher    workshop.OnlineFetcher
	OpenPublisher    func(dllPath string) (steamugc.Publisher, error)
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type toolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type toolCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type toolCallResult struct {
	Content []contentItem `json:"content"`
	IsError bool          `json:"isError"`
}

type contentItem struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// ServeStdio runs the MCP server over os.Stdin / os.Stdout.
func (s *Server) ServeStdio() error {
	return s.Serve(os.Stdin, os.Stdout)
}

// Serve processes newline-delimited JSON-RPC 2.0 messages until EOF.
func (s *Server) Serve(r io.Reader, w io.Writer) error {
	if s.OpenPublisher == nil {
		s.OpenPublisher = steamugc.OpenIsolatedClient
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(w)

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = enc.Encode(rpcResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &rpcError{Code: -32700, Message: "parse error: " + err.Error()},
			})
			continue
		}

		// Notifications carry no id and expect no response.
		if len(req.ID) == 0 || string(req.ID) == "null" {
			if strings.HasPrefix(req.Method, "notifications/") {
				continue
			}
			continue
		}

		resp := s.handleRequest(req)
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	return sc.Err()
}

func (s *Server) handleRequest(req rpcRequest) rpcResponse {
	switch req.Method {
	case "initialize":
		proto := defaultProtocol
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if err := json.Unmarshal(req.Params, &params); err == nil && params.ProtocolVersion != "" {
			proto = params.ProtocolVersion
		}
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": proto,
				"capabilities": map[string]any{
					"tools": map[string]any{},
				},
				"serverInfo": map[string]any{
					"name":    serverName,
					"version": serverVersion,
				},
			},
		}

	case "ping":
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}

	case "tools/list":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"tools": toolDefinitions(),
			},
		}

	case "tools/call":
		var params toolCallParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: "invalid params: " + err.Error()},
			}
		}
		res := s.callTool(params.Name, params.Arguments)
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: res}

	default:
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: "method not found: " + req.Method},
		}
	}
}

func toolDefinitions() []toolDef {
	return []toolDef{
		{
			Name:        "pz_workshop_list",
			Description: "List all Project Zomboid mods under the Workshop directory with their Workshop ID, title, visibility, tags, Mod IDs, and validation status.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workshop_dir": map[string]any{"type": "string", "description": "Optional Workshop root directory override."},
				},
			},
		},
		{
			Name:        "pz_workshop_info",
			Description: "Inspect full metadata, preview info, submitDescription preview, Workshop URL, SteamDLL path, and validation report for a single mod.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"folder"},
				"properties": map[string]any{
					"folder":       map[string]any{"type": "string", "description": "Mod folder name under Workshop dir, or an absolute path."},
					"workshop_dir": map[string]any{"type": "string", "description": "Optional Workshop root directory override."},
					"game_dir":     map[string]any{"type": "string", "description": "Optional Project Zomboid installation directory override."},
					"no_filter":    map[string]any{"type": "boolean", "description": "Disable automatic content filtering (defaults and .workshopignore)."},
					"exclude":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Extra exclude glob patterns relative to Contents/."},
				},
			},
		},
		{
			Name:        "pz_workshop_new",
			Description: "Scaffold a new Build 42 Project Zomboid Workshop mod directory that passes SteamWorkshopItem validation (workshop.txt, 512x512 preview.png, 42/mod.info, common/, media/lua/{client,server,shared}/).",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"folder"},
				"properties": map[string]any{
					"folder":       map[string]any{"type": "string", "description": "Folder name to create inside Workshop dir."},
					"mod_id":       map[string]any{"type": "string", "description": "mod.info id= field (defaults to folder)."},
					"title":        map[string]any{"type": "string", "description": "Workshop display title (defaults to folder)."},
					"author":       map[string]any{"type": "string", "description": "Optional author name."},
					"description":  map[string]any{"type": "string", "description": "Optional multi-line mod description."},
					"version_min":  map[string]any{"type": "string", "description": "Minimum PZ version (default 42.0.0)."},
					"tags":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Workshop tags (defaults to ['Build 42'])."},
					"visibility":   map[string]any{"type": "string", "enum": []string{"public", "friendsOnly", "private", "unlisted"}, "description": "Visibility (default private)."},
					"preview_src":  map[string]any{"type": "string", "description": "Optional PNG/JPEG path to center-crop and resize to 512x512 preview.png."},
					"workshop_dir": map[string]any{"type": "string", "description": "Optional Workshop root directory override."},
				},
			},
		},
		{
			Name:        "pz_workshop_set",
			Description: "Update workshop.txt fields (title, description, visibility, tags, tags_add, tags_remove, id) for an existing mod.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"folder"},
				"properties": map[string]any{
					"folder":           map[string]any{"type": "string", "description": "Mod folder name or absolute path."},
					"title":            map[string]any{"type": "string"},
					"description":      map[string]any{"type": "string"},
					"visibility":       map[string]any{"type": "string", "enum": []string{"public", "friendsOnly", "private", "unlisted"}},
					"tags":             map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Replace all tags."},
					"tags_add":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Append tags if missing."},
					"tags_remove":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Remove matching tags."},
					"id":               map[string]any{"type": "string", "description": "Steam Workshop ID (digits only or empty string)."},
					"workshop_ignore":  map[string]any{"type": "string", "description": "Optional content to write to <mod>/.workshopignore (empty string deletes the file)."},
					"default_language": map[string]any{"type": "string", "description": "Default Steam API language code for workshop.txt (e.g. english, schinese)."},
					"translations":     map[string]any{"type": "object", "description": "Map of Steam API language code to {title, description} stored in workshop_i18n.json."},
					"remove_languages": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Language codes to remove from workshop_i18n.json."},
					"workshop_dir":     map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "pz_workshop_preview",
			Description: "Generate a default 512x512 preview.png or convert a PNG/JPEG image into a validated 512x512 preview.png.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"folder"},
				"properties": map[string]any{
					"folder":       map[string]any{"type": "string"},
					"generate":     map[string]any{"type": "boolean", "description": "Generate default 512x512 PNG preview."},
					"from_path":    map[string]any{"type": "string", "description": "Source PNG/JPEG path to convert to 512x512 PNG."},
					"workshop_dir": map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "pz_workshop_validate",
			Description: "Run exact SteamWorkshopItem.validateContents() rules on a mod folder and return any issues.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"folder"},
				"properties": map[string]any{
					"folder":       map[string]any{"type": "string"},
					"workshop_dir": map[string]any{"type": "string"},
					"no_filter":    map[string]any{"type": "boolean", "description": "Disable automatic content filtering (defaults and .workshopignore)."},
					"exclude":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Extra exclude glob patterns relative to Contents/."},
				},
			},
		},
		{
			Name:        "pz_workshop_publish",
			Description: "Validate and publish or update a mod on Steam Workshop without launching Project Zomboid. Set dry_run=true to preview without connecting to Steam.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"folder"},
				"properties": map[string]any{
					"folder":            map[string]any{"type": "string"},
					"changelog":         map[string]any{"type": "string", "description": "Workshop update change note."},
					"create_if_missing": map[string]any{"type": "boolean", "description": "Create a new Workshop item and save its ID to workshop.txt if id= is empty."},
					"dry_run":           map[string]any{"type": "boolean", "description": "Validate and return submission payload without calling Steam."},
					"no_filter":         map[string]any{"type": "boolean", "description": "Disable automatic content filtering (defaults and .workshopignore)."},
					"exclude":           map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Extra exclude glob patterns relative to Contents/."},
					"skip_i18n":         map[string]any{"type": "boolean", "description": "Skip extra languages in workshop_i18n.json and publish only the default language."},
					"i18n_only":         map[string]any{"type": "boolean", "description": "Push only localized titles/descriptions without re-uploading Contents/ or preview.png."},
					"workshop_dir":      map[string]any{"type": "string"},
					"game_dir":          map[string]any{"type": "string"},
					"steam_dll":         map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "pz_workshop_tags",
			Description: "List allowed Project Zomboid Steam Workshop tags (from media/WorkshopTags.txt or built-in B42 list).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"game_dir": map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "pz_workshop_sync",
			Description: "Compare local Workshop staging folders against Steam Workshop online metadata (GetPublishedFileDetails) and local subscribed Steam cache (SHA-256 file diff).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"folder":             map[string]any{"type": "string", "description": "Optional single mod folder name or absolute path. Omit to check all mods."},
					"workshop_dir":       map[string]any{"type": "string"},
					"game_dir":           map[string]any{"type": "string"},
					"steam_workshop_dir": map[string]any{"type": "string", "description": "Optional Steam workshop cache directory override."},
					"offline":            map[string]any{"type": "boolean", "description": "Skip Steam Web API and compare only against local Steam cache."},
					"no_filter":          map[string]any{"type": "boolean", "description": "Disable automatic content filtering when hashing local Contents/."},
					"exclude":            map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Extra exclude glob patterns relative to Contents/."},
				},
			},
		},
	}
}

func (s *Server) wsDir(override string) string {
	if strings.TrimSpace(override) != "" {
		return override
	}
	if strings.TrimSpace(s.WorkshopDir) != "" {
		return s.WorkshopDir
	}
	return workshop.DefaultWorkshopDir()
}

func (s *Server) gameDir(override string) string {
	if strings.TrimSpace(override) != "" {
		return override
	}
	if strings.TrimSpace(s.GameDir) != "" {
		return s.GameDir
	}
	return workshop.DetectGameDir()
}

func (s *Server) resolveFolder(wsOverride, folder string) string {
	if filepath.IsAbs(folder) {
		return folder
	}
	return filepath.Join(s.wsDir(wsOverride), folder)
}

func jsonResult(v any, isErr bool) toolCallResult {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		raw = []byte(fmt.Sprintf(`{"error":%q}`, err.Error()))
		isErr = true
	}
	return toolCallResult{
		Content: []contentItem{{Type: "text", Text: string(raw)}},
		IsError: isErr,
	}
}

func errResult(msg string) toolCallResult {
	return jsonResult(map[string]any{"ok": false, "error": msg}, true)
}

func (s *Server) callTool(name string, rawArgs json.RawMessage) toolCallResult {
	if len(rawArgs) == 0 {
		rawArgs = []byte("{}")
	}
	switch name {
	case "pz_workshop_list":
		var a struct {
			WorkshopDir string `json:"workshop_dir"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return errResult("invalid arguments: " + err.Error())
		}
		ws := s.wsDir(a.WorkshopDir)
		items, err := workshop.ScanWorkshopDir(ws)
		if err != nil {
			return errResult(err.Error())
		}
		type entry struct {
			Folder     string   `json:"folder"`
			FolderPath string   `json:"folderPath"`
			ID         string   `json:"id"`
			Title      string   `json:"title"`
			Visibility string   `json:"visibility"`
			Tags       []string `json:"tags"`
			Valid      bool     `json:"valid"`
			Issues     int      `json:"issues"`
			ModIDs     []string `json:"modIds"`
			MapFolders []string `json:"mapFolders"`
		}
		out := make([]entry, 0, len(items))
		for _, it := range items {
			rep := workshop.Validate(it)
			out = append(out, entry{
				Folder:     it.FolderName,
				FolderPath: it.FolderPath,
				ID:         it.ID,
				Title:      it.Title,
				Visibility: it.Visibility,
				Tags:       nonNil(it.Tags),
				Valid:      rep.Valid(),
				Issues:     len(rep.Issues),
				ModIDs:     nonNil(rep.ModIDs),
				MapFolders: nonNil(rep.MapFolders),
			})
		}
		return jsonResult(map[string]any{"ok": true, "workshopDir": ws, "count": len(out), "items": out}, false)

	case "pz_workshop_info":
		var a struct {
			Folder      string   `json:"folder"`
			WorkshopDir string   `json:"workshop_dir"`
			GameDir     string   `json:"game_dir"`
			NoFilter    bool     `json:"no_filter"`
			Exclude     []string `json:"exclude"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil || strings.TrimSpace(a.Folder) == "" {
			return errResult("folder is required")
		}
		folder := s.resolveFolder(a.WorkshopDir, a.Folder)
		it, err := workshop.ReadWorkshopTxt(folder)
		if err != nil {
			return errResult(err.Error())
		}
		if _, err := os.Stat(it.FolderPath); err != nil {
			return errResult("folder not found: " + it.FolderPath)
		}
		filterOpts := buildFilterOptions(a.NoFilter, a.Exclude)
		rep := workshop.ValidateWithFilter(it, filterOpts)
		filterPlan := scanFilterPlan(it, filterOpts)
		i18n, _, _ := workshop.ReadWorkshopI18n(it.FolderPath)
		if i18n == nil {
			i18n = workshop.NewWorkshopI18n()
		}
		dll := workshop.DetectSteamDLL(s.SteamDLL, s.gameDir(a.GameDir))
		return jsonResult(map[string]any{
			"ok":                true,
			"folder":            it.FolderName,
			"folderPath":        it.FolderPath,
			"id":                it.ID,
			"title":             it.Title,
			"description":       it.Description,
			"visibility":        it.Visibility,
			"tags":              nonNil(it.Tags),
			"modIds":            nonNil(rep.ModIDs),
			"mapFolders":        nonNil(rep.MapFolders),
			"previewWidth":      rep.PreviewWidth,
			"previewHeight":     rep.PreviewHeight,
			"previewBytes":      rep.PreviewBytes,
			"valid":             rep.Valid(),
			"issues":            rep.Issues,
			"submitDescription": it.SubmitDescription(),
			"workshopUrl":       it.WorkshopURL(),
			"steamDll":          dll,
			"filterEnabled":     filterPlan.Enabled,
			"includedFileCount": len(filterPlan.IncludedFiles),
			"excludedFileCount": len(filterPlan.ExcludedFiles),
			"excludedFiles":     nonNil(filterPlan.ExcludedFiles),
			"ignoreFiles":       nonNil(filterPlan.IgnoreFiles),
			"defaultLanguage":   i18n.DefaultLanguage,
			"translations":      i18n.Translations,
		}, false)

	case "pz_workshop_new":
		var a struct {
			Folder      string   `json:"folder"`
			ModID       string   `json:"mod_id"`
			Title       string   `json:"title"`
			Author      string   `json:"author"`
			Description string   `json:"description"`
			VersionMin  string   `json:"version_min"`
			Tags        []string `json:"tags"`
			Visibility  string   `json:"visibility"`
			PreviewSrc  string   `json:"preview_src"`
			WorkshopDir string   `json:"workshop_dir"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil || strings.TrimSpace(a.Folder) == "" {
			return errResult("folder is required")
		}
		it, err := workshop.ScaffoldNewMod(workshop.ScaffoldOptions{
			WorkshopDir:    s.wsDir(a.WorkshopDir),
			FolderName:     a.Folder,
			ModID:          a.ModID,
			Title:          a.Title,
			Author:         a.Author,
			Description:    a.Description,
			VersionMin:     a.VersionMin,
			Tags:           a.Tags,
			Visibility:     a.Visibility,
			PreviewSrcPath: a.PreviewSrc,
		})
		if err != nil {
			return errResult(err.Error())
		}
		rep := workshop.Validate(it)
		return jsonResult(map[string]any{
			"ok":            true,
			"folder":        it.FolderName,
			"folderPath":    it.FolderPath,
			"workshopTxt":   it.WorkshopTxtPath(),
			"previewPath":   it.PreviewImage(),
			"previewWidth":  rep.PreviewWidth,
			"previewHeight": rep.PreviewHeight,
			"previewBytes":  rep.PreviewBytes,
			"modIds":        nonNil(rep.ModIDs),
			"valid":         rep.Valid(),
			"issues":        rep.Issues,
		}, false)

	case "pz_workshop_set":
		var a struct {
			Folder          string                            `json:"folder"`
			Title           *string                           `json:"title"`
			Description     *string                           `json:"description"`
			Visibility      *string                           `json:"visibility"`
			Tags            []string                          `json:"tags"`
			TagsAdd         []string                          `json:"tags_add"`
			TagsRemove      []string                          `json:"tags_remove"`
			ID              *string                           `json:"id"`
			WorkshopIgnore  *string                           `json:"workshop_ignore"`
			DefaultLanguage *string                           `json:"default_language"`
			Translations    map[string]workshop.LocalizedText `json:"translations"`
			RemoveLanguages []string                          `json:"remove_languages"`
			WorkshopDir     string                            `json:"workshop_dir"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil || strings.TrimSpace(a.Folder) == "" {
			return errResult("folder is required")
		}
		folder := s.resolveFolder(a.WorkshopDir, a.Folder)
		it, err := workshop.ReadWorkshopTxt(folder)
		if err != nil {
			return errResult(err.Error())
		}
		if a.Title != nil {
			it.Title = *a.Title
		}
		if a.Description != nil {
			it.Description = *a.Description
		}
		if a.Visibility != nil {
			norm, err := workshop.NormalizeVisibility(*a.Visibility)
			if err != nil {
				return errResult(err.Error())
			}
			it.Visibility = norm
		}
		if a.Tags != nil {
			it.Tags = a.Tags
		}
		if len(a.TagsAdd) > 0 {
			for _, add := range a.TagsAdd {
				add = strings.TrimSpace(add)
				if add == "" {
					continue
				}
				found := false
				for _, cur := range it.Tags {
					if strings.EqualFold(cur, add) {
						found = true
						break
					}
				}
				if !found {
					it.Tags = append(it.Tags, add)
				}
			}
		}
		if len(a.TagsRemove) > 0 {
			filtered := make([]string, 0, len(it.Tags))
			for _, cur := range it.Tags {
				drop := false
				for _, rem := range a.TagsRemove {
					if strings.EqualFold(cur, strings.TrimSpace(rem)) {
						drop = true
						break
					}
				}
				if !drop {
					filtered = append(filtered, cur)
				}
			}
			it.Tags = filtered
		}
		if a.ID != nil {
			v := strings.TrimSpace(*a.ID)
			if v != "" && !workshop.IsValidSteamID(v) {
				return errResult(fmt.Sprintf("invalid Workshop ID %q", v))
			}
			it.ID = v
		}
		if err := workshop.WriteWorkshopTxt(it); err != nil {
			return errResult(err.Error())
		}
		if a.WorkshopIgnore != nil {
			if err := workshop.WriteModWorkshopIgnore(it.FolderPath, *a.WorkshopIgnore); err != nil {
				return errResult("failed to write .workshopignore: " + err.Error())
			}
		}
		i18n, _, err := workshop.ReadWorkshopI18n(it.FolderPath)
		if err != nil {
			return errResult(err.Error())
		}
		if i18n == nil {
			i18n = workshop.NewWorkshopI18n()
		}
		i18nChanged := false
		if a.DefaultLanguage != nil && strings.TrimSpace(*a.DefaultLanguage) != "" {
			norm, err := workshop.NormalizeSteamLanguage(*a.DefaultLanguage)
			if err != nil {
				return errResult(err.Error())
			}
			i18n.DefaultLanguage = norm
			i18nChanged = true
		}
		for _, rem := range a.RemoveLanguages {
			norm, err := workshop.NormalizeSteamLanguage(rem)
			if err != nil {
				return errResult(err.Error())
			}
			delete(i18n.Translations, norm)
			i18nChanged = true
		}
		for k, v := range a.Translations {
			norm, err := workshop.NormalizeSteamLanguage(k)
			if err != nil {
				return errResult(err.Error())
			}
			i18n.Translations[norm] = v
			i18nChanged = true
		}
		if i18nChanged {
			if err := workshop.WriteWorkshopI18n(it.FolderPath, i18n); err != nil {
				return errResult("failed to write workshop_i18n.json: " + err.Error())
			}
		}
		out := map[string]any{
			"ok":              true,
			"folder":          it.FolderName,
			"workshopTxt":     it.WorkshopTxtPath(),
			"id":              it.ID,
			"title":           it.Title,
			"description":     it.Description,
			"visibility":      it.Visibility,
			"tags":            nonNil(it.Tags),
			"defaultLanguage": i18n.DefaultLanguage,
			"translations":    i18n.Translations,
		}
		if a.WorkshopIgnore != nil {
			out["workshopIgnoreUpdated"] = true
		}
		return jsonResult(out, false)

	case "pz_workshop_preview":
		var a struct {
			Folder      string `json:"folder"`
			Generate    bool   `json:"generate"`
			FromPath    string `json:"from_path"`
			WorkshopDir string `json:"workshop_dir"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil || strings.TrimSpace(a.Folder) == "" {
			return errResult("folder is required")
		}
		if !a.Generate && strings.TrimSpace(a.FromPath) == "" {
			return errResult("either generate=true or from_path is required")
		}
		folder := s.resolveFolder(a.WorkshopDir, a.Folder)
		it, err := workshop.ReadWorkshopTxt(folder)
		if err != nil {
			return errResult(err.Error())
		}
		if strings.TrimSpace(a.FromPath) != "" {
			if err := workshop.ConvertToPreview(a.FromPath, it.PreviewImage()); err != nil {
				return errResult(err.Error())
			}
		} else {
			if err := workshop.GenerateDefaultPreview(it.PreviewImage(), it.Title); err != nil {
				return errResult(err.Error())
			}
		}
		rep := workshop.Validate(it)
		return jsonResult(map[string]any{
			"ok":            true,
			"folder":        it.FolderName,
			"previewPath":   it.PreviewImage(),
			"previewWidth":  rep.PreviewWidth,
			"previewHeight": rep.PreviewHeight,
			"previewBytes":  rep.PreviewBytes,
			"valid":         rep.Valid(),
			"issues":        rep.Issues,
		}, false)

	case "pz_workshop_validate":
		var a struct {
			Folder      string   `json:"folder"`
			WorkshopDir string   `json:"workshop_dir"`
			NoFilter    bool     `json:"no_filter"`
			Exclude     []string `json:"exclude"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil || strings.TrimSpace(a.Folder) == "" {
			return errResult("folder is required")
		}
		folder := s.resolveFolder(a.WorkshopDir, a.Folder)
		it, err := workshop.ReadWorkshopTxt(folder)
		if err != nil {
			return errResult(err.Error())
		}
		filterOpts := buildFilterOptions(a.NoFilter, a.Exclude)
		rep := workshop.ValidateWithFilter(it, filterOpts)
		filterPlan := scanFilterPlan(it, filterOpts)
		return jsonResult(map[string]any{
			"ok":                rep.Valid(),
			"folder":            it.FolderName,
			"folderPath":        it.FolderPath,
			"modIds":            nonNil(rep.ModIDs),
			"mapFolders":        nonNil(rep.MapFolders),
			"previewWidth":      rep.PreviewWidth,
			"previewHeight":     rep.PreviewHeight,
			"previewBytes":      rep.PreviewBytes,
			"valid":             rep.Valid(),
			"issues":            rep.Issues,
			"filterEnabled":     filterPlan.Enabled,
			"includedFileCount": len(filterPlan.IncludedFiles),
			"excludedFileCount": len(filterPlan.ExcludedFiles),
			"excludedFiles":     nonNil(filterPlan.ExcludedFiles),
			"ignoreFiles":       nonNil(filterPlan.IgnoreFiles),
		}, !rep.Valid())

	case "pz_workshop_publish":
		var a struct {
			Folder          string   `json:"folder"`
			Changelog       string   `json:"changelog"`
			CreateIfMissing bool     `json:"create_if_missing"`
			DryRun          bool     `json:"dry_run"`
			NoFilter        bool     `json:"no_filter"`
			Exclude         []string `json:"exclude"`
			SkipI18n        bool     `json:"skip_i18n"`
			I18nOnly        bool     `json:"i18n_only"`
			WorkshopDir     string   `json:"workshop_dir"`
			GameDir         string   `json:"game_dir"`
			SteamDLL        string   `json:"steam_dll"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil || strings.TrimSpace(a.Folder) == "" {
			return errResult("folder is required")
		}
		folder := s.resolveFolder(a.WorkshopDir, a.Folder)
		it, err := workshop.ReadWorkshopTxt(folder)
		if err != nil {
			return errResult(err.Error())
		}
		i18n, _, err := workshop.ReadWorkshopI18n(it.FolderPath)
		if err != nil {
			return errResult(err.Error())
		}
		if i18n == nil {
			i18n = workshop.NewWorkshopI18n()
		}
		var plannedLangs []string
		if !a.I18nOnly {
			plannedLangs = append(plannedLangs, i18n.DefaultLanguage)
		}
		if !a.SkipI18n {
			plannedLangs = append(plannedLangs, i18n.OrderedLanguages()...)
		}
		filterOpts := buildFilterOptions(a.NoFilter, a.Exclude)
		rep := workshop.ValidateWithFilter(it, filterOpts)
		filterPlan := scanFilterPlan(it, filterOpts)
		if !a.I18nOnly && !rep.Valid() {
			return jsonResult(map[string]any{
				"ok":                false,
				"folder":            it.FolderName,
				"valid":             false,
				"issues":            rep.Issues,
				"filterEnabled":     filterPlan.Enabled,
				"includedFileCount": len(filterPlan.IncludedFiles),
				"excludedFileCount": len(filterPlan.ExcludedFiles),
				"excludedFiles":     nonNil(filterPlan.ExcludedFiles),
				"ignoreFiles":       nonNil(filterPlan.IgnoreFiles),
				"error":             fmt.Sprintf("validation failed with %d issue(s)", len(rep.Issues)),
			}, true)
		}
		vis := workshop.VisibilityToInt(it.Visibility)
		if it.Title == "Mod Template" {
			vis = 2
		}
		dll := strings.TrimSpace(a.SteamDLL)
		if dll == "" {
			dll = workshop.DetectSteamDLL(s.SteamDLL, s.gameDir(a.GameDir))
		}
		if a.DryRun {
			return jsonResult(map[string]any{
				"ok":                true,
				"dryRun":            true,
				"folder":            it.FolderName,
				"workshopId":        it.ID,
				"willCreateNew":     it.ID == "",
				"title":             it.Title,
				"visibility":        it.Visibility,
				"visibilityCode":    vis,
				"tags":              nonNil(it.Tags),
				"contentDir":        it.ContentFolder(),
				"preview":           it.PreviewImage(),
				"previewWidth":      rep.PreviewWidth,
				"previewHeight":     rep.PreviewHeight,
				"previewBytes":      rep.PreviewBytes,
				"changeNote":        a.Changelog,
				"steamDll":          dll,
				"submitDescription": it.SubmitDescription(),
				"filterEnabled":     filterPlan.Enabled,
				"includedFileCount": len(filterPlan.IncludedFiles),
				"excludedFileCount": len(filterPlan.ExcludedFiles),
				"excludedFiles":     nonNil(filterPlan.ExcludedFiles),
				"ignoreFiles":       nonNil(filterPlan.IgnoreFiles),
				"defaultLanguage":   i18n.DefaultLanguage,
				"translations":      i18n.Translations,
				"pushedLanguages":   nonNil(plannedLangs),
				"i18nOnly":          a.I18nOnly,
			}, false)
		}
		if a.I18nOnly && it.ID == "" {
			return errResult("i18n_only=true requires an existing Workshop ID in workshop.txt")
		}
		if it.ID == "" && !a.CreateIfMissing {
			return errResult("workshop.txt has no Workshop ID; pass create_if_missing=true to create one")
		}

		pub, err := s.OpenPublisher(dll)
		if err != nil {
			return errResult("Steamworks init failed: " + err.Error())
		}
		defer func() { _ = pub.Close() }()

		ctx := context.Background()
		createdNew := false
		var pubID uint64
		if it.ID == "" {
			newID, needsLegal, err := pub.CreateItem(ctx)
			if err != nil {
				return errResult(fmt.Sprintf("CreateItem failed (needsLegal=%v): %v", needsLegal, err))
			}
			it.ID = strconv.FormatUint(newID, 10)
			pubID = newID
			createdNew = true
			_ = workshop.WriteWorkshopTxt(it)
		} else {
			pubID, err = workshop.ParseSteamID(it.ID)
			if err != nil {
				return errResult(err.Error())
			}
		}

		stagedPlan := filterPlan
		needsLegal := false
		pushedLangs := []string{}
		if !a.I18nOnly {
			uploadDir, plan, cleanup, err := workshop.PrepareFilteredUploadDir(it, filterOpts)
			if err != nil {
				return errResult("PrepareFilteredUploadDir failed: " + err.Error())
			}
			defer cleanup()
			stagedPlan = plan

			req := steamugc.UploadRequest{
				PublishedFileID: pubID,
				Language:        i18n.DefaultLanguage,
				Title:           it.Title,
				Description:     it.SubmitDescription(),
				Visibility:      vis,
				Tags:            it.Tags,
				ContentDir:      uploadDir,
				PreviewFile:     it.PreviewImage(),
				ChangeNote:      a.Changelog,
			}
			res, err := pub.SubmitUpdate(ctx, req, nil)
			if err != nil {
				return errResult("SubmitUpdate failed: " + err.Error())
			}
			pubID = res.PublishedFileID
			needsLegal = res.NeedsLegalAgreement
			pushedLangs = append(pushedLangs, i18n.DefaultLanguage)
		}

		if !a.SkipI18n {
			for _, lang := range i18n.OrderedLanguages() {
				loc := i18n.Translations[lang]
				locTitle := loc.Title
				if strings.TrimSpace(locTitle) == "" {
					locTitle = it.Title
				}
				locDesc := it.SubmitDescription()
				if strings.TrimSpace(loc.Description) != "" {
					locDesc = it.SubmitDescriptionFor(loc.Description)
				}
				locRes, locErr := pub.SubmitUpdate(ctx, steamugc.UploadRequest{
					PublishedFileID: pubID,
					Language:        lang,
					MetadataOnly:    true,
					Title:           locTitle,
					Description:     locDesc,
				}, nil)
				if locErr != nil {
					return errResult(fmt.Sprintf("SubmitUpdate(%s) failed: %v", lang, locErr))
				}
				needsLegal = needsLegal || locRes.NeedsLegalAgreement
				pushedLangs = append(pushedLangs, lang)
			}
		}

		url := fmt.Sprintf("https://steamcommunity.com/sharedfiles/filedetails/?id=%d", pubID)
		return jsonResult(map[string]any{
			"ok":                  true,
			"dryRun":              false,
			"folder":              it.FolderName,
			"workshopId":          strconv.FormatUint(pubID, 10),
			"createdNew":          createdNew,
			"needsLegalAgreement": needsLegal,
			"workshopUrl":         url,
			"filterEnabled":       stagedPlan.Enabled,
			"includedFileCount":   len(stagedPlan.IncludedFiles),
			"excludedFileCount":   len(stagedPlan.ExcludedFiles),
			"excludedFiles":       nonNil(stagedPlan.ExcludedFiles),
			"ignoreFiles":         nonNil(stagedPlan.IgnoreFiles),
			"defaultLanguage":     i18n.DefaultLanguage,
			"pushedLanguages":     nonNil(pushedLangs),
			"i18nOnly":            a.I18nOnly,
		}, false)

	case "pz_workshop_tags":
		var a struct {
			GameDir string `json:"game_dir"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return errResult("invalid arguments: " + err.Error())
		}
		tags := workshop.LoadAllowedTags(s.gameDir(a.GameDir))
		return jsonResult(map[string]any{"ok": true, "count": len(tags), "tags": tags}, false)

	case "pz_workshop_sync":
		var a struct {
			Folder           string   `json:"folder"`
			WorkshopDir      string   `json:"workshop_dir"`
			GameDir          string   `json:"game_dir"`
			SteamWorkshopDir string   `json:"steam_workshop_dir"`
			Offline          bool     `json:"offline"`
			NoFilter         bool     `json:"no_filter"`
			Exclude          []string `json:"exclude"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return errResult("invalid arguments: " + err.Error())
		}
		var items []*workshop.Item
		ws := s.wsDir(a.WorkshopDir)
		if strings.TrimSpace(a.Folder) != "" {
			folder := s.resolveFolder(a.WorkshopDir, a.Folder)
			it, err := workshop.ReadWorkshopTxt(folder)
			if err != nil {
				return errResult(err.Error())
			}
			if _, err := os.Stat(it.FolderPath); err != nil {
				return errResult("folder not found: " + it.FolderPath)
			}
			items = []*workshop.Item{it}
		} else {
			scanned, err := workshop.ScanWorkshopDir(ws)
			if err != nil {
				return errResult(err.Error())
			}
			items = scanned
		}

		gameDir := s.gameDir(a.GameDir)
		steamWSDir := strings.TrimSpace(a.SteamWorkshopDir)
		if steamWSDir == "" {
			steamWSDir = strings.TrimSpace(s.SteamWorkshopDir)
		}
		if steamWSDir == "" {
			steamWSDir = workshop.DetectSteamWorkshopDir(gameDir)
		}

		repsMap := workshop.CheckSyncBatch(context.Background(), items, workshop.SyncOptions{
			GameDir:          gameDir,
			SteamWorkshopDir: steamWSDir,
			SkipOnline:       a.Offline,
			OnlineFetcher:    s.OnlineFetcher,
			Filter:           buildFilterOptions(a.NoFilter, a.Exclude),
		})
		reps := make([]*workshop.SyncReport, 0, len(items))
		outOfSync := 0
		for _, it := range items {
			r := repsMap[it.FolderPath]
			if r == nil {
				continue
			}
			if r.Status == workshop.SyncOutOfSync {
				outOfSync++
			}
			reps = append(reps, r)
		}
		return jsonResult(map[string]any{
			"ok":               true,
			"workshopDir":      ws,
			"steamWorkshopDir": steamWSDir,
			"count":            len(reps),
			"outOfSync":        outOfSync,
			"items":            reps,
		}, false)

	default:
		return errResult("unknown tool: " + name)
	}
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func buildFilterOptions(noFilter bool, extra []string) workshop.FilterOptions {
	opts := workshop.DefaultFilterOptions()
	opts.Disabled = noFilter
	for _, raw := range extra {
		p := strings.TrimSpace(raw)
		if p != "" {
			opts.ExtraPatterns = append(opts.ExtraPatterns, p)
		}
	}
	return opts
}

func scanFilterPlan(it *workshop.Item, opts workshop.FilterOptions) *workshop.FilterPlan {
	cf, err := workshop.NewContentFilter(it, opts)
	if err != nil {
		return &workshop.FilterPlan{
			Enabled:        !opts.Disabled,
			IncludedFiles:  []string{},
			ExcludedFiles:  []string{},
			IgnoreFiles:    []string{},
			ActivePatterns: []string{},
		}
	}
	plan, err := cf.ScanContents(it.ContentFolder())
	if err != nil {
		return &workshop.FilterPlan{
			Enabled:        !opts.Disabled,
			IncludedFiles:  []string{},
			ExcludedFiles:  []string{},
			IgnoreFiles:    cf.IgnoreFiles(),
			ActivePatterns: cf.ActivePatterns(),
		}
	}
	return plan
}
