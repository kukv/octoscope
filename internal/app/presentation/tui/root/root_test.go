package root

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/text/language"

	"github.com/kukv/octoscope/internal/app/domain"
	"github.com/kukv/octoscope/internal/app/presentation/tui/checks"
	"github.com/kukv/octoscope/internal/app/presentation/tui/detail"
	"github.com/kukv/octoscope/internal/app/presentation/tui/diff"
	"github.com/kukv/octoscope/internal/app/presentation/tui/merge"
	"github.com/kukv/octoscope/internal/app/presentation/tui/nav"
	"github.com/kukv/octoscope/internal/app/presentation/tui/repo"
	"github.com/kukv/octoscope/internal/app/presentation/tui/review"
	"github.com/kukv/octoscope/internal/app/presentation/tui/theme"
	"github.com/kukv/octoscope/internal/app/presentation/tui/work"
	"github.com/kukv/octoscope/internal/browser"
	"github.com/kukv/octoscope/internal/i18n"
)

// fakeSource satisfies Source. The child views have their own tests; here we
// only exercise the root's routing, so most methods return zero values.
type fakeSource struct {
	work      domain.Work
	prs       []domain.Item
	pr        domain.Item
	prErr     error
	labels    []domain.Label
	files     []domain.FileDiff
	diffErr   error
	checks    domain.Checks
	checksErr error
	// workSections is every board column that was asked for. The board makes
	// one request per column now, so a refresh that dropped a column and one
	// that did not are told apart by which columns were asked for, not by how
	// many requests went out.
	workSections []domain.WorkSection
	workErr      error
	prCalls      int
	prRepos      []string
	issueRepos   []string
	countCalls   [][]string

	searchedFor []string
	found       []domain.RepoCandidate
	seed        []domain.RepoCandidate
	saved       []string

	searchItems []domain.WorkItem
	// searchMore is the page after searchItems; none follows when it is empty.
	searchMore  []domain.WorkItem
	searchCalls int

	viewer      string
	viewerErr   error
	viewerAsked bool
}

func (f *fakeSource) SearchItems(_ context.Context, _ string, after domain.SearchHandle) (domain.SearchPage, error) {
	f.searchCalls++
	if after != "" {
		return domain.SearchPage{Items: f.searchMore}, nil
	}
	page := domain.SearchPage{Items: f.searchItems}
	if len(f.searchMore) > 0 {
		page.Next = "more"
	}
	return page, nil
}

func (f *fakeSource) ListWorkSection(_ context.Context, s domain.WorkSection) ([]domain.WorkItem, error) {
	f.workSections = append(f.workSections, s)
	return f.work[s], f.workErr
}

// refreshedTheBoard reports whether every column was asked for. A column left
// out stays on screen as it was, which is what a refresh is meant to undo.
func (f *fakeSource) refreshedTheBoard() bool {
	seen := map[domain.WorkSection]bool{}
	for _, s := range f.workSections {
		seen[s] = true
	}
	return len(seen) == domain.WorkSectionCount
}

// ListItems records the two kinds apart so the tests can still say which
// pane asked for which repository. That is this fake's bookkeeping, not a
// branch the view has.
func (f *fakeSource) ListItems(_ context.Context, repo string, kind domain.ItemKind) ([]domain.Item, error) {
	if kind == domain.ItemIssue {
		f.issueRepos = append(f.issueRepos, repo)
		return nil, nil
	}
	f.prCalls++
	f.prRepos = append(f.prRepos, repo)
	return f.prs, nil
}

func (f *fakeSource) ListLabels(context.Context, string) ([]domain.Label, error) {
	return f.labels, nil
}

func (f *fakeSource) RepoName(context.Context) (string, error) { return "kukv/demo", nil }

func (f *fakeSource) Viewer(context.Context) (string, error) {
	f.viewerAsked = true
	return f.viewer, f.viewerErr
}

func (f *fakeSource) RepoCounts(_ context.Context, repos []string) ([]domain.RepoCount, error) {
	f.countCalls = append(f.countCalls, repos)
	return nil, nil
}

func (f *fakeSource) SearchRepos(_ context.Context, query string, _ int) ([]domain.RepoCandidate, error) {
	f.searchedFor = append(f.searchedFor, query)
	return f.found, nil
}

func (f *fakeSource) SeedCandidates(context.Context) ([]domain.RepoCandidate, error) {
	return f.seed, nil
}

func (f *fakeSource) SaveRepositories(repos []string) error {
	f.saved = repos
	return nil
}

func (f *fakeSource) ValidRepoName(string) bool { return true }

func (f *fakeSource) SaveQueries([]domain.SavedQuery) error { return nil }

func (f *fakeSource) GetItem(_ context.Context, ref domain.ItemRef) (domain.Item, error) {
	if ref.Kind == domain.ItemIssue {
		return domain.Item{Ref: domain.ItemRef{Kind: domain.ItemIssue}}, nil
	}
	return f.pr, f.prErr
}

func (f *fakeSource) AddComment(context.Context, domain.ItemRef, string) error { return nil }
func (f *fakeSource) SetState(context.Context, domain.ItemRef, bool) error     { return nil }
func (f *fakeSource) EditLabels(context.Context, domain.ItemRef, []string, []string) error {
	return nil
}

func (f *fakeSource) EditAssignees(context.Context, domain.ItemRef, []string, []string) error {
	return nil
}

func (f *fakeSource) ListAssignees(context.Context, string) ([]string, error) { return nil, nil }

func (f *fakeSource) PRDiff(context.Context, string, int) ([]domain.FileDiff, error) {
	return f.files, f.diffErr
}

func (f *fakeSource) PRReviewContext(context.Context, string, int) (domain.ReviewContext, error) {
	return domain.ReviewContext{}, nil
}

func (f *fakeSource) PostLineComment(context.Context, domain.ReviewTarget, domain.PendingComment) (domain.ReviewHandle, domain.ReviewThread, error) {
	return "", domain.ReviewThread{}, nil
}

func (f *fakeSource) DiscardReview(context.Context, domain.ReviewHandle) error { return nil }

func (f *fakeSource) SubmitReview(context.Context, domain.ReviewTarget, domain.ReviewEvent, string) error {
	return nil
}

func (f *fakeSource) PRChecks(context.Context, string, int) (domain.Checks, error) {
	return f.checks, f.checksErr
}

func (f *fakeSource) JobLog(context.Context, string, domain.JobHandle, bool) ([]domain.LogLine, error) {
	return nil, nil
}

func (f *fakeSource) RerunWorkflow(context.Context, string, domain.RunHandle, domain.RerunScope) error {
	return nil
}

func (f *fakeSource) PRMergeContext(context.Context, string, int) (domain.MergeContext, error) {
	return domain.MergeContext{}, nil
}

func (f *fakeSource) MergePR(context.Context, domain.MergeTarget, domain.MergeMethod) error {
	return nil
}

func (f *fakeSource) EnableAutoMerge(context.Context, domain.MergeTarget, domain.MergeMethod) error {
	return nil
}

func (f *fakeSource) DisableAutoMerge(context.Context, domain.PullRequestHandle) error { return nil }

func newTestModelWith(src Source, opts Options) Model {
	m := New(src, opts)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return next.(Model)
}

func newTestModel(opts Options) Model {
	return newTestModelWith(&fakeSource{}, opts)
}

// started is loadedApp with the search tab's own item, so it can be reached
// through app's own key routing without a t.Helper() at every call site.
func started(t *testing.T) Model {
	t.Helper()
	src := &fakeSource{searchItems: []domain.WorkItem{{
		Ref:   domain.ItemRef{Kind: domain.ItemPR, Repo: "kukv/demo", Number: 1},
		Title: "a result",
	}}}
	next, cmd := New(src, Options{}).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return resolve(t, next.(Model), cmd)
}

func key(s string) tea.KeyPressMsg {
	switch s {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace}
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	case "ctrl+s":
		return tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	case "ctrl+o":
		return tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	default:
		return tea.KeyPressMsg{Code: []rune(s)[0], Text: s}
	}
}

func press(m Model, k string) Model {
	next, _ := m.Update(key(k))
	return next.(Model)
}

// pressCmd is press for the cases where the returned command matters.
func pressCmd(m Model, k string) (Model, tea.Cmd) {
	next, cmd := m.Update(key(k))
	return next.(Model), cmd
}

