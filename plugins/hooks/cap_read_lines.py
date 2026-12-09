#!/usr/bin/env python3
"""Keep read tool output bounded (tool.before, args rewrite).

Large files blow up the model's context. This hook replaces the read tool's
`limit` argument with a ceiling (default 200 lines) before the tool runs.

Two things to notice:
  * `{"args": {...}}` replaces the whole args object, so copy every field you
    want to keep — this script starts from the incoming args. A hook that only
    changes one field can print `{"argsPatch": {...}}` instead and let the
    runtime merge it.
  * Args rewrites are cumulative: a later tool.before hook receives the args
    this hook produced, so chains compose instead of overwriting each other.
"""

import json
import os
import sys

MAX_LINES = int(os.environ.get("MYAGENT_HOOK_MAX_LINES", "200"))


def main():
    try:
        payload = json.load(sys.stdin)
    except Exception:
        print("{}")  # fail open: this is a convenience hook, not a security gate
        return 0

    if payload.get("tool") != "read":
        print("{}")
        return 0

    args = dict(payload.get("args") or {})
    try:
        limit = int(args["limit"])
    except (KeyError, TypeError, ValueError):
        limit = None
    # An omitted limit is not "small enough": the read tool would fall back to
    # its much larger default cap. Set our ceiling explicitly in that case too.
    if limit is None or limit <= 0 or limit > MAX_LINES:
        args["limit"] = MAX_LINES
        print(json.dumps({"args": args}))
        return 0

    print("{}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
