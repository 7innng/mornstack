---
name: mornstack
description: Control the local Mornstack desktop app to read project tasks (#n), full original captured notes & screenshots, and mark tasks done (with PR number & completion notes enforced when PR mode is enabled). Use whenever the user mentions Mornstack, references a task like "#3" / "做 #3" / "完成 #3", or asks to inspect today's/tomorrow's Mornstack todos and source screenshots.
---

# Mornstack AI Control Skill

Use this skill to read Mornstack's task stack, inspect original captured chat logs & screenshots, and update task completion status directly inside the running Mornstack desktop app.

## Helper Script

Run the bundled cross-platform script (Python 3 stdlib only, works on macOS & Windows with zero dependencies):

```bash
python3 "<skill_dir>/scripts/mornstack.py" <command> [args...]
```

Replace `<skill_dir>` with the directory containing this `SKILL.md`. On Windows where `python3` is unavailable, use `python`.

Every command automatically detects the current Mornstack project from `--cwd "$PWD"` (default: current working directory). Pass `--project "<name>"` only when operating on a different project.

## Core Commands

1. **List projects & check PR mode**:
   ```bash
   python3 "<skill_dir>/scripts/mornstack.py" projects --cwd "$PWD"
   ```
2. **List tasks for today / tomorrow / all dates**:
   ```bash
   python3 "<skill_dir>/scripts/mornstack.py" list --date today --status open
   python3 "<skill_dir>/scripts/mornstack.py" list --date all
   ```
   Task numbers (`#1`, `#2`, `#12`, ...) are **permanent project-scoped numbers** — completing, reopening, or moving a task never changes its `#n`.
3. **Read full details, prompt, original captured text (`原文`), and screenshot paths for `#n`**:
   ```bash
   python3 "<skill_dir>/scripts/mornstack.py" show 3
   ```
   - Always run `show <n>` before implementing a task so you see:
     - The full execution prompt & verified code evidence (`path:line`)
     - Dependencies (`#k`) and cross-day related hints (`与昨日 #12 相关`)
     - The **original captured notes (`原文`)** and local file paths to any attached **screenshots** (inspect those image files with your file-reading tool when available!)
     - Whether the project has **PR Mode (`PR模式`)** enabled
4. **Read raw captured materials (`原文`) for a date**:
   ```bash
   python3 "<skill_dir>/scripts/mornstack.py" sources --date today
   ```
5. **Mark `#n` completed (`完成 #n`)**:
   ```bash
   python3 "<skill_dir>/scripts/mornstack.py" done 3 --note "简明说明已完成内容与验证结果"
   ```
   With PR Mode enabled:
   ```bash
   python3 "<skill_dir>/scripts/mornstack.py" done 3 --pr "#128" --pr-url "https://github.com/org/repo/pull/128" --note "已完成功能改造并通过单测，已提交 PR #128"
   ```
6. **Reopen `#n` / Capture a follow-up todo**:
   ```bash
   python3 "<skill_dir>/scripts/mornstack.py" undone 3
   python3 "<skill_dir>/scripts/mornstack.py" capture --date tomorrow --text "补充边界用例"
   ```

## Mandatory Workflow Rules

### When the user says "看看待办" / "做 #n" / "读取 #n 原文"
1. Run `list` or `show <n>` (add `--json` if you want structured fields).
2. If `show <n>` lists local screenshot paths, inspect the screenshots directly so no visual requirement is missed.
3. Check `dependencies` and `relatedTasks` (cross-day context) before editing code.

### When the user says "完成 #n" (CRITICAL — PR Mode Enforcement)
1. First check whether the project has **PR Mode (`prMode: true`)** enabled (returned by `projects`, `list`, and `show <n>`).
2. **If PR Mode is OFF**:
   - Run `done <n> --note "<concise summary of changes and verification>"`.
3. **If PR Mode is ON**:
   - **NEVER** mark `#n` done without a real PR number and a clear completion summary.
   - Check if a PR already exists for the current branch (e.g., `gh pr view --json number,url`) or, if the user asked you to submit/finish the work, push the branch and create the PR (or ask the user for the PR number if they prefer to create it themselves).
   - Once you have the PR number (and optional URL), run:
     ```bash
     python3 "<skill_dir>/scripts/mornstack.py" done <n> --pr "<PR number or URL>" --note "<clear summary of what was implemented and verified>"
     ```
   - Mornstack's backend enforces PR Mode (`pr_required` error) and updates the desktop UI live with the registered PR badge and completion note.

## Troubleshooting
- If the script says `Mornstack 桌面应用未运行`, ask the user to open Mornstack first (the running app exposes a localhost-only authenticated control bridge in `control.json`).
- Add `--json` to any command for machine-readable output.
