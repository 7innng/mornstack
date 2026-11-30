# Mornstack

> **Drop chats & screenshots today. Wake up to codebase-aware, agent-ready plans tomorrow.**
>
> 白天随手丢进零散聊天记录与截图，后台由本地 Coding Agent（优先支持 Codex / GPT）只读理解项目代码并自动决策**合并、拆分、排序与缺信息预警**，次日一条条复制即可直接开干。

🚧 **Work in Progress** — Currently in early design and setup.

## Why Mornstack?

In daily development, requirements rarely arrive as clean specs — they show up as scattered chat messages and screenshots across the day. The real friction isn't letting a coding agent write code; it's context-switching, mapping messy feedback onto the codebase, figuring out which requests belong together, and crafting crisp prompts.

**Mornstack** acts as an asynchronous **AI Pre-Planner** on macOS:

1. **Zero-Friction Capture**: Paste screenshots + chat snippets anytime and tag them as **Today** or **Tomorrow**.
2. **Read-Only Codebase-Aware Planning**: Connects to your local Coding Agent (starting with **Codex CLI / GPT**) in strict `read-only` sandbox mode to inspect the target repository before planning.
3. **Smart Triage (Merge / Split / Order / Clarify)**:
   - **Merge** scattered feedback touching the same component or module into one cohesive task.
   - **Split** bundled messages touching unrelated domains or different risk levels into clean, atomic steps.
   - **Order** tasks by dependency.
   - **Flag Clarifications** instead of guessing when chat logs or screenshots lack key context.
4. **Morning Execution Stack**: Wake up to a neat stack of ready-to-copy prompts with full traceability back to the original screenshots and messages.

## Planned Tech Stack (v0.1)

- **Desktop App**: macOS native app via Go + React (Wails)
- **Local Storage**: SQLite + local image archive
- **Agent Engine**: Local `codex exec` (read-only sandbox, native multi-image input, JSON Schema structured output)

## License

[MIT](./LICENSE)