// A board every column of which failed has answered, but has never been
// answered with anything: there is no age to report, and the zero time read
// as an age is a hundred thousand days. Starting octoscope with no network
// reaches this.
func TestATabRowReportsNoAgeWhenNothingWasFetched(t *testing.T) {
	f := &fakeSource{workErr: errors.New("gh api: gh: HTTP 502")}
	m := New(f, Options{})
	next, cmd := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = resolve(t, next.(Model), cmd)

	if !m.work.Summary().Ready {
		t.Fatal("setup: the board has not answered, so the row says nothing anyway")
	}
	if got := m.summary(); got != "" {
		t.Errorf("the tab row dates a board that was never fetched: %q", ansi.Strip(got))
	}
}

// resolve runs cmd and feeds every message it produces back into the model.
// The child views keep their message types unexported, so running their
// commands is the only way to reach a loaded state from here.
func resolve(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd == nil {
		return m
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			m = resolve(t, m, c)
		}
		return m
	}
	if msg == nil {
		return m
	}
	next, nextCmd := m.Update(msg)
	m = next.(Model)
	// Spinner ticks command themselves forever; running them would not
	// terminate.
	if _, isTick := msg.(spinner.TickMsg); isTick {
		return m
	}
	return resolve(t, m, nextCmd)
}

// content is the rendered view with its styling stripped, so an assertion
// about a word is not defeated by the escape codes lipgloss puts inside it.
func content(m Model) string { return ansi.Strip(m.View().Content) }

// repoResolvedMsg is the only thing that can settle whether the working
// directory is a repository, so the root has to pass on an empty answer as
// well as a name. Without that, an empty Repos tab says "no repositories
// yet" for as long as the lookup takes.
func TestTheReposTabWaitsForTheLookupBeforeCallingItEmpty(t *testing.T) {
	m := press(newTestModel(Options{}), "2")
	if strings.Contains(content(m), i18n.T("repos.none")) {
		t.Errorf("the tab answered before the lookup did:\n%s", content(m))
	}
	next, _ := m.Update(repoResolvedMsg{})
	if got := content(next.(Model)); !strings.Contains(got, i18n.T("repos.none")) {
		t.Errorf("the tab never answered:\n%s", got)
	}
}

func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

// TestTheFirstTabFollowsTheFlag covers both halves of the rule: --repo says
// which repository the user came for, so they land on it; without the flag
// there is no repository yet to land on.
func TestTheFirstTabFollowsTheFlag(t *testing.T) {
	if m := New(&fakeSource{}, Options{Repo: "kukv/demo"}); m.tab != tabRepos {
		t.Errorf("with --repo: tab = %d, want tabRepos", m.tab)
	}
	if m := New(&fakeSource{}, Options{}); m.tab != tabWork {
		t.Errorf("without --repo: tab = %d, want tabWork", m.tab)
	}
}

// TestAResolvedRepositoryDoesNotMoveTheUser is the other half: the working
// directory's repository is answered seconds after the board is already on
// screen, and swapping the tab under the user then is not a courtesy.
func TestAResolvedRepositoryDoesNotMoveTheUser(t *testing.T) {
	m := newTestModel(Options{})
	next, _ := m.Update(repoResolvedMsg{name: "kukv/demo"})
	if got := next.(Model); got.tab != tabWork {
		t.Errorf("tab = %d after the repository was resolved, want tabWork", got.tab)
	}
}

func TestThreeShowsTheSearchTab(t *testing.T) {
	t.Parallel()

	m := started(t)
	m = press(m, "3")
	if !strings.Contains(m.View().Content, i18n.T("search.filters")) {
		t.Errorf("3 did not reach the Search tab:\n%s", m.View().Content)
	}
}

// The root acts on q, 1, 2 and 3 before the tabs see them. A query with one
// of those in it must still reach the field.
func TestTypingTheTabKeysIntoTheSearchFieldTypesThem(t *testing.T) {
	t.Parallel()

	m := started(t)
	m = press(m, "3")
	m = press(m, "e")
	for _, key := range []string{"q", "1", "2", "3"} {
		m = press(m, key)
	}
	if !strings.Contains(m.View().Content, "q123") {
		t.Errorf("the tab keys did not reach the field:\n%s", m.View().Content)
	}
}

func TestASearchResultOpensTheDetailView(t *testing.T) {
	t.Parallel()

	m := started(t)
	m, cmd := pressCmd(m, "3")
	m = resolve(t, m, cmd)
	m = press(m, "l")
	m, cmd = pressCmd(m, "enter")
	m = resolve(t, m, cmd)
	if len(m.stack) == 0 {
		t.Error("enter on a result opened nothing")
	}
}

func TestTabKeysSwitchTabs(t *testing.T) {
	// --repo starts on Repos, so 1 is the key that has somewhere to go first.
	m := press(newTestModel(Options{Repo: "kukv/demo"}), "1")
	if m.tab != tabWork {
		t.Errorf("after 1: got %d, want tabWork", m.tab)
	}
	if m = press(m, "2"); m.tab != tabRepos {
		t.Errorf("after 2: got %d, want tabRepos", m.tab)
	}
}

// The Repos tab lists what the settings file holds, so it is there whether or
// not the working directory is a repository.
func TestReposTabExistsWithoutACurrentRepository(t *testing.T) {
	m := press(newTestModel(Options{}), "2")
	if m.tab != tabRepos {
		t.Error("2 did not reach the Repos tab")
	}
	if !strings.Contains(content(m), i18n.T("tab.repos")) {
		t.Errorf("the tab row does not offer Repos:\n%s", content(m))
	}
}

// The lookup's answer names the repository, which is what the list needs to
// put a temporary row at the top of the sidebar.
func TestResolvedRepositoryReachesTheList(t *testing.T) {
	m := newTestModel(Options{})
	next, _ := m.Update(repoResolvedMsg{name: "kukv/demo"})
	if got := next.(Model).repo.Current(); got != "kukv/demo" {
		t.Errorf("the list's current repository = %q, want kukv/demo", got)
	}
}

// The lookup's answer replaces the list's rows, which resets every badge to
// uncounted; without a fresh count fetch, a row counted before the answer
// arrived would be stuck showing its old numbers.
func TestResolvedRepositoryFetchesCounts(t *testing.T) {
	f := &fakeSource{}
	m := newTestModelWith(f, Options{})
	_, cmd := m.Update(repoResolvedMsg{name: "kukv/demo"})
	resolve(t, m, cmd)
	if len(f.countCalls) == 0 {
		t.Error("RepoCounts was not called after the repository was resolved")
	}
}

// TestSidebarMoveAsksListItemsForTheNewRow covers the argument fetchList hands
// down through the routing that reaches this package's Source: moving the
// Repos sidebar's cursor here, not just inside internal/app/presentation/tui/repo, must ask
// ListItems for the row the cursor landed on.
func TestSidebarMoveAsksListItemsForTheNewRow(t *testing.T) {
	f := &fakeSource{}
	next, cmd := New(f, Options{
		Repo:         "kukv/octoscope",
		Repositories: []string{"kukv/octoscope", "kukv/koto"},
	}).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m := resolve(t, next.(Model), cmd)

	m = press(m, "h") // focus the sidebar
	f.prRepos = nil
	moved, moveCmd := pressCmd(m, "j") // onto kukv/koto
	resolve(t, moved, moveCmd)

	if got := f.prRepos; len(got) != 1 || got[0] != "kukv/koto" {
		t.Errorf("ListItems got %v, want the row the cursor moved onto", got)
	}
}

// --repo is a statement about this run: its repository is current from the
// start, without waiting for a lookup.
func TestRepoFlagIsCurrentFromTheStart(t *testing.T) {
	m := New(&fakeSource{}, Options{Repo: "kukv/flagged"})
	if got := m.repo.Current(); got != "kukv/flagged" {
		t.Errorf("the list's current repository = %q, want kukv/flagged", got)
	}
	if m.tab != tabRepos {
		t.Error("--repo did not land on the Repos tab")
	}
}

// TestTheFirstWindowSizeStartsTheFetches covers the reason app carries a
// started flag: Init cannot hold the cancel function work.Refresh hands back,
// so the first fetch waits for the first size. A later resize must not cancel
// and restart it.
func TestTheFirstWindowSizeStartsTheFetches(t *testing.T) {
	m := New(&fakeSource{}, Options{Repo: "kukv/demo"})
	// Init asks the terminal for its background colour; that is all it does.
	if m.Init() == nil {
		t.Fatal("Init did not ask the terminal for its background colour")
	}
	next, cmd := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	if cmd == nil {
		t.Fatal("the first WindowSizeMsg did not start the fetches")
	}
	if _, cmd = next.(Model).Update(tea.WindowSizeMsg{Width: 80, Height: 24}); cmd != nil {
		t.Error("a resize started the fetches again")
	}
}

