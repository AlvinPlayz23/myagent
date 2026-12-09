#!/usr/bin/env python3
"""Self-test for the example hooks: payload in, expected decision out.

Run from anywhere:  python plugins/hooks/selftest.py
"""

import json
import os
import subprocess
import sys
import tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
WORKSPACE = os.path.dirname(os.path.dirname(HERE))  # repo root when run in-tree

BASE = {
    "event": "tool.before",
    "hook": "selftest",
    "cwd": WORKSPACE,
    "sessionId": "selftest",
    "profile": "",
    "toolCallId": "c1",
    "rendered": "",
}


def run(script, payload, extra_env=None):
    env = dict(os.environ)
    if extra_env:
        env.update(extra_env)
    proc = subprocess.run(
        [sys.executable, os.path.join(HERE, script)],
        input=json.dumps(payload),
        capture_output=True,
        text=True,
        env=env,
        timeout=15,
    )
    if proc.returncode != 0:
        raise AssertionError("%s exited %d: %s" % (script, proc.returncode, proc.stderr.strip()))
    out = proc.stdout.strip()
    return json.loads(out.splitlines()[-1]) if out else {}


# (description, script, payload, expected subset, extra env)
CASES = [
    ("protect-env blocks read", "protect_env.py",
     dict(BASE, tool="read", args={"filePath": ".env"}),
     {"decision": "deny"}),
    ("protect-env allows normal read", "protect_env.py",
     dict(BASE, tool="read", args={"filePath": "README.md"}),
     {}),
    ("protect-env allows .envrc", "protect_env.py",
     dict(BASE, tool="read", args={"filePath": ".envrc"}),
     {}),
    ("protect-env allows config.env.yml", "protect_env.py",
     dict(BASE, tool="read", args={"filePath": "config.env.yml"}),
     {}),
    ("protect-env blocks nested .env.production", "protect_env.py",
     dict(BASE, tool="read", args={"filePath": "/srv/app/.env.production"}),
     {"decision": "deny"}),
    ("protect-env sees rendered command", "protect_env.py",
     dict(BASE, tool="bash", args={"command": "cat config"},
          rendered="cat /srv/app/.env.production"),
     {"decision": "deny"}),
    ("block-dangerous stops rm -rf /", "block_dangerous.py",
     dict(BASE, tool="bash", args={"command": "rm -rf /"}, rendered="rm -rf /"),
     {"decision": "deny"}),
    ("block-dangerous stops force push", "block_dangerous.py",
     dict(BASE, tool="bash", args={"command": "git push --force origin main"}),
     {"decision": "deny"}),
    ("block-dangerous allows git status", "block_dangerous.py",
     dict(BASE, tool="bash", args={"command": "git status"}),
     {}),
    ("workspace-guard denies ../escape", "workspace_guard.py",
     dict(BASE, tool="write", args={"filePath": "../outside.txt"}),
     {"decision": "deny"}),
    ("workspace-guard allows file in cwd", "workspace_guard.py",
     dict(BASE, tool="write", args={"filePath": "notes.txt"}),
     {}),
    ("cap-read-lines rewrites a big limit", "cap_read_lines.py",
     dict(BASE, tool="read", args={"filePath": "big.txt", "offset": 0, "limit": 5000}),
     {"args": {"filePath": "big.txt", "offset": 0, "limit": 200}}),
    ("cap-read-lines leaves small limit alone", "cap_read_lines.py",
     dict(BASE, tool="read", args={"filePath": "big.txt", "limit": 30}),
     {}),
    ("cap-read-lines sets a missing limit", "cap_read_lines.py",
     dict(BASE, tool="read", args={"filePath": "big.txt"}),
     {"args": {"filePath": "big.txt", "limit": 200}}),
    ("cap-read-lines ignores other tools", "cap_read_lines.py",
     dict(BASE, tool="bash", args={"command": "echo hi", "limit": 9999}),
     {}),
    ("autoformat ignores other tools", "autoformat.py",
     dict(BASE, event="tool.after", tool="read", isError=False, args={}),
     {}),
]


