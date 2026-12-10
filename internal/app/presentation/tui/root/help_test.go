package root

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/text/language"

	"github.com/kukv/octoscope/internal/app/domain"
	"github.com/kukv/octoscope/internal/i18n"
)

// TestQuestionMarkOpensHelpOnEveryView walks to each screen the user can be
// on, opens the help there, and closes it again: the list is that screen's
// own keys, and closing it leaves the screen as it was.
func TestQuestionMarkOpensHelpOnEveryView(t *testing.T) {
	for name, tc := range map[string]struct {
		open  func(t *testing.T, m Model) Model
		hints func(m Model) []string
	}{
		"work": {
			open:  func(_ *testing.T, m Model) Model { return m },
			hints: func(m Model) []string { return m.work.Hints() },
		},
		"repo": {
			open:  func(t *testing.T, m Model) Model { return run(t, m, "2") },
			hints: func(m Model) []string { return m.repo.Hints() },
		},
		"search": {
			open:  func(t *testing.T, m Model) Model { return run(t, m, "3") },
			hints: func(m Model) []string { return m.search.Hints() },
		},
		"detail": {
			open:  func(t *testing.T, m Model) Model { return run(t, m, "2", "enter") },
			hints: func(m Model) []string { return m.detail.Hints() },
		},
		"diff": {
			open:  func(t *testing.T, m Model) Model { return run(t, m, "d") },
			hints: func(m Model) []string { return m.diff.Hints() },
		},
		"checks": {
			open:  func(t *testing.T, m Model) Model { return run(t, m, "s") },
			hints: func(m Model) []string { return m.checks.Hints() },
		},
		"merge": {
			open: func(t *testing.T, m Model) Model {
				m = run(t, m, "2", "enter", "m")
				// The popup lives inside the detail view, which hands on its
				// keys while it is open; esc:cancel is the popup's, not the view's.
				if h := m.detail.Hints(); len(h) == 0 || h[0] != i18n.T("merge.key_cancel") {
					t.Fatalf("precondition: the merge popup is not open: hints = %q", h)
				}
				return m
			},
			hints: func(m Model) []string { return m.detail.Hints() },
		},
		"error": {
			open: func(_ *testing.T, m Model) Model {
				next, _ := m.fail(errors.New("boom"))
				return next.(Model)
			},
			hints: func(m Model) []string { return m.errorHints() },
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := tc.open(t, scenarioModel(t, &scenarioSource{pr: scenarioPR()}))
			hints := tc.hints(m)
			if len(hints) == 0 {
				t.Fatal("precondition: the view offers no keys")
			}
			before := content(m)
			if strings.Contains(before, i18n.T("help.title")) {
				t.Fatalf("precondition: the help is showing before ? was pressed:\n%s", before)
			}

			m = run(t, m, "?")
			got := content(m)
			if !strings.Contains(got, i18n.T("help.title")) {
				t.Errorf("? did not open the help:\n%s", got)
			}
			if !strings.Contains(got, hints[0]) {
				t.Errorf("the help does not list %q:\n%s", hints[0], got)
			}

			m = run(t, m, "esc")
			if after := content(m); after != before {
				t.Errorf("esc did not go back to the screen under the help:\n--- before\n%s\n--- after\n%s", before, after)
			}
		})
	}
}

// TestHelpSwallowsKeys keeps the help from acting on what is under it: a key
// the board would have taken, pressed while the board is hidden, would show
// its result only once the help is gone.
func TestHelpSwallowsKeys(t *testing.T) {
	m := scenarioModel(t, &scenarioSource{pr: scenarioPR()})
	before := content(m)

	// l moves the board's cursor into an empty column, a change that esc does
	// not undo; enter would open the detail view.
	m = run(t, m, "?", "j", "l", "enter", "esc")

	if len(m.stack) != 0 {
		t.Errorf("enter reached the board through the help: stack = %v", m.stack)
	}
	if after := content(m); after != before {
		t.Errorf("a key reached the board through the help:\n--- before\n%s\n--- after\n%s", before, after)
	}
}

