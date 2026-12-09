#!/usr/bin/env python3
"""Example myagent tool.before hook: block .env access.

Reads one JSON payload on stdin and prints one JSON decision on stdout.
Copy to ~/.myagent/hooks/protect_env.py and reference it from plugins.json.
"""

import json
import sys


def touches_env_file(value):
    """True only for an actual .env file name, not any path containing ".env".

    A substring check would reject `.envrc`, `config.env.yml` and
    `settings.env.json`; DOTENV files are named `.env` or `.env.<suffix>`.
    """
    for token in value.lower().replace("\\", "/").split():
        name = token.rsplit("/", 1)[-1].strip("'\"`;,:")
        if name == ".env" or name.startswith(".env."):
            return True
    return False


def main():
    try:
        payload = json.load(sys.stdin)
    except Exception:
        # Fail closed: a broken payload means we cannot verify the call.
        print(json.dumps({"decision": "deny", "reason": "protect-env: unreadable payload"}))
        return 0

    args = payload.get("args") or {}
    candidates = [
        str(args.get("filePath", "")),
        str(args.get("path", "")),
        str(args.get("command", "")),
        str(payload.get("rendered", "")),
    ]

    if any(touches_env_file(c) for c in candidates if c):
        print(json.dumps({
            "decision": "deny",
            "reason": "protect-env: access to .env files is blocked by a hook",
        }))
        return 0

    print("{}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