def subset_matches(got, want):
    for key, value in want.items():
        if key == "args":
            if got.get("args") != value:
                return False
        elif got.get(key) != value:
            return False
    return True


def main():
    failures = 0
    for desc, script, payload, expected, *rest in CASES:
        try:
            got = run(script, payload, rest[0] if rest else None)
        except Exception as exc:
            print("FAIL  %-45s %s" % (desc, exc))
            failures += 1
            continue
        if subset_matches(got, expected):
            print("ok    %s" % desc)
        else:
            print("FAIL  %-45s got %s, want subset %s" % (desc, got, expected))
            failures += 1

    # autoformat happy path: use a harmless formatter command that always
    # succeeds, so this works even when no real formatter is installed.
    with tempfile.TemporaryDirectory() as tmp:
        target = os.path.join(tmp, "sample.py")
        with open(target, "w", encoding="utf-8") as f:
            f.write("x=1\n")
        env = {"MYAGENT_HOOK_FORMATTERS": json.dumps({"py": [
            sys.executable, "-c", "pass", "{file}",
        ]})}
        payload = dict(BASE, event="tool.after", tool="write", isError=False,
                       args={"filePath": target},
                       result={"content": [{"type": "text", "text": "wrote sample.py"}],
                               "isError": False})
        try:
            got = run("autoformat.py", payload, env)
        except Exception as exc:
            print("FAIL  %-45s %s" % ("autoformat rewrites result", exc))
            failures += 1
        else:
            text = got.get("text", "")
            if "Formatted" in text and "wrote sample.py" in text:
                print("ok    autoformat rewrites result")
            else:
                print("FAIL  %-45s got %s" % ("autoformat rewrites result", got))
                failures += 1

    # Observe-only scripts: stdout must stay empty (it would confuse the hook
    # protocol), and event_log must append one JSONL line when configured.
    with tempfile.TemporaryDirectory() as tmp:
        log = os.path.join(tmp, "events.jsonl")
        notify = os.path.join(tmp, "notifications.log")
        env = {"MYAGENT_HOOK_LOG": log, "MYAGENT_HOOK_NOTIFY_LOG": notify}
        for script, event in [
            ("event_log.py", "session.start"),
            ("event_log.py", "prompt.submit"),
            ("event_log.py", "session.end"),
            ("notify_done.py", "session.end"),
        ]:
            payload = dict(BASE, event=event, stopReason="stop")
            try:
                proc = subprocess.run(
                    [sys.executable, os.path.join(HERE, script)],
                    input=json.dumps(payload), capture_output=True, text=True, env=dict(os.environ, **env), timeout=15,
                )
            except Exception as exc:
                print("FAIL  %-45s %s" % (script + " " + event, exc))
                failures += 1
                continue
            if proc.returncode != 0 or proc.stdout.strip():
                print("FAIL  %-45s stdout=%r stderr=%r" % (script + " " + event, proc.stdout, proc.stderr))
                failures += 1
            else:
                print("ok    %s produces no stdout" % (script + " " + event))
        try:
            with open(log, encoding="utf-8") as f:
                lines = [json.loads(line) for line in f]
        except OSError as exc:
            print("FAIL  event_log did not write JSONL: %s" % exc)
            failures += 1
        else:
            if len(lines) == 3 and all("loggedAt" in line for line in lines):
                print("ok    event_log wrote 3 JSONL records")
            else:
                print("FAIL  event_log records = %s" % lines)
                failures += 1
        try:
            with open(notify, encoding="utf-8") as f:
                notes = f.read().splitlines()
        except OSError as exc:
            print("FAIL  notify_done did not write its log: %s" % exc)
            failures += 1
        else:
            if len(notes) == 1 and "run finished" in notes[0]:
                print("ok    notify_done wrote one completion record")
            else:
                print("FAIL  notify_done records = %s" % notes)
                failures += 1

    if failures:
        print("\n%d failure(s)" % failures)
        return 1
    print("\nall example hooks passed")
    return 0


if __name__ == "__main__":
    sys.exit(main())
