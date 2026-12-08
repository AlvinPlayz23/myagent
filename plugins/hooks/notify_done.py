#!/usr/bin/env python3
"""Example myagent session.end hook: one-line run summary.

Session hooks are observe-only, so this prints to stderr (the terminal) and
exits 0. Replace the print with a desktop notification, a webhook, a log
append, or anything else you want to happen when a run finishes.
"""

import json
import sys


def main():
    try:
        payload = json.load(sys.stdin)
    except Exception:
        return 0

    stop = payload.get("stopReason") or "unknown"
    calls = payload.get("toolCalls", 0)
    duration = payload.get("durationMs", 0)
    error = payload.get("error") or ""
    profile = payload.get("profile") or "default"

    line = f"[myagent] run finished: stop={stop} tools={calls} {duration}ms profile={profile}"
    if error:
        line += f" error={error}"
    print(line, file=sys.stderr)
    return 0


if __name__ == "__main__":
    sys.exit(main())
