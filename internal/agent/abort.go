package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"

	"github.com/AlvinPlayz23/myagent/internal/types"
)

// InterruptedText is the model-facing tool output used whenever the user
// aborts a tool call. It replaces raw Go errors ("context canceled",
// "Operation aborted", ...) so the next provider request sees a coherent
// explanation instead of junk, and strict providers don't reject the turn
// for incomplete tool output.
const InterruptedText = "User interrupted the tool execution before it completed."

// runWasAborted centralizes cancellation checks at agent lifecycle boundaries.
// The context remains the sole source of truth, so this adds no conversation
// state and cannot affect normal history or compaction behavior.
func runWasAborted(ctx context.Context) bool { return ctx.Err() != nil }

// isAbortText reports whether a persisted tool-result text looks like a
// cancellation artifact from the old code (raw ctx errors, "Operation
// aborted", bash's "Command aborted", stream "Request was aborted").
// Used to normalize legacy sessions in-memory on the next Run so the model
// sees InterruptedText instead.
func isAbortText(s string) bool {
	return strings.Contains(s, "context canceled") ||
		strings.Contains(s, "context cancelled") ||
		strings.Contains(s, "Operation aborted") ||
		strings.Contains(s, "Command aborted") ||
		strings.Contains(s, "Request was aborted")
}

// interruptedTextForError maps a tool error string observed under
// cancellation to the model-facing text. Bash (and plugin shell tools that
// delegate to it) embed partial output plus a "Command aborted" status —
// that partial output is preserved and only the status suffix is swapped for
// InterruptedText. Any other abort-like error collapses to InterruptedText.
func interruptedTextForError(errText string) string {
	if strings.Contains(errText, InterruptedText) {
		return errText
	}
	if strings.Contains(errText, "Command aborted") {
		return strings.ReplaceAll(errText, "Command aborted", InterruptedText)
	}
	return InterruptedText
}

func interruptedToolResult(call types.ContentBlock) types.Message {
	return types.Message{
		Role:       types.RoleToolResult,
		ToolCallID: call.ID,
		ToolName:   call.Name,
		Content:    []types.ContentBlock{types.TextBlock(InterruptedText)},
		IsError:    true,
	}
}

func (l *Loop) normalizeAbortHistory() {
	for i := range l.messages {
		if l.messages[i].Role != types.RoleToolResult {
			continue
		}
		for j := range l.messages[i].Content {
			if l.messages[i].Content[j].Type == types.ContentText && isAbortText(l.messages[i].Content[j].Text) {
				l.messages[i].Content[j].Text = interruptedTextForError(l.messages[i].Content[j].Text)
			}
		}
	}
}

// ensureToolCallIDs mints an ID for every tool call that arrived without one
// (some gateways never send call_id/id). An empty ID would be emitted as
// call_id:"" on the wire while the matching tool result falls back to the
// tool name, guaranteeing a mismatch on strict providers. The minted ID is
// written back into the assistant message before it enters history, so the
// call and its result share one key everywhere (history, session file,
// converters). Assistant messages without tool calls pass through untouched.
func ensureToolCallIDs(m types.Message) types.Message {
	needs := false
	for _, c := range m.Content {
		if c.Type == types.ContentToolCall && c.ID == "" {
			needs = true
			break
		}
	}
	if !needs {
		return m
	}
	content := make([]types.ContentBlock, len(m.Content))
	copy(content, m.Content)
	m.Content = content
	for i := range m.Content {
		if m.Content[i].Type == types.ContentToolCall && m.Content[i].ID == "" {
			m.Content[i].ID = mintToolCallID()
		}
	}
	return m
}

func mintToolCallID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// Practically unreachable; a static suffix still beats an empty ID.
		return "call_minted"
	}
	return "call_" + hex.EncodeToString(b[:])
}

