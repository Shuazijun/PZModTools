# PZModTools MCP Server Guide

**English** | [简体中文](MCP.zh-CN.md) | [Back to README](../README.md)

`PZModTools` includes a built-in, pure-Go **Model Context Protocol (MCP)** server speaking **JSON-RPC 2.0 over `stdio`** (default protocol version `2024-11-05`). It exposes **9 structured tools** so AI assistants can inspect, scaffold, validate, diff, localize, and publish Project Zomboid (Build 42) Steam Workshop mods without launching the game.

---

## Transport & Launch Command

- **Executable:** `PZModTools.exe`
- **Arguments:** `["mcp"]`
- **Transport:** `stdio` (newline-delimited JSON-RPC 2.0 on `stdin`/`stdout`)
- **Server identity:** `name: "pzmodtools"`, `version: "1.0.0"`

### Environment Variables

| Variable | Description |
| :--- | :--- |
| `PZ_WORKSHOP_DIR` | Workshop root directory (defaults to `%USERPROFILE%\Zomboid\Workshop`). |
| `PZ_GAME_DIR` | Project Zomboid installation directory (auto-detected if omitted). |
| `PZ_STEAM_DLL` | Explicit path to `steam_api64.dll` (overrides auto-detection). |
| `PZ_STEAM_WORKSHOP_DIR` | Steam workshop cache root containing `appworkshop_108600.acf` and `content/108600/`. |
| `PZ_EXCLUDE_PATTERNS` | Optional semicolon-separated global exclude globs (e.g. `*.bak;*.psd`). |
| `PZMODTOOLS_LANG` | Optional UI/CLI/message language override (`zh` or `en`; defaults to saved GUI choice or OS UI language). |

---

## Client Configuration

### Claude Desktop / Cursor / Antigravity / Generic MCP Clients

See [mcp-config.example.json](../mcp-config.example.json):

```json
{
  "mcpServers": {
    "pzmodtools": {
      "command": "C:\\path\\to\\PZModTools.exe",
      "args": ["mcp"],
      "env": {
        "PZ_WORKSHOP_DIR": "C:\\Users\\<YourName>\\Zomboid\\Workshop",
        "PZ_GAME_DIR": "C:\\Program Files (x86)\\Steam\\steamapps\\common\\ProjectZomboid"
      }
    }
  }
}
```

### Claude Code

```powershell
claude mcp add pzmodtools `
  -e PZ_WORKSHOP_DIR="C:\Users\<YourName>\Zomboid\Workshop" `
  -e PZ_GAME_DIR="C:\Program Files (x86)\Steam\steamapps\common\ProjectZomboid" `
  -- "C:\path\to\PZModTools.exe" mcp
