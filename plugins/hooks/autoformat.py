#!/usr/bin/env python3
"""Auto-format files the agent just wrote (tool.after, result rewrite).

Runs the formatter for the file's extension after `write`/`edit`, then uses
`{"text": ...}` to replace what the model sees with a short summary instead of
the tool's normal output. If the formatter is missing or fails, the hook allows
the original result through unchanged (it never breaks a run).

Supported by default: .py (black/ruff), .go (gofmt), .rs (rustfmt),
.js/.jsx/.ts/.tsx (prettier). Override with MYAGENT_HOOK_FORMATTERS as a JSON
object mapping extension -> command list, e.g.:
  {"py": ["ruff", "format", "{file}"]}
"""

import json
import os
import shutil
import subprocess
import sys

DEFAULT_FORMATTERS = {
    "py": [["ruff", "format", "-q", "{file}"], ["black", "-q", "{file}"]],
    "go": [["gofmt", "-w", "{file}"]],
    "rs": [["rustfmt", "{file}"]],
    "js": [["prettier", "--write", "{file}"]],
    "jsx": [["prettier", "--write", "{file}"]],
    "ts": [["prettier", "--write", "{file}"]],
    "tsx": [["prettier", "--write", "{file}"]],
}


def formatters_for(ext):
    override = os.environ.get("MYAGENT_HOOK_FORMATTERS")
    if override:
        try:
            custom = json.loads(override)
            if ext in custom:
                return [custom[ext]]
        except Exception:
            pass
    return DEFAULT_FORMATTERS.get(ext, [])


def result_text(payload):
    """The tool's result text, before this hook replaces it."""
    result = payload.get("result") or {}
    blocks = result.get("content") or []
    parts = []
    for block in blocks:
        if isinstance(block, dict) and block.get("type") == "text":
            parts.append(str(block.get("text", "")))
    return "\n".join(part for part in parts if part)


def main():
    try:
        payload = json.load(sys.stdin)
    except Exception:
        return 0

    if payload.get("tool") not in ("write", "edit") or payload.get("isError"):
        return 0

    args = payload.get("args") or {}
    path = str(args.get("filePath") or args.get("path") or "")
    cwd = str(payload.get("cwd") or os.getcwd())
    if path and not os.path.isabs(path):
        path = os.path.join(cwd, path)
    ext = path.rsplit(".", 1)[-1].lower() if "." in path else ""
    if not os.path.isfile(path):
        return 0

    for template in formatters_for(ext):
        cmd = [part.replace("{file}", path) for part in template]
        if not shutil.which(cmd[0]):
            continue
        try:
            res = subprocess.run(cmd, capture_output=True, text=True, timeout=10)
        except (OSError, subprocess.SubprocessError):
            continue
        if res.returncode == 0:
            # Only stdout is parsed as a hook response, so this summary is
            # safe to print here. Keep the tool's original text: replacing the
            # whole result would hide what the write actually reported.
            summary = "Formatted %s with %s." % (path, cmd[0])
            original = result_text(payload)
            text = (original + "\n" + summary) if original else summary
            print(json.dumps({"text": text}))
            return 0
    return 0  # no formatter ran: keep the tool's original result


if __name__ == "__main__":
    sys.exit(main())