// dropOrphanToolResults removes tool-result messages whose ToolCallID matches
// no preceding assistant tool call. Such orphans are leftovers from an emit
// race during an aborted run (result persisted to the session file but never
// admitted to history, or vice versa). Strict providers (the Responses API)
// reject any request carrying a function_call_output with no preceding
// function_call of the same call_id — and since the broken history is resent
// verbatim, every later turn fails identically. Dropping the orphan here
// un-bricks the session. A duplicate result for a call that already produced
// one is equally invalid, so second copies are dropped too. Runs in-memory
// only; the append-only session file still holds the orphan entry, so the
// sweep re-applies on every Run until the file is rewritten — and the wire
// converters apply the same guard as a backstop.
func (l *Loop) dropOrphanToolResults() {
	called := map[string]bool{}
	produced := map[string]bool{}
	// NOTE: must NOT filter in place via l.messages[:0] while ranging the
	// same slice — a dropped element shifts later reads onto already-kept
	// values (messages would be duplicated/skipped). Build a fresh slice.
	var kept []types.Message
	for _, m := range l.messages {
		if m.Role == types.RoleAssistant {
			for _, c := range m.ToolCalls() {
				if c.ID != "" {
					called[c.ID] = true
				}
			}
		}
		if m.Role == types.RoleToolResult {
			if m.ToolCallID == "" || !called[m.ToolCallID] || produced[m.ToolCallID] {
				continue
			}
			produced[m.ToolCallID] = true
		}
		kept = append(kept, m)
	}
	if len(kept) != len(l.messages) {
		l.messages = kept
	}
}

// repairDanglingMiddle repairs pairs that are followed by another message.
// Tail repairs are emitted separately because session persistence is append-only.
func (l *Loop) repairDanglingMiddle() {
	for i := 0; i < len(l.messages); i++ {
		calls := l.messages[i].ToolCalls()
		if l.messages[i].Role != types.RoleAssistant || len(calls) == 0 {
			continue
		}
		if i+1 >= len(l.messages) {
			continue
		}
		insert := l.missingResults(i, calls)
		if len(insert) > 0 {
			l.messages = append(l.messages[:i+1], append(insert, l.messages[i+1:]...)...)
			i += len(insert)
		}
	}
}

func (l *Loop) missingResults(index int, calls []types.ContentBlock) []types.Message {
	seen := map[string]bool{}
	for j := index + 1; j < len(l.messages) && l.messages[j].Role == types.RoleToolResult; j++ {
		seen[l.messages[j].ToolCallID] = true
	}
	var missing []types.Message
	for _, call := range calls {
		if !seen[call.ID] {
			missing = append(missing, interruptedToolResult(call))
		}
	}
	return missing
}

// repairDanglingTail synthesizes interrupted results for tool calls dangling
// at the tail of history (abort during streaming, or the emit race). It scans
// backward past any trailing toolResults to the last assistant message with
// tool calls — a batch truncated after result #1 of 2 ends in a toolResult,
// which a last-message-only check misses entirely. Synthesized results are
// inserted immediately after the results that batch already produced, keeping
// persisted order [assistant, results…, user]. Emits use emitMessageLocked so
// a cancel landing during repair cannot re-strand the pair being healed.
func (l *Loop) repairDanglingTail(ctx context.Context, produced *[]types.Message) error {
	i := -1
	for idx := len(l.messages) - 1; idx >= 0; idx-- {
		if l.messages[idx].Role == types.RoleAssistant && len(l.messages[idx].ToolCalls()) > 0 {
			i = idx
			break
		}
		if l.messages[idx].Role != types.RoleToolResult {
			break
		}
	}
	if i < 0 {
		return nil
	}
	insert := l.missingResults(i, l.messages[i].ToolCalls())
	for _, msg := range insert {
		m := msg
		if err := l.emitMessageLocked(ctx, &m); err != nil {
			return err
		}
		// Insert right after the batch's existing results so order stays
		// [assistant, results…]. (Repair runs before new prompts are
		// appended, so nothing but those results can follow the batch.)
		at := i + 1
		for at < len(l.messages) && l.messages[at].Role == types.RoleToolResult {
			at++
		}
		l.messages = append(l.messages, types.Message{})
		copy(l.messages[at+1:], l.messages[at:])
		l.messages[at] = msg
		*produced = append(*produced, msg)
	}
	return nil
}
