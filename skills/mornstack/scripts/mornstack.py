#!/usr/bin/env python3
"""Cross-platform zero-dependency control client for Mornstack desktop app."""

from __future__ import annotations

import argparse
import json
import os
import platform
import sys
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path


def default_control_file() -> Path:
    override = os.environ.get("MORNSTACK_CONTROL_FILE", "").strip()
    if override:
        return Path(override)
    system = platform.system()
    if system == "Darwin":
        return Path.home() / "Library" / "Application Support" / "Mornstack" / "control.json"
    if system == "Windows":
        appdata = os.environ.get("APPDATA", "")
        if appdata:
            return Path(appdata) / "Mornstack" / "control.json"
    xdg = os.environ.get("XDG_CONFIG_HOME", "")
    if xdg:
        return Path(xdg) / "Mornstack" / "control.json"
    return Path.home() / ".config" / "Mornstack" / "control.json"


def load_connection(control_file: str | None) -> tuple[str, str]:
    path = Path(control_file) if control_file else default_control_file()
    if not path.is_file():
        raise RuntimeError(
            f"Mornstack 桌面应用未运行（未找到 {path}），请先打开 Mornstack 后重试。"
        )
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
        url = str(data["url"]).rstrip("/")
        token = str(data["token"])
        if not url or not token:
            raise ValueError("empty fields")
        return url, token
    except Exception as exc:
        raise RuntimeError(f"无法解析 Mornstack 控制配置 {path}：{exc}") from exc


def request_api(
    base_url: str,
    token: str,
    method: str,
    path: str,
    query: dict[str, str] | None = None,
    body: dict | None = None,
) -> dict:
    url = base_url + path
    if query:
        filtered = {k: v for k, v in query.items() if v != ""}
        if filtered:
            url += "?" + urllib.parse.urlencode(filtered)
    data = json.dumps(body).encode("utf-8") if body is not None else None
    headers = {"Authorization": f"Bearer {token}"}
    if data is not None:
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=15) as resp:
            raw = resp.read().decode("utf-8")
            return json.loads(raw) if raw else {}
    except urllib.error.HTTPError as err:
        raw = err.read().decode("utf-8", errors="replace")
        try:
            payload = json.loads(raw)
            code = payload.get("code", "")
            msg = payload.get("message", raw)
            raise RuntimeError(f"[{code}] {msg}" if code else msg)
        except json.JSONDecodeError:
            raise RuntimeError(f"HTTP {err.code}: {raw.strip()}") from err
    except urllib.error.URLError as err:
        raise RuntimeError(
            "无法连接本地 Mornstack 桌面应用，请确认 Mornstack 正在运行。"
        ) from err


def parse_number(raw: str) -> int:
    clean = raw.strip().lstrip("#")
    if not clean.isdigit() or int(clean) <= 0:
        raise RuntimeError(f"无效的任务编号：{raw!r}（示例：3 或 #3）")
    return int(clean)


def format_projects(res: dict) -> str:
    projects = res.get("projects") or []
    matched = (res.get("matchedProject") or {}).get("id")
    if not projects:
        return "暂无已登记项目。"
    lines = []
    for p in projects:
        tags = []
        if matched and p.get("id") == matched:
            tags.append("当前目录")
        if p.get("prMode"):
            tags.append("PR模式")
        tag_str = f" [{' · '.join(tags)}]" if tags else ""
        lines.append(f"- {p['name']}{tag_str} ({p['path']})")
    return "\n".join(lines)


def format_list(res: dict) -> str:
    project = res["project"]
    pr_text = "已开启（标记完成需登记 PR 编号并说明完成情况）" if project.get("prMode") else "关闭"
    lines = [f"# {project['name']} ({res['date']}) · PR模式：{pr_text}", ""]
    tasks = res.get("tasks") or []
    if not tasks:
        lines.append("当前条件下没有任务。")
        return "\n".join(lines)
    for t in tasks:
        box = "[x]" if t.get("done") else ("[!]" if t.get("blocked") else "[ ]")
        meta = []
        if res["date"] == "all":
            meta.append(t["targetDate"])
        dep_nums = t.get("dependencyNumbers") or []
        if dep_nums:
            meta.append("依赖 " + ",".join(f"#{n}" for n in dep_nums))
        if t.get("prNumber"):
            meta.append(f"PR {t['prNumber']}")
        for rel in t.get("relatedTasks") or []:
            meta.append(f"关联 {rel.get('targetDate', '')} #{rel.get('number', '')}")
        suffix = f"  ({' · '.join(meta)})" if meta else ""
        lines.append(f"- {box} #{t['number']} {t['title']}{suffix}")
        if t.get("completionNote"):
            lines.append(f"    完成说明：{t['completionNote']}")
    return "\n".join(lines)