```

### VS Code (`.vscode/mcp.json`)

```json
{
  "servers": {
    "pzmodtools": {
      "type": "stdio",
      "command": "C:\\path\\to\\PZModTools.exe",
      "args": ["mcp"],
      "env": {
        "PZ_WORKSHOP_DIR": "C:\\Users\\<YourName>\\Zomboid\\Workshop",
        "PZ_GAME_DIR": "C:\\Program Files (x86)\\Steam\\steamapps\\common\\ProjectZomboid"
      }
    }
  }
}
```

---

## Available Tools (9)

All tools return a JSON string inside `content[0].text` and set `isError: true` on failure.

### 1. `pz_workshop_list`
List all Project Zomboid mods under the Workshop directory with their Workshop ID, title, visibility, tags, Mod IDs, and validation status.

| Parameter | Type | Required | Description |
| :--- | :--- | :--- | :--- |
| `workshop_dir` | `string` | No | Optional Workshop root directory override. |

### 2. `pz_workshop_info`
Inspect full metadata, preview info, `submitDescription` preview, Workshop URL, `steamDll` path, filter plan, `defaultLanguage`, `translations`, and validation report for a single mod.

| Parameter | Type | Required | Description |
| :--- | :--- | :--- | :--- |
| `folder` | `string` | Yes | Mod folder name under Workshop dir, or an absolute path. |
| `workshop_dir` | `string` | No | Optional Workshop root directory override. |
| `game_dir` | `string` | No | Optional Project Zomboid installation directory override. |
| `no_filter` | `boolean` | No | Disable automatic content filtering (defaults and `.workshopignore`). |
| `exclude` | `string[]` | No | Extra exclude glob patterns relative to `Contents/`. |

### 3. `pz_workshop_new`
Scaffold a new Build 42 Project Zomboid Workshop mod directory that passes `SteamWorkshopItem` validation (`workshop.txt`, `512x512` `preview.png`, `42/mod.info`, `common/`, `media/lua/{client,server,shared}/`).

| Parameter | Type | Required | Description |
| :--- | :--- | :--- | :--- |
| `folder` | `string` | Yes | Folder name to create inside Workshop dir. |
| `mod_id` | `string` | No | `mod.info` `id=` field (defaults to `folder`). |
| `title` | `string` | No | Workshop display title (defaults to `folder`). |
| `author` | `string` | No | Optional author name. |
| `description` | `string` | No | Optional multi-line mod description. |
| `version_min` | `string` | No | Minimum PZ version (default `42.0.0`). |
| `tags` | `string[]` | No | Workshop tags (defaults to `["Build 42"]`). |
| `visibility` | `string` | No | `"public"` \| `"friendsOnly"` \| `"private"` \| `"unlisted"` (default `"private"`). |
| `preview_src` | `string` | No | Optional PNG/JPEG path to center-crop and resize to `512x512` `preview.png`. |
| `workshop_dir` | `string` | No | Optional Workshop root directory override. |

### 4. `pz_workshop_set`
Update `workshop.txt` fields, `.workshopignore`, and `workshop_i18n.json` for an existing mod.

| Parameter | Type | Required | Description |
| :--- | :--- | :--- | :--- |
| `folder` | `string` | Yes | Mod folder name or absolute path. |
| `title` | `string` | No | Primary Workshop title. |
| `description` | `string` | No | Primary Workshop description. |
| `visibility` | `string` | No | `"public"` \| `"friendsOnly"` \| `"private"` \| `"unlisted"`. |
| `tags` | `string[]` | No | Replace all tags. |
| `tags_add` | `string[]` | No | Append tags if missing. |
| `tags_remove` | `string[]` | No | Remove matching tags. |
| `id` | `string` | No | Steam Workshop ID (digits only or empty string). |
| `workshop_ignore` | `string` | No | Content to write to `<mod>/.workshopignore` (empty string deletes the file). |
| `default_language` | `string` | No | Default Steam API language code for `workshop.txt` (e.g. `english`, `schinese`). |
| `translations` | `object` | No | Map of Steam API language code to `{ "title": string, "description": string }` stored in `workshop_i18n.json`. |
| `remove_languages` | `string[]` | No | Language codes to remove from `workshop_i18n.json`. |
| `workshop_dir` | `string` | No | Optional Workshop root directory override. |

### 5. `pz_workshop_preview`
Generate a default `512x512` `preview.png` or convert a PNG/JPEG image into a validated `512x512` `preview.png`.

| Parameter | Type | Required | Description |
| :--- | :--- | :--- | :--- |
| `folder` | `string` | Yes | Mod folder name or absolute path. |
| `generate` | `boolean` | No | Generate default `512x512` PNG preview. |
| `from_path` | `string` | No | Source PNG/JPEG path to convert to `512x512` PNG. |
| `workshop_dir` | `string` | No | Optional Workshop root directory override. |

### 6. `pz_workshop_validate`
Run exact `SteamWorkshopItem.validateContents()` rules on a mod folder and return any issues.

| Parameter | Type | Required | Description |
| :--- | :--- | :--- | :--- |
| `folder` | `string` | Yes | Mod folder name or absolute path. |
| `workshop_dir` | `string` | No | Optional Workshop root directory override. |
| `no_filter` | `boolean` | No | Disable automatic content filtering (defaults and `.workshopignore`). |
| `exclude` | `string[]` | No | Extra exclude glob patterns relative to `Contents/`. |

### 7. `pz_workshop_publish`
Validate and publish or update a mod on Steam Workshop without launching Project Zomboid. Set `dry_run: true` to preview without connecting to Steam.

| Parameter | Type | Required | Description |
| :--- | :--- | :--- | :--- |
| `folder` | `string` | Yes | Mod folder name or absolute path. |
| `changelog` | `string` | No | Workshop update change note. |
| `create_if_missing` | `boolean` | No | Create a new Workshop item and save its ID to `workshop.txt` if `id=` is empty. |
| `dry_run` | `boolean` | No | Validate and return submission payload without calling Steam. |
| `no_filter` | `boolean` | No | Disable automatic content filtering (defaults and `.workshopignore`). |
| `exclude` | `string[]` | No | Extra exclude glob patterns relative to `Contents/`. |
| `skip_i18n` | `boolean` | No | Skip extra languages in `workshop_i18n.json` and publish only the default language. |
| `i18n_only` | `boolean` | No | Push only localized titles/descriptions without re-uploading `Contents/` or `preview.png`. |
| `workshop_dir` | `string` | No | Optional Workshop root directory override. |
| `game_dir` | `string` | No | Optional Project Zomboid installation directory override. |
| `steam_dll` | `string` | No | Explicit path to `steam_api64.dll`. |

### 8. `pz_workshop_tags`
List allowed Project Zomboid Steam Workshop tags (from `media/WorkshopTags.txt` or built-in B42 list).

| Parameter | Type | Required | Description |
| :--- | :--- | :--- | :--- |
| `game_dir` | `string` | No | Optional Project Zomboid installation directory override. |

### 9. `pz_workshop_sync`
Compare local Workshop staging folders against Steam Workshop online metadata (`GetPublishedFileDetails`) and local subscribed Steam cache (SHA-256 file diff).

| Parameter | Type | Required | Description |
| :--- | :--- | :--- | :--- |
| `folder` | `string` | No | Optional single mod folder name or absolute path. Omit to check all mods. |
| `workshop_dir` | `string` | No | Optional Workshop root directory override. |
| `game_dir` | `string` | No | Optional Project Zomboid installation directory override. |
| `steam_workshop_dir` | `string` | No | Optional Steam workshop cache directory override. |
| `offline` | `boolean` | No | Skip Steam Web API and compare only against local Steam cache. |
| `no_filter` | `boolean` | No | Disable automatic content filtering when hashing local `Contents/`. |
| `exclude` | `string[]` | No | Extra exclude glob patterns relative to `Contents/`. |

---

## Recommended Safe AI Publishing Workflow

1. **Inspect & diff:** Call `pz_workshop_validate` and `pz_workshop_sync` to verify rules and check added/modified/deleted files.
2. **Dry-run preview:** Call `pz_workshop_publish` with `"dry_run": true` to confirm included/excluded files, target `submitDescription`, and language list without contacting Steam.
3. **Live publish:** Confirm with the user, then call `pz_workshop_publish` (use `"create_if_missing": true` for first-time uploads, or `"i18n_only": true` when only updating translations).

---

## Steam Workshop Constraints

- **Fallback language:** Steam uses `english` whenever a user's client language has no localized translation. Always keep `english` populated as your primary fallback.
- **Official API language codes:** Use Steamworks API codes in `default_language` and `translations` (all 31 full-platform codes supported; e.g. `english`, `schinese`, `tchinese`, `japanese`, **`koreana`** — not `korean`, though common aliases are normalized automatically).
- **UTF-8 byte limits:** Steam enforces `k_cchPublishedDocumentTitleMax` (**128 bytes** UTF-8) and `k_cchPublishedDocumentDescriptionMax` (**8000 bytes** UTF-8, including appended `Workshop ID:` / `Mod ID:` footer lines). Keep CJK text well under those byte budgets.
- **BBCode notes:** `[color]` is disabled by Steam, and `[hr]` is inconsistent inside Workshop item descriptions; prefer blank lines and `[h1]`/`[h2]` headings.
