<div align="center">
  <img src="./build/appicon.png" alt="Mornstack 软件图标" width="128" height="128" />

  <h1>Mornstack</h1>

  <p>
    <strong>白天随手丢进聊天记录与截图，次日醒来直接拿到懂代码、可复制开干的任务堆栈。</strong>
  </p>

  <p>
    支持 API 直连只读工具与本地 Codex 沙箱、固定项目级 <code>#n</code> 编号、以及外部 AI Skill 联动与项目 PR 模式的异步 AI 预规划桌面工具。
  </p>

  <p>
    <a href="https://github.com/7innng/mornstack/releases">
      <img src="https://img.shields.io/github/v/release/7innng/mornstack?include_prereleases&style=flat-square&color=111827&labelColor=27272a&label=Release" alt="Release" />
    </a>
    <a href="https://github.com/7innng/mornstack/releases">
      <img src="https://img.shields.io/badge/Platform-macOS%2012%2B%20%7C%20Windows%20x64-111827?style=flat-square&labelColor=27272a" alt="Platform" />
    </a>
    <img src="https://img.shields.io/badge/Built%20with-Go%20%2B%20React%20(Wails%20v2)-111827?style=flat-square&labelColor=27272a" alt="Built with Wails v2" />
    <a href="./LICENSE">
      <img src="https://img.shields.io/badge/License-MIT-111827?style=flat-square&labelColor=27272a" alt="MIT License" />
    </a>
  </p>

  <p>
    <a href="./README.md">English</a> &nbsp;·&nbsp; <strong>简体中文</strong>
  </p>
</div>

---

## 为什么做 Mornstack？

日常开发中，需求极少以完整规格书的形式出现——它们往往散落在微信、飞书的零散对话、局部截屏和临时想法里。

真正消耗精力的从来不是让 Coding Agent 写代码，而是**频繁上下文切换**：把杂乱反馈映射回真实代码库、判断哪些改动该合在一起或拆开做、排好依赖顺序，再整理成清晰无歧义的 Prompt。

**Mornstack** 是一款安静驻留在菜单栏的异步 **AI 预规划器**：白天随时把聊天记录和截图丢进去，后台通过**API 直连内置只读文件工具**或本地 **Codex CLI 只读沙箱**通读项目源码，自动完成**合并、拆分、依赖梳理与跨天关联**；次日打开软件，不仅能逐条复制开干，还能通过内置 **AI Skill** 直接让 Claude Code、Codex、Antigravity、Cursor 等外部 AI 读取原文与截图并按固定 `#n` 编号直接打卡完成。

```mermaid
flowchart LR
    A["零散聊天与截图<br/>⌘⇧M 快捷收集 / ⌘V 粘贴"] --> B["收件箱与自动归类<br/>自学习项目画像"]
    B --> C["只读源码核实<br/>API 直连工具 / Codex 沙箱"]
    C --> D["智能整理决策<br/>合并 · 拆分 · 同域联动 · 跨天关联"]
    D --> E["晨间执行堆栈<br/>固定 #n · AI Skill · PR 模式"]
```

---

## 核心特性

<table>
  <tr>
    <td width="50%" valign="top">
      <h3>零摩擦随时收集</h3>
      <p>
        macOS 下可在任意应用按 <code>⌘⇧M</code> 呼出原生悬浮快捷收集面板（不抢占、不带出主窗口），或在主窗口任意位置直接 <code>⌘V</code> 粘贴截图，一键标记到<strong>今日</strong>或<strong>明日</strong>。
      </p>
    </td>
    <td width="50%" valign="top">
      <h3>自动项目归类与自学习画像</h3>
      <p>
        直接把截图和需求丢进收件箱即可，无需先切项目。Mornstack 会为每个仓库建立紧凑的页面/模块与 UI 关键词画像，通过无工具分类自动匹配项目，低置信度时提示一键确认并持续学习你的项目别名与业务术语。
      </p>
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <h3>固定 <code>#n</code> 任务编号与跨天关联提示</h3>
      <p>
        任务编号与卡片展示顺序彻底分离：同一项目内每条任务生成即获永久递增 <code>#n</code>，完成、撤销、顺延到明天或一对一重生成均不改号。同项目其他日期未完成任务会作为只读上下文参与规划，卡片上显示可点击的「与昨日 #12 相关」提示，绝不擅自改日期。
      </p>
    </td>
    <td width="50%" valign="top">
      <h3>更聪明的规划：同域联动与解除过时依赖</h3>
      <p>
        定向 <code>@#n</code> 调整不仅沿显式依赖查找，还会自动识别涉及同一文件、接口或业务规则的未完成关联任务（受影响但不强制串行）；重新规划时可主动解除已过时的前置依赖，并继续在缺关键信息时提出阻塞澄清问题。
      </p>
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <h3>外部 AI Skill 联动与项目 PR 模式</h3>
      <p>
        内置本地认证控制接口与零依赖通用 Skill，可一键安装到 <strong>Claude Code</strong>、<strong>Codex</strong>、<strong>Antigravity</strong>，或复制通用安装提示词给 Cursor / Windsurf / Cline 等任意 AI。支持按项目开启 <strong>PR 模式</strong>，强制外部 AI 完成 <code>#n</code> 时登记 PR 编号与完成说明并实时回显到卡片。
      </p>
    </td>
    <td width="50%" valign="top">
      <h3>四种连接方式与 100% 本地数据</h3>
      <p>
        支持 <strong>API 直连（无需 Codex）</strong>、<strong>Codex 直连</strong>、<strong>API + Codex</strong> 与本地 <strong>Magpie</strong> 网关，内置本机代理自动识别。所有待办、计划与截图全部保存在本地 SQLite，并支持按天数一键清理历史归档。
      </p>
    </td>
  </tr>
