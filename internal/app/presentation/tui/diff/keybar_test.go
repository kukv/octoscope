package diff

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/text/language"

	"github.com/kukv/octoscope/internal/app/domain"
	"github.com/kukv/octoscope/internal/i18n"
)

// inEveryMode returns the view in each of its modes, reached by the keys a
// user would press.
func inEveryMode(t *testing.T) map[mode]Model {
	t.Helper()
	view := withThreads(t, 120, 40)
	view, _ = view.Update(reviewMsg{ref: view.ref, ctx: threadFixture()})
	compose := press(cursorOnLine(t, loadedWith(t, &recordingSource{fakeSource: fakeSource{files: fixture()}}), domain.LineAdded, 13), "c")
	submit := press(view, "v")
	pending := view
	pending.review.Pending = "PRR_9"
	discard := press(pending, "X")
	ms := map[mode]Model{modeView: view, modeCompose: compose, modeSubmit: submit, modeDiscard: discard}
	for want, m := range ms {
		if m.mode != want || m.phase != phaseIdle {
			t.Fatalf("precondition: mode/phase = %v/%v, want %v/idle", m.mode, m.phase, want)
		}
	}
	return ms
}

// TestDiffHintsPerMode: the help lists the keys of the mode on screen, so a
// mode answering with another mode's keys would teach keys that do nothing.
// The way out leads: layout.FitKeyBar never drops the first hint.
func TestDiffHintsPerMode(t *testing.T) {
	want := map[mode][]string{
		modeView:    {"esc:back", "c:comment"},
		modeCompose: {"esc:cancel", "ctrl+s:send"},
		modeSubmit:  {"esc:cancel", "tab:event", "ctrl+s:submit"},
		modeDiscard: {"y:discard", "n:keep"},
	}
	for md, m := range inEveryMode(t) {
		got := m.Hints()
		if len(got) < len(want[md]) || !slices.Equal(got[:len(want[md])], want[md]) {
			t.Errorf("%v: Hints() = %q, want it to start with %q", md, got, want[md])
		}
		if md != modeView && len(got) != len(want[md]) {
			t.Errorf("%v: Hints() = %q, want exactly %q", md, got, want[md])
		}
	}
}

// TestDiffCapturingOnlyWhileTyping: only the composer and the review popup
// take text; there ? is a character and must not open the help.
func TestDiffCapturingOnlyWhileTyping(t *testing.T) {
	for md, m := range inEveryMode(t) {
		want := md == modeCompose || md == modeSubmit
		if got := m.Capturing(); got != want {
			t.Errorf("%v: Capturing() = %v, want %v", md, got, want)
		}
	}
}

// TestDiffDiscardBarKeepsHelp: the discard confirmation takes no text, so its
// bar carries ?:help; the typing bars do not.
func TestDiffDiscardBarKeepsHelp(t *testing.T) {
	for md, m := range inEveryMode(t) {
		bar := ansi.Strip(m.keyBar())
		has := strings.Contains(bar, i18n.T("footer.help"))
		if want := !m.Capturing(); has != want {
			t.Errorf("%v: key bar %q has help = %v, want %v", md, bar, has, want)
		}
		if strings.Contains(bar, "\n") {
			t.Errorf("%v: key bar spans lines: %q", md, bar)
		}
	}
}

// TestDiffHintsEmptyWhileWorking: while a comment or a discard is in flight
// every key is ignored, so there is nothing to list and no help to open.
func TestDiffHintsEmptyWhileWorking(t *testing.T) {
	for _, md := range []mode{modeCompose, modeDiscard} {
		m := inEveryMode(t)[md]
		m.phase = phaseWorking
		if hints := m.Hints(); len(hints) != 0 {
			t.Errorf("%v: Hints() = %q while working, want none", md, hints)
		}
		if bar := ansi.Strip(m.keyBar()); strings.Contains(bar, i18n.T("footer.help")) {
			t.Errorf("%v: key bar %q offers help while working", md, bar)
		}
	}
}

// TestTheKeyBarNeverDropsEsc is what would have caught the bug: adding
// c:comment pushed footer.diff past 80 columns, and what the naive
// truncation cut off was esc -- the only hint telling the user how to leave
// the view. esc must survive at every width the terminal is guaranteed to
// have.
func TestTheKeyBarNeverDropsEsc(t *testing.T) {
	for _, lang := range goldenLanguages {
		for _, w := range goldenWidths {
			t.Run(lang.name, func(t *testing.T) {
				i18n.SetLanguage(lang.tag)
				t.Cleanup(func() { i18n.SetLanguage(language.English) })
				m := loaded(t, w, 30)
				bar := ansi.Strip(m.keyBar())
				if !strings.Contains(bar, i18n.T("footer.diff.esc")) {
					t.Errorf("key bar at %d columns (%s) has no esc hint: %q", w, lang.name, bar)
				}
			})
		}
	}
}

// TestTheSubmitFooterFitsAt80InBothLanguages guards the same terminal-width
// guarantee for the popup's own footer, which is a fixed string rather than
// a fit-aware bar: it must never overrun 80 columns either.
func TestTheSubmitFooterFitsAt80InBothLanguages(t *testing.T) {
	for _, lang := range goldenLanguages {
		t.Run(lang.name, func(t *testing.T) {
			i18n.SetLanguage(lang.tag)
			t.Cleanup(func() { i18n.SetLanguage(language.English) })
			m := loaded(t, 80, 30)
			m, _ = m.Update(reviewMsg{ref: m.ref, ctx: threadFixture()})
			m = press(m, "v")
			if got := ansi.StringWidth(ansi.Strip(m.keyBar())); got > 80 {
				t.Errorf("submit footer is %d columns wide at 80: %q", got, ansi.Strip(m.keyBar()))
			}
		})
	}
}

// TestTheDiscardFooterFitsAt80InBothLanguages is the discard confirmation's
// share of the same guarantee.
func TestTheDiscardFooterFitsAt80InBothLanguages(t *testing.T) {
	for _, lang := range goldenLanguages {
		t.Run(lang.name, func(t *testing.T) {
			i18n.SetLanguage(lang.tag)
			t.Cleanup(func() { i18n.SetLanguage(language.English) })
			m := loaded(t, 80, 30)
			m, _ = m.Update(reviewMsg{ref: m.ref, ctx: threadFixture()})
			m.review.Pending = "PRR_9"
			m = press(m, "X")
			if got := ansi.StringWidth(ansi.Strip(m.keyBar())); got > 80 {
				t.Errorf("discard footer is %d columns wide at 80: %q", got, ansi.Strip(m.keyBar()))
			}
		})
	}
}