// TestALateRepositoryStillGetsTheTerminalWidth guards the row the lookup's
// answer adds to an already-sized list: it must wrap within the width every
// other row already respects, not run off the terminal like an unsized one
// would.
func TestALateRepositoryStillGetsTheTerminalWidth(t *testing.T) {
	const width = 120
	src := &fakeSource{prs: []domain.Item{
		{
			Ref: domain.ItemRef{Kind: domain.ItemPR, Number: 1},
			Title: "レンダリングのパイプラインをまるごと置き換える " +
				"refactor with an English clause long enough to run off any screen",
			Author: domain.Author{Login: "a-contributor-with-a-very-long-handle"},
			Change: &domain.Change{},
		},
	}}

	next, cmd := New(src, Options{}).Update(tea.WindowSizeMsg{Width: width, Height: 40})
	m := resolve(t, next.(Model), cmd)
	m = press(m, "2")

	for _, line := range strings.Split(content(m), "\n") {
		if w := ansi.StringWidth(line); w > width {
			t.Errorf("the list is %d columns wide: %q", w, line)
		}
	}
}

// TestANotFoundRepositoryStartsNoFetch covers the case a lookup answers with
// neither a repository nor a timeout: a directory that is not a repository
// gives the list nothing new to show.
func TestANotFoundRepositoryStartsNoFetch(t *testing.T) {
	m := newTestModel(Options{})
	if _, cmd := m.Update(repoResolvedMsg{}); cmd != nil {
		t.Error("a directory with no repository still started a fetch")
	}
}

// TestTheFirstSizeAsksWhichRepositoryThisIs is the other half: without this,
// the lookup never runs and the list's current repository is never learned.
func TestTheFirstSizeAsksWhichRepositoryThisIs(t *testing.T) {
	m := New(&fakeSource{}, Options{})
	next, cmd := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	if cmd == nil {
		t.Fatal("the first size started nothing")
	}
	resolved := resolve(t, next.(Model), cmd)
	if got := resolved.repo.Current(); got != "kukv/demo" {
		t.Errorf("the list's current repository = %q, want kukv/demo", got)
	}
}

// TestOpenDetailMsgShowsTheDetailView: any tab sends the same nav message,
// so root's answer does not depend on which one the user was looking at.
func TestOpenDetailMsgShowsTheDetailView(t *testing.T) {
	m := newTestModel(Options{Repo: "kukv/demo"})
	next, _ := m.Update(nav.OpenDetailMsg{
		Ref: domain.ItemRef{Kind: domain.ItemPR, Repo: "kukv/koto", Number: 3},
	})
	m = next.(Model)
	if !m.has(overlayDetail) {
		t.Fatal("the detail view did not open")
	}
	next, _ = m.Update(detail.ClosedMsg{})
	if next.(Model).has(overlayDetail) {
		t.Error("the detail view did not close on ClosedMsg")
	}
}

var someRef = domain.ItemRef{Kind: domain.ItemPR, Repo: "kukv/koto", Number: 3}

func TestDFromTheBoardOpensTheDiffOnItsOwn(t *testing.T) {
	m := newTestModel(Options{Repo: "kukv/demo"})
	next, _ := m.Update(nav.OpenDiffMsg{Ref: someRef})
	got := next.(Model)
	if len(got.stack) != 1 || got.stack[0] != overlayDiff {
		t.Errorf("stack = %v, want just the diff", got.stack)
	}
}

func TestDOpensTheDiffOverTheDetailView(t *testing.T) {
	m := newTestModel(Options{Repo: "kukv/demo"})
	next, _ := m.Update(nav.OpenDetailMsg{Ref: someRef})
	next, _ = next.(Model).Update(detail.OpenDiffMsg{Ref: someRef})
	got := next.(Model)
	if len(got.stack) != 2 {
		t.Fatalf("stack = %v, want the detail view with the diff over it", got.stack)
	}
	if got.stack[1] != overlayDiff {
		t.Errorf("the top of the stack is %v, want the diff", got.stack[1])
	}
}

func TestEscTakesTheDiffOffAndLeavesTheDetailView(t *testing.T) {
	m := newTestModel(Options{Repo: "kukv/demo"})
	next, _ := m.Update(nav.OpenDetailMsg{Ref: someRef})
	next, _ = next.(Model).Update(detail.OpenDiffMsg{Ref: someRef})
	next, _ = next.(Model).Update(diff.ClosedMsg{})
	got := next.(Model)
	if len(got.stack) != 1 || got.stack[0] != overlayDetail {
		t.Errorf("stack = %v, want just the detail view", got.stack)
	}
}

func TestSFromTheBoardOpensTheChecksOnItsOwn(t *testing.T) {
	m := newTestModel(Options{Repo: "kukv/demo"})
	next, _ := m.Update(nav.OpenChecksMsg{Ref: someRef})
	got := next.(Model)
	if len(got.stack) != 1 || got.stack[0] != overlayChecks {
		t.Errorf("stack = %v, want just the checks", got.stack)
	}
}

func TestEscTakesTheChecksOffAndLeavesTheDetailView(t *testing.T) {
	m := newTestModel(Options{Repo: "kukv/demo"})
	next, _ := m.Update(nav.OpenDetailMsg{Ref: someRef})
	next, _ = next.(Model).Update(detail.OpenChecksMsg{Ref: someRef})
	next, _ = next.(Model).Update(checks.ClosedMsg{})
	got := next.(Model)
	if len(got.stack) != 1 || got.stack[0] != overlayDetail {
		t.Errorf("stack = %v, want just the detail view", got.stack)
	}
}

// TestAStaleClosedMsgDoesNotPopTwice covers two esc presses queued before the
// first ClosedMsg lands: the old showingDetail bool was idempotent to a
// second one, and a stack must be too, or the next legitimate close pops the
// tabs instead of nothing.
func TestAStaleClosedMsgDoesNotPopTwice(t *testing.T) {
	m := newTestModel(Options{Repo: "kukv/demo"})
	next, _ := m.Update(nav.OpenDetailMsg{Ref: someRef})
	next, _ = next.(Model).Update(detail.ClosedMsg{})
	next, _ = next.(Model).Update(detail.ClosedMsg{})
	got := next.(Model)
	if len(got.stack) != 0 {
		t.Errorf("stack = %v, want empty after two closes", got.stack)
	}
}

// TestAClosedDiffsFailureIsNotShown mirrors the rule the detail view already
// follows: a request outlives the view that started it, and its failure must
// not drag a closed view's error onto the screen.
func TestAClosedDiffsFailureIsNotShown(t *testing.T) {
	m := newTestModel(Options{Repo: "kukv/demo"})
	next, _ := m.Update(diff.ErrorMsg{Err: errors.New("boom")})
	if got := next.(Model).errText; got != "" {
		t.Errorf("error screen shows %q for a diff that is not open", got)
	}
}

// TestASubmittedReviewRefreshesTheBoardAndTheReposList: a
// submitted review must be reflected in the Work board and the Repos list,
// not just in the detail/diff view the reviewer submitted it from.
func TestASubmittedReviewRefreshesTheBoardAndTheReposList(t *testing.T) {
	f := &fakeSource{}
	m := newTestModelWith(f, Options{Repo: "kukv/demo"})

	_, cmd := m.Update(review.SubmittedMsg{})
	if cmd == nil {
		t.Fatal("review.SubmittedMsg produced no command")
	}
	resolve(t, m, cmd)

	if !f.refreshedTheBoard() {
		t.Errorf("the board was not fully refreshed after a submitted review; asked for %v", f.workSections)
	}
	if f.prCalls == 0 {
		t.Error("the Repos list was not refreshed after a submitted review")
	}
}

// TestAMergeRefreshesTheBoardAndTheReposList: a merged
// pull request must leave the Work board, not only the view it was merged
// from.
func TestAMergeRefreshesTheBoardAndTheReposList(t *testing.T) {
	f := &fakeSource{}
	m := newTestModelWith(f, Options{Repo: "kukv/demo"})

	_, cmd := m.Update(merge.MergedMsg{})
	if cmd == nil {
		t.Fatal("merge.MergedMsg produced no command")
	}
	resolve(t, m, cmd)

	if !f.refreshedTheBoard() {
		t.Errorf("the board was not fully refreshed after a merge; asked for %v", f.workSections)
	}
	if f.prCalls == 0 {
		t.Error("the Repos list was not refreshed after a merge")
	}
}

