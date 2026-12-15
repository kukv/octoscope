package root

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/text/language"

	"github.com/kukv/octoscope/internal/app/domain"
	"github.com/kukv/octoscope/internal/i18n"
)

// scenarioSource answers like the real thing does: a change lands, and the
// next fetch sees it. app_test.go's fakeSource returns fixed values, which
// cannot show a scenario reaching its end.
type scenarioSource struct {
	pr      domain.Item
	files   []domain.FileDiff
	labels  []domain.Label
	threads []domain.ReviewThread
	checks  domain.Checks

	pendingID domain.ReviewHandle
	posted    []domain.PendingComment

	// itemCalls counts GetItem, and failItemCall is the one call that fails
	// (zero for none): a refetch that fails has to follow one that did not.
	itemCalls    int
	failItemCall int

	prRepos    []string
	issueRepos []string

	found []domain.RepoCandidate
	seed  []domain.RepoCandidate
	saved []string
}

func (f *scenarioSource) SearchRepos(context.Context, string, int) ([]domain.RepoCandidate, error) {
	return f.found, nil
}

func (f *scenarioSource) SearchItems(context.Context, string, domain.SearchHandle) (domain.SearchPage, error) {
	return domain.SearchPage{}, nil
}

func (f *scenarioSource) SeedCandidates(context.Context) ([]domain.RepoCandidate, error) {
	return f.seed, nil
}

func (f *scenarioSource) SaveRepositories(repos []string) error {
	f.saved = repos
	return nil
}

func (f *scenarioSource) ValidRepoName(string) bool { return true }

func (f *scenarioSource) SaveQueries([]domain.SavedQuery) error { return nil }

func (f *scenarioSource) ListWorkSection(_ context.Context, s domain.WorkSection) ([]domain.WorkItem, error) {
	if s != domain.SectionReviewRequested {
		return nil, nil
	}
	return []domain.WorkItem{{
		Ref:       domain.ItemRef{Kind: domain.ItemPR, Number: f.pr.Ref.Number},
		Title:     f.pr.Title,
		Author:    f.pr.Author.Login,
		UpdatedAt: f.pr.UpdatedAt,
	}}, nil
}

func (f *scenarioSource) ListItems(_ context.Context, repo string, kind domain.ItemKind) ([]domain.Item, error) {
	if kind == domain.ItemIssue {
		f.issueRepos = append(f.issueRepos, repo)
		return nil, nil
	}
	f.prRepos = append(f.prRepos, repo)
	return []domain.Item{f.pr}, nil
}

func (f *scenarioSource) RepoName(context.Context) (string, error) { return "kukv/demo", nil }

func (f *scenarioSource) Viewer(context.Context) (string, error) { return "kukv", nil }

func (f *scenarioSource) RepoCounts(context.Context, []string) ([]domain.RepoCount, error) {
	return nil, nil
}

func (f *scenarioSource) GetItem(context.Context, domain.ItemRef) (domain.Item, error) {
	f.itemCalls++
	if f.itemCalls == f.failItemCall {
		return domain.Item{}, errors.New("HTTP 502: Bad Gateway")
	}
	return f.pr, nil
}

func (f *scenarioSource) AddComment(_ context.Context, _ domain.ItemRef, body string) error {
	f.pr.Comments = append(f.pr.Comments, domain.Comment{
		Author: domain.Author{Login: "kukv"}, Body: body, CreatedAt: scenarioAt,
	})
	return nil
}

func (f *scenarioSource) SetState(_ context.Context, _ domain.ItemRef, closing bool) error {
	if closing {
		f.pr.State = domain.StateClosed
	} else {
		f.pr.State = domain.StateOpen
	}
	return nil
}

func (f *scenarioSource) EditLabels(_ context.Context, _ domain.ItemRef, add, remove []string) error {
	for _, name := range add {
		f.pr.Labels = append(f.pr.Labels, domain.Label{Name: name})
	}
	for _, name := range remove {
		kept := f.pr.Labels[:0]
		for _, l := range f.pr.Labels {
			if l.Name != name {
				kept = append(kept, l)
			}
		}
		f.pr.Labels = kept
	}
	return nil
}

func (f *scenarioSource) EditAssignees(context.Context, domain.ItemRef, []string, []string) error {
	return nil
}

func (f *scenarioSource) ListLabels(context.Context, string) ([]domain.Label, error) {
	return f.labels, nil
}

func (f *scenarioSource) ListAssignees(context.Context, string) ([]string, error) { return nil, nil }

func (f *scenarioSource) PRDiff(context.Context, string, int) ([]domain.FileDiff, error) {
	return f.files, nil
}