def format_detail(res: dict) -> str:
    project = res["project"]
    task = res["task"]
    status = "已完成" if task.get("done") else ("阻塞中" if task.get("blocked") else "待执行")
    pr_mode = "已开启" if project.get("prMode") else "关闭"
    lines = [
        f"# #{task.get('number', '')} {task['title']}",
        f"项目：{project['name']} ({project['path']}) | 日期：{res['targetDate']} | 状态：{status} | PR模式：{pr_mode}",
    ]
    if task.get("prNumber"):
        pr_info = task["prNumber"]
        if task.get("prUrl"):
            pr_info += f" ({task['prUrl']})"
        lines.append(f"已登记 PR：{pr_info}")
    if task.get("completionNote"):
        lines.append(f"完成说明：{task['completionNote']}")
    deps = res.get("dependencies") or []
    if deps:
        lines.append("\n## 前置依赖")
        for d in deps:
            st = "已完成" if d.get("done") else "未完成"
            lines.append(f"- #{d['number']} {d['title']} ({st})")
    rels = task.get("relatedTasks") or []
    if rels:
        lines.append("\n## 跨天关联任务（仅供参考）")
        for rel in rels:
            lines.append(f"- {rel.get('targetDate', '')} #{rel.get('number', '')} {rel.get('title', '')}：{rel.get('reason', '')}")
    lines.append(f"\n## 执行说明 (Prompt)\n{task['prompt']}")
    evidence = task.get("evidence") or []
    if evidence:
        lines.append("\n## 代码定位证据")
        for ev in evidence:
            lines.append(f"- {ev['path']}:{ev['line']} — {ev['note']}")
    sources = res.get("sources") or []
    if sources:
        lines.append("\n## 原始素材（原文与截图）")
        for idx, src in enumerate(sources, 1):
            lines.append(f"### 原文 {idx} ({src['targetDate']})\n{src.get('text', '')}")
            for im in src.get("images") or []:
                if im.get("path"):
                    lines.append(f"- 截图：{im['path']}")
    task_imgs = res.get("taskImages") or []
    if task_imgs:
        lines.append("\n## 任务附图")
        for im in task_imgs:
            if im.get("path"):
                lines.append(f"- {im['path']}")
    questions = res.get("questions") or []
    if questions:
        lines.append("\n## 相关澄清")
        for q in questions:
            ans = q.get("answer") or "待澄清"
            lines.append(f"- 问：{q['question']} | 答：{ans}")
    return "\n".join(lines)


def format_sources(res: dict) -> str:
    project = res["project"]
    lines = [f"# {project['name']} 原始素材 ({res['date']})", ""]
    sources = res.get("sources") or []
    if not sources:
        lines.append("当日没有原始素材。")
        return "\n".join(lines)
    for idx, src in enumerate(sources, 1):
        nums = src.get("taskNumbers") or []
        ref = " -> " + ", ".join(f"#{n}" for n in nums) if nums else ""
        lines.append(f"## [{idx}]{ref}\n{src.get('text', '')}")
        for im in src.get("images") or []:
            if im.get("path"):
                lines.append(f"- 截图：{im['path']}")
        lines.append("")
    return "\n".join(lines)