// The Search tab gets the rest of a list from the keyboard alone, with the
// filters still holding the cursor: that is where a search leaves it.
func TestMFetchesTheNextPageOfASearch(t *testing.T) {
	f := &fakeSource{
		searchItems: []domain.WorkItem{{Ref: domain.ItemRef{Repo: "kukv/demo", Number: 1}, Title: "on the first page"}},
		searchMore:  []domain.WorkItem{{Ref: domain.ItemRef{Repo: "kukv/demo", Number: 2}, Title: "on the second page"}},
	}
	m := run(t, firstSize(t, f, Options{}), "3")
	if strings.Contains(content(m), "on the second page") {
		t.Fatal("precondition: the second page is on screen before m")
	}
	m = run(t, m, "m")
	for _, want := range []string{"on the first page", "on the second page"} {
		if !strings.Contains(content(m), want) {
			t.Errorf("%q is not on screen after m:\n%s", want, content(m))
		}
	}
}

// TestAMergeRefreshesSearchToo guards against Search being treated
// differently from Work and Repos: reached through the root's own key
// routing (3, then l, then enter), a pull request merged from Search's
// detail view must re-run Search's own query too, not only the board and
// the Repos list.
func TestAMergeRefreshesSearchToo(t *testing.T) {
	f := &fakeSource{searchItems: []domain.WorkItem{{
		Ref:   domain.ItemRef{Kind: domain.ItemPR, Repo: "kukv/demo", Number: 1},
		Title: "a result",
	}}}
	next, cmd := New(f, Options{}).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m := resolve(t, next.(Model), cmd)
	m = pressResolving(t, m, "3")
	m = press(m, "l")
	m, cmd = pressCmd(m, "enter")
	m = resolve(t, m, cmd)
	if len(m.stack) == 0 {
		t.Fatal("setup: opening the search result did not open a detail view")
	}
	before := f.searchCalls

	_, cmd = m.Update(merge.MergedMsg{})
	if cmd == nil {
		t.Fatal("merge.MergedMsg produced no command")
	}
	resolve(t, m, cmd)

	if f.searchCalls <= before {
		t.Error("Search was not refreshed after a merge")
	}
}

// TestTheDetailViewGetsTheCurrentSize guards the one place a child is built
// after the WindowSizeMsg has already been seen: without handing it the stored
// size, its viewport would wrap at its own 80-column default forever.
func TestTheDetailViewGetsTheCurrentSize(t *testing.T) {
	src := &fakeSource{pr: domain.Item{
		Ref:    domain.ItemRef{Kind: domain.ItemPR, Number: 3},
		Title:  "wide",
		Body:   strings.Repeat("word ", 200),
		Change: &domain.Change{},
	}}
	// Not 80: that is the viewport's own default, so a detail view that never
	// heard the size would look right there by accident. Not narrower either,
	// because the detail footer is 73 columns of key bindings and does not
	// clip itself — that is the detail package's business, not the root's.
	const width = 76

	m := New(src, Options{Repo: "kukv/demo"})
	next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
	m = next.(Model)

	next, cmd := m.Update(nav.OpenDetailMsg{Ref: domain.ItemRef{Kind: domain.ItemPR, Number: 3}})
	m = resolve(t, next.(Model), cmd)

	for _, line := range strings.Split(content(m), "\n") {
		if w := ansi.StringWidth(line); w > width {
			t.Fatalf("line is %d columns wide at %d columns: %q", w, width, line)
		}
	}
}

func TestErrorMsgShowsTheErrorScreen(t *testing.T) {
	// The detail view's error only counts while that view is on screen, so its
	// case opens one first.
	for name, tc := range map[string]struct {
		open bool
		msg  tea.Msg
	}{
		"work":   {msg: work.FatalMsg{Err: errors.New("boom")}},
		"repo":   {msg: repo.FatalMsg{Err: errors.New("boom")}},
		"detail": {open: true, msg: detail.ErrorMsg{Err: errors.New("boom")}},
	} {
		t.Run(name, func(t *testing.T) {
			m := newTestModel(Options{Repo: "kukv/demo"})
			if tc.open {
				opened, _ := m.Update(nav.OpenDetailMsg{Ref: domain.ItemRef{Kind: domain.ItemPR, Number: 1}})
				m = opened.(Model)
			}
			next, _ := m.Update(tc.msg)
			view := content(next.(Model))
			if !strings.Contains(view, "boom") {
				t.Errorf("the error screen does not show the message:\n%s", view)
			}
			if !strings.Contains(view, i18n.T("app.error_title")) {
				t.Errorf("the error screen has no title:\n%s", view)
			}
		})
	}
}

func TestGhNotFoundIsTranslated(t *testing.T) {
	next, _ := newTestModel(Options{Repo: "kukv/demo"}).
		Update(work.FatalMsg{Err: domain.ErrBackendUnavailable})
	view := content(next.(Model))
	if !strings.Contains(view, i18n.T("error.gh_not_found")) {
		t.Errorf("gh_not_found was not translated:\n%s", view)
	}
}

// Credentials are the user's to fix, and gh's own wording does not say how.
func TestUnauthenticatedIsTranslated(t *testing.T) {
	next, _ := newTestModel(Options{Repo: "kukv/demo"}).
		Update(work.FatalMsg{Err: fmt.Errorf("gh pr list: %w", domain.ErrUnauthenticated)})
	view := content(next.(Model))
	if !strings.Contains(view, i18n.T("error.unauthenticated")) {
		t.Errorf("unauthenticated was not translated:\n%s", view)
	}
}

// TestNoBrowserShowsTheAddress is the whole point of the error carrying the
// URL: a machine with nothing to open it with can still be read off the
// screen and typed in by hand.
func TestNoBrowserShowsTheAddress(t *testing.T) {
	const url = "https://github.com/kukv/octoscope/pull/55"
	next, _ := newTestModel(Options{Repo: "kukv/demo"}).
		Update(work.FatalMsg{Err: &browser.NoneError{URL: url}})
	view := content(next.(Model))
	if !strings.Contains(view, url) {
		t.Errorf("the error screen does not carry the address:\n%s", view)
	}
}

func TestErrorScreenKeysQuit(t *testing.T) {
	for _, k := range []string{"q", "esc", "ctrl+c"} {
		t.Run(k, func(t *testing.T) {
			next, _ := newTestModel(Options{Repo: "kukv/demo"}).
				Update(work.FatalMsg{Err: errors.New("boom")})
			_, cmd := next.(Model).Update(key(k))
			if !isQuit(cmd) {
				t.Errorf("%s did not quit from the error screen", k)
			}
		})
	}
}

// TestEscGoesBackFromAnErrorOverAnOverlay covers the diff view failing on a
// pull request too large for gh: esc must return to what was underneath
// rather than quitting the whole session (the bug the user hit).
func TestEscGoesBackFromAnErrorOverAnOverlay(t *testing.T) {
	m := newTestModel(Options{Repo: "kukv/demo"})
	next, _ := m.Update(nav.OpenDiffMsg{Ref: someRef})
	m = next.(Model)
	next, _ = m.Update(diff.ErrorMsg{Err: errors.New("boom")})
	m = next.(Model)
	if m.errText == "" {
		t.Fatal("the error screen did not show")
	}

	next, cmd := m.Update(key("esc"))
	m = next.(Model)
	if isQuit(cmd) {
		t.Fatal("esc quit the app instead of going back")
	}
	if m.errText != "" {
		t.Error("esc did not clear the error")
	}
	if len(m.stack) != 0 {
		t.Errorf("stack = %v, want empty: the failed diff view must come off it", m.stack)
	}
}

// TestEscGoesBackToTheDetailViewFromAnErrorOverIt is the deeper case: a diff
// opened over the detail view fails, and esc must land back on the detail
// view, not on the tabs.
func TestEscGoesBackToTheDetailViewFromAnErrorOverIt(t *testing.T) {
	m := newTestModel(Options{Repo: "kukv/demo"})
	next, _ := m.Update(nav.OpenDetailMsg{Ref: someRef})
	m = next.(Model)
	next, _ = m.Update(detail.OpenDiffMsg{Ref: someRef})
	m = next.(Model)
	next, _ = m.Update(diff.ErrorMsg{Err: errors.New("boom")})
	m = next.(Model)

	next, _ = m.Update(key("esc"))
	m = next.(Model)
	if m.errText != "" {
		t.Error("esc did not clear the error")
	}
	if len(m.stack) != 1 || m.stack[0] != overlayDetail {
		t.Errorf("stack = %v, want just the detail view", m.stack)
	}
}

