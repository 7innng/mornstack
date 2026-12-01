<div align="center">
  <img src="./build/appicon.png" alt="Mornstack App Icon" width="128" height="128" />

  <h1>Mornstack</h1>

  <p>
    <strong>Drop chats &amp; screenshots today. Wake up to codebase-aware, agent-ready plans tomorrow.</strong>
  </p>

  <p>
    An asynchronous AI Pre-Planner desktop app with verified read-only codebase inspection via Direct Responses API or local Codex CLI.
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

**Mornstack** sits quietly in your menu bar as an asynchronous **AI Pre-Planner**: throw in raw chats and screenshots whenever they happen, let Mornstack inspect your repository strictly **read-only** (via **Direct API** with built-in read-only file tools, or a local **Codex CLI** sandbox), and start your morning with a structured, dependency-ordered stack of copy-and-go execution prompts.

```mermaid
flowchart LR
    A["Chats & Screenshots<br/>⌘⇧M Quick Capture / ⌘V Paste"] --> B["Inbox & Auto-Route<br/>Self-Learning Project Profile"]
    B --> C["Read-Only Inspection<br/>Direct API Tools or Codex Sandbox"]
    C --> D["Smart Triage<br/>Merge · Split · Order · Clarify"]
    D --> E["Morning Execution Stack<br/>Copy Prompts · @#n Q&A · Track"]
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
      <h3>Smart Codebase-Aware Triage</h3>
      <p>
        Before planning, Mornstack inspects actual frontend &amp; backend source files read-only to <strong>merge</strong> overlapping requests, <strong>split</strong> unrelated changes, <strong>order</strong> tasks by dependency, and <strong>flag blocking questions</strong> instead of guessing.
      </p>
    </td>
    <td width="50%" valign="top">
      <h3>Incremental Replanning &amp; <code>@#n</code> Q&amp;A</h3>
      <p>
        New screenshots or answered questions incrementally refine remaining plans while preserving finished work. Reference any unfinished task with <code>@#n</code> to ask codebase-verified questions or selectively adjust that task and its unfinished dependencies.
      </p>
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <h3>Live Progress &amp; Clean Execution Stack</h3>
      <p>
        Watch real-time four-stage progress (<em>Prepare · Explore · Generate · Validate</em>) with sanitized file counters and step summaries. Every task card includes full screenshot/message traceability, verified <code>file:line</code> evidence, one-click prompt copy, and persistent completion ordering.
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

## Security & Read-Only Isolation

Mornstack treats repository content, chat text, and screenshots strictly as untrusted data across both execution backends:

| Boundary | Enforcement |
| :--- | :--- |
| **Direct API Read-Only Tools** | Built-in `list_files`, `search_files`, and `read_file` tools operate strictly inside the selected project directory — no shell execution, no writes, no symlink/junction following, and no hidden directories or secret files. Auto-routing disables project file tools completely. |
| **Codex CLI Sandbox Probe** | Before Codex CLI reads a single file of your repo, Mornstack runs a synthetic capability probe verifying read-only scope, blocked writes, blocked `.env*` / `.git` / `.codex` / `.ssh` / `.aws` / `*.pem` / `*.key`, blocked symlink/junction escapes, and disabled subprocess networking. |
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
4. Launch **Mornstack**, open **Settings** to set up **Direct API** or **Codex**, add a local repository, and start capturing.

> **Minimum Requirement:** macOS 12.0 (Monterey) or later.

### Windows x64

- Download the portable executable from [**GitHub Releases**](https://github.com/7innng/mornstack/releases), or build from source with `wails build -platform windows/amd64` (output at `build/bin/Mornstack.exe`).
- Choose **Direct API** in Settings to run immediately without installing Codex CLI or enabling MXC Sandbox, or use Codex CLI on Windows 11 with [MXC Sandbox](https://learn.chatgpt.com/docs/windows/windows-sandbox#mxc-compatibility).

---

## Quick Start & Shortcuts

1. **Add Projects**: Click the project switcher to link one or more local repositories. Mornstack automatically generates a read-only Project Profile (tech stack, pages/modules, UI keywords).
2. **Capture All Day**: Drop screenshots, bug reports, or chat snippets into **Today** or **Tomorrow** — or let **Auto-Route** file them to the right project.
3. **Plan & Refine**: Let background planning run automatically or trigger it manually. Answer any blocking questions, or type `@#1` in the composer to ask about or adjust a specific unfinished task.
4. **Execute in the Morning**: Copy each ready-to-use prompt into your coding agent of choice and check tasks off as you go.

### Keyboard Shortcuts

| Shortcut | Action |
| :--- | :--- |
| `⌘⇧M` *(macOS)* | Toggle the global floating **Quick Capture** panel from any app |
| `⌘1` / `⌘2` *(Quick Capture)* | Switch target date between **Today** and **Tomorrow** |
| `⌘V` | Paste clipboard screenshots anywhere in the main window |
| `⌘↩` | Submit capture, or run read-only `@#n` task Q&A |
| `@#n` | Mention an unfinished task in the composer to ask questions or regenerate |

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
| **Planning Engine** | Direct Responses API with built-in read-only project tools & local `codex exec` sandbox with JSON Schema structured output and multi-image input |

**Local Data Locations:**
- **macOS:** `~/Library/Application Support/Mornstack/`
- **Windows:** `%APPDATA%\Mornstack\`

---

## License

Released under the [MIT License](./LICENSE).
