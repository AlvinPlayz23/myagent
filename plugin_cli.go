package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/AlvinPlayz23/myagent/internal/plugin"
)

// runPlugin implements `myagent plugin <list|validate|hook-test>`.
func runPlugin(argv []string) error {
	if len(argv) == 0 {
		return fmt.Errorf("usage: myagent plugin <list|validate [path]|hook-test <name|event> [flags]>")
	}
	cwd, _ := os.Getwd()
	switch argv[0] {
	case "list":
		b := plugin.Load(cwd, false)
		fmt.Println(b.Summary())
		for _, w := range b.Warnings {
			fmt.Fprintln(os.Stderr, "warning: "+w)
		}
		if len(b.Profiles) > 0 {
			fmt.Println("profiles:")
			for _, p := range b.Profiles {
				fmt.Printf("  %-21s %s\n", p.Name, p.Description)
			}
		}
		if len(b.Hooks) > 0 {
			fmt.Println("hooks:")
			for _, h := range b.Hooks {
				scope := "all tools"
				if len(h.Tools) > 0 {
					scope = strings.Join(h.Tools, ", ")
				}
				status := ""
				if !h.IsEnabled() {
					status = " (disabled)"
				}
				if h.Scope != "" {
					status += " [" + h.Scope + "]"
				}
				fmt.Printf("  %-21s %-14s %-16s %s%s\n", h.Name, h.Event, scope, h.Command, status)
			}
		}
		return nil
	case "validate":
		if len(argv) >= 2 {
			data, err := os.ReadFile(argv[1])
			if err != nil {
				return fmt.Errorf("read %s: %w", argv[1], err)
			}
			var f plugin.File
			if err := json.Unmarshal(data, &f); err != nil {
				return fmt.Errorf("invalid JSON: %v", err)
			}
			b := plugin.LoadBytes(data, nil)
			if len(b.Warnings) > 0 {
				for _, w := range b.Warnings {
					fmt.Println("warning: " + w)
				}
				return fmt.Errorf("plugins.json has %d warning(s)", len(b.Warnings))
			}
			fmt.Println("valid: " + b.Summary())
			return nil
		}
		b := plugin.Load(cwd, false)
		if len(b.Warnings) > 0 {
			for _, w := range b.Warnings {
				fmt.Println("warning: " + w)
			}
			return fmt.Errorf("plugins.json has %d warning(s)", len(b.Warnings))
		}
		fmt.Println("valid: " + b.Summary())
		return nil
	case "hook-test":
		return runPluginHookTest(cwd, argv[1:])
	default:
		return fmt.Errorf("usage: myagent plugin <list|validate [path]|hook-test <name|event> [flags]>")
	}
}

// hookTestResult is the machine-readable form of one hook-test invocation
// (--json). It is intentionally a flat summary: the full payload is included
// once so a script can diff the rewrite.
type hookTestResult struct {
	Hook       string         `json:"hook"`
	Event      string         `json:"event"`
	Payload    map[string]any `json:"payload"`
	Denied     bool           `json:"denied,omitempty"`
	Reason     string         `json:"reason,omitempty"`
	Args       map[string]any `json:"args,omitempty"`
	Text       *string        `json:"text,omitempty"`
	IsError    bool           `json:"isError,omitempty"`
	Warnings   []string       `json:"warnings,omitempty"`
	Runs       int            `json:"runs"`
	DurationMs int64          `json:"durationMs"`
}