def main() -> int:
    parser = argparse.ArgumentParser(description="Control local Mornstack desktop app")
    sub = parser.add_subparsers(dest="cmd", required=True)

    def add_common(p: argparse.ArgumentParser, with_project: bool = True) -> None:
        if with_project:
            p.add_argument("--project", default="", help="Project name, ID, or path")
        p.add_argument("--cwd", default=os.getcwd(), help="Working directory for project matching")
        p.add_argument("--json", dest="as_json", action="store_true", help="Output raw JSON")
        p.add_argument("--control-file", default="", help="Override control.json path")

    p_proj = sub.add_parser("projects", help="List projects")
    add_common(p_proj, with_project=False)

    p_list = sub.add_parser("list", aliases=["tasks"], help="List tasks")
    add_common(p_list)
    p_list.add_argument("--date", default="today", help="today | tomorrow | yesterday | all | YYYY-MM-DD")
    p_list.add_argument("--status", default="all", help="all | open | done")

    p_show = sub.add_parser("show", aliases=["get"], help="Show task #n details & original sources")
    p_show.add_argument("number", help="Task number (e.g. 3 or #3)")
    add_common(p_show)

    p_src = sub.add_parser("sources", aliases=["inbox"], help="List raw captured materials")
    add_common(p_src)
    p_src.add_argument("--date", default="today", help="today | tomorrow | yesterday | YYYY-MM-DD")

    p_done = sub.add_parser("done", aliases=["complete"], help="Mark task #n completed")
    p_done.add_argument("number", help="Task number (e.g. 3 or #3)")
    p_done.add_argument("--pr", default="", help="PR number or URL (required in PR mode)")
    p_done.add_argument("--pr-url", default="", help="Optional PR URL")
    p_done.add_argument("--note", default="", help="Completion summary note")
    add_common(p_done)

    p_undone = sub.add_parser("undone", aliases=["reopen"], help="Reopen task #n")
    p_undone.add_argument("number", help="Task number (e.g. 3 or #3)")
    add_common(p_undone)

    p_pr = sub.add_parser("pr-mode", help="Enable or disable project PR mode")
    p_pr.add_argument("state", choices=["on", "off"], help="on or off")
    add_common(p_pr)

    p_cap = sub.add_parser("capture", help="Capture a new todo into Mornstack")
    p_cap.add_argument("--text", required=True, help="Todo text")
    p_cap.add_argument("--date", default="today", help="today | tomorrow | YYYY-MM-DD")
    add_common(p_cap)

    args = parser.parse_args()
    try:
        base_url, token = load_connection(args.control_file or None)
        cmd = args.cmd
        if cmd == "projects":
            res = request_api(base_url, token, "GET", "/v1/projects", {"cwd": args.cwd})
            print(json.dumps(res, ensure_ascii=False, indent=2) if args.as_json else format_projects(res))
        elif cmd in ("list", "tasks"):
            res = request_api(
                base_url,
                token,
                "GET",
                "/v1/tasks",
                {"project": args.project, "cwd": args.cwd, "date": args.date, "status": args.status},
            )
            print(json.dumps(res, ensure_ascii=False, indent=2) if args.as_json else format_list(res))
        elif cmd in ("show", "get"):
            num = parse_number(args.number)
            res = request_api(
                base_url,
                token,
                "GET",
                "/v1/tasks/by-number",
                {"project": args.project, "cwd": args.cwd, "number": str(num)},
            )
            print(json.dumps(res, ensure_ascii=False, indent=2) if args.as_json else format_detail(res))
        elif cmd in ("sources", "inbox"):
            res = request_api(
                base_url,
                token,
                "GET",
                "/v1/sources",
                {"project": args.project, "cwd": args.cwd, "date": args.date},
            )
            print(json.dumps(res, ensure_ascii=False, indent=2) if args.as_json else format_sources(res))
        elif cmd in ("done", "complete"):
            num = parse_number(args.number)
            res = request_api(
                base_url,
                token,
                "POST",
                "/v1/tasks/complete",
                body={
                    "project": args.project,
                    "cwd": args.cwd,
                    "number": num,
                    "done": True,
                    "prNumber": args.pr,
                    "prUrl": args.pr_url,
                    "note": args.note,
                    "completedBy": "ai",
                },
            )
            if args.as_json:
                print(json.dumps(res, ensure_ascii=False, indent=2))
            else:
                t = res["task"]
                extra = f" · PR {t['prNumber']}" if t.get("prNumber") else ""
                print(f"已完成 #{t['number']} {t['title']}{extra}")
                if t.get("completionNote"):
                    print(f"完成说明：{t['completionNote']}")
        elif cmd in ("undone", "reopen"):
            num = parse_number(args.number)
            res = request_api(
                base_url,
                token,
                "POST",
                "/v1/tasks/complete",
                body={
                    "project": args.project,
                    "cwd": args.cwd,
                    "number": num,
                    "done": False,
                    "completedBy": "ai",
                },
            )
            if args.as_json:
                print(json.dumps(res, ensure_ascii=False, indent=2))
            else:
                t = res["task"]
                print(f"已恢复未完成：#{t['number']} {t['title']}")
        elif cmd == "pr-mode":
            res = request_api(
                base_url,
                token,
                "POST",
                "/v1/projects/pr-mode",
                body={"project": args.project, "cwd": args.cwd, "enabled": args.state == "on"},
            )
            if args.as_json:
                print(json.dumps(res, ensure_ascii=False, indent=2))
            else:
                p = res["project"]
                print(f"项目「{p['name']}」PR 模式已{'开启' if p.get('prMode') else '关闭'}。")
        elif cmd == "capture":
            res = request_api(
                base_url,
                token,
                "POST",
                "/v1/todos",
                body={"project": args.project, "cwd": args.cwd, "date": args.date, "text": args.text},
            )
            if args.as_json:
                print(json.dumps(res, ensure_ascii=False, indent=2))
            else:
                td = res["todo"]
                print(f"已添加到 {td['targetDate']}：{td['text']}")
        return 0
    except Exception as exc:
        if getattr(args, "as_json", False):
            print(json.dumps({"error": str(exc)}, ensure_ascii=False), file=sys.stderr)
        else:
            print(f"错误: {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