// TestQuestionMarkTypesWhileCapturing leaves ? to a field being typed into:
// a query or a comment can carry one.
func TestQuestionMarkTypesWhileCapturing(t *testing.T) {
	for name, keys := range map[string][]string{
		"search field":   {"3", "e"},
		"detail comment": {"2", "enter", "c"},
	} {
		t.Run(name, func(t *testing.T) {
			m := scenarioModel(t, &scenarioSource{pr: scenarioPR()})
			m = run(t, m, keys...)
			m = run(t, m, "a", "?", "b")

			got := content(m)
			if strings.Contains(got, i18n.T("help.title")) {
				t.Errorf("? opened the help instead of being typed:\n%s", got)
			}
			if !strings.Contains(got, "a?b") {
				t.Errorf("? did not reach the field:\n%s", got)
			}
		})
	}
}

// TestFailureClosesHelp puts an error in front of the help: the user has to
// act on it, and it must not wait behind a list of keys.
func TestFailureClosesHelp(t *testing.T) {
	m := scenarioModel(t, &scenarioSource{pr: scenarioPR()})
	m = run(t, m, "?")

	next, _ := m.fail(errors.New("boom"))
	got := content(next.(Model))

	if !strings.Contains(got, i18n.T("app.error_title")) || !strings.Contains(got, "boom") {
		t.Errorf("the error screen is not showing:\n%s", got)
	}
	if strings.Contains(got, i18n.T("help.title")) {
		t.Errorf("the help is still open over the error:\n%s", got)
	}
}

// TestMouseIgnoredWhileHelpOpen keeps a click on the help from landing on the
// board under it.
func TestMouseIgnoredWhileHelpOpen(t *testing.T) {
	src := &fakeSource{work: domain.Work{domain.SectionReviewRequested: {
		{Ref: domain.ItemRef{Kind: domain.ItemPR, Repo: "kukv/octoscope", Number: 1}, Title: "first card"},
		{Ref: domain.ItemRef{Kind: domain.ItemPR, Repo: "kukv/koto", Number: 2}, Title: "second card"},
	}}}
	m := loadedApp(t, src, Options{})
	x, y := tokenAt(t, m, "second card")

	m = press(m, "?")
	next, _ := m.Update(click(x, y))
	m = press(next.(Model), "esc")

	ref, ok := m.work.SelectedRef()
	if !ok || ref.Number != 1 {
		t.Errorf("selection = #%d (%v), want #1: the click reached the board", ref.Number, ok)
	}
}