// runPluginHookTest runs the named hook (or every hook for an event) against a
// sample payload, so a hook can be debugged without starting an agent run.
// Flags make it useful for reproducing a real failure: --args/--payload supply
// the input, --result-file supplies tool.after result text, and --repeat shows
// how long an invocation actually takes.
func runPluginHookTest(cwd string, argv []string) error {
	target := ""
	toolName := "bash"
	argsJSON, payloadFile, resultFile := "", "", ""
	repeat := 1
	asJSON := false
	needValue := func(i int, flag string) (string, error) {
		if i+1 >= len(argv) {
			return "", fmt.Errorf("%s needs a value", flag)
		}
		return argv[i+1], nil
	}
	for i := 0; i < len(argv); i++ {
		switch argv[i] {
		case "--tool":
			v, err := needValue(i, "--tool")
			if err != nil {
				return err
			}
			toolName, i = v, i+1
		case "--args":
			v, err := needValue(i, "--args")
			if err != nil {
				return err
			}
			argsJSON, i = v, i+1
		case "--payload":
			v, err := needValue(i, "--payload")
			if err != nil {
				return err
			}
			payloadFile, i = v, i+1
		case "--result-file":
			v, err := needValue(i, "--result-file")
			if err != nil {
				return err
			}
			resultFile, i = v, i+1
		case "--repeat":
			v, err := needValue(i, "--repeat")
			if err != nil {
				return err
			}
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				return fmt.Errorf("--repeat needs a positive integer")
			}
			repeat, i = n, i+1
		case "--json":
			asJSON = true
		default:
			if target != "" {
				return fmt.Errorf("unexpected argument %q", argv[i])
			}
			target = argv[i]
		}
	}
	if target == "" {
		return fmt.Errorf("usage: myagent plugin hook-test <name|event> [--tool NAME] [--args JSON] [--payload FILE] [--result-file FILE] [--repeat N] [--json]")
	}

	b := plugin.Load(cwd, false)
	var selected []plugin.HookDef
	for _, h := range b.Hooks {
		if h.Name == target || h.Event == target {
			selected = append(selected, h)
		}
	}
	if len(selected) == 0 {
		names := make([]string, 0, len(b.Hooks))
		for _, h := range b.Hooks {
			names = append(names, h.Name+" ("+h.Event+")")
		}
		if len(names) == 0 {
			return fmt.Errorf("no hooks configured")
		}
		return fmt.Errorf("unknown hook %q (available: %s)", target, strings.Join(names, ", "))
	}

	var payloadOverride map[string]any
	if payloadFile != "" {
		data, err := os.ReadFile(payloadFile)
		if err != nil {
			return fmt.Errorf("read %s: %w", payloadFile, err)
		}
		if err := json.Unmarshal(data, &payloadOverride); err != nil {
			return fmt.Errorf("parse %s: %v", payloadFile, err)
		}
		if payloadOverride == nil {
			return fmt.Errorf("%s must contain a JSON object", payloadFile)
		}
	}
	var argsOverride map[string]any
	if argsJSON != "" {
		if err := json.Unmarshal([]byte(argsJSON), &argsOverride); err != nil {
			return fmt.Errorf("--args is not a JSON object: %v", err)
		}
		if argsOverride == nil {
			argsOverride = map[string]any{}
		}
	}
	var resultText string
	if resultFile != "" {
		data, err := os.ReadFile(resultFile)
		if err != nil {
			return fmt.Errorf("read %s: %w", resultFile, err)
		}
		resultText = string(data)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, h := range selected {
		if resultText != "" && h.Event != plugin.HookToolAfter {
			return fmt.Errorf("--result-file is only valid for %s", plugin.HookToolAfter)
		}
		payload := payloadOverride
		if payload == nil {
			payload = sampleHookPayload(h.Event, cwd, toolName)
		}
		payload["sessionId"] = "hook-test"
		payload["profile"] = "hook-test"
		if argsOverride != nil {
			payload["args"] = argsOverride
		}
		if h.Event == plugin.HookToolAfter {
			text := resultText
			if text == "" {
				text = "hook-test result"
			}
			payload["result"] = map[string]any{
				"content": []map[string]any{{"type": "text", "text": text}},
				"isError": false,
			}
		}

		res := hookTestResult{Hook: h.Name, Event: h.Event, Payload: payload, Runs: repeat}
		if !h.IsEnabled() {
			res.Warnings = []string{"disabled, skipped"}
			if asJSON {
				fmt.Println(payloadJSON(res))
			} else {
				fmt.Printf("%s: disabled, skipped\n", h.Name)
			}
			continue
		}

		d := plugin.NewDispatcher([]plugin.HookDef{h}, plugin.HookEnv{
			Cwd: cwd, SessionID: "hook-test", Profile: "hook-test",
			Model: "hook-test", Provider: "hook-test",
		})
		started := time.Now()
		var out plugin.Outcome
		for n := 0; n < repeat; n++ {
			out = d.Dispatch(ctx, h.Event, payload)
		}
		res.DurationMs = time.Since(started).Milliseconds()
		res.Denied, res.Reason = out.Denied, out.Reason
		res.Args, res.Text, res.IsError = out.Args, out.Text, out.IsError
		res.Warnings = d.Warnings()

		if asJSON {
			fmt.Println(payloadJSON(res))
			continue
		}
		fmt.Printf("%s (%s) with %s\n", h.Name, h.Event, payloadJSON(payload))
		switch {
		case res.Denied:
			fmt.Printf("  denied: %s\n", res.Reason)
		case res.Text != nil:
			fmt.Printf("  result text: %s\n", *res.Text)
		case res.Args != nil:
			fmt.Printf("  args: %s\n", payloadJSON(res.Args))
		default:
			fmt.Println("  allowed")
		}
		if res.IsError {
			fmt.Println("  isError: true")
		}
		for _, w := range res.Warnings {
			fmt.Println("  warning: " + w)
		}
		fmt.Printf("  %d run(s) in %dms\n", repeat, res.DurationMs)
	}
	return nil
}

// sampleHookPayload builds a minimal payload for each event.
func sampleHookPayload(event, cwd, toolName string) map[string]any {
	switch event {
	case plugin.HookToolBefore, plugin.HookToolAfter:
		p := map[string]any{
			"tool":       toolName,
			"toolCallId": "hook-test",
			"args":       map[string]any{},
			"cwd":        cwd,
		}
		if event == plugin.HookToolAfter {
			p["result"] = map[string]any{
				"content": []map[string]any{{"type": "text", "text": "hook-test result"}},
				"isError": false,
			}
		}
		return p
	case plugin.HookSessionStart:
		return map[string]any{"cwd": cwd, "model": "hook-test", "provider": "hook-test"}
	case plugin.HookPromptSubmit:
		return map[string]any{"cwd": cwd, "text": "hello from hook-test"}
	case plugin.HookSessionEnd:
		return map[string]any{"cwd": cwd, "stopReason": "stop", "toolCalls": 0, "durationMs": 0}
	default:
		return map[string]any{"cwd": cwd}
	}
}

func payloadJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}
