#!/usr/bin/env python3
"""Example myagent session.end hook: append a one-line run summary.

Successful hook stderr is not surfaced by the dispatcher, so writing the
notification there would silently disappear. This appends to a log instead;
point MYAGENT_HOOK_NOTIFY_LOG elsewhere, or replace the append with a desktop
notification, webhook, or whatever channel you actually want.
"""

import json
import os
import sys


def notification_path():
    return os.environ.get("MYAGENT_HOOK_NOTIFY_LOG") or os.path.expanduser(
        "~/.myagent/notifications.log"
    )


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

    path = notification_path()
    try:
        parent = os.path.dirname(path)
        if parent:
            os.makedirs(parent, exist_ok=True)
        with open(path, "a", encoding="utf-8") as f:
            f.write(line + "\n")
    except OSError as exc:
        # stderr is only shown when the hook fails, but returning non-zero from a
        # session hook would just produce a warning; fail soft for an example.
        print(f"notify_done: {exc}", file=sys.stderr)
    return 0


if __name__ == "__main__":
    sys.exit(main())
