package tui

import "strings"

// loaderStyle selects the busy animation on the footer's activity line.
type loaderStyle string

const (
	loaderSpinner loaderStyle = "spinner"
	loaderShimmer loaderStyle = "shimmer"
	loaderWave    loaderStyle = "wave"
)

// loaderChoice is one selectable working-loader style in /customize.
type loaderChoice struct {
	style       loaderStyle
	label       string
	description string
}

var loaderChoices = []loaderChoice{
	{style: loaderSpinner, label: "Spinner", description: "(default) braille spinner + activity text"},
	{style: loaderShimmer, label: "Shimmer", description: "sweep a bright band across the activity text"},
	{style: loaderWave, label: "Wave", description: "the traveling dot comet"},
}

// normalizeLoaderStyle maps a saved value onto a known style, defaulting to the
// spinner.
func normalizeLoaderStyle(value string) loaderStyle {
	switch loaderStyle(strings.ToLower(strings.TrimSpace(value))) {
	case loaderShimmer:
		return loaderShimmer
	case loaderWave:
		return loaderWave
	default:
		return loaderSpinner
	}
}

// label returns the /customize label for a saved style.
func (s loaderStyle) label() string {
	for _, choice := range loaderChoices {
		if choice.style == s {
			return choice.label
		}
	}
	return string(s)
}
