package checks

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/text/language"

	"github.com/kukv/octoscope/internal/app/domain"
	"github.com/kukv/octoscope/internal/i18n"
)

// recordingSource embeds fakeSource and records what RerunWorkflow was
// called with, so a test can assert on the scope and run id it sent.
type recordingSource struct {
	fakeSource
	reruns int
	scope  domain.RerunScope
	runID  domain.RunHandle
}

func (s *recordingSource) RerunWorkflow(_ context.Context, _ string, runID domain.RunHandle, scope domain.RerunScope) error {
	s.reruns++
	s.scope = scope
	s.runID = runID
	return nil
}

func TestRerunAsksWhichScope(t *testing.T) {
	t.Parallel()

	m := press(open(t, 120), "R")
	if view := m.View(); !strings.Contains(view, i18n.T("checks.rerun_failed_only")) ||
		!strings.Contains(view, i18n.T("checks.rerun_all")) {
		t.Errorf("R did not offer both scopes:\n%s", view)
	}
}

func TestChoosingAScopeSendsIt(t *testing.T) {
	t.Parallel()

	src := &recordingSource{fakeSource: fakeSource{checks: fixture()}}
	m := New(src, domain.ItemRef{Kind: domain.ItemPR, Repo: "kukv/octoscope", Number: 61})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m, _ = m.Update(checksMsg{ref: m.ref, checks: fixture()})
	m = press(m, "R")
	m = press(m, "j") // move from "only the failed jobs" to "the whole workflow"
	_, cmd := m.Update(keyPress("enter"))
	if cmd == nil {
		t.Fatal("enter sent nothing")
	}
	cmd()
	if src.scope != domain.RerunAll {
		t.Errorf("scope = %v, want RerunAll", src.scope)
	}
	// arrange puts the failing workflow first, so the cursor starts on sca,
	// whose run is 20.
	if src.runID != "20" {
		t.Errorf("runID = %q, want %q, the run of the selected check", src.runID, "20")
	}
}

func TestEscLeavesTheRerunPopupWithoutSending(t *testing.T) {
	t.Parallel()

	src := &recordingSource{fakeSource: fakeSource{checks: fixture()}}
	m := New(src, domain.ItemRef{Kind: domain.ItemPR, Repo: "kukv/octoscope", Number: 61})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m, _ = m.Update(checksMsg{ref: m.ref, checks: fixture()})
	m = press(press(m, "R"), "esc")
	if src.reruns != 0 {
		t.Errorf("esc sent %d reruns, want 0", src.reruns)
	}
	if view := m.View(); strings.Contains(view, i18n.T("checks.rerun_all")) {
		t.Errorf("the popup is still up after esc:\n%s", view)
	}
}

func TestRerunOnACheckWithNoWorkflowRunSaysWhyItCannot(t *testing.T) {
	t.Parallel()

	src := &recordingSource{fakeSource: fakeSource{checks: appCheck()}}
	m := New(src, domain.ItemRef{Kind: domain.ItemPR, Repo: "kukv/octoscope", Number: 61})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m, _ = m.Update(checksMsg{ref: m.ref, checks: appCheck()})
	m = press(m, "R")
	if m.mode == modeRerun {
		t.Error("the rerun popup opened for a check with no workflow run behind it")
	}
	if view := m.View(); !strings.Contains(view, i18n.T("checks.decline_rerun_status_context")) {
		t.Errorf("R on a check with no workflow run said nothing:\n%s", view)
	}
}

func TestRerunOnAStatusContextSaysWhyItCannot(t *testing.T) {
	t.Parallel()

	m := press(moveTo(t, open(t, 120), "ci/circleci"), "R")
	if view := m.View(); !strings.Contains(view, i18n.T("checks.decline_rerun_status_context")) {
		t.Errorf("R on a StatusContext said nothing:\n%s", view)
	}
}

func TestChecksHintsPerState(t *testing.T) {
	m := open(t, 120)
	if got := m.Hints(); len(got) == 0 || got[0] != i18n.T("footer.checks.esc") {
		t.Errorf("view: Hints() = %q, want the view's keys led by esc", got)
	}

	m = press(m, "R")
	want := []string{
		i18n.T("footer.checks.rerun_cancel"),
		i18n.T("footer.checks.rerun_scope"),
		i18n.T("footer.checks.rerun_send"),
	}
	if got := m.Hints(); !slices.Equal(got, want) {
		t.Errorf("rerun popup: Hints() = %q, want %q", got, want)
	}

	m.rerunPhase = rerunWorking
	if got := m.Hints(); len(got) != 0 {
		t.Errorf("rerun working: Hints() = %q, want none (every key is swallowed)", got)
	}
	if bar := m.keyBar(); bar != "" {
		t.Errorf("rerun working: keyBar() = %q, want none", bar)
	}
}

func TestRerunKeyBarLeadsWithEscAndKeepsHelpAtJa80(t *testing.T) {
	i18n.SetLanguage(language.Japanese)
	t.Cleanup(func() { i18n.SetLanguage(language.English) })
	bar := ansi.Strip(press(open(t, 80), "R").keyBar())
	if !strings.HasPrefix(bar, i18n.T("footer.checks.rerun_cancel")) ||
		!strings.HasSuffix(bar, i18n.T("footer.help")) {
		t.Errorf("rerun bar = %q, want esc first and %q last", bar, i18n.T("footer.help"))
	}
}