func (f *scenarioSource) PRReviewContext(context.Context, string, int) (domain.ReviewContext, error) {
	return domain.ReviewContext{
		PullRequest: "PR_1", Pending: f.pendingID, Threads: f.threads,
	}, nil
}

// PostLineComment starts the pending review the first time, the way the
// usecase does, and answers the thread it created.
func (f *scenarioSource) PostLineComment(_ context.Context, _ domain.ReviewTarget, c domain.PendingComment) (domain.ReviewHandle, domain.ReviewThread, error) {
	f.posted = append(f.posted, c)
	f.pendingID = "PRR_1"
	thread := domain.ReviewThread{
		Path: c.Path, Line: c.Line, Side: c.Side,
		Comments: []domain.ThreadComment{{Author: domain.Author{Login: "kukv"}, Body: c.Body, Pending: true}},
	}
	f.threads = append(f.threads, thread)
	return f.pendingID, thread, nil
}

func (f *scenarioSource) DiscardReview(context.Context, domain.ReviewHandle) error { return nil }

func (f *scenarioSource) SubmitReview(context.Context, domain.ReviewTarget, domain.ReviewEvent, string) error {
	return nil
}

func (f *scenarioSource) PRChecks(context.Context, string, int) (domain.Checks, error) {
	return f.checks, nil
}

func (f *scenarioSource) JobLog(context.Context, string, domain.JobHandle, bool) ([]domain.LogLine, error) {
	return nil, nil
}

func (f *scenarioSource) RerunWorkflow(context.Context, string, domain.RunHandle, domain.RerunScope) error {
	return nil
}

func (f *scenarioSource) PRMergeContext(context.Context, string, int) (domain.MergeContext, error) {
	return domain.MergeContext{}, nil
}

func (f *scenarioSource) MergePR(context.Context, domain.MergeTarget, domain.MergeMethod) error {
	return nil
}

func (f *scenarioSource) EnableAutoMerge(context.Context, domain.MergeTarget, domain.MergeMethod) error {
	return nil
}

func (f *scenarioSource) DisableAutoMerge(context.Context, domain.PullRequestHandle) error {
	return nil
}

var scenarioAt = time.Date(2026, 9, 6, 12, 0, 0, 0, time.UTC)

func scenarioPR() domain.Item {
	return domain.Item{
		Ref:       domain.ItemRef{Kind: domain.ItemPR, Number: 12},
		Title:     "replace the renderer",
		Author:    domain.Author{Login: "kukv"},
		State:     domain.StateOpen,
		UpdatedAt: scenarioAt,
		Body:      "body",
		Change:    &domain.Change{},
	}
}

// run presses each key and lets whatever it started finish, so a scenario
// reads as the keys a user types.
func run(t *testing.T, m Model, keys ...string) Model {
	t.Helper()
	for _, k := range keys {
		next, cmd := pressCmd(m, k)
		m = resolve(t, next, cmd)
	}
	return m
}

func scenarioModel(t *testing.T, f *scenarioSource) Model {
	t.Helper()
	return scenarioModelWithRepos(t, f, nil)
}

// scenarioModelWithRepos starts the app with a settings file that already
// lists repositories, which is what the sidebar needs before x has anything
// to take away.
func scenarioModelWithRepos(t *testing.T, f *scenarioSource, repos []string) Model {
	t.Helper()
	i18n.SetLanguage(language.English)
	t.Cleanup(func() { i18n.SetLanguage(language.English) })

	// No --repo: the repository is the working directory's, so the app starts
	// on the board and the Repos tab appears when the lookup answers.
	m := New(f, Options{Repositories: repos})
	next, cmd := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return resolve(t, next.(Model), cmd)
}

// containsStateRow reports whether some line of the view carries the detail
// view's state label and the state beside it. The gap between the two is that
// view's label column, which is its business and not this test's.
func containsStateRow(view, state string) bool {
	label := i18n.T("detail.meta.state")
	for _, line := range strings.Split(ansi.Strip(view), "\n") {
		if strings.Contains(line, label) && strings.Contains(line, state) {
			return true
		}
	}
	return false
}