</table>

---

## AI Skill 联动与项目 PR 模式

Mornstack 运行时会自动在本机环回地址（`127.0.0.1`）启动带随机 Bearer Token 的控制服务（连接配置以 `0600` 权限写入 `control.json`），并内置跨平台零依赖 Skill（[`skills/mornstack`](./skills/mornstack)）与 CLI（`Mornstack ctl ...` / `mornstack-ctl`）。

### 快速接入
1. 保持 **Mornstack** 运行，打开 **设置 → AI Skill 联动**。
2. 点击一键安装到 **Claude Code**、**Codex** 或 **Antigravity**。
3. 使用 **Cursor、Windsurf、OpenCode、Cline、Trae** 等其他 AI 工具？点击 **「复制通用安装提示词」** 直接发给你的 AI，Mornstack 会先自动导出本地 Skill 文件，再由你的 AI 自行完成安装与连通测试。

### 外部 AI 可以直接做什么
- **读取待办堆栈**：按当前工作目录自动匹配项目，查看今日/明日/全部日期的固定 `#n` 待办、前置依赖与跨天关联
- **读取完整上下文（规划 + 原文 + 截图）**：运行 `show <n>` 获取完整执行 Prompt、代码定位证据（`文件:行号`）、**全部原始素材原文**及**本地截图文件路径**，方便多模态 AI 直接看图核对细节
- **一句话标记完成**：对外部 AI 说「完成 `#3`」，桌面端卡片实时同步完成状态与完成说明，且不改变其他任务的 `#n` 编号
- **项目 PR 模式（`PR 模式`）**：在新建项目或项目档案弹窗中开启。开启后，外部 AI 标记 `#n` 完成时后端会强制校验（`pr_required`），必须同时登记 **PR 编号/链接**（如 `#128` 或完整 PR URL）与 **完成情况说明**，并在任务卡片上展示可点击的 PR 徽章与说明。

---

## 安全与只读隔离机制

Mornstack 将仓库源码、聊天记录和截图一律视为不可信数据，在两种后端模式下均严格执行只读隔离：

| 安全边界 | 落实方式 |
| :--- | :--- |
| **API 直连内置只读工具** | 在选定目录内编制索引并提供只读的 `list_files`、`search_files`、`read_file` 工具：不执行任何命令、不写入文件、不跟随符号链接/目录联接，自动排除隐藏目录与密钥文件；自动归类不开放项目文件工具。 |
| **Codex CLI 沙箱探针** | 在 Codex CLI 读取项目任何文件前，先用本地合成样例校验只读范围、写操作拒绝、`.env*`/`.git`/`.codex`/`.ssh`/`.aws`/`*.pem`/`*.key` 拦截、软链/目录联接逃逸拦截与子进程断网。 |
| **本地控制桥接隔离** | 仅绑定 `127.0.0.1` 环回地址，每次启动生成随机 Bearer Token 并以 `0600` 权限写入 `<dataDir>/control.json`，应用退出时自动清理。 |
| **独立配置与系统凭据库** | Codex 以 `--ignore-user-config`、`--ephemeral` 与独立 `CODEX_HOME` 运行并关闭 `web_search`/MCP/hooks/plugins；API Key 加密保存在 **macOS 钥匙串** 或 **Windows 凭据管理器** 中。 |
| **不落盘原始命令输出** | 进度流仅解析脱敏后的阶段、命令/工具摘要、读取文件数与 Token 用量，绝不解码或持久化原始命令输出。 |

---

## 连接方式

在「设置 → 连接」中可按需切换以下模式：

