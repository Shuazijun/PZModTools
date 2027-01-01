# PZModTools MCP Server 接入指南

[English](MCP.md) | **简体中文** | [返回 README](../README.zh-CN.md)

`PZModTools` 内置纯 Go 实现的 **Model Context Protocol (MCP)** 服务，基于 **`stdio` 上的 JSON-RPC 2.0** 协议（默认协议版本 `2024-11-05`），暴露 **9 个结构化工具**。AI 助手无需启动 Project Zomboid 游戏本体即可完成新建、校验、差异核对、多语言配置与创意工坊发布。

---

## 传输与启动参数

- **可执行文件：** `PZModTools.exe`
- **参数：** `["mcp"]`
- **传输方式：** `stdio`（按行分隔的 JSON-RPC 2.0，`stdin`/`stdout`）
- **服务标识：** `name: "pzmodtools"`，`version: "1.0.0"`

### 环境变量

| 变量名 | 说明 |
| :--- | :--- |
| `PZ_WORKSHOP_DIR` | Workshop 根目录（默认 `%USERPROFILE%\Zomboid\Workshop`）。 |
| `PZ_GAME_DIR` | Project Zomboid 安装目录（省略时自动检测）。 |
| `PZ_STEAM_DLL` | 显式指定 `steam_api64.dll` 路径（覆盖自动检测）。 |
| `PZ_STEAM_WORKSHOP_DIR` | Steam 工坊缓存根目录（含 `appworkshop_108600.acf` 与 `content/108600/`）。 |
| `PZ_EXCLUDE_PATTERNS` | 可选全局附加排除规则（分号分隔，例如 `*.bak;*.psd`）。 |
| `PZMODTOOLS_LANG` | 可选界面/CLI/校验与同步提示语言覆盖（`zh` 或 `en`；默认跟随 GUI 保存偏好或系统语言）。 |

---

## 主流 AI 客户端配置

### Claude Desktop / Cursor / Antigravity / 通用 MCP 客户端

参考仓库根目录 [mcp-config.example.json](../mcp-config.example.json)：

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

### VS Code（`.vscode/mcp.json`）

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

## 工具列表与参数说明（共 9 个）

所有工具均在 `content[0].text` 中返回 JSON 字符串；出错时设置 `isError: true`。

### 1. `pz_workshop_list`
列出 Workshop 目录下所有 Mod 及其 Workshop ID、标题、可见性、标签、Mod ID 与校验状态。

| 参数 | 类型 | 必填 | 说明 |
| :--- | :--- | :--- | :--- |
| `workshop_dir` | `string` | 否 | 可选 Workshop 根目录覆盖。 |

### 2. `pz_workshop_info`
查看单个 Mod 的完整元数据、预览图信息、`submitDescription` 提交描述预览、工坊链接、`steamDll` 路径、过滤计划、`defaultLanguage`、`translations` 与校验报告。

| 参数 | 类型 | 必填 | 说明 |
| :--- | :--- | :--- | :--- |
| `folder` | `string` | 是 | Workshop 目录下的文件夹名或绝对路径。 |
| `workshop_dir` | `string` | 否 | 可选 Workshop 根目录覆盖。 |
| `game_dir` | `string` | 否 | 可选游戏安装目录覆盖。 |
| `no_filter` | `boolean` | 否 | 禁用自动文件过滤（默认规则与 `.workshopignore`）。 |
| `exclude` | `string[]` | 否 | 相对于 `Contents/` 的额外排除通配符列表。 |

### 3. `pz_workshop_new`
创建符合 `SteamWorkshopItem` 校验规则的 Build 42 Mod 目录骨架（`workshop.txt`、`512x512` `preview.png`、`42/mod.info`、`common/`、`media/lua/{client,server,shared}/`）。