// TestEscLeavesAnUnrelatedOverlayStanding covers the reachable path a tab's
// failure takes while an overlay is open: submit a review from the diff, the
// root refreshes the board, and the board finds gh gone with the diff still
// on top. That failure belongs to neither overlay on the stack, so esc must
// clear it without discarding a diff that never failed.
func TestEscLeavesAnUnrelatedOverlayStanding(t *testing.T) {
	m := newTestModel(Options{Repo: "kukv/demo"})
	next, _ := m.Update(nav.OpenDetailMsg{Ref: someRef})
	m = next.(Model)
	next, _ = m.Update(detail.OpenDiffMsg{Ref: someRef})
	m = next.(Model)
	next, _ = m.Update(work.FatalMsg{Err: domain.ErrBackendUnavailable})
	m = next.(Model)
	if m.errText == "" {
		t.Fatal("the error screen did not show")
	}

	next, _ = m.Update(key("esc"))
	m = next.(Model)
	if m.errText != "" {
		t.Error("esc did not clear the error")
	}
	if len(m.stack) != 2 || m.stack[1] != overlayDiff {
		t.Errorf("stack = %v, want [detail diff] still: esc must not discard a diff that never failed", m.stack)
	}
}

// TestEscStillQuitsWithNoOverlay is the start-up case: gh not being on PATH
// fails before anything is on the stack, and there is nowhere for esc to go
// back to, so it must keep quitting like q does.
func TestEscStillQuitsWithNoOverlay(t *testing.T) {
	next, _ := newTestModel(Options{Repo: "kukv/demo"}).
		Update(work.FatalMsg{Err: domain.ErrBackendUnavailable})
	m := next.(Model)
	if len(m.stack) != 0 {
		t.Fatalf("stack = %v, want empty for this case", m.stack)
	}
	_, cmd := m.Update(key("esc"))
	if !isQuit(cmd) {
		t.Error("esc did not quit with nothing to go back to")
	}
}

// TestErrorScreenKeyBarNamesWhatIsAvailable guards the footer: it must say
// esc:back only when there is something to go back to.
func TestErrorScreenKeyBarNamesWhatIsAvailable(t *testing.T) {
	m := newTestModel(Options{Repo: "kukv/demo"})
	next, _ := m.Update(nav.OpenDiffMsg{Ref: someRef})
	next, _ = next.(Model).Update(diff.ErrorMsg{Err: errors.New("boom")})

	view := content(next.(Model))
	if !strings.Contains(view, i18n.T("footer.error.esc")) {
		t.Errorf("key bar does not offer esc:back with an overlay open:\n%s", view)
	}

	noOverlay, _ := newTestModel(Options{Repo: "kukv/demo"}).
		Update(work.FatalMsg{Err: errors.New("boom")})
	view = content(noOverlay.(Model))
	if strings.Contains(view, i18n.T("footer.error.esc")) {
		t.Errorf("key bar offers esc:back with nothing to go back to:\n%s", view)
	}
	if !strings.Contains(view, i18n.T("footer.error.quit")) {
		t.Errorf("key bar does not offer q:quit:\n%s", view)
	}
}

func TestQQuitsOnTheTabs(t *testing.T) {
	_, cmd := pressCmd(newTestModel(Options{Repo: "kukv/demo"}), "q")
	if !isQuit(cmd) {
		t.Error("q did not quit the app")
	}
}

// TestQGoesBackInTheDetailView guards the one place q does not mean quit: the
// detail view answers it with ClosedMsg, the way esc does.
func TestQGoesBackInTheDetailView(t *testing.T) {
	for _, k := range []string{"q", "esc"} {
		t.Run(k, func(t *testing.T) {
			m := newTestModel(Options{Repo: "kukv/demo"})
			next, _ := m.Update(nav.OpenDetailMsg{Ref: domain.ItemRef{Kind: domain.ItemPR, Number: 1}})
			m, cmd := pressCmd(next.(Model), k)
			if isQuit(cmd) {
				t.Fatalf("%s quit the app instead of leaving the detail view", k)
			}
			m = resolve(t, m, cmd)
			if m.has(overlayDetail) {
				t.Errorf("%s did not leave the detail view", k)
			}
		})
	}
}

// TestCtrlCQuitsWhileTheDetailViewIsBusy is the reason app tests ctrl+c before
// delegating. The detail view swallows every key while an operation is in
// flight, so a ctrl+c routed through it would leave the app unquittable.
func TestCtrlCQuitsWhileTheDetailViewIsBusy(t *testing.T) {
	tests := map[string]func(t *testing.T, m Model) Model{
		"posting a comment": func(t *testing.T, m Model) Model {
			m = press(m, "c")
			next, _ := m.Update(tea.KeyPressMsg{Code: 'h', Text: "hi"})
			m, cmd := pressCmd(next.(Model), "ctrl+s")
			if cmd == nil {
				t.Fatal("ctrl+s did not post the comment")
			}
			return m
		},
		"closing the item": func(t *testing.T, m Model) Model {
			m = press(m, "x")
			m, cmd := pressCmd(m, "y")
			if cmd == nil {
				t.Fatal("y did not start the state change")
			}
			return m
		},
		"loading picker candidates": func(_ *testing.T, m Model) Model {
			return press(m, "l")
		},
		"applying a picker": func(t *testing.T, m Model) Model {
			m, cmd := pressCmd(m, "l")
			m = resolve(t, m, cmd)
			m = press(m, "space")
			m, cmd = pressCmd(m, "enter")
			if cmd == nil {
				t.Fatal("enter did not apply the picker")
			}
			return m
		},
	}

	for name, busy := range tests {
		t.Run(name, func(t *testing.T) {
			src := &fakeSource{
				pr: domain.Item{
					Ref:    domain.ItemRef{Kind: domain.ItemPR, Number: 1},
					Title:  "a pr",
					State:  domain.StateOpen,
					Change: &domain.Change{},
				},
				labels: []domain.Label{{Name: "bug", Color: "d73a4a"}},
			}
			m := newTestModelWith(src, Options{Repo: "kukv/demo"})
			next, cmd := m.Update(nav.OpenDetailMsg{Ref: domain.ItemRef{Kind: domain.ItemPR, Number: 1}})
			m = resolve(t, next.(Model), cmd)

			m = busy(t, m)
			if _, cmd := m.Update(key("ctrl+c")); !isQuit(cmd) {
				t.Error("ctrl+c did not quit while the detail view was busy")
			}
		})
	}
}

// TestALateRepoMessageIsNotDropped covers the seam between the views: r on the
// Repos tab, then a card opened before the refresh returns. The late list must
// still reach repo, or its spinner is stuck when the user comes back.
func TestALateRepoMessageIsNotDropped(t *testing.T) {
	m := newTestModel(Options{Repo: "kukv/demo"})
	m = press(m, "2")

	m, refresh := pressCmd(m, "r")
	if refresh == nil {
		t.Fatal("r did not refresh the list")
	}

	next, _ := m.Update(nav.OpenDetailMsg{Ref: domain.ItemRef{Kind: domain.ItemPR, Number: 1}})
	m = next.(Model)

	m = resolve(t, m, refresh) // the list arrives while the detail view is front

	// The list's own message must not touch the detail view, which is still
	// fetching and must still say so.
	if !strings.Contains(content(m), i18n.T("common.loading")) {
		t.Errorf("the detail view lost its spinner to the list's message:\n%s", content(m))
	}

	next, _ = m.Update(detail.ClosedMsg{})
	view := content(next.(Model))
	if strings.Contains(view, i18n.T("common.loading")) {
		t.Errorf("the list is still loading after its data arrived:\n%s", view)
	}
	if !strings.Contains(view, i18n.T("list.no_open_prs")) {
		t.Errorf("the list did not render its data:\n%s", view)
	}
}

func TestKeysReachTheTabUnderneath(t *testing.T) {
	src := &fakeSource{work: domain.Work{
		domain.SectionReviewRequested: {{Ref: domain.ItemRef{Kind: domain.ItemPR, Number: 1}, Title: "first"}},
	}}
	m := New(src, Options{}) // no --repo: the board is the first tab
	next, cmd := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = resolve(t, next.(Model), cmd)

	if _, ok := m.work.SelectedRef(); !ok {
		t.Fatal("the board has no selection to move")
	}
	// l moves the board's cursor to the next column, which is empty here.
	m = press(m, "l")
	if _, ok := m.work.SelectedRef(); ok {
		t.Error("the Work board did not receive the key")
	}
}

