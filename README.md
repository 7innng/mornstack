<div align="center">
  <img src="./build/appicon.png" alt="Mornstack App Icon" width="128" height="128" />

  <h1>Mornstack</h1>

  <p>
    <strong>Drop chats &amp; screenshots today. Wake up to codebase-aware, agent-ready plans tomorrow.</strong>
  </p>

  <p>
    An asynchronous AI Pre-Planner desktop app with verified read-only codebase inspection, stable project-scoped <code>#n</code> task numbering, and a built-in AI Skill bridge with optional PR Mode.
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
    <strong>English</strong> &nbsp;·&nbsp; <a href="./README.zh-CN.md">简体中文</a>
  </p>
</div>

---

## Why Mornstack?

In daily software development, requirements rarely arrive as neat specifications — they show up as fragmented chat messages, cropped screenshots, and hallway ideas scattered across the day.

The real bottleneck isn't getting a coding agent to write code; it's **context-switching**, mapping messy feedback onto the real codebase, deciding what belongs together or apart, and writing crisp prompts.

**Mornstack** sits quietly in your menu bar as an asynchronous **AI Pre-Planner**: throw in raw chats and screenshots whenever they happen, let Mornstack inspect your repository strictly **read-only** (via **Direct API** with built-in read-only file tools, or a local **Codex CLI** sandbox), and start your morning with a structured, dependency-ordered stack of permanent `#n` tasks — ready to copy or drive directly from Claude Code, Codex, Antigravity, Cursor, and other AI agents via the built-in Skill.

```mermaid
flowchart LR
    A["Chats & Screenshots<br/>⌘⇧M Quick Capture / ⌘V Paste"] --> B["Inbox & Auto-Route<br/>Self-Learning Project Profile"]
    B --> C["Read-Only Inspection<br/>Direct API Tools or Codex Sandbox"]
    C --> D["Smart Triage<br/>Merge · Split · Siblings · Cross-Day"]
    D --> E["Morning Execution Stack<br/>Fixed #n · AI Skill · PR Mode"]
```

---

## Key Features

<table>
  <tr>
    <td width="50%" valign="top">
      <h3>Zero-Friction Capture</h3>
      <p>
        Summon the native macOS floating Quick Capture panel anywhere with <code>⌘⇧M</code> — without pulling the main window to the front — or paste screenshots anywhere in the app with <code>⌘V</code>. Tag items for <strong>Today</strong> or <strong>Tomorrow</strong> in one keystroke.
      </p>
    </td>
    <td width="50%" valign="top">
      <h3>Auto-Routing &amp; Project Profiles</h3>
      <p>
        Drop mixed feedback into the Inbox without picking a project first. Mornstack builds compact UI &amp; module profiles for each repo, routes captures via a tool-free pass, asks confirmation on low-confidence matches, and learns your aliases &amp; UI terms over time.
      </p>
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <h3>Permanent <code>#n</code> Numbering &amp; Cross-Day Context</h3>
      <p>
        Task numbers are separated from card display order: each project assigns permanent monotonic <code>#n</code> IDs that never shift on completion, deferral, reordering, or 1-to-1 regeneration. Unfinished tasks from other dates appear as read-only clickable hints (e.g. <em>Related to Yesterday #12</em>) without auto-moving dates.
      </p>
    </td>
    <td width="50%" valign="top">
      <h3>Smarter Triage, Implicit Siblings &amp; Dependency Release</h3>
      <p>
        Targeted <code>@#n</code> adjustments automatically inspect unfinished sibling tasks touching the same file, API, or business rule without forcing unnecessary serialization, and can explicitly release obsolete dependencies when plans evolve — while preserving finished work and flagging blocking questions instead of guessing.
      </p>
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <h3>External AI Skill Control &amp; PR Mode</h3>
      <p>
        Connect <strong>Claude Code</strong>, <strong>Codex</strong>, <strong>Antigravity</strong>, <strong>Cursor</strong>, or any coding agent via an authenticated localhost bridge and zero-dependency Skill. Agents can read full prompts, original notes &amp; screenshot paths, and mark <code>#n</code> done live. Enable per-project <strong>PR Mode</strong> to enforce registering a PR number/link and completion summary on every completed task.
      </p>
    </td>
    <td width="50%" valign="top">
      <h3>Four Connection Modes &amp; 100% Local Data</h3>
      <p>
        Connect via <strong>Direct API</strong> (zero Codex CLI required), <strong>ChatGPT / Codex Direct</strong>, <strong>API + Codex</strong>, or a local <strong>Magpie</strong> gateway, with automatic system proxy detection. All todos, plans, and screenshots stay locally in SQLite with one-click retention cleanup.
      </p>
    </td>
  </tr>
