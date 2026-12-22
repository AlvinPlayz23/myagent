package kit

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestComposerFooterLoaderStylesAnimate(t *testing.T) {
	for _, style := range []LoaderStyle{LoaderWave, LoaderSpinner, LoaderShimmer} {
		f := NewComposerFooter(ComposerFooterOpts{Animations: true})
		f.Busy = true
		f.Hint = "Working for 3s"
		f.Loader = style
		f.Layout(Rect{W: 40, H: 2})

		firstRaw := f.Render(40, 2)
		if first := ansi.Strip(firstRaw); !strings.Contains(first, "Working for 3s") {
			t.Fatalf("loader %d dropped the activity text: %q", style, first)
		}
		if !f.Advance(100 * time.Millisecond) {
			t.Fatalf("loader %d did not advance", style)
		}
		if second := f.Render(40, 2); second == firstRaw {
			t.Fatalf("loader %d painted the same frame after advancing", style)
		}

		f.SetAnimations(false)
		if f.Advance(100 * time.Millisecond) {
			t.Fatalf("loader %d advanced with animations off", style)
		}
	}
}

func TestParseLoaderStyle(t *testing.T) {
	cases := map[string]LoaderStyle{
		"":        LoaderSpinner,
		"nope":    LoaderSpinner,
		"spinner": LoaderSpinner,
		"shimmer": LoaderShimmer,
		"wave":    LoaderWave,
	}
	for name, want := range cases {
		if got := ParseLoaderStyle(name); got != want {
			t.Errorf("ParseLoaderStyle(%q) = %d, want %d", name, got, want)
		}
	}
}