- **API 直连（推荐跨平台开箱即用）**：**无需安装 Codex CLI 或开启 MXC 沙箱。** 填写 Base URL、API Key（如服务要求）和模型 ID，点击「测试」，确认数据授权后保存。同样完整支持项目画像、规划、`@#n` 任务问答与自动归类；服务需兼容 OpenAI **Responses 接口**、函数工具调用与结构化输出（分析截图需模型支持图片输入）。
- **Codex 直连 / Magpie / API + Codex**：使用本机已安装的 **Codex CLI**（可通过 `npm install -g @openai/codex` 安装，或自动发现 `Codex.app` / `ChatGPT.app` / VS Code 插件内置 CLI）。Windows 上通过 Codex CLI 分析项目需 Windows 11 且 [MXC 沙箱](https://learn.chatgpt.com/docs/windows/windows-sandbox#mxc-compatibility)通过只读检查；未通过时可在设置中直接切换至「API 直连」。

---

## 安装与使用

### macOS（推荐）

1. 前往 [**GitHub Releases**](https://github.com/7innng/mornstack/releases) 下载最新的 macOS 发布包（`Mornstack-v*-darwin-arm64.zip`）。
2. 解压后将 **`Mornstack.app`** 拖入 **`应用程序（/Applications）`** 文件夹。
3. 如首次打开遇到 macOS 未签名隔离提示，可在终端执行：
   ```bash
   xattr -cr /Applications/Mornstack.app
   ```
4. 打开 **Mornstack**，在「设置」中配置 **API 直连** 或 **Codex**，按需一键安装 **AI Skill**，添加本地代码仓库即可开始收集与规划。

> **系统要求：** macOS 12.0 及以上版本。

### Windows x64

- 前往 [**GitHub Releases**](https://github.com/7innng/mornstack/releases) 下载免安装版可执行文件（`Mornstack-v*-windows-x64.exe`），或从源码执行 `wails build -platform windows/amd64` 构建（产物位于 `build/bin/Mornstack.exe`）。
- 推荐在设置中选择 **API 直连** 开箱即用（无需安装 Codex CLI 或 MXC）；如需搭配 Codex CLI 进行项目分析，需 Windows 11 且支持 [MXC 沙箱](https://learn.chatgpt.com/docs/windows/windows-sandbox#mxc-compatibility)。

---

## 快速上手与快捷键

1. **添加项目**：在顶部项目切换器添加本地仓库（可按需开启 **PR 模式**），应用会自动建立只读项目画像（技术栈、页面/模块与界面关键词）。
2. **随时丢入素材**：白天遇到问题直接截屏或复制聊天丢进「今日 / 明日」，或交由「自动归类」识别所属项目。
3. **自动规划与细调**：后台自动生成计划或手动触发；查看跨天关联提示、回复阻塞澄清卡片，或在输入框用 `@#n` 针对固定编号的未完成任务问答、定向调整（自动排查同域受影响任务与过时依赖）。
4. **次日逐条执行**：既可手动复制 Prompt 逐条执行，也可直接通过 **Mornstack Skill** 让外部 AI 读取 `#n` 原文/截图并在完成后登记 PR 与说明。

### 常用快捷键

| 快捷键 | 功能 |
| :--- | :--- |
| `⌘⇧M` *（macOS）* | 在任意应用中呼出 / 收起全局悬浮**快捷收集**面板 |
| `⌘1` / `⌘2` *（快捷收集）* | 快速切换收集日期为**今日**或**明日** |
| `⌘V` | 在主窗口任意位置直接粘贴剪贴板截图 |
| `⌘↩` | 提交收集内容，或在 `@#n` 模式下发起只读任务问答 |
| `@#n` | 在输入框引用固定编号的未完成任务，进行源码问答或定向调整 |

---

## 从源码构建

### 环境要求

- **Go** `1.27+`（见 [`go.mod`](./go.mod)）
- **Node.js** `20+` 与 **npm**
- **Wails CLI v2**（`go install github.com/wailsapp/wails/v2/cmd/wails@latest`）

### 构建命令

```bash
# 克隆仓库
git clone https://github.com/7innng/mornstack.git
cd mornstack

# 启动热更新开发环境
wails dev

# 构建 macOS 应用 -> build/bin/Mornstack.app
wails build

# 构建 Windows x64 免安装版 -> build/bin/Mornstack.exe
wails build -platform windows/amd64

# 可选：单独编译本地控制命令行工具
go build ./cmd/mornstack-ctl
```

### 运行测试

```bash
# 后端 Go 测试（含竞态检测）
go test -race -count=1 ./...

# 前端单元测试与交互回归测试
cd frontend && npm test
```

---

## 技术栈与本地数据路径

| 层级 | 技术选型 |
| :--- | :--- |
| **桌面容器** | [Wails v2](https://wails.io/)（Go + 原生 WebView）、macOS Objective-C `NSPanel` 与状态栏图标 |
| **前端界面** | React 19、TypeScript、Tailwind CSS v4、Radix UI、Lucide Icons |
| **本地存储** | 嵌入式 SQLite（`modernc.org/sqlite`，WAL 模式）+ 本地图片归档 |
| **凭据保护** | macOS Keychain（`go-keychain`）与 Windows 凭据管理器（`advapi32.dll`） |
| **AI 联动桥接** | 本地认证 `127.0.0.1` HTTP JSON 服务（`control.json`）、内置通用 Skill（`skills/mornstack`）与 Go CLI（`mornstack-ctl`） |
| **规划引擎** | 直连 Responses API（内置只读项目工具）与本地 `codex exec` 沙箱（JSON Schema 结构化输出、原生多图输入、脱敏进度流） |

**本地数据目录：**
- **macOS：** `~/Library/Application Support/Mornstack/`
- **Windows：** `%APPDATA%\Mornstack\`

---

## 开源协议

本项目基于 [MIT License](./LICENSE) 开源。
