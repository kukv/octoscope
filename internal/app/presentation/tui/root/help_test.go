package root

import (
	"errors"
	"strings"
	"testing"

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

// TestHelpViewColumns lays the keys out in as many columns as fit, counting
// a Japanese character as two columns.
func TestHelpViewColumns(t *testing.T) {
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
	lines := strings.Split(ansi.Strip(helpView(hints, 40, 24)), "\n")

	for _, line := range lines {
		if w := ansi.StringWidth(line); w > 40 {
			t.Errorf("line is %d columns wide, want at most 40: %q", w, line)
		}
	}
	if len(lines) != 5 {
		t.Fatalf("got %d lines, want a heading, a blank line and 3 rows of 2:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	if !strings.Contains(lines[0], i18n.T("help.title")) || !strings.Contains(lines[0], i18n.T("help.close")) {
		t.Errorf("the heading line = %q, want the title and how to close", lines[0])
	}
	for i, row := range lines[2:] {
		for _, h := range hints[i*2 : i*2+2] {
			if !strings.Contains(row, h) {
				t.Errorf("row %d = %q, want %q in it", i, row, h)
			}
		}
	}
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
	got := ansi.Strip(helpView(nil, 80, 24))
	if !strings.Contains(got, i18n.T("help.title")) || !strings.Contains(got, i18n.T("help.close")) {
		t.Errorf("helpView(nil) = %q, want the heading and how to close", got)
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