func TestClosingFromTheReposTabShowsTheNewState(t *testing.T) {
	f := &scenarioSource{pr: scenarioPR()}
	m := scenarioModel(t, f)

	m = run(t, m, "2")
	// The Work board's own enter opens the same detail view, so without
	// this the scenario would still pass with no Repos tab at all.
	if m.tab != tabRepos {
		t.Fatalf("precondition: tab = %d, want the Repos tab", m.tab)
	}

	m = run(t, m, "enter") // the Repos row -> the detail view
	// The Repos row carries the number too; the state line is detail's alone.
	if !containsStateRow(content(m), "open") {
		t.Fatalf("the detail view did not open:\n%s", content(m))
	}

	m = run(t, m, "x", "y")

	if f.pr.State != domain.StateClosed {
		t.Fatalf("state = %v, want closed", f.pr.State)
	}
	if got := content(m); !containsStateRow(got, "closed") {
		t.Errorf("the view does not show the new state:\n%s", got)
	}
}

func TestPickingALabelFromTheDetailViewAppliesIt(t *testing.T) {
	f := &scenarioSource{pr: scenarioPR(), labels: []domain.Label{{Name: "bug", Color: "d73a4a"}}}
	m := scenarioModel(t, f)

	m = run(t, m, "2")
	if m.tab != tabRepos {
		t.Fatalf("precondition: tab = %d, want the Repos tab", m.tab)
	}

	m = run(t, m, "enter")
	if !containsStateRow(content(m), "open") {
		t.Fatalf("precondition: the detail view did not open:\n%s", content(m))
	}

	m = run(t, m, "l", "space", "enter")

	if len(f.pr.Labels) != 1 || f.pr.Labels[0].Name != "bug" {
		t.Fatalf("labels = %+v, want bug applied", f.pr.Labels)
	}
	if got := content(m); !strings.Contains(got, "bug") {
		t.Errorf("the view does not show the new label:\n%s", got)
	}
}

func TestCommentingOnADiffLineFromTheWorkBoardShowsTheThread(t *testing.T) {
	f := &scenarioSource{
		pr: scenarioPR(),
		files: []domain.FileDiff{{
			Path: "main.go", Status: domain.FileModified, Additions: 1,
			Hunks: []domain.Hunk{{
				Header: "@@ -1,1 +1,1 @@",
				Lines: []domain.DiffLine{
					{Kind: domain.LineAdded, Text: "+package main", NewLine: 1},
				},
			}},
		}},
	}
	m := scenarioModel(t, f)
	if m.tab != tabWork {
		t.Fatalf("precondition: tab = %d, want the board", m.tab)
	}

	// The board's own d opens the diff too, so enter is checked on its own.
	m = run(t, m, "enter") // the card under the cursor -> the detail view
	// The card carries the number too; the state line is detail's alone.
	if !containsStateRow(content(m), "open") {
		t.Fatalf("the detail view did not open:\n%s", content(m))
	}

	m = run(t, m, "d") // the detail view -> the diff
	m = run(t, m, "j") // onto a line that can carry a comment
	// An empty body is not sent, so type one character.
	m = run(t, m, "c", "n", "ctrl+s")

	if len(f.posted) != 1 {
		t.Fatalf("posted = %+v, want one comment", f.posted)
	}
	if f.posted[0].Path != "main.go" || f.posted[0].Line != 1 {
		t.Errorf("posted at %s:%d, want main.go:1", f.posted[0].Path, f.posted[0].Line)
	}
	// The author is drawn by the thread row alone.
	if got := content(m); !strings.Contains(got, "kukv") {
		t.Errorf("the view does not show the posted thread:\n%s", got)
	}
}

// TestAFailedRefetchInTheDetailViewKeepsTheUserThere covers the trip a failed
// r used to cut short: the error screen replaced the item, and its esc closed
// the detail view along with it, back to the board.
func TestAFailedRefetchInTheDetailViewKeepsTheUserThere(t *testing.T) {
	f := &scenarioSource{pr: scenarioPR(), failItemCall: 2}
	m := scenarioModel(t, f)

	m = run(t, m, "enter") // the card under the cursor -> the detail view
	if f.itemCalls != 1 || !containsStateRow(content(m), "open") {
		t.Fatalf("precondition: the detail view did not open on the first fetch:\n%s", content(m))
	}

	m = run(t, m, "r")
	if m.errText != "" {
		t.Fatalf("a failed refetch went to the error screen: %q", m.errText)
	}
	if !m.has(overlayDetail) {
		t.Fatalf("a failed refetch closed the detail view:\n%s", content(m))
	}
	got := content(m)
	for _, want := range []string{i18n.T("notice.fetch_failed"), "502", "replace the renderer"} {
		if !strings.Contains(got, want) {
			t.Errorf("the detail view is missing %q after a failed refetch:\n%s", want, got)
		}
	}

	m = run(t, m, "esc")
	if m.has(overlayDetail) {
		t.Fatalf("esc did not close the detail view:\n%s", content(m))
	}
	if m.tab != tabWork {
		t.Errorf("tab = %d after esc, want the board", m.tab)
	}
}