// TestEnterOnTheBoardOpensTheDetailView walks the whole path a user takes:
// the key reaches the board, the board asks for the detail view, and the root
// puts it on screen.
func TestEnterOnTheBoardOpensTheDetailView(t *testing.T) {
	src := &fakeSource{
		work: domain.Work{
			domain.SectionReviewRequested: {{
				Ref:   domain.ItemRef{Kind: domain.ItemPR, Repo: "kukv/koto", Number: 41},
				Title: "add the work board",
			}},
		},
		pr: domain.Item{
			Ref:    domain.ItemRef{Kind: domain.ItemPR, Number: 41},
			Title:  "add the work board",
			State:  domain.StateOpen,
			Change: &domain.Change{},
		},
	}
	m := New(src, Options{}) // no --repo: the board is the first tab
	next, cmd := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = resolve(t, next.(Model), cmd)

	m, cmd = pressCmd(m, "enter")
	m = resolve(t, m, cmd)
	if !m.has(overlayDetail) {
		t.Fatal("enter on the board did not open the detail view")
	}
	if !strings.Contains(content(m), "add the work board") {
		t.Errorf("the detail view did not fetch the selected item:\n%s", content(m))
	}
}

func TestTheTabRowMarksTheActiveTab(t *testing.T) {
	m := newTestModel(Options{Repo: "kukv/demo"})
	view := content(m)
	for _, want := range []string{i18n.T("tab.work"), i18n.T("tab.repos")} {
		if !strings.Contains(view, want) {
			t.Errorf("the tab row is missing %q:\n%s", want, view)
		}
	}
	i18n.AssertNoUnresolvedIDs(t, view)
}

// A settings file that cannot be read must not be silent: the user is running
// with defaults and has no other way to find out.
func TestTheTabRowSaysTheSettingsFileCouldNotBeRead(t *testing.T) {
	m := New(&fakeSource{}, Options{ConfigError: "parse config.yaml: yaml: line 1: did not find expected node content"})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	view := next.(Model).View().Content
	if !strings.Contains(view, i18n.T("tab.config_unreadable")) {
		t.Error("the tab row does not report the unreadable settings file")
	}
	i18n.AssertNoUnresolvedIDs(t, view)
}

// Both warnings at once ran the tab row past 80 columns in both languages,
// and the terminal wrapped it onto the board. Cutting one off would leave the
// user unable to tell which it was, so both turn short instead, and only when
// the full wording does not fit.
func TestTwoWarningsKeepTheTabRowOnOneLine(t *testing.T) {
	t.Cleanup(func() { i18n.SetLanguage(language.English) })

	for _, lang := range []language.Tag{language.English, language.Japanese} {
		i18n.SetLanguage(lang)
		for _, tc := range []struct {
			width int
			ids   []string
		}{
			{80, []string{"tab.repo_lookup_timeout_short", "tab.config_unreadable_short"}},
			{160, []string{"tab.repo_lookup_timeout", "tab.config_unreadable"}},
		} {
			m := New(&fakeSource{}, Options{ConfigError: "parse config.yaml: yaml: line 1: did not find expected node content"})
			next, _ := m.Update(tea.WindowSizeMsg{Width: tc.width, Height: 40})
			m = next.(Model)
			m.repoLookupTimedOut = true

			row := ansi.Strip(m.tabRow())
			if got := ansi.StringWidth(row); got > tc.width {
				t.Errorf("%s/%d: the tab row is %d columns wide: %q", lang, tc.width, got, row)
			}
			for _, id := range tc.ids {
				if !strings.Contains(row, i18n.T(id)) {
					t.Errorf("%s/%d: the tab row is missing %s: %q", lang, tc.width, id, row)
				}
			}
		}
	}
}

func TestTheTabRowIsQuietWhenTheSettingsFileIsFine(t *testing.T) {
	m := New(&fakeSource{}, Options{})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	if strings.Contains(next.(Model).View().Content, i18n.T("tab.config_unreadable")) {
		t.Error("the tab row reports an unreadable settings file that was fine")
	}
}

func TestTheDetailViewHasNoTabRow(t *testing.T) {
	m := newTestModel(Options{Repo: "kukv/demo"})
	next, _ := m.Update(nav.OpenDetailMsg{Ref: domain.ItemRef{Kind: domain.ItemPR, Number: 1}})
	if strings.Contains(content(next.(Model)), i18n.T("tab.repos")) {
		t.Error("the detail view is drawn under the tab row")
	}
}

// overlongTitle is wider than any terminal the width test uses, in both
// scripts, so the fixture reaches the edge at every width instead of leaving
// the truncation untested.
const overlongTitle = "レンダリングのパイプラインをまるごと置き換える " +
	"refactor that nobody asked for"

// overlongSource fills every tab with content that overflows on its own.
func overlongSource() *fakeSource {
	return &fakeSource{
		work: domain.Work{
			domain.SectionReviewRequested: {{
				Ref:   domain.ItemRef{Kind: domain.ItemPR, Repo: "kukv/a-repository-nobody-would-name-this-way", Number: 1},
				Title: overlongTitle,
			}},
		},
		prs: []domain.Item{
			{
				Ref:    domain.ItemRef{Kind: domain.ItemPR, Number: 1},
				Title:  overlongTitle,
				Author: domain.Author{Login: "a-contributor-with-a-very-long-handle"},
				Change: &domain.Change{},
			},
		},
		pr: domain.Item{
			Ref:    domain.ItemRef{Kind: domain.ItemPR, Number: 1},
			Title:  overlongTitle,
			State:  domain.StateOpen,
			Change: &domain.Change{},
		},
	}
}

func renderEveryScreen(t *testing.T, width int) map[string]string {
	t.Helper()
	size := tea.WindowSizeMsg{Width: width, Height: 40}

	src := overlongSource()
	// --repo opens on the Repos tab; 1 is what reaches the board from there.
	next, cmd := New(src, Options{Repo: "kukv/demo"}).Update(size)
	reposM := resolve(t, next.(Model), cmd)

	next, cmd = reposM.Update(key("1"))
	board := resolve(t, next.(Model), cmd)

	item, cmd := reposM.Update(key("enter"))
	item = resolve(t, item.(Model), cmd)

	failed, _ := board.Update(work.FatalMsg{Err: errors.New(overlongTitle)})

	// An error tied to an overlay draws a different key bar (esc:back, not
	// just q:quit) from the board/Repos-list case above, and that bar's IDs
	// (footer.error.esc in particular) are only ever exercised through this
	// state — nothing else in this function opens an overlay and fails it.
	overlayFailed, cmd := board.Update(nav.OpenDiffMsg{Ref: domain.ItemRef{Kind: domain.ItemPR, Repo: "kukv/koto", Number: 1}})
	overlayFailed = resolve(t, overlayFailed.(Model), cmd)
	overlayFailed, _ = overlayFailed.(Model).Update(diff.ErrorMsg{Err: errors.New(overlongTitle)})

	noRepo, cmd := New(src, Options{}).Update(size)
	noRepo = resolve(t, noRepo.(Model), cmd)

	return map[string]string{
		"work":          content(board),
		"repos":         content(reposM),
		"detail":        content(item.(Model)),
		"error":         content(failed.(Model)),
		"error_overlay": content(overlayFailed.(Model)),
		"no_repo":       content(noRepo.(Model)),
	}
}

// TestNoLineExceedsTheTerminalWidth guards the width across every screen the
// root can show. A Japanese character occupies two columns, so a line that
// fits in English can still run off the screen in Japanese.
func TestNoLineExceedsTheTerminalWidth(t *testing.T) {
	t.Cleanup(func() { i18n.SetLanguage(language.English) })

	for _, lang := range []language.Tag{language.English, language.Japanese} {
		i18n.SetLanguage(lang)
		for _, width := range []int{50, 80, 100, 120} {
			for name, view := range renderEveryScreen(t, width) {
				for _, line := range strings.Split(view, "\n") {
					if w := ansi.StringWidth(line); w > width {
						t.Errorf("%s lang %s width %d: line is %d columns: %q",
							name, lang, width, w, line)
					}
				}
			}
		}
	}
}

// TestAClosedDetailViewDoesNotShowItsError covers the fetch that fails after
// the user already left: nothing is on screen for that view any more, so the
// failure has nowhere to go but away.
func TestAClosedDetailViewDoesNotShowItsError(t *testing.T) {
	m := newTestModel(Options{Repo: "kukv/demo"})
	next, _ := m.Update(nav.OpenDetailMsg{Ref: domain.ItemRef{Kind: domain.ItemPR, Number: 1}})
	m, cmd := pressCmd(next.(Model), "q")
	m = resolve(t, m, cmd)
	if m.has(overlayDetail) {
		t.Fatal("q did not leave the detail view")
	}

	next, _ = m.Update(detail.ErrorMsg{Err: errors.New("boom")})
	if view := content(next.(Model)); strings.Contains(view, "boom") {
		t.Errorf("a closed detail view's error took over the screen:\n%s", view)
	}
}