| 参数 | 类型 | 必填 | 说明 |
| :--- | :--- | :--- | :--- |
| `folder` | `string` | 是 | 要在 Workshop 目录下创建的文件夹名。 |
| `mod_id` | `string` | 否 | `mod.info` 的 `id=` 字段（默认同 `folder`）。 |
| `title` | `string` | 否 | 工坊显示标题（默认同 `folder`）。 |
| `author` | `string` | 否 | 可选作者名。 |
| `description` | `string` | 否 | 可选多行模组简介。 |
| `version_min` | `string` | 否 | 最低支持 PZ 版本（默认 `42.0.0`）。 |
| `tags` | `string[]` | 否 | 工坊标签数组（默认 `["Build 42"]`）。 |
| `visibility` | `string` | 否 | `"public"` \| `"friendsOnly"` \| `"private"` \| `"unlisted"`（默认 `"private"`）。 |
| `preview_src` | `string` | 否 | 可选 PNG/JPEG 源图片路径，自动居中裁剪并缩放为 `512x512` `preview.png`。 |
| `workshop_dir` | `string` | 否 | 可选 Workshop 根目录覆盖。 |

### 4. `pz_workshop_set`
修改已有 Mod 的 `workshop.txt` 字段、`.workshopignore` 与多语言配置 `workshop_i18n.json`。

| 参数 | 类型 | 必填 | 说明 |
| :--- | :--- | :--- | :--- |
| `folder` | `string` | 是 | Mod 文件夹名或绝对路径。 |
| `title` | `string` | 否 | 主语言工坊标题。 |
| `description` | `string` | 否 | 主语言工坊简介。 |
| `visibility` | `string` | 否 | `"public"` \| `"friendsOnly"` \| `"private"` \| `"unlisted"`。 |
| `tags` | `string[]` | 否 | 整体替换标签列表。 |
| `tags_add` | `string[]` | 否 | 增量追加缺失标签。 |
| `tags_remove` | `string[]` | 否 | 删除匹配标签。 |
| `id` | `string` | 否 | Steam Workshop ID（纯数字或空字符串）。 |
| `workshop_ignore` | `string` | 否 | 写入 `<mod>/.workshopignore` 的内容（传空字符串则删除该文件）。 |
| `default_language` | `string` | 否 | `workshop.txt` 对应的默认 Steam API 语言代码（如 `english`、`schinese`）。 |
| `translations` | `object` | 否 | 语言代码到 `{ "title": string, "description": string }` 的映射，写入 `workshop_i18n.json`。 |
| `remove_languages` | `string[]` | 否 | 要从 `workshop_i18n.json` 移除的语言代码列表。 |
| `workshop_dir` | `string` | 否 | 可选 Workshop 根目录覆盖。 |

### 5. `pz_workshop_preview`
生成默认 `512x512` `preview.png`，或将 PNG/JPEG 图片转换为合规的 `512x512` `preview.png`。

| 参数 | 类型 | 必填 | 说明 |
| :--- | :--- | :--- | :--- |
| `folder` | `string` | 是 | Mod 文件夹名或绝对路径。 |
| `generate` | `boolean` | 否 | 生成默认 `512x512` PNG 预览图。 |
| `from_path` | `string` | 否 | 源 PNG/JPEG 图片路径。 |
| `workshop_dir` | `string` | 否 | 可选 Workshop 根目录覆盖。 |

### 6. `pz_workshop_validate`
按游戏原版 `SteamWorkshopItem.validateContents()` 规则校验 Mod 并返回所有问题。

| 参数 | 类型 | 必填 | 说明 |
| :--- | :--- | :--- | :--- |
| `folder` | `string` | 是 | Mod 文件夹名或绝对路径。 |
| `workshop_dir` | `string` | 否 | 可选 Workshop 根目录覆盖。 |
| `no_filter` | `boolean` | 否 | 禁用自动文件过滤（默认规则与 `.workshopignore`）。 |
| `exclude` | `string[]` | 否 | 相对于 `Contents/` 的额外排除通配符列表。 |

### 7. `pz_workshop_publish`
无需启动游戏，直接校验并发布或更新 Mod 到 Steam 创意工坊。传入 `dry_run: true` 可在不连接 Steam 的情况下预检提交载荷。