// TestHelpPopupColumns lays the keys out in as many columns as fit the box,
// counting a Japanese character as two columns.
func TestHelpPopupColumns(t *testing.T) {
	i18n.SetLanguage(language.Japanese)
	t.Cleanup(func() { i18n.SetLanguage(language.English) })

	hints := []string{
		i18n.T("footer.work.column"),
		i18n.T("footer.work.move"),
		i18n.T("footer.work.open"),
		i18n.T("footer.work.refresh"),
		i18n.T("footer.work.diff"),
		i18n.T("footer.work.checks"),
	}
	lines := strings.Split(ansi.Strip(helpPopup(hints, 40, 24)), "\n")

	for _, line := range lines {
		if w := ansi.StringWidth(line); w > 40 {
			t.Errorf("line is %d columns wide, want at most 40: %q", w, line)
		}
	}
	if len(lines) != 7 {
		t.Fatalf("got %d lines, want a frame around a heading, a blank line and 3 rows of 2:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	if !strings.HasPrefix(lines[0], "╭") || !strings.HasPrefix(lines[6], "╰") {
		t.Errorf("the box is not framed:\n%s", strings.Join(lines, "\n"))
	}
	if !strings.Contains(lines[1], i18n.T("help.title")) || !strings.Contains(lines[1], i18n.T("help.close")) {
		t.Errorf("the heading line = %q, want the title and how to close", lines[1])
	}
	for i, row := range lines[3:6] {
		for _, h := range hints[i*2 : i*2+2] {
			if !strings.Contains(row, h) {
				t.Errorf("row %d = %q, want %q in it", i, row, h)
			}
		}
	}
}

// TestHelpPopupLeavesTheScreenAroundIt keeps the screen under the help where
// it was: only the cells the box covers change.
func TestHelpPopupLeavesTheScreenAroundIt(t *testing.T) {
	m := helpScreen(t, language.Japanese, 120, 40)
	before := strings.Split(content(m), "\n")
	after := strings.Split(content(run(t, m, "?")), "\n")

	row, col, boxWidth, boxHeight := findBox(t, before, after)
	for i := range 40 {
		if i < row || i >= row+boxHeight {
			if got, want := line(after, i), line(before, i); got != want {
				t.Errorf("row %d changed outside the box:\n got %q\nwant %q", i, got, want)
			}
			continue
		}
		if got, want := columns(line(after, i), 0, col), columns(line(before, i), 0, col); got != want {
			t.Errorf("row %d changed left of the box:\n got %q\nwant %q", i, got, want)
		}
		if got, want := columns(line(after, i), col+boxWidth, 120), columns(line(before, i), col+boxWidth, 120); got != want {
			t.Errorf("row %d changed right of the box:\n got %q\nwant %q", i, got, want)
		}
	}
}

// TestHelpPopupHasAtMostThreeColumns keeps the box a box on a wide terminal:
// with every key on one or two rows it reads as a strip across the screen.
func TestHelpPopupHasAtMostThreeColumns(t *testing.T) {
	m := helpScreen(t, language.English, 160, 40)
	hints := m.work.Hints()
	if len(hints) != 7 {
		t.Fatalf("precondition: the board offers %d keys, want 7: %q", len(hints), hints)
	}
	before := strings.Split(content(m), "\n")
	after := strings.Split(content(run(t, m, "?")), "\n")

	row, _, _, height := findBox(t, before, after)
	// The heading, a blank line and the frame take 4 of the box's rows.
	rows := after[row+3 : row+height-1]
	if len(rows) != 3 {
		t.Fatalf("got %d rows of keys, want 3:\n%s", len(rows), strings.Join(after[row:row+height], "\n"))
	}
	for i, r := range rows {
		for j, h := range hints {
			if want := j/3 == i; strings.Contains(r, h) != want {
				t.Errorf("row %d = %q: has %q is %v, want %v", i, r, h, !want, want)
			}
		}
	}
}

// TestHelpPopupIsCentred puts the box in the middle of the screen.
func TestHelpPopupIsCentred(t *testing.T) {
	m := helpScreen(t, language.Japanese, 120, 40)
	before := strings.Split(content(m), "\n")
	after := strings.Split(content(run(t, m, "?")), "\n")

	row, col, boxWidth, boxHeight := findBox(t, before, after)
	if want := (40 - boxHeight) / 2; row != want {
		t.Errorf("the box starts on row %d, want %d", row, want)
	}
	if want := (120 - boxWidth) / 2; col != want {
		t.Errorf("the box starts at column %d, want %d", col, want)
	}
}

// TestHelpPopupFitsNarrowTerminals keeps the box on the screen however small
// the terminal is: a box wider or taller than the screen loses its frame and
// the keys past the edge. The board under it may run past a short terminal on
// its own; that is the board's business, so only the box is held to the
// height.
func TestHelpPopupFitsNarrowTerminals(t *testing.T) {
	for _, lang := range []struct {
		name string
		tag  language.Tag
	}{{"en", language.English}, {"ja", language.Japanese}} {
		// 40x6 is too short for the keys of the board, so rows are cut.
		for _, size := range []struct{ width, height int }{{40, 24}, {80, 10}, {40, 6}} {
			t.Run(fmt.Sprintf("%s_%dx%d", lang.name, size.width, size.height), func(t *testing.T) {
				m := helpScreen(t, lang.tag, size.width, size.height)
				before := strings.Split(content(m), "\n")
				got := content(run(t, m, "?"))
				after := strings.Split(got, "\n")
				for _, l := range after {
					if w := ansi.StringWidth(l); w > size.width {
						t.Errorf("line is %d columns wide, want at most %d: %q", w, size.width, l)
					}
				}
				if len(after) > max(len(before), size.height) {
					t.Errorf("got %d lines, want at most %d:\n%s", len(after), max(len(before), size.height), got)
				}
				row, col, w, h := findBox(t, before, after)
				if row < 0 || row+h > size.height || col < 0 || col+w > size.width {
					t.Errorf("the box is %dx%d at row %d, column %d: off a %dx%d screen:\n%s",
						w, h, row, col, size.width, size.height, got)
				}
			})
		}
	}
}

// TestOverlayCentreSplitsWideCharacters keeps every column in place when the
// edge of the box falls in the middle of a Japanese character.
func TestOverlayCentreSplitsWideCharacters(t *testing.T) {
	base := strings.TrimSuffix(strings.Repeat(strings.Repeat("あ", 10)+"\n", 5), "\n")
	box := "+----+\n|    |\n+----+" // 6 wide: from the odd column 7 to the odd column 13

	lines := strings.Split(ansi.Strip(overlayCentre(base, box, 20, 5)), "\n")
	if len(lines) != 5 {
		t.Fatalf("got %d lines, want 5:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != 20 {
			t.Errorf("line %d is %d columns wide, want 20: %q", i, w, l)
		}
		if i == 0 || i == 4 {
			continue
		}
		if got, want := columns(l, 7, 13), strings.Split(box, "\n")[i-1]; got != want {
			t.Errorf("line %d has %q in columns 7-12, want %q", i, got, want)
		}
	}
}

// TestOverlayCentrePadsShortLines reaches the middle of a screen whose lines
// stop short of it, such as the error screen's few lines, and adds nothing
// past the box.
func TestOverlayCentrePadsShortLines(t *testing.T) {
	box := "+---+\n|   |\n+---+"
	want := []string{"short", "       +---+", "       |   |", "       +---+"}

	got := strings.Split(ansi.Strip(overlayCentre("short", box, 20, 5)), "\n")
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
}

// helpScreen is the Work board loaded at the given size and language, with
// Japanese titles on its cards so the box has wide characters to cut through.
func helpScreen(t *testing.T, lang language.Tag, width, height int) Model {
	t.Helper()
	i18n.SetLanguage(lang)
	t.Cleanup(func() { i18n.SetLanguage(language.English) })
	src := &fakeSource{work: domain.Work{domain.SectionReviewRequested: {
		{Ref: domain.ItemRef{Kind: domain.ItemPR, Repo: "kukv/octoscope", Number: 1}, Title: "ヘルプを画面の中央に重ねて表示する"},
		{Ref: domain.ItemRef{Kind: domain.ItemPR, Repo: "kukv/koto", Number: 2}, Title: "日本語の見出しが途中で切れないようにする"},
	}}}
	next, cmd := New(src, Options{}).Update(tea.WindowSizeMsg{Width: width, Height: height})
	return resolve(t, next.(Model), cmd)
}

// findBox reports where the help's box sits: the row and column of its top
// left corner, and its size. The board draws boxes of its own, so the help's
// is found from its heading, which sits behind a border and a column of
// padding.
func findBox(t *testing.T, before, after []string) (row, col, width, height int) {
	t.Helper()
	title := i18n.T("help.title")
	if strings.Contains(strings.Join(before, "\n"), title) {
		t.Fatalf("precondition: the screen under the help already says %q", title)
	}
	for i, l := range after {
		j := strings.Index(l, title)
		if j < 0 {
			continue
		}
		if i == 0 || ansi.StringWidth(l[:j]) < 2 {
			t.Fatalf("the heading has no frame around it:\n%s", strings.Join(after, "\n"))
		}
		row, col = i-1, ansi.StringWidth(l[:j])-2
		top := ansi.TruncateLeft(line(after, row), col, "")
		end := strings.Index(top, "╮")
		if !strings.HasPrefix(top, "╭") || end < 0 {
			t.Fatalf("no top border above the heading: %q", top)
		}
		width = ansi.StringWidth(top[:end]) + 1
		for k := row + 1; k < len(after); k++ {
			if strings.HasPrefix(ansi.TruncateLeft(after[k], col, ""), "╰") {
				return row, col, width, k - row + 1
			}
		}
		t.Fatalf("the box has no bottom:\n%s", strings.Join(after, "\n"))
	}
	t.Fatalf("no box on the screen:\n%s", strings.Join(after, "\n"))
	return 0, 0, 0, 0
}

// line is the i-th line, or nothing past the last one.
func line(lines []string, i int) string {
	if i < len(lines) {
		return lines[i]
	}
	return ""
}

// columns is what s shows in the display columns [from, to), with half of a
// wide character cut at either end shown as a space and a short line padded.
func columns(s string, from, to int) string {
	head := ansi.Truncate(s, to, "")
	head += strings.Repeat(" ", to-ansi.StringWidth(head))
	tail := ansi.TruncateLeft(head, from, "")
	if ansi.StringWidth(tail) > to-from { // TruncateLeft kept the cut character
		tail = " " + ansi.TruncateLeft(head, from+1, "")
	}
	return strings.Repeat(" ", to-from-ansi.StringWidth(tail)) + tail
}

// TestHelpFollowsTheViewUnderIt lists the keys the screen offers now, not the
// ones it offered when ? was pressed: a detail view knows it can merge only
// once its item has loaded, and a help left open across that load must not
// keep hiding the key.
func TestHelpFollowsTheViewUnderIt(t *testing.T) {
	m := scenarioModel(t, &scenarioSource{pr: scenarioPR()})
	m = run(t, m, "2")
	// enter asks the root to open the detail view; the root's answer is the
	// fetch, which is held back so the help opens over an item not loaded yet.
	m, open := pressCmd(m, "enter")
	next, load := m.Update(open())
	m = run(t, next.(Model), "?")

	merge := i18n.T("footer.detail.merge")
	got := content(m)
	if !strings.Contains(got, i18n.T("help.title")) || !strings.Contains(got, i18n.T("footer.detail.esc")) ||
		strings.Contains(got, merge) {
		t.Fatalf("precondition: want the help open over a detail view that cannot merge yet:\n%s", got)
	}

	m = resolve(t, m, load)
	got = content(m)
	if !strings.Contains(got, i18n.T("help.title")) {
		t.Fatalf("the load closed the help:\n%s", got)
	}
	if !strings.Contains(got, merge) {
		t.Errorf("the help does not list %q once the item has loaded:\n%s", merge, got)
	}
}

// TestHelpWithNoKeysStillDraws keeps the frame up when the view under the
// help stops taking keys while it is open: the heading still says how to
// close it, and an empty list must not bring the screen down.
func TestHelpWithNoKeysStillDraws(t *testing.T) {
	got := ansi.Strip(helpPopup(nil, 80, 24))
	if !strings.Contains(got, i18n.T("help.title")) || !strings.Contains(got, i18n.T("help.close")) {
		t.Errorf("helpPopup(nil) = %q, want the heading and how to close", got)
	}

	f := &scenarioSource{pr: scenarioPR(), labels: []domain.Label{{Name: "bug"}}}
	m := scenarioModel(t, f)
	m = run(t, m, "2", "enter", "l", "space", "?")
	if !strings.Contains(content(m), i18n.T("help.title")) {
		t.Fatalf("precondition: the help is not open over the picker:\n%s", content(m))
	}
	// Applying the picker leaves the detail view ignoring every key. The
	// apply is not run: its answer would give the keys back.
	m.detail, _ = m.detail.Update(key("enter"))
	if hints := m.activeHints(); len(hints) != 0 {
		t.Fatalf("precondition: the detail view still offers %q", hints)
	}
	if got := content(m); !strings.Contains(got, i18n.T("help.close")) {
		t.Errorf("the help lost its heading with no keys to list:\n%s", got)
	}
}

// TestHelpKeepsTheRootKeys holds q and the tab keys back while the help is
// open: only ? and esc close it, and only ctrl+c quits. A q that quit or a 1
// that switched tabs behind the help would act on a screen the user cannot see.
func TestHelpKeepsTheRootKeys(t *testing.T) {
	m := scenarioModel(t, &scenarioSource{pr: scenarioPR()})
	m = run(t, m, "3", "?")
	if m.tab != tabSearch {
		t.Fatalf("precondition: tab = %v, want Search", m.tab)
	}

	for _, k := range []string{"q", "1", "2"} {
		next, cmd := pressCmd(m, k)
		if isQuit(cmd) {
			t.Errorf("%s quit through the help", k)
		}
		m = resolve(t, next, cmd)
		if m.tab != tabSearch {
			t.Errorf("%s switched the tab through the help: tab = %v", k, m.tab)
		}
		if !strings.Contains(content(m), i18n.T("help.title")) {
			t.Fatalf("%s closed the help:\n%s", k, content(m))
		}
	}

	m = run(t, m, "?")
	if got := content(m); strings.Contains(got, i18n.T("help.title")) {
		t.Errorf("? did not close the help:\n%s", got)
	}
}
