// Package layout fits rendered text to the terminal.
package layout

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// ClipLines cuts every line of s to w display columns, marking a cut line with
// an ellipsis. Japanese takes two columns per character, so the count is never
// a byte or a rune count. A w of zero or less means the caller has no width
// yet — before the first tea.WindowSizeMsg — and s is returned unchanged.
func ClipLines(s string, w int) string {
	if w <= 0 {
		return s
	}
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, w, "…")
	}
	return strings.Join(lines, "\n")
}

// Notice renders one line of what went wrong, cut to the terminal's width.
// It is a line of its own rather than part of the key bar: the Japanese key
// bar already fills eighty columns.
func Notice(text string, width int) string {
	return ClipLines(text, width)
}

// OneLine puts multi-line text on one line: each line's whitespace folded to
// single spaces, blank lines dropped, and the rest joined with "; " so that
// two failures errors.Join put on lines of their own still read as two.
func OneLine(s string) string {
	var parts []string
	for _, line := range strings.Split(s, "\n") {
		if f := strings.Join(strings.Fields(line), " "); f != "" {
			parts = append(parts, f)
		}
	}
	return strings.Join(parts, "; ")
}

// PadLines appends blank lines until the block is n tall, so that whatever is
// drawn under it lands on the same row however few lines there were to draw.
// A block already taller than n is returned as it is: n is a budget for what
// fits, not a length to cut to, and an empty state that runs past it is still
// worth reading (repo.visibleRows bottoms out at one).
func PadLines(lines []string, n int) []string {
	for len(lines) < n {
		lines = append(lines, "")
	}
	return lines
}

// FitKeyBar joins hints in order and drops from the low-priority end (the
// tail of the slice) until the joined line fits width. No ellipsis: a bar
// that shows fewer hints cleanly beats one that shows more but cuts one off
// mid-word. hints[0] is never dropped, so as long as the caller orders its
// most important hint first, that hint is what survives when only one hint
// fits — clipped, if even it does not fit, rather than left to overrun width.
// A width of zero or less means no width is known yet, and every hint is
// joined unclipped.
//
// A non-empty help is placed last and is never dropped either: the hints
// between hints[0] and help go first, from the tail. When hints[0] and help
// together do not fit, only hints[0] is kept (clipped if need be).
func FitKeyBar(hints []string, help string, width int) string {
	join := func(n int) string {
		parts := append([]string(nil), hints[:n]...)
		if help != "" {
			parts = append(parts, help)
		}
		return strings.Join(parts, "  ")
	}
	if width <= 0 {
		return join(len(hints))
	}
	for n := len(hints); n > 0; n-- {
		joined := join(n)
		if ansi.StringWidth(joined) <= width {
			return joined
		}
	}
	return ClipLines(hints[0], width)
}