| 参数 | 类型 | 必填 | 说明 |
| :--- | :--- | :--- | :--- |
| `folder` | `string` | 是 | Mod 文件夹名或绝对路径。 |
| `changelog` | `string` | 否 | 更新日志（change note）。 |
| `create_if_missing` | `boolean` | 否 | 当 `id=` 为空时自动创建工坊物品并将 ID 写回 `workshop.txt`。 |
| `dry_run` | `boolean` | 否 | 仅校验并返回提交载荷，不连接 Steam。 |
| `no_filter` | `boolean` | 否 | 禁用自动文件过滤（默认规则与 `.workshopignore`）。 |
| `exclude` | `string[]` | 否 | 相对于 `Contents/` 的额外排除通配符列表。 |
| `skip_i18n` | `boolean` | 否 | 跳过 `workshop_i18n.json` 中的附加语言，仅发布默认语言。 |
| `i18n_only` | `boolean` | 否 | 仅推送多语言标题与简介，不重新上传 `Contents/` 与 `preview.png`。 |
| `workshop_dir` | `string` | 否 | 可选 Workshop 根目录覆盖。 |
| `game_dir` | `string` | 否 | 可选游戏安装目录覆盖。 |
| `steam_dll` | `string` | 否 | 显式指定 `steam_api64.dll` 路径。 |

### 8. `pz_workshop_tags`
列出允许的创意工坊标签（优先读取 `media/WorkshopTags.txt`，否则使用内置 B42 列表）。

| 参数 | 类型 | 必填 | 说明 |
| :--- | :--- | :--- | :--- |
| `game_dir` | `string` | 否 | 可选游戏安装目录覆盖。 |

### 9. `pz_workshop_sync`
将本地 Workshop 目录与 Steam 在线元数据（`GetPublishedFileDetails`）及本机 Steam 订阅缓存进行 SHA-256 文件级差异比对。

| 参数 | 类型 | 必填 | 说明 |
| :--- | :--- | :--- | :--- |
| `folder` | `string` | 否 | 可选单个 Mod 文件夹名或绝对路径；省略则核对全部 Mod。 |
| `workshop_dir` | `string` | 否 | 可选 Workshop 根目录覆盖。 |
| `game_dir` | `string` | 否 | 可选游戏安装目录覆盖。 |
| `steam_workshop_dir` | `string` | 否 | 可选 Steam 工坊缓存根目录覆盖。 |
| `offline` | `boolean` | 否 | 跳过 Steam Web API，仅对比本地 Steam 缓存。 |
| `no_filter` | `boolean` | 否 | 哈希本地 `Contents/` 时禁用自动文件过滤。 |
| `exclude` | `string[]` | 否 | 相对于 `Contents/` 的额外排除通配符列表。 |

---

## 推荐的安全 AI 发布流程

1. **校验与核对差异：** 先调用 `pz_workshop_validate` 与 `pz_workshop_sync` 确认规则通过并查看增删改文件列表。
2. **Dry-Run 预检：** 调用 `pz_workshop_publish`（`"dry_run": true`），在不触达 Steam 的前提下核对包含/排除文件、`submitDescription` 以及将推送的语言列表。
3. **正式发布：** 经用户确认后执行正式 `pz_workshop_publish`（首次发布传 `"create_if_missing": true`；仅更新译文传 `"i18n_only": true`）。

---

## Steam 工坊官方约束提醒

- **回退语言：** 玩家客户端语言无译文时，Steam 自动回退显示 `english`，请始终保留 `english` 作为兜底。
- **官方 API 语言代码：** 支持全部 31 种 Steam 完整平台支持语言；注意韩语官方代码为 **`koreana`**（不是 `korean`，工具会自动将常见别名归一化）。
- **UTF-8 字节上限：** 标题上限 `k_cchPublishedDocumentTitleMax` = **128 字节**，简介上限 `k_cchPublishedDocumentDescriptionMax` = **8000 字节**（含自动附加的 `Workshop ID:` / `Mod ID:` 行）。中文约 3 字节/字，请注意控制长度。
- **BBCode 注意事项：** `[color]` 已被 Steam 禁用，`[hr]` 在工坊描述中表现不稳定，建议优先使用空行和 `[h1]`/`[h2]` 分段。