// TestAStaleDetailErrorDoesNotReplaceTheOpenOne covers the same failure
// arriving after the user opened a second item: the error belongs to the
// request the user abandoned, while the view now on screen has its own in
// flight.
func TestAStaleDetailErrorDoesNotReplaceTheOpenOne(t *testing.T) {
	m := newTestModelWith(&fakeSource{prErr: errors.New("boom")}, Options{Repo: "kukv/demo"})

	next, first := m.Update(nav.OpenDetailMsg{Ref: domain.ItemRef{Kind: domain.ItemPR, Number: 1}})
	m, cmd := pressCmd(next.(Model), "q")
	m = resolve(t, m, cmd)

	next, second := m.Update(nav.OpenDetailMsg{Ref: domain.ItemRef{Kind: domain.ItemPR, Number: 2}})
	m = next.(Model)

	m = resolve(t, m, first) // the first item's failure lands on the second
	if view := content(m); strings.Contains(view, "boom") {
		t.Errorf("a stale detail error took over the screen:\n%s", view)
	}

	// The control: the shown item's own failure still reaches the error screen.
	m = resolve(t, m, second)
	if view := content(m); !strings.Contains(view, "boom") {
		t.Errorf("the open item's own error was suppressed too:\n%s", view)
	}
}

// TestNoUnresolvedIDsInTheRootViews guards the catalog: a message ID the code
// asks for but the catalog of the active language does not carry renders as
// "!the.id" rather than failing anywhere else.
func TestNoUnresolvedIDsInTheRootViews(t *testing.T) {
	t.Cleanup(func() { i18n.SetLanguage(language.English) })

	for _, lang := range []language.Tag{language.English, language.Japanese} {
		i18n.SetLanguage(lang)
		for name, view := range renderEveryScreen(t, 80) {
			t.Run(lang.String()+"/"+name, func(t *testing.T) {
				i18n.AssertNoUnresolvedIDs(t, view)
			})
		}
	}
}

// TestTheTerminalBackgroundReachesThePalette covers the one thing the root
// does with a colour: the palette cannot assume a background, and this is the
// only message that reports the real one.
func TestTheTerminalBackgroundReachesThePalette(t *testing.T) {
	t.Cleanup(func() { theme.SetDark(true) })

	m := newTestModel(Options{})
	onDark := theme.Dim().Render("x")

	if _, cmd := m.Update(tea.BackgroundColorMsg{Color: lipgloss.Color("#ffffff")}); cmd != nil {
		t.Error("learning the background started work")
	}
	if theme.Dim().Render("x") == onDark {
		t.Error("a light terminal is still drawn with the dark palette")
	}
}

// TestASlowLookupSaysSoInsteadOfStayingSilent is the difference between the
// two ways the current repository can stay unknown. `gh repo view` reaches
// the API and a cold one has been measured at over six seconds; treating
// that the same as "this directory is not a repository" leaves no trace on
// screen, and the missing current repository gets blamed on whatever else
// changed that day.
func TestASlowLookupSaysSoInsteadOfStayingSilent(t *testing.T) {
	m := newTestModel(Options{})

	quiet, _ := m.Update(repoResolvedMsg{})
	if got := content(quiet.(Model)); strings.Contains(got, i18n.T("tab.repo_lookup_timeout")) {
		t.Errorf("a directory with no repository is reported as a timeout: %q", got)
	}

	slow, _ := m.Update(repoResolvedMsg{timedOut: true})
	if got := content(slow.(Model)); !strings.Contains(got, i18n.T("tab.repo_lookup_timeout")) {
		t.Errorf("a lookup that timed out says nothing: %q", got)
	}
}

// TestALookupThatRanOutOfTimeIsToldApartFromOneThatAnswered covers the seam
// the test above cannot. exec reports a killed subprocess as "signal: killed",
// so the error alone misses this lookup's own deadline. The context alone
// misses the backend's shorter limit, which ends the call while the context
// is still alive.
func TestALookupThatRanOutOfTimeIsToldApartFromOneThatAnswered(t *testing.T) {
	expired, cancel := context.WithCancel(context.Background())
	cancel()

	cases := map[string]struct {
		ctx  context.Context
		name string
		err  error
		want repoResolvedMsg
	}{
		"a repository": {
			context.Background(), "kukv/octoscope", nil,
			repoResolvedMsg{name: "kukv/octoscope"},
		},
		"none here": {
			context.Background(), "", errors.New("no repository in this directory"),
			repoResolvedMsg{},
		},
		"out of time": {
			expired, "", errors.New("signal: killed"),
			repoResolvedMsg{timedOut: true},
		},
		"the backend's own limit": {
			context.Background(), "", fmt.Errorf("gh api: no answer in 16s: %w", context.DeadlineExceeded),
			repoResolvedMsg{timedOut: true},
		},
	}
	for name, c := range cases {
		if got := resolved(c.ctx, c.name, c.err); got != c.want {
			t.Errorf("%s: resolved = %+v, want %+v", name, got, c.want)
		}
	}
}

// Someone who set default_tab: repos wants the Repos tab even when the
// repository is found from the working directory rather than named on the
// command line -- but that move waits for the lookup to answer.
func TestDefaultReposWaitsForTheRepositoryToBeFound(t *testing.T) {
	m := New(&fakeSource{}, Options{DefaultTab: "repos"})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = next.(Model)

	if m.tab != tabWork {
		t.Fatalf("tab before the lookup answered = %v, want tabWork", m.tab)
	}

	next, _ = m.Update(repoResolvedMsg{name: "kukv/octoscope"})
	if got := next.(Model).tab; got != tabRepos {
		t.Errorf("tab after the repository was found = %v, want tabRepos", got)
	}
}

// Without the setting, a repository found from the working directory does not
// move the user off the board they started on.
func TestAFoundRepositoryDoesNotMoveTheUserByItself(t *testing.T) {
	m := New(&fakeSource{}, Options{})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	next, _ = next.(Model).Update(repoResolvedMsg{name: "kukv/octoscope"})

	if got := next.(Model).tab; got != tabWork {
		t.Errorf("tab = %v, want tabWork", got)
	}
}

// The setting must not pull the user back after they have moved: it chooses
// where the run starts, not where it stays.
func TestDefaultReposDoesNotPullTheUserBackAfterTheyMove(t *testing.T) {
	m := New(&fakeSource{}, Options{DefaultTab: "repos"})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	next, _ = next.(Model).Update(repoResolvedMsg{name: "kukv/octoscope"})
	onWork := press(next.(Model), "1")

	after, _ := onWork.Update(repoResolvedMsg{name: "kukv/octoscope"})
	if got := after.(Model).tab; got != tabWork {
		t.Errorf("tab = %v, want tabWork", got)
	}
}

// The lookup can take seconds. A tab the user picks while it is still out is
// where they want to be, and the answer arriving later must not take it away.
func TestDefaultReposDoesNotPullTheUserOffATabTheyPickedFirst(t *testing.T) {
	for _, tt := range []struct {
		name string
		pick func(Model) Model
		want tabID
	}{
		{"key", func(m Model) Model { return press(m, "3") }, tabSearch},
		{"tab row click", func(m Model) Model {
			next, _ := m.Update(click(0, 0)) // the Work label
			return next.(Model)
		}, tabWork},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := New(&fakeSource{}, Options{DefaultTab: "repos"})
			next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
			picked := tt.pick(next.(Model))

			after, _ := picked.Update(repoResolvedMsg{name: "kukv/octoscope"})
			if got := after.(Model).tab; got != tt.want {
				t.Errorf("tab = %v, want %v", got, tt.want)
			}
		})
	}
}

// default_tab: search has no dependency on the current repository, unlike
// repos, so it must not wait for the lookup: the Search tab is there before
// any message reaches Update.
func TestDefaultSearchStartsThereImmediately(t *testing.T) {
	m := New(&fakeSource{}, Options{DefaultTab: "search"})

	if m.tab != tabSearch {
		t.Errorf("tab = %v, want tabSearch", m.tab)
	}
}

// --repo names a repository for this run; default_tab is a standing
// preference. The flag wins regardless of what default_tab says.
func TestRepoFlagOutranksDefaultSearch(t *testing.T) {
	m := New(&fakeSource{}, Options{DefaultTab: "search", Repo: "kukv/octoscope"})

	if m.tab != tabRepos {
		t.Errorf("tab = %v, want tabRepos", m.tab)
	}
}

