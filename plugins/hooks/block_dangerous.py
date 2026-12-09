#!/usr/bin/env python3
"""Deny dangerous shell commands (tool.before).

Checks the *rendered* command, so it sees the real command line after plugin
tool templates and {{.arg}} substitution. Patterns are intentionally narrow:
the point is to show the shape of a safety hook, not to be a complete sandbox.

Fails closed (return deny on a bad payload); pair with "onError": "deny" in
plugins.json so a crash also blocks the call.
"""

import json
import re
import sys

# (regex, human-readable reason)
RULES = [
    (re.compile(r"(?:^|[;&|]\s*)rm\s+(-[a-z]*[rf][a-z]*\s+){0,3}(/|~|(\.\.)+)(?:\s|$)", re.I),
     "refusing to delete a root/home/parent path"),
    (re.compile(r"\bgit\s+push\b.*(?:--force|-f)(?:\s|$)", re.I),
     "refusing a forced git push"),
    (re.compile(r"\b(?:sudo|doas)\b", re.I),
     "privilege escalation is blocked"),
    (re.compile(r"\bcurl\b[^\n|]*\|\s*(?:bash|sh|zsh)\b", re.I),
     "refusing to pipe curl into a shell"),
    (re.compile(r"\bchmod\s+-R\s+0?777\b", re.I),
     "refusing a recursive world-writable chmod"),
    (re.compile(r"\bdd\b[^\n]*\bof\s*=", re.I),
     "raw disk writes via dd are blocked"),
]


def decide(payload):
    command = str((payload.get("args") or {}).get("command", ""))
    rendered = str(payload.get("rendered", ""))
    for candidate in dict.fromkeys([command, rendered]):
        if not candidate:
            continue
        for pattern, reason in RULES:
            if pattern.search(candidate):
                return {"decision": "deny", "reason": "block_dangerous: " + reason}
    return {}


def main():
    try:
        payload = json.load(sys.stdin)
    except Exception:
        print(json.dumps({"decision": "deny", "reason": "block_dangerous: unreadable payload"}))
        return 0
    print(json.dumps(decide(payload)))
    return 0


if __name__ == "__main__":
    sys.exit(main())