// TestOpeningTheChecksFromTheReposTabNamesTheRepository covers a bug that
// only showed on a real terminal: the Repos tab handed out a ref with no
// repository, and the checks view drew a bare " #12".
func TestOpeningTheChecksFromTheReposTabNamesTheRepository(t *testing.T) {
	f := &scenarioSource{pr: scenarioPR()}
	m := scenarioModel(t, f)

	m = run(t, m, "2")
	if m.tab != tabRepos {
		t.Fatalf("precondition: tab = %d, want the Repos tab", m.tab)
	}
	// The ref borrows the header's name, so the name has to have arrived.
	if !strings.Contains(content(m), "kukv/demo") {
		t.Fatalf("precondition: the Repos header has no repository name:\n%s", content(m))
	}

	m = run(t, m, "s")
	// The summary line is the checks view's alone.
	if !strings.Contains(content(m), "0 failing") {
		t.Fatalf("precondition: the checks view did not open:\n%s", content(m))
	}

	if got := content(m); !strings.Contains(got, "kukv/demo #12") {
		t.Errorf("the checks title does not name the repository:\n%s", got)
	}
}

// The keys a user actually presses to grow the list. The repo package tests
// the dialog itself; what this covers is that a, the letters and enter reach
// the Repos tab through the root's key routing at all.
func TestAddingARepositoryFromTheReposTab(t *testing.T) {
	f := &scenarioSource{pr: scenarioPR()}
	m := scenarioModelWithRepos(t, f, []string{"kukv/octoscope"})

	m = run(t, m, "2")
	if m.tab != tabRepos {
		t.Fatalf("precondition: tab = %d, want the Repos tab", m.tab)
	}
	if strings.Contains(content(m), "a/b") {
		t.Fatalf("precondition: a/b is listed before it was added:\n%s", content(m))
	}

	// Off the temporary row first: standing on it, a opens the dialog with
	// that repository's name already in the field.
	m = run(t, m, "h", "j")
	// Short on purpose: every letter schedules a debounce tick that run waits
	// out, and what this covers is the routing, not the name.
	m = run(t, m, "a", "a", "/", "b", "enter")

	if !slices.Contains(f.saved, "a/b") {
		t.Errorf("saved = %v, want a/b written out", f.saved)
	}
	if !strings.Contains(content(m), "a/b") {
		t.Errorf("the added repository never reached the sidebar:\n%s", content(m))
	}
}

// q quits and 1 and 2 switch tabs, and the root acts on all three before it
// hands a key to the tab. A repository whose name carries one of them -- and
// q is not rare -- would quit octoscope or jump to the board mid-word.
func TestTypingAQuitKeyIntoTheDialogTypesIt(t *testing.T) {
	f := &scenarioSource{pr: scenarioPR()}
	m := scenarioModelWithRepos(t, f, []string{"kukv/octoscope"})

	m = run(t, m, "2", "h", "j")
	m = press(m, "a")

	for _, k := range []string{"q", "1", "/", "2"} {
		next, cmd := m.Update(key(k))
		if isQuit(cmd) {
			t.Fatalf("%q quit octoscope instead of reaching the field", k)
		}
		m = next.(Model)
		if m.tab != tabRepos {
			t.Fatalf("%q left the Repos tab", k)
		}
	}

	m = run(t, m, "enter")
	if !slices.Contains(f.saved, "q1/2") {
		t.Errorf("saved = %v, want the name that was typed", f.saved)
	}
}

// The same route for x, including the pane move h that has to reach the
// sidebar first.
func TestRemovingARepositoryFromTheReposTab(t *testing.T) {
	f := &scenarioSource{pr: scenarioPR()}
	m := scenarioModelWithRepos(t, f, []string{"kukv/octoscope", "kukv/koto"})

	m = run(t, m, "2")
	if !strings.Contains(content(m), "kukv/koto") {
		t.Fatalf("precondition: kukv/koto is not listed to begin with:\n%s", content(m))
	}

	// kukv/demo is the working directory's repository and leads the list as a
	// temporary row, so the settings file's two are the second and third.
	m = run(t, m, "h", "j", "j", "x")

	if strings.Contains(content(m), "kukv/koto") {
		t.Errorf("x did not remove the row:\n%s", content(m))
	}
	if !strings.Contains(content(m), "kukv/octoscope") {
		t.Errorf("x took the wrong row:\n%s", content(m))
	}
	if !slices.Equal(f.saved, []string{"kukv/octoscope"}) {
		t.Errorf("saved = %v, want [kukv/octoscope]", f.saved)
	}
}
