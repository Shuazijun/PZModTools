# PZModTools

[English](README.md) | **简体中文**

Project Zomboid（Build 42）创意工坊独立管理工具：**GUI + CLI + MCP 三模式**，无需启动游戏本体即可完成模组新建、校验、差异核对、预览图处理与上传更新。

基于纯 Go（零 CGO）构建，桌面 GUI 使用 [Viva](https://github.com/vivaui/viva)，上传直接动态调用本机 `steam_api64.dll`（`ISteamUGC_v021` / `ISteamUtils_v010`，AppID `108600`）。

---

## 核心功能

- **新建 Build 42 Mod**：在 Workshop 目录下生成符合校验规则的目录骨架（`workshop.txt`、`512x512` `preview.png`、`Contents/mods/<id>/42/mod.info`、`common/`、`media/lua/{client,server,shared}/`）。
- **中/英双语界面与 CLI**：自动识别系统语言（或 `PZMODTOOLS_LANG` 环境变量），GUI 顶栏内置 `EN` / `中文` 一键切换（自动记忆到用户缓存目录），全部 CLI 子命令支持 `--ui-lang zh|en`；校验、同步、上传进度提示同步切换，CLI `--json` 字段名与 MCP 工具 Schema 保持英文稳定。
- **编辑、原版规则预检与 Steam 字节上限**：扫描并编辑 `workshop.txt`（标题、Workshop ID、多行简介、标签、可见性），实时复刻游戏原版 `SteamWorkshopItem.validateContents()` 校验规则，并按 Steam 官方 UTF-8 字节上限校验标题（`128` 字节）与提交简介（`8000` 字节，含自动附加的 `Workshop ID:` / `Mod ID:` 行），同时覆盖 `workshop.txt` 与 `workshop_i18n.json`；GUI 编辑区实时显示字节计数并在超限时标红。
- **原生 Steam BBCode 预览**：GUI 预览区直接将 `[h1]`/`[h2]`/`[h3]`、`[b]`/`[i]`/`[u]`/`[strike]`、`[list]`/`[olist]`/`[*]`、`[url]`、`[img]`、`[code]`、`[quote]`、`[hr]`、`[table]`/`[tr]`/`[th]`/`[td]`、`[noparse]`、`[spoiler]` 解析为渲染视图（正确处理中文标点边界，如 `[b]中文：[/b]`、`[b]/[/b]：`），支持一键切换查看源码，并主动提示 `[color]`（Steam 已禁用）与 `[hr]`（工坊描述表现不稳定）兼容性风险。
- **多语言工坊标题与简介**：在 Mod 根目录 `workshop_i18n.json`（位于 `Contents/` 之外，不会混入模组文件）维护全部 **31 种 Steam 官方完整平台支持语言**（含韩语官方代码 `koreana`、`schinese`、`tchinese` 等）。上传时通过 `ISteamUGC::SetItemUpdateLanguage` 推送主语言完整内容，再以仅元数据模式（不重复上传 `Contents/` 与预览图）逐语言推送其余译文。
  > **Steam 官方回退规则**：玩家客户端语言无对应译文时，Steam 会自动回退显示 `english` 版本，建议始终保留 `english` 作为默认兜底。
- **自动文件过滤与 `.workshopignore`（兼容 [ZBetterWorkshopUpload](https://github.com/zed-0xff/ZBetterWorkshopUpload)）**：自动排除开发残留文件（`.workshopignore`、`.DS_Store`、`.git*`、`.gradle`、`.idea`、`.vscode`、`*.log`、`*.tmp`、`*.swp`、`Thumbs.db`、`tmp`）；支持在 `<WorkshopDir>/.workshopignore`、`<Mod>/.workshopignore` 与 `Contents/` 子目录中编写递归 `.workshopignore`（`#` 注释、`/` 目录、`*`/`?`/`**` 通配符、`!` 反选）。仅在存在排除项时复制到临时目录上传，源文件夹零修改，无排除项时零拷贝直传。
- **简介 `@include()` 展开**：提交描述支持 `@include("relative/file.txt")` 引入 Mod 根目录下的 UTF-8 文本片段（自动拦截绝对路径与 `..` 越界）。
- **在线与本地缓存版本核对（`sync`）**：自动查询 Steam Web API（`GetPublishedFileDetails`）并结合本机 Steam 订阅缓存（`appworkshop_108600.acf` + `content/108600/<ID>` SHA-256 哈希比对），精确列出新增（`+`）、修改（`~`）、删除（`-`）文件及标题/简介/标签差异。
- **预览图处理**：支持一键生成 `512x512` 默认预览图，或将任意 PNG/JPEG 自动居中裁剪并缩放为 `512x512` PNG（校验体积 `<= 1,024,000` 字节）。
- **内嵌隔离子进程上传（单文件随用随放、用完即删）**：发布版将精简无界面的 Steamworks 上传子进程直接内嵌进单个 `PZModTools.exe`（无额外伴随文件）。仅在上传时按需释放到临时目录并隐藏运行（`CREATE_NO_WINDOW`），主程序（GUI / MCP / CLI）本身从不直接加载 `steam_api64.dll`。上传完成或取消后，子进程立即执行 `Shutdown` 退出并自动删除临时 `.exe`——Steam 会立刻解除“正在运行”，在 Steam 中点击“停止”也只会结束子进程，不会关掉 `PZModTools.exe`。普通源码编译版会自动以隐藏的 `steam-worker` 子进程模式运行，同样保持进程隔离。
- **批量上传与独立上传进度队列**：内置独立的**批量上传与进度**页面，支持一键勾选待推送/全部有效 Mod，上传前自动拦截重复 Workshop ID 与未通过校验的项，复用同一个 Steamworks 会话按顺序逐个上传，实时展示每个 Mod 的状态、字节进度与耗时，支持停止队列、重试失败项、清空已完成，并从结构上确保任务严格绑定各自目录与 ID、杜绝跨 Mod 串 ID。
- **AI 原生 CLI 与 MCP Server**：内置纯 Go **MCP stdio Server**（9 个结构化工具），所有 CLI 子命令支持统一 `--json` 输出。详见 [docs/MCP.zh-CN.md](docs/MCP.zh-CN.md)（[English Docs](docs/MCP.md)）。

---

## 使用前提

1. **Windows 10/11（x64）**，上传时本机 Steam 客户端需处于运行并已登录状态，且账号拥有 Project Zomboid。
2. **`steam_api64.dll` 自动检测顺序**：
   - `--steam-dll` / `PZ_STEAM_DLL`
   - 可执行文件同目录
   - `PZ_GAME_DIR`
   - 常见 Steam 库路径（`C:\Program Files (x86)\Steam\...`、`C:\Program Files\Steam\...`、`D:`/`E:`/`F:\SteamLibrary\...`）与 `libraryfolders.vdf`

> **界面语言优先级**：桌面 GUI、CLI 文本输出与校验/同步提示均支持**简体中文**与 **English**。优先级：`--ui-lang zh|en` > `PZMODTOOLS_LANG` > GUI 顶栏保存的偏好（`<UserCacheDir>/PZModTools/ui_lang.txt`）> `LC_ALL`/`LC_MESSAGES`/`LANG` > 操作系统 UI 语言。CLI `--json` 字段名与 MCP 全部工具名称/Schema 始终保持英文。

---

## 运行模式

### 1. 桌面 GUI 模式

从 [GitHub Releases](https://github.com/Shuazijun/PZModTools/releases) 下载可执行文件，或从源码编译后直接运行：

```powershell
.\PZModTools.exe
# 或
.\PZModTools.exe gui
```

### 2. MCP Server 模式（推荐 AI 客户端调用）

完整工具参数表、主流 AI 客户端配置及安全发布流程请参考：
- 简体中文：[docs/MCP.zh-CN.md](docs/MCP.zh-CN.md)
- English：[docs/MCP.md](docs/MCP.md)

基础配置示例（另见 [mcp-config.example.json](mcp-config.example.json)）：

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

### 3. CLI 命令行模式（全部支持 `--json`）

加上 `--json` 后，`stdout` 仅输出统一 JSON：`{"ok": bool, "command": string, "data": ..., "error": ...}`（上传进度自动分流至 `stderr`）。

```powershell
# 临时指定 CLI 显示语言
.\PZModTools.exe help --ui-lang en
.\PZModTools.exe validate MyMod --ui-lang zh

# 列出所有 Mod 及校验状态
.\PZModTools.exe list --json

# 查看单个 Mod 完整元数据、过滤计划、多语言与校验报告
.\PZModTools.exe info MyMod --json

# 列出允许的创意工坊标签
.\PZModTools.exe tags --json

# 新建 Build 42 Mod 工程
.\PZModTools.exe new --folder MyMod --id MyModID --title "我的 Mod" --tags "Build 42;QoL" --visibility private --json

# 校验 Mod（退出码 0=通过，1=有问题）
.\PZModTools.exe validate MyMod --json
.\PZModTools.exe validate MyMod --exclude "*.zip" --json

# 修改 workshop.txt（支持增量增删标签与文件读取简介）
.\PZModTools.exe set MyMod --desc-file desc.txt --tags-add "Multiplayer" --tags-remove "WIP" --visibility unlisted --json

# 生成默认或转换预览图为 512x512 PNG
.\PZModTools.exe preview MyMod --generate --json
.\PZModTools.exe preview MyMod --from C:\path\to\cover.jpg --json

# 预检上传参数（不连接 Steam；支持 --no-filter / --exclude）
.\PZModTools.exe publish MyMod --dry-run --json

# 首次发布（无 ID 时自动创建并写回 workshop.txt）
.\PZModTools.exe publish MyMod --create-if-missing --changelog-file notes.txt --json

# 更新已有 Mod
.\PZModTools.exe publish MyMod --changelog "修复问题" --json

# 设置多语言标题与简介（保存至 workshop_i18n.json）
.\PZModTools.exe set MyMod --default-lang english --lang schinese --title "我的模组" --desc-file desc_zh.txt --json

# 仅推送多语言元数据（不重传 Contents/ 与预览图）
.\PZModTools.exe publish MyMod --i18n-only --json

# 核对本地 Mod 与 Steam 创意工坊在线版本及订阅缓存差异
.\PZModTools.exe sync --json
.\PZModTools.exe sync MyMod --json
.\PZModTools.exe sync --offline --json
```

可通过环境变量 `PZ_EXCLUDE_PATTERNS` 配置全局附加过滤规则（分号分隔）：

```powershell
$env:PZ_EXCLUDE_PATTERNS = "*.bak;*.psd"
```

---

## 从源码编译

需要 Go 1.26+。

```powershell
go run ./cmd/genicon   # 可选：重新生成多分辨率 ICO、512x512 PNG 与 resource_windows_amd64.syso
gofmt -w .
go vet ./...
go test ./... -count=1
go build -ldflags="-H=windowsgui" -o PZModTools.exe .   # 开发版（自动以隐藏的自身 steam-worker 子进程隔离）
pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/build.ps1   # 发布版单文件（内嵌随用随放、用完自动删的隔离子进程）
```

- 使用 `-ldflags="-H=windowsgui"` 编译可避免双击启动 GUI 时弹出额外的 CMD 窗口；命令行子命令仍会自动附着父控制台，`mcp` 与 `steam-worker` 的 stdio 管道不受影响。
- `scripts/build.ps1` 会先编译极简无界面的 `./cmd/steamworker`，再通过 `-tags embed_steamworker` 内嵌进单个 `PZModTools.exe`，并在构建完成后自动清理临时子进程文件。
- 根目录 `resource_windows_amd64.syso` 内嵌 10 档高清图标分辨率（`16/20/24/32/40/48/64/96/128/256`）。

---

## 开源协议

基于 [MIT License](LICENSE) 发布。