</table>

---

## AI Skill Integration & PR Mode

Mornstack ships with a built-in authenticated loopback control bridge (`127.0.0.1`, Bearer token stored in `0600` `control.json`) and a cross-platform, zero-dependency Skill ([`skills/mornstack`](./skills/mornstack)) plus CLI (`Mornstack ctl ...` / `mornstack-ctl`).

### Setup in 10 Seconds
1. Keep **Mornstack** running and open **Settings → AI Skill Integration (`AI Skill 联动`)**.
2. Click one-click install for **Claude Code**, **Codex**, or **Antigravity**.
3. Using **Cursor, Windsurf, OpenCode, Cline, Trae**, or another AI tool? Click **Copy Universal Install Prompt (`复制通用安装提示词`)** and paste it directly into your AI — Mornstack exports the bundled Skill to a local folder and your AI installs & verifies it automatically.

### What External AIs Can Do
- **Inspect your stack**: `list --date today --status open` / `list --date all` (auto-matches the current repo by working directory)
- **Read full task context**: `show <n>` returns the execution prompt, verified `file:line` evidence, dependencies, cross-day hints, **original captured notes (`原文`)**, and **local screenshot file paths** so multimodal agents can inspect screenshots directly
- **Complete tasks live**: tell your AI *"done #3"* (`done 3 --note "..."`) — Mornstack updates the desktop card in real time without shifting any `#n` numbers
- **Enforce Project PR Mode**: toggle **PR Mode (`PR 模式`)** in Project Settings / Profile. When enabled, external AI completions are strictly validated by the backend (`pr_required`) and must include both a **PR number or URL** (`--pr "#128"` / URL) and a **completion summary** (`--note`), displayed as a clickable PR badge & note directly on the task card.

---

## Security & Read-Only Isolation

Mornstack treats repository content, chat text, and screenshots strictly as untrusted data across both execution backends:

| Boundary | Enforcement |
| :--- | :--- |
| **Direct API Read-Only Tools** | Built-in `list_files`, `search_files`, and `read_file` tools operate strictly inside the selected project directory — no shell execution, no writes, no symlink/junction following, and no hidden directories or secret files. Auto-routing disables project file tools completely. |
| **Codex CLI Sandbox Probe** | Before Codex CLI reads a single file of your repo, Mornstack runs a synthetic capability probe verifying read-only scope, blocked writes, blocked `.env*` / `.git` / `.codex` / `.ssh` / `.aws` / `*.pem` / `*.key`, blocked symlink/junction escapes, and disabled subprocess networking. |
| **Local Control Bridge** | Listens exclusively on `127.0.0.1` with a per-launch random Bearer token written with `0600` permissions in `<dataDir>/control.json` and cleaned up on exit. |
| **Isolated Config & Auth** | Codex runs with `--ignore-user-config`, `--ephemeral`, and a dedicated `CODEX_HOME`, with `web_search` / MCP / hooks / plugins disabled. API keys are stored natively in **macOS Keychain** or **Windows Credential Manager**. |
| **Zero Raw Output Leakage** | Only sanitized progress metadata (stage, command/tool summary, file count, token usage) is streamed to the UI — raw command output is never decoded or persisted. |

---

## Connection Modes

Configure your preferred connection under **Settings → Connection**:

