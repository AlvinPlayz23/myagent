#!/usr/bin/env python3
"""Append every hook payload to a JSONL file (observe-only events).

Wire the same script to session.start, prompt.submit and session.end with
MYAGENT_HOOK_LOG set in the hook's command string. Each record is appended with
one write call per line; that is good enough for one agent process, but it is
not a cross-process locking guarantee.

Prints nothing on stdout: session hooks are observe-only, and an empty stdout
is the cleanest "no opinion" answer.
"""

import json
import os
import sys
from datetime import datetime, timezone


def main():
    try:
        payload = json.load(sys.stdin)
    except Exception:
        return 0

    path = os.environ.get("MYAGENT_HOOK_LOG")
    if not path:
        return 0
    record = dict(payload)
    record["loggedAt"] = datetime.now(timezone.utc).isoformat()
    line = json.dumps(record, ensure_ascii=False, default=str)
    try:
        with open(path, "a", encoding="utf-8") as f:
            f.write(line + "\n")
    except OSError:
        pass  # a logger must never break the run
    return 0


if __name__ == "__main__":
    sys.exit(main())
