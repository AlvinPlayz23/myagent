package plugin

import (
	"context"
	"time"

	"github.com/AlvinPlayz23/myagent/internal/agent"
	"github.com/AlvinPlayz23/myagent/internal/types"
)

// WrapSink implements agent.EventHook: it maps agent lifecycle events onto
// session hooks and forwards every event to inner unchanged. Hook failures are
// reported as warnings and never break the event stream.
func (d *Dispatcher) WrapSink(inner agent.EventSink) agent.EventSink {
	if d == nil || inner == nil {
		return inner
	}
	if !d.HasEvent(HookSessionStart) && !d.HasEvent(HookPromptSubmit) && !d.HasEvent(HookSessionEnd) {
		return inner
	}
	state := &sinkState{start: time.Now()}
	return func(ctx context.Context, ev types.AgentEvent) error {
		state.observe(ctx, d, ev)
		return inner(ctx, ev)
	}
}

// sinkState accumulates the facts a session.end payload needs. The agent loop
// emits events sequentially from one goroutine, so no lock is required.
type sinkState struct {
	start      time.Time
	toolCalls  int
	stopReason string
	errText    string
	ended      bool
}

func (s *sinkState) observe(ctx context.Context, d *Dispatcher, ev types.AgentEvent) {
	env := d.Env()
	base := map[string]any{
		"cwd":       env.Cwd,
		"sessionId": env.SessionID,
		"profile":   env.Profile,
		"agent":     "main",
	}
	if meta, ok := agent.HookMetaFrom(ctx); ok {
		if meta.Agent != "" {
			base["agent"] = meta.Agent
		}
		if meta.TaskID != "" {
			base["taskId"] = meta.TaskID
		}
		if meta.ParentSessionID != "" {
			base["parentSessionId"] = meta.ParentSessionID
		}
	}
	switch ev.Type {
	case types.EventAgentStart:
		// A Loop may run more than once; each run starts a fresh end cycle.
		s.start = time.Now()
		s.toolCalls = 0
		s.stopReason = ""
		s.errText = ""
		s.ended = false
		payload := clonePayload(base)
		payload["model"] = env.Model
		payload["provider"] = env.Provider
		d.Dispatch(ctx, HookSessionStart, payload)
	case types.EventMessageStart:
		if ev.Message == nil || ev.Message.Role != types.RoleUser {
			return
		}
		payload := clonePayload(base)
		payload["text"] = messageText(*ev.Message)
		payload["source"] = ev.Message.Source
		d.Dispatch(ctx, HookPromptSubmit, payload)
	case types.EventMessageEnd:
		if ev.Message == nil || ev.Message.Role != types.RoleAssistant {
			return
		}
		if ev.Message.StopReason != "" {
			s.stopReason = string(ev.Message.StopReason)
		}
		if ev.Message.ErrorMessage != "" {
			s.errText = ev.Message.ErrorMessage
		}
		s.toolCalls += len(ev.Message.ToolCalls())
	case types.EventAgentEnd:
		if s.ended {
			return
		}
		s.ended = true
		payload := clonePayload(base)
		payload["stopReason"] = s.stopReason
		payload["error"] = s.errText
		payload["toolCalls"] = s.toolCalls
		payload["durationMs"] = time.Since(s.start).Milliseconds()
		// A cancelled or failed run still needs its end hooks (logs, cleanup,
		// notifications). The run context is already dead on those paths, so the
		// end chain gets its own bounded context instead of inheriting it.
		endCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), hookDispatchBudget)
		defer cancel()
		d.Dispatch(endCtx, HookSessionEnd, payload)
	}
}

// messageText joins the text blocks of a message.
func messageText(m types.Message) string {
	text := ""
	for _, c := range m.Content {
		if c.Type != types.ContentText || c.Text == "" {
			continue
		}
		if text != "" {
			text += "\n"
		}
		text += c.Text
	}
	return text
}
