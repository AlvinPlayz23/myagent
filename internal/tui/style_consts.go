package tui

// Style constants adopted from the kimi-code TUI (constant/symbols.ts and
// constant/rendering.ts). They are the single source for the transcript and
// composer glyph grammar so markers, indents and fold limits never drift.
const (
	// CHROME_GUTTER is the global left + right inset for every component.
	CHROME_GUTTER = 1
	// MESSAGE_INDENT is the two-cell continuation indent under every 2-cell
	// message marker (and also the body indent behind a 2-cell marker).
	MESSAGE_INDENT = "  "

	STATUS_BULLET       = "● "
	USER_MESSAGE_BULLET = "❯ "
	SUCCESS_MARK        = "✓ "
	FAILURE_MARK        = "✗ "
	ABORTED_MARK        = "⊘ "
	SELECT_POINTER      = "❯"
	CURRENT_MARK        = "← current"
	TRUNCATION_ELLIPSIS = "…"

	// Fold limits.
	RESULT_PREVIEW_LINES       = 3
	SHELL_OUTPUT_PREVIEW_LINES = 10
	THINKING_PREVIEW_LINES     = 2
	OUTCOME_MAX_LINES          = 3
	OUTCOME_ROW_INDENT         = "  "
)

// toolAnimFrames is the running-tool spinner: a half circle that turns. Every
// tool shares it because the dot already carries state, not tool kind.
var toolAnimFrames = []string{"◐", "◓", "◑", "◒"}

// moonSpinFrames is the optional moon spinner used by the activity line.
var moonSpinFrames = []string{"🌑", "🌒", "🌓", "🌔", "🌕", "🌖", "🌗", "🌘"}