// typeRaw types s into whichever field is open, one key at a time, the way a
// terminal delivers it.
func typeRaw(m Model, s string) Model {
	for _, r := range s {
		m = press(m, string(r))
	}
	return m
}

// clearRaw backspaces out whatever is already in the open field: the raw
// editor and the name field both start filled with the current query, so
// typing on top of that would append rather than replace it.
func clearRaw(m Model, s string) Model {
	for range []rune(s) {
		m = press(m, "backspace")
	}
	return m
}

// setRawQuery goes through e, clear, type, enter, the way a user replaces
// the raw query. It leaves the model back in browse mode with the search
// started.
func setRawQuery(t *testing.T, m Model, current, query string) Model {
	t.Helper()
	m = press(m, "e")
	m = clearRaw(m, current)
	m = typeRaw(m, query)
	m, cmd := pressCmd(m, "enter")
	return resolve(t, m, cmd)
}

// The whole path a user takes, through the root model that owns the tabs:
// nothing here reaches into a sub-model's fields.
func TestSavingAQueryAndCallingItBack(t *testing.T) {
	t.Parallel()

	m := started(t)
	m = press(m, "3")

	// is:open is the default filters query the raw editor and the name field
	// both start filled with.
	m = setRawQuery(t, m, "is:open", "author:kukv")

	m = press(m, "s")
	m = typeRaw(m, "mine")
	m, cmd := pressCmd(m, "enter")
	m = resolve(t, m, cmd)

	// Change the raw query away from what was saved, so calling the saved
	// query back is what brings "author:kukv" back, not it never leaving.
	m = setRawQuery(t, m, "author:kukv", "is:closed")

	m = press(m, "ctrl+o")

	// The root routes q, 1 and 3 to the tabs before a tab sees them; while
	// the picker is open they must reach it instead, or q would quit
	// octoscope and 1 would jump to the Work tab out from under the popup.
	m, cmd = pressCmd(m, "q")
	if isQuit(cmd) {
		t.Fatal("q quit octoscope instead of reaching the open picker")
	}
	m = press(m, "1")
	if m.tab != tabSearch {
		t.Fatalf("1 left the Search tab while the picker was open: tab = %v", m.tab)
	}

	m, cmd = pressCmd(m, "enter")
	m = resolve(t, m, cmd)

	if got := content(m); !strings.Contains(got, "author:kukv") {
		t.Errorf("the raw query row does not show the saved query back:\n%s", got)
	}
	if got := content(m); strings.Contains(got, "is:closed") {
		t.Errorf("the raw query row still shows the query that was replaced:\n%s", got)
	}
}

// The settings file's saved queries have to reach the Search tab's picker.
// Nothing else in these tests sets Options.SavedQueries, so without this the
// wiring in New can be cut and every test stays green.
func TestTheSettingsFileSavedQueriesReachThePicker(t *testing.T) {
	t.Parallel()

	src := &fakeSource{}
	next, cmd := New(src, Options{
		SavedQueries: []domain.SavedQuery{{Name: "from-the-file", Query: "is:open author:@me"}},
	}).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m := resolve(t, next.(Model), cmd)

	m = press(m, "3")
	m = press(m, "ctrl+o")

	if got := content(m); !strings.Contains(got, "from-the-file") {
		t.Errorf("the picker does not list what the settings file held:\n%s", got)
	}
}

// TestTheViewerLookupReachesTheDetailView covers the one thing the login is
// fetched for. The lookup answers while the board is on screen, and the view
// built afterwards has to be told.
func TestTheViewerLookupReachesTheDetailView(t *testing.T) {
	src := &fakeSource{}
	next, cmd := New(src, Options{}).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m := resolve(t, next.(Model), cmd)

	// Running the commands the size returned is what proves the lookup is
	// fired at all: handing the answer in below would keep this green with
	// the command gone.
	if !src.viewerAsked {
		t.Error("the root never asked who is signed in")
	}

	next, _ = m.Update(viewerResolvedMsg{login: "kukv"})
	m = next.(Model)

	if m.viewer != "kukv" {
		t.Errorf("the root kept %q, want %q", m.viewer, "kukv")
	}

	next, _ = m.openDetail(domain.ItemRef{Kind: domain.ItemPR, Repo: "kukv/demo", Number: 1})
	if got := next.(Model).detail.ViewerForTest(); got != "kukv" {
		t.Errorf("the detail view was told %q, want %q", got, "kukv")
	}
}

// TestTheViewerLookupRunsEvenWithTheRepoFlag covers the branch the line in
// resize is most likely to be lost from: --repo skips the repository lookup,
// and who is signed in is not a fact about the repository being looked at.
func TestTheViewerLookupRunsEvenWithTheRepoFlag(t *testing.T) {
	src := &fakeSource{}
	next, cmd := New(src, Options{Repo: "kukv/demo"}).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	resolve(t, next.(Model), cmd)

	if !src.viewerAsked {
		t.Error("the root never asked who is signed in")
	}
}

// TestAFailedViewerLookupIsNotAnError covers what happens when GitHub will
// not say who is signed in: the highlight is worth doing without, and an
// error screen over a decoration would cost the whole session.
func TestAFailedViewerLookupIsNotAnError(t *testing.T) {
	m := New(&fakeSource{viewerErr: errors.New("boom")}, Options{})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = next.(Model)

	next, _ = m.Update(resolveViewer(m.src)())
	m = next.(Model)

	if m.viewer != "" {
		t.Errorf("a failed lookup left %q behind", m.viewer)
	}
	if strings.Contains(content(m), "boom") {
		t.Error("a failed viewer lookup reached the screen")
	}
}

// firstSize is the WindowSizeMsg Bubble Tea sends at start-up, with every
// command it yields run.
func firstSize(t *testing.T, f *fakeSource, opts Options) Model {
	t.Helper()
	next, cmd := New(f, opts).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return resolve(t, next.(Model), cmd)
}

// pressResolving is press for a key whose commands must run too.
func pressResolving(t *testing.T, m Model, k string) Model {
	t.Helper()
	m, cmd := pressCmd(m, k)
	return resolve(t, m, cmd)
}

// A search spans all of GitHub. Starting octoscope must not run one for a tab
// that is not on screen, whichever tab it lands on.
func TestStartUpDoesNotSearch(t *testing.T) {
	for name, opts := range map[string]Options{
		"no options": {},
		"--repo":     {Repo: "kukv/demo"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeSource{}
			firstSize(t, f, opts)

			if f.searchCalls != 0 {
				t.Errorf("start-up ran %d searches, want 0", f.searchCalls)
			}
		})
	}
}

func TestOpeningSearchTwiceSearchesOnce(t *testing.T) {
	f := &fakeSource{}
	m := firstSize(t, f, Options{})

	m = pressResolving(t, m, "3")
	m = pressResolving(t, m, "1")
	_ = pressResolving(t, m, "3")
	if f.searchCalls != 1 {
		t.Errorf("searches after opening Search twice = %d, want 1", f.searchCalls)
	}

	// Opening it by clicking its tab is opening it as well.
	g := &fakeSource{}
	m = firstSize(t, g, Options{})
	x := strings.Index(strings.Split(content(m), "\n")[0], i18n.T("tab.search"))
	if x < 0 {
		t.Fatal("setup: the tab row does not show the Search tab")
	}
	next, cmd := m.Update(click(x, 0))
	resolve(t, next.(Model), cmd)
	if g.searchCalls != 1 {
		t.Errorf("searches after clicking the Search tab = %d, want 1", g.searchCalls)
	}
}

// default_tab: search starts on a tab that is on screen from the first frame,
// so the first search must run without the user pressing anything.
func TestDefaultTabSearchRunsTheFirstSearch(t *testing.T) {
	f := &fakeSource{searchItems: []domain.WorkItem{{
		Ref:   domain.ItemRef{Kind: domain.ItemPR, Repo: "kukv/demo", Number: 1},
		Title: "a result",
	}}}
	m := firstSize(t, f, Options{DefaultTab: "search"})

	if f.searchCalls != 1 {
		t.Errorf("searches = %d, want 1", f.searchCalls)
	}
	if !strings.Contains(content(m), "a result") {
		t.Errorf("the result is not on screen:\n%s", content(m))
	}
}

// Nothing a write does may search a tab nobody opened.
func TestWritesDoNotSearchAnUnopenedTab(t *testing.T) {
	f := &fakeSource{}
	m := firstSize(t, f, Options{Repo: "kukv/demo"})

	_, cmd := m.Update(merge.MergedMsg{})
	resolve(t, m, cmd)

	if f.searchCalls != 0 {
		t.Errorf("a merge ran %d searches on a tab never opened, want 0", f.searchCalls)
	}
}
