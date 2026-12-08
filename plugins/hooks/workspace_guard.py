#!/usr/bin/env python3
"""Block writes outside the session's working directory (tool.before).

A project-local policy hook: `write`/`edit` calls whose target path escapes
`{{.cwd}}` get denied with a clear reason. The cwd comes from the payload, so
the same config works in every checkout.

Paths that don't resolve to a filesystem location (URLs, unnamed targets) are
allowed. Set MYAGENT_HOOK_ALLOW to a JSON array of extra allowed absolute
prefixes if you need exceptions (e.g. a shared scratch dir).
"""

import json
import os
import sys


def main():
    try:
        payload = json.load(sys.stdin)
    except Exception:
        print(json.dumps({"decision": "deny", "reason": "workspace_guard: unreadable payload"}))
        return 0

    if payload.get("tool") not in ("write", "edit"):
        print("{}")
        return 0

    args = payload.get("args") or {}
    path = str(args.get("filePath") or args.get("path") or "")
    if not path or "://" in path:
        print("{}")
        return 0

    cwd = os.path.realpath(os.path.abspath(str(payload.get("cwd") or os.getcwd())))
    target = os.path.realpath(os.path.abspath(os.path.join(cwd, path)))
    allowed = [cwd]
    try:
        extra = json.loads(os.environ.get("MYAGENT_HOOK_ALLOW", "[]"))
        if isinstance(extra, list):
            allowed += [os.path.realpath(os.path.abspath(str(p))) for p in extra]
    except Exception:
        pass

    for root in allowed:
        try:
            if os.path.commonpath([root, target]) == root:
                print("{}")
                return 0
        except ValueError:  # different drives on Windows
            continue

    print(json.dumps({
        "decision": "deny",
        "reason": "workspace_guard: %s is outside %s" % (path, cwd),
    }))
    return 0


if __name__ == "__main__":
    sys.exit(main())