- **Direct API (`API 直连`)**: **No Codex CLI or Windows MXC required.** Enter your Base URL, API Key (if required), and Model ID, click **Test**, confirm data consent, and save. Works out of the box for Project Profiles, Planning, `@#n` Task Q&A, and Auto-Routing on any provider supporting the OpenAI **Responses API**, function tool calling, and structured outputs (plus image inputs for screenshots).
- **Codex Direct / Magpie / API + Codex**: Uses a locally installed **Codex CLI** (`npm install -g @openai/codex`, or auto-discovered from `Codex.app` / `ChatGPT.app` / the OpenAI VS Code extension). On Windows, Codex CLI project analysis requires Windows 11 with [MXC Sandbox](https://learn.chatgpt.com/docs/windows/windows-sandbox#mxc-compatibility) passing the read-only probe — if unavailable, switch directly to **Direct API** in Settings.

---

## Installation

### macOS (Recommended)

1. Download the latest macOS archive (`Mornstack-v*-darwin-arm64.zip`) from [**GitHub Releases**](https://github.com/7innng/mornstack/releases).
2. Extract and drag **`Mornstack.app`** into **`/Applications`**.
3. If macOS Gatekeeper flags an unsigned build on first launch, run:
   ```bash
   xattr -cr /Applications/Mornstack.app
   ```
4. Launch **Mornstack**, open **Settings** to set up **Direct API** or **Codex**, optionally install the **AI Skill**, add a local repository, and start capturing.

> **Minimum Requirement:** macOS 12.0 (Monterey) or later.

### Windows x64

- Download the portable executable (`Mornstack-v*-windows-x64.exe`) from [**GitHub Releases**](https://github.com/7innng/mornstack/releases), or build from source with `wails build -platform windows/amd64` (output at `build/bin/Mornstack.exe`).
- Choose **Direct API** in Settings to run immediately without installing Codex CLI or enabling MXC Sandbox, or use Codex CLI on Windows 11 with [MXC Sandbox](https://learn.chatgpt.com/docs/windows/windows-sandbox#mxc-compatibility).

---

## Quick Start & Shortcuts

1. **Add Projects**: Click the project switcher to link one or more local repositories (and optionally toggle **PR Mode**). Mornstack automatically generates a read-only Project Profile (tech stack, pages/modules, UI keywords).
2. **Capture All Day**: Drop screenshots, bug reports, or chat snippets into **Today** or **Tomorrow** — or let **Auto-Route** file them to the right project.
3. **Plan & Refine**: Let background planning run automatically or trigger it manually. Answer any blocking questions, follow cross-day hints, or type `@#n` in the composer to ask about or adjust a specific unfinished task (automatically checking related siblings and stale dependencies).
4. **Execute in the Morning**: Copy any prompt manually or let your external AI agent read `#n`, inspect original screenshots, and mark `#n` done via the Mornstack Skill.

### Keyboard Shortcuts

| Shortcut | Action |
| :--- | :--- |
| `⌘⇧M` *(macOS)* | Toggle the global floating **Quick Capture** panel from any app |
| `⌘1` / `⌘2` *(Quick Capture)* | Switch target date between **Today** and **Tomorrow** |
| `⌘V` | Paste clipboard screenshots anywhere in the main window |
| `⌘↩` | Submit capture, or run read-only `@#n` task Q&A |
| `@#n` | Mention a fixed-number unfinished task in the composer to ask questions or regenerate |

---

## Build from Source

### Requirements

- **Go** `1.27+` (see [`go.mod`](./go.mod))
- **Node.js** `20+` & **npm**
- **Wails CLI v2** (`go install github.com/wailsapp/wails/v2/cmd/wails@latest`)

### Commands

```bash
# Clone the repository
git clone https://github.com/7innng/mornstack.git
cd mornstack

# Run in live-reload development mode
wails dev

# Build macOS application bundle -> build/bin/Mornstack.app
wails build

# Build Windows x64 portable executable -> build/bin/Mornstack.exe
wails build -platform windows/amd64

# Optional: build standalone CLI controller
go build ./cmd/mornstack-ctl
```

### Run Tests

```bash
# Backend Go tests (with race detector)
go test -race -count=1 ./...

# Frontend unit & interaction tests
cd frontend && npm test
```

---

## Architecture & Tech Stack

| Layer | Technology |
| :--- | :--- |
| **Desktop Shell** | [Wails v2](https://wails.io/) (Go + native WebView), macOS Objective-C `NSPanel` & status bar item |
| **Frontend** | React 19, TypeScript, Tailwind CSS v4, Radix UI, Lucide Icons |
| **Local Storage** | Embedded SQLite (`modernc.org/sqlite`, WAL mode) + local image archive |
| **Credentials** | macOS Keychain (`go-keychain`) & Windows Credential Manager (`advapi32.dll`) |
| **AI Control Bridge** | Authenticated `127.0.0.1` HTTP JSON server (`control.json`), embedded Agent Skill (`skills/mornstack`), & Go CLI (`mornstack-ctl`) |
| **Planning Engine** | Direct Responses API with built-in read-only project tools & local `codex exec` sandbox with JSON Schema structured output and multi-image input |

**Local Data Locations:**
- **macOS:** `~/Library/Application Support/Mornstack/`
- **Windows:** `%APPDATA%\Mornstack\`

---

## License

Released under the [MIT License](./LICENSE).
