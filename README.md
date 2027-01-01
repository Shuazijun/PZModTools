# PZModTools

**English** | [简体中文](README.zh-CN.md)

Standalone **Project Zomboid (Build 42)** Steam Workshop manager with **GUI + CLI + MCP** modes — scaffold, validate, diff, preview, and publish mods without launching the game.

Built in pure Go (zero CGO) with a native desktop UI powered by [Viva](https://github.com/vivaui/viva) and direct `steam_api64.dll` bindings (`ISteamUGC_v021` / `ISteamUtils_v010`, AppID `108600`).

---

## Features

- **Build 42 Mod Scaffolding** — Creates a validation-ready layout under your Workshop folder (`workshop.txt`, `512x512` `preview.png`, `Contents/mods/<id>/42/mod.info`, `common/`, and `media/lua/{client,server,shared}/`).
- **Bilingual UI & CLI (ZH / EN)** — Automatically detects your OS UI language (or `PZMODTOOLS_LANG`), includes a top-bar `EN` / `中文` toggle in the GUI (persisted in your user cache dir), and supports `--ui-lang zh|en` on every CLI command. All CLI `--json` keys and MCP schemas remain English.
- **Pre-Flight Validation & Steam Byte Limits** — Scans and edits `workshop.txt` (title, Workshop ID, multi-line description, tags, visibility), enforces the exact rules from Project Zomboid's `SteamWorkshopItem.validateContents()`, and checks Steam's official UTF-8 byte limits (`128` bytes for titles, `8000` bytes for submitted descriptions including appended `Workshop ID:` / `Mod ID:` lines) across both `workshop.txt` and `workshop_i18n.json`, with live GUI byte counters.
- **Native Steam BBCode Preview** — Renders `[h1]`/`[h2]`/`[h3]`, `[b]`/`[i]`/`[u]`/`[strike]`, `[list]`/`[olist]`/`[*]`, `[url]`, `[img]`, `[code]`, `[quote]`, `[hr]`, `[table]`/`[tr]`/`[th]`/`[td]`, `[noparse]`, and `[spoiler]` directly inside the GUI (including CJK punctuation edge cases), with a one-click raw source toggle and compatibility warnings for `[color]` (disabled by Steam) and `[hr]` (inconsistent in Workshop descriptions).
- **Multi-Language Steam Workshop Metadata** — Stores default language and localized titles/descriptions in `<ModFolder>/workshop_i18n.json` (kept outside `Contents/`, never packed into mod files). Supports all **31 official Steam full-platform supported API language codes** (including `koreana` for Korean, `schinese`, `tchinese`, etc.). Uploads the primary language with full content/preview/tags and pushes extra languages via `ISteamUGC::SetItemUpdateLanguage` in metadata-only mode without re-uploading mod files.
  > **Steam fallback rule:** Steam falls back to `english` whenever a viewer's client language has no localized entry. Keep `english` populated as the baseline language.
- **Automatic File Filtering & `.workshopignore`** — Compatible with [ZBetterWorkshopUpload](https://github.com/zed-0xff/ZBetterWorkshopUpload). Automatically excludes dev clutter (`.workshopignore`, `.DS_Store`, `.git*`, `.gradle`, `.idea`, `.vscode`, `*.log`, `*.tmp`, `*.swp`, `Thumbs.db`, `tmp`) and supports recursive `.workshopignore` files in `<WorkshopDir>/.workshopignore`, `<Mod>/.workshopignore`, and `Contents/` subdirectories (`#` comments, `/` dirs, `*`/`?`/`**` globs, `!` negations). Staging copies only excluded builds to a temporary directory and leaves source files untouched (zero-copy when nothing is excluded).
- **`@include()` Description Expansion** — Supports `@include("relative/file.txt")` inside descriptions to inline UTF-8 fragments relative to the mod root (blocks absolute paths and `..` traversal).
- **Online & Local Cache Version Diff (`sync`)** — Queries Steam Web API (`GetPublishedFileDetails`) and compares against local Steam Workshop cache (`appworkshop_108600.acf` + `content/108600/<ID>` SHA-256 hashes), reporting added (`+`), modified (`~`), and deleted (`-`) files plus title/description/tag differences.
- **Preview Image Tools** — One-click `512x512` default preview generation, or center-crop & resize any PNG/JPEG into a validated `512x512` PNG (`<= 1,024,000` bytes).
- **Isolated Subprocess Steamworks Upload** — Dynamically loads `steam_api64.dll` inside an embedded, extract-on-demand, auto-deleted hidden worker subprocess (single-file release binary with zero sibling `.exe`). No passwords, API keys, or tokens required. Once an upload finishes, the worker shuts down Steamworks, exits, and removes its temporary binary immediately — so Steam clears Project Zomboid's "Running" status right away and clicking Stop in Steam never terminates `PZModTools.exe`. Plain dev builds fall back to a hidden `steam-worker` self-subprocess so isolation always holds.
- **Batch Upload & Dedicated Upload Queue** — Dedicated **Batch & Uploads** view lets you select multiple mods (with quick-select for out-of-sync or all valid mods), block duplicate Workshop IDs or validation issues before upload, run all queued jobs sequentially over a single Steamworks session with per-mod progress bars and byte counters, cancel remaining jobs, retry failed/cancelled items, and keep every job strictly bound to its source folder.
- **AI-Native CLI & MCP Server** — Built-in pure-Go **MCP stdio server** (9 structured tools) and `--json` output across all CLI subcommands. See [docs/MCP.md](docs/MCP.md) ([中文文档](docs/MCP.zh-CN.md)).

---

## Prerequisites

1. **Windows 10/11 (x64)** with a running, logged-in **Steam client** owning Project Zomboid (required only when uploading).
2. **`steam_api64.dll` auto-detection order:**
   - `--steam-dll` / `PZ_STEAM_DLL`
   - Next to `PZModTools.exe`
   - `PZ_GAME_DIR`
   - Standard Steam library paths (`C:\Program Files (x86)\Steam\...`, `C:\Program Files\Steam\...`, `D:`/`E:`/`F:\SteamLibrary\...`) and `libraryfolders.vdf`

> **Display language:** GUI, CLI output, and validation/sync messages support **English** and **Simplified Chinese**. Priority order: `--ui-lang zh|en` > `PZMODTOOLS_LANG` > saved GUI toggle (`<UserCacheDir>/PZModTools/ui_lang.txt`) > `LC_ALL`/`LC_MESSAGES`/`LANG` > OS UI language. CLI `--json` keys and all MCP tool names/schemas are always English.

---

## Usage

### 1. Desktop GUI

Launch the prebuilt executable from [GitHub Releases](https://github.com/Shuazijun/PZModTools/releases) or build from source:

```powershell
.\PZModTools.exe
# or
.\PZModTools.exe gui
```

### 2. MCP Server (AI Clients)

Full integration guide with schemas, client configs, and safe publishing workflows:
- English: [docs/MCP.md](docs/MCP.md)
- 简体中文: [docs/MCP.zh-CN.md](docs/MCP.zh-CN.md)

Minimal configuration (see [mcp-config.example.json](mcp-config.example.json)):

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

### 3. CLI (`--json` supported on all commands)

Adding `--json` writes a uniform envelope to `stdout`: `{"ok": bool, "command": string, "data": ..., "error": ...}` (upload progress streams to `stderr`).

```powershell
# Override CLI display language
.\PZModTools.exe help --ui-lang en
.\PZModTools.exe validate MyMod --ui-lang zh

# List all mods and validation status
.\PZModTools.exe list --json

# Inspect full metadata, filter plan, i18n, and validation report
.\PZModTools.exe info MyMod --json

# List allowed Steam Workshop tags
.\PZModTools.exe tags --json

# Scaffold a new Build 42 mod
.\PZModTools.exe new --folder MyMod --id MyModID --title "My Mod" --tags "Build 42;QoL" --visibility private --json

# Validate a mod (exit code 0 = pass, 1 = issues found)
.\PZModTools.exe validate MyMod --json
.\PZModTools.exe validate MyMod --exclude "*.zip" --json

# Update workshop.txt fields
.\PZModTools.exe set MyMod --desc-file desc.txt --tags-add "Multiplayer" --tags-remove "WIP" --visibility unlisted --json

# Generate or convert preview.png (512x512 PNG)
.\PZModTools.exe preview MyMod --generate --json
.\PZModTools.exe preview MyMod --from C:\path\to\cover.jpg --json

# Dry-run upload payload without contacting Steam
.\PZModTools.exe publish MyMod --dry-run --json

# First-time publish (creates Workshop item and writes ID back to workshop.txt)
.\PZModTools.exe publish MyMod --create-if-missing --changelog-file notes.txt --json

# Update an existing Workshop mod
.\PZModTools.exe publish MyMod --changelog "Bug fixes" --json

# Set localized title & description (stored in workshop_i18n.json)
.\PZModTools.exe set MyMod --default-lang english --lang schinese --title "我的模组" --desc-file desc_zh.txt --json

# Push localized metadata only (skips re-uploading Contents/ and preview.png)
.\PZModTools.exe publish MyMod --i18n-only --json

# Compare local staging folders against online Workshop & local Steam cache
.\PZModTools.exe sync --json
.\PZModTools.exe sync MyMod --json
.\PZModTools.exe sync --offline --json
```

Optional global extra excludes via environment variable (semicolon-separated):

```powershell
$env:PZ_EXCLUDE_PATTERNS = "*.bak;*.psd"
```

---

## Build from Source

Requires Go 1.26+.

```powershell
go run ./cmd/genicon   # optional: regenerate .ico, 512x512 PNG, and resource_windows_amd64.syso
gofmt -w .
go vet ./...
go test ./... -count=1
go build -ldflags="-H=windowsgui" -o PZModTools.exe .   # dev build (uses hidden self steam-worker subprocess)
pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/build.ps1   # single-file release build with embedded auto-deleted worker
```

- `-ldflags="-H=windowsgui"` prevents a blank CMD console window when launching the GUI directly, while CLI subcommands still attach to the parent terminal automatically and `mcp` / `steam-worker` stdio stay clean.
- `scripts/build.ps1` compiles the tiny headless worker (`./cmd/steamworker`), embeds it via `-tags embed_steamworker` into a single `PZModTools.exe`, and removes the intermediate worker executable afterward.
- `resource_windows_amd64.syso` embeds 10 icon resolutions (`16`–`256` px) for Explorer, Task Manager, and Windows taskbar integration.

---

## License

Released under the [MIT License](LICENSE).
