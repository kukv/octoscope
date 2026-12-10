package repo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/text/language"

	"github.com/kukv/octoscope/internal/app/domain"
	"github.com/kukv/octoscope/internal/app/presentation/tui/nav"
	"github.com/kukv/octoscope/internal/browser"
	"github.com/kukv/octoscope/internal/i18n"
)

type fakeSource struct {
	prs      []domain.Item
	issues   []domain.Item
	err      error
	webCalls []string // the URLs handed to the browser
	webErr   error

	counts     []domain.RepoCount
	countErr   error
	countCalls [][]string

	prRepos    []string // the repositories the PR pane asked for, in call order
	issueRepos []string
	listCtxs   []context.Context

	saved     []string // the list handed to SaveRepositories, most recent last
	saveErr   error
	searches  int
	lastQuery string
	found     []domain.RepoCandidate
	searchErr error
	seed      []domain.RepoCandidate
	seedErr   error

	rejectName bool // ValidRepoName says no to everything
}

// ValidRepoName answers what the test asked for. The rule itself lives in
// the gateway; copying it here would be the duplication this replaced.
func (f *fakeSource) ValidRepoName(string) bool { return !f.rejectName }

func (f *fakeSource) SaveRepositories(repos []string) error {
	f.saved = repos
	return f.saveErr
}

func (f *fakeSource) SearchRepos(_ context.Context, query string, _ int) ([]domain.RepoCandidate, error) {
	f.searches++
	f.lastQuery = query
	return f.found, f.searchErr
}

func (f *fakeSource) SeedCandidates(context.Context) ([]domain.RepoCandidate, error) {
	return f.seed, f.seedErr
}

// typeInto presses each character of s in turn, the way the dialog is
// actually filled in.
func typeInto(m Model, s string) Model {
	for _, r := range s {
		m, _ = m.Update(key(string(r)))
	}
	return m
}

// ListItems records the two kinds apart so the tests can still say which
// pane asked for which repository. That is this fake's bookkeeping, not a
// branch the view has.
func (f *fakeSource) ListItems(ctx context.Context, repo string, kind domain.ItemKind) ([]domain.Item, error) {
	f.listCtxs = append(f.listCtxs, ctx)
	if kind == domain.ItemPR {
		f.prRepos = append(f.prRepos, repo)
		return f.prs, f.err
	}
	f.issueRepos = append(f.issueRepos, repo)
	return f.issues, f.err
}

// open stands in for browser.Open in tests: it is wired onto a Model's open
// field rather than reached through Source, since opening a URL no longer
// goes through the backend.
func (f *fakeSource) open(url string) error {
	f.webCalls = append(f.webCalls, url)
	return f.webErr
}

func (f *fakeSource) RepoCounts(ctx context.Context, repos []string) ([]domain.RepoCount, error) {
	f.countCalls = append(f.countCalls, repos)
	return f.counts, f.countErr
}

func samplePRs() []domain.Item {
	return []domain.Item{
		{
			Ref:       domain.ItemRef{Kind: domain.ItemPR, Number: 1},
			Title:     "first pr",
			Author:    domain.Author{Login: "kukv"},
			UpdatedAt: time.Now(),
			URL:       "https://github.com/kukv/demo/pull/1",
			Change: &domain.Change{
				Review: domain.ReviewApproved,
			},
		},
		{
			Ref:       domain.ItemRef{Kind: domain.ItemPR, Number: 2},
			Title:     "second pr",
			Author:    domain.Author{Login: "bob"},
			UpdatedAt: time.Now(),
			Change:    &domain.Change{},
		},
	}
}

func key(s string) tea.KeyPressMsg {
	switch s {
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	default:
		return tea.KeyPressMsg{Code: []rune(s)[0], Text: s}
	}
}

// loadedModel returns a Model with the PR list already loaded, sized as the
// app sizes it. The list lays itself out to the terminal it was given, so an
// unsized one draws nothing at all.
func loadedModel(f *fakeSource) Model {
	m := sized(New(f, Options{}), 120)
	m, _ = m.Update(prListMsg{prs: f.prs})
	return m
}

// currentModel is loadedModel with a current repository, for tests that
// switch tabs or refresh: with no rows, Refresh and showTab have nothing to
// fetch (TestRefreshWithNoRowsFetchesNothing, TestSwitchingTabWithNoRowsFetchesNothing).
func currentModel(f *fakeSource, width int) Model {
	m := sized(New(f, Options{Current: "kukv/octoscope"}), width)
	m, _ = m.Update(prListMsg{prs: f.prs})
	return m
}

// sidebarModel returns a Model with a sidebar and its PR list already
// loaded, before selectRow has run at all, so the response's zero-value gen
// matches the model's own.
func sidebarModel(f *fakeSource, width int) Model {
	m := sized(New(f, Options{
		Repositories: []string{"kukv/octoscope", "kukv/koto"},
		Current:      "kukv/octoscope",
	}), width)
	m, _ = m.Update(prListMsg{prs: f.prs})
	return m
}

func TestPRListRenders(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := loadedModel(f)
	view := m.View()
	for _, want := range []string{"first pr", "second pr", "@kukv", "#1"} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q:\n%s", want, view)
		}
	}
}

// The header names the repository under the sidebar's cursor, which is
// Current once SetCurrent has placed it there.
func TestRepoNameShownInHeader(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := sized(New(f, Options{Current: "kukv/demo"}), 120)
	if !strings.Contains(m.View(), "kukv/demo") {
		t.Errorf("header missing the repository name:\n%s", m.View())
	}
}

func TestEmptyPRList(t *testing.T) {
	f := &fakeSource{}
	m := sized(New(f, Options{Current: "kukv/octoscope"}), 120)
	m, _ = m.Update(prListMsg{prs: f.prs})
	if !strings.Contains(m.View(), "No open pull requests") {
		t.Errorf("view missing empty state:\n%s", m.View())
	}
}

// An empty settings file and no current repository is a different state from
// a repository with no open pull requests: there is nothing to list at all.
// It is said once the repository lookup has answered, and not before -- see
// TestTheEmptySidebarWaitsForTheLookup.
func TestEmptyListSaysSo(t *testing.T) {
	m := sized(New(&fakeSource{}, Options{}), 120)
	m, _ = m.SetCurrent("")
	view := m.View()
	if !strings.Contains(view, i18n.T("repos.none")) {
		t.Errorf("an empty Repos tab says nothing:\n%s", view)
	}
	if strings.Contains(view, i18n.T("common.loading")) {
		t.Errorf("an empty Repos tab spins forever:\n%s", view)
	}
}

// spinnerFrame is the first frame of spinner.Dot, which is what a freshly
// built model draws.
const spinnerFrame = "⣾"

func TestLoadingShowsSpinnerAndText(t *testing.T) {
	m := sized(New(&fakeSource{prs: samplePRs()}, Options{Current: "kukv/octoscope"}), 120)
	view := m.View()
	if !strings.Contains(view, "loading...") {
		t.Errorf("view missing the loading text before the list arrives:\n%s", view)
	}
	if !strings.Contains(view, spinnerFrame) {
		t.Errorf("view missing the spinner frame while loading:\n%s", view)
	}
}

// TestInitStartsTheSpinnerAndTheFetches covers what Init batches: the spinner
// tick and the first list. See TestInitFetchesTheSidebarsCounts for the
// counts fetch.
func TestInitStartsTheSpinnerAndTheFetches(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := New(f, Options{Current: "kukv/octoscope"})
	msgs := drain(t, m.Init())
	var haveList bool
	for _, msg := range msgs {
		if _, ok := msg.(prListMsg); ok {
			haveList = true
		}
	}
	if !haveList {
		t.Errorf("Init's batch is missing prListMsg: %v", msgs)
	}
}

func TestInitFetchesTheSidebarsCounts(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := New(f, Options{
		Repositories: []string{"kukv/octoscope", "kukv/koto"},
		Current:      "kukv/octoscope",
	})
	drain(t, m.Init())
	if len(f.countCalls) != 1 {
		t.Errorf("RepoCounts called %d times on Init, want 1", len(f.countCalls))
	}
	if got := f.countCalls[0]; len(got) != 2 || got[0] != "kukv/octoscope" {
		t.Errorf("RepoCounts got %v, want every row's name", got)
	}
}

func TestSpinnerTickAdvancesTheFrame(t *testing.T) {
	m := New(&fakeSource{}, Options{})
	before := m.spin.View()
	m, cmd := m.Update(m.spin.Tick())
	if cmd == nil {
		t.Fatal("a tick produced no follow-up command; the animation would stop")
	}
	if m.spin.View() == before {
		t.Errorf("the spinner frame did not advance: still %q", before)
	}
}

func TestCursorMovesAndClamps(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := loadedModel(f)
	for _, k := range []string{"j", "j", "j"} { // only two items: it stops at the end
		m, _ = m.Update(key(k))
	}
	if m.cursors[tabPRs] != 1 {
		t.Errorf("cursor = %d, want 1", m.cursors[tabPRs])
	}
	m, _ = m.Update(key("k"))
	if m.cursors[tabPRs] != 0 {
		t.Errorf("cursor = %d, want 0", m.cursors[tabPRs])
	}
}

func TestTabSwitchLoadsIssues(t *testing.T) {
	f := &fakeSource{issues: []domain.Item{
		{
			Ref:   domain.ItemRef{Kind: domain.ItemIssue, Number: 3},
			Title: "an issue",
		},
	}}
	m := currentModel(f, 120)
	m, cmd := m.Update(key("tab"))
	if m.tab != tabIssues || cmd == nil {
		t.Fatalf("tab = %v, cmd = %v; want tabIssues with fetch cmd", m.tab, cmd)
	}
	m, _ = m.Update(cmd()) // run the fetch synchronously and feed the result back
	if !strings.Contains(m.View(), "an issue") {
		t.Errorf("view missing issue:\n%s", m.View())
	}
}

// A failure the user can do nothing about must not cost them the list they
// already have. It says what happened above the key bar and r asks again.
func TestATransientFailureKeepsTheList(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := loadedModel(f)
	m, cmd := m.Update(fetchFailedMsg{gen: m.gen, err: errors.New("gh: HTTP 502")})
	if cmd != nil {
		if _, fatal := cmd().(FatalMsg); fatal {
			t.Error("a transient failure reached the full-screen error")
		}
	}
	view := ansi.Strip(m.View())
	if !strings.Contains(view, samplePRs()[0].Title) {
		t.Errorf("the list was lost:\n%s", view)
	}
	if !strings.Contains(view, "HTTP 502") {
		t.Errorf("the notice does not say what GitHub said:\n%s", view)
	}
}

// Only what the user must act on takes the whole screen.
func TestAMissingGhIsFatal(t *testing.T) {
	m := sized(New(&fakeSource{}, Options{}), 120)
	_, cmd := m.Update(fetchFailedMsg{gen: m.gen, err: domain.ErrBackendUnavailable})
	if cmd == nil {
		t.Fatal("a missing gh produced no message")
	}
	if _, fatal := cmd().(FatalMsg); !fatal {
		t.Errorf("a missing gh produced %T, want FatalMsg", cmd())
	}
}

// A complaint that outlives what it described is a lie.
func TestASuccessfulRefetchClearsTheNotice(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := sized(New(f, Options{Current: "kukv/octoscope"}), 120)
	m, _ = m.Update(fetchFailedMsg{gen: m.gen, err: errors.New("gh: HTTP 502")})
	m, _ = m.Update(prListMsg{gen: m.gen, prs: f.prs})
	if strings.Contains(ansi.Strip(m.View()), "HTTP 502") {
		t.Errorf("the notice outlived the failure:\n%s", ansi.Strip(m.View()))
	}
}

// A machine with no browser is not a reason to lose the list: o is one key
// out of nine, and the address it could not open is in the notice.
func TestAFailureToOpenTheBrowserIsNotFatal(t *testing.T) {
	f := &fakeSource{prs: samplePRs(), webErr: &browser.NoneError{URL: samplePRs()[0].URL}}
	m := loadedModel(f)
	m.open = f.open
	m, cmd := m.Update(key("o"))
	if cmd == nil {
		t.Fatal("o produced no command")
	}
	m, cmd = m.Update(cmd())
	if cmd != nil {
		if _, fatal := cmd().(FatalMsg); fatal {
			t.Error("a browser that would not start reached the full-screen error")
		}
	}
	view := ansi.Strip(m.View())
	if !strings.Contains(view, samplePRs()[0].Title) {
		t.Errorf("the list was lost:\n%s", view)
	}
	if !strings.Contains(view, samplePRs()[0].URL) {
		t.Errorf("the notice does not name the address to open by hand:\n%s", view)
	}
	// A browser that would not start has nothing to do with fetching.
	if strings.Contains(view, i18n.T("notice.fetch_failed")) {
		t.Errorf("the notice blames the fetch for the browser:\n%s", view)
	}
	// "no browser to open ..." is octoscope's own English, and this line is
	// drawn in whatever language the user asked for. The prefix already says
	// what happened; the address is what is left to act on.
	if strings.Contains(view, "no browser") {
		t.Errorf("the notice carries octoscope's own English:\n%s", view)
	}
	if !strings.Contains(view, i18n.T("notice.open_failed")) {
		t.Errorf("the notice does not say what could not be done:\n%s", view)
	}
}

// The two tabs are fetched separately, so one answering says nothing about
// the other: the Issues tab is still broken while the user is reading the
// pull requests.
func TestAnotherTabsSuccessDoesNotClearThisTabsNotice(t *testing.T) {
	f := &fakeSource{prs: samplePRs(), issues: []domain.Item{
		{
			Ref:   domain.ItemRef{Kind: domain.ItemIssue, Number: 3},
			Title: "an issue",
		},
	}}
	m := currentModel(f, 120)
	m, cmd := m.Update(key("tab")) // to Issues, which fetches
	m, _ = m.Update(cmd())         // the fetch answers; drop it and fail instead
	m, _ = m.Update(fetchFailedMsg{gen: m.gen, tab: tabIssues, err: errors.New("gh: HTTP 502")})
	if !strings.Contains(ansi.Strip(m.View()), "HTTP 502") {
		t.Fatalf("setup: the Issues tab does not carry the notice:\n%s", ansi.Strip(m.View()))
	}

	m, _ = m.Update(key("tab")) // back to the pull requests
	m, _ = m.Update(prListMsg{gen: m.gen, prs: f.prs})
	m, _ = m.Update(key("tab")) // and back to Issues, which never recovered

	if !strings.Contains(ansi.Strip(m.View()), "HTTP 502") {
		t.Errorf("a fetch on the other tab cleared this tab's notice:\n%s", ansi.Strip(m.View()))
	}
}

// The other half: a tab that answered must not carry the other one's
// complaint. The Issues tab is loaded before the move, so switching to it
// starts no fetch -- which is the case where nothing else would clear the
// notice on the way.
func TestANoticeDoesNotFollowTheUserToTheOtherTab(t *testing.T) {
	f := &fakeSource{prs: samplePRs(), issues: []domain.Item{
		{
			Ref:   domain.ItemRef{Kind: domain.ItemIssue, Number: 3},
			Title: "an issue",
		},
	}}
	m := currentModel(f, 120)
	m, _ = m.Update(issueListMsg{gen: m.gen, issues: f.issues})
	m, _ = m.Update(fetchFailedMsg{gen: m.gen, tab: tabPRs, err: errors.New("gh: HTTP 502")})

	m, cmd := m.Update(key("tab"))
	if cmd != nil {
		t.Fatalf("setup: the move started a fetch, which would clear the notice by itself")
	}

	view := ansi.Strip(m.View())
	if !strings.Contains(view, "an issue") {
		t.Fatalf("setup: the Issues tab did not load:\n%s", view)
	}
	if strings.Contains(view, "HTTP 502") {
		t.Errorf("the other tab's notice followed the user onto a tab that answered:\n%s", view)
	}
}

// A fetch answers the tab it was started for, not whichever tab the user is
// on when it comes back. Switching tabs does not bump gen -- only moving to
// another repository does -- so the generation guard does not cover this: the
// pull requests are still loading when the user moves to Issues, and their
// fetch then fails.
func TestAFailureLandsOnTheTabItsFetchWasStartedFor(t *testing.T) {
	f := &fakeSource{prs: samplePRs(), issues: []domain.Item{
		{
			Ref:   domain.ItemRef{Kind: domain.ItemIssue, Number: 3},
			Title: "an issue",
		},
	}}
	m := sized(New(f, Options{Current: "kukv/octoscope"}), 120)
	if !m.loading[tabPRs] {
		t.Fatal("setup: the pull requests are not being fetched")
	}

	m, cmd := m.Update(key("tab")) // to Issues, whose own fetch is now in flight
	m, _ = m.Update(cmd())         // and answers
	m, _ = m.Update(fetchFailedMsg{gen: m.gen, tab: tabPRs, err: errors.New("gh: HTTP 502")})

	view := ansi.Strip(m.View())
	if strings.Contains(view, "HTTP 502") {
		t.Errorf("the pull requests' failure landed on the Issues tab:\n%s", view)
	}
	if !strings.Contains(view, "an issue") {
		t.Errorf("the Issues tab was not drawn:\n%s", view)
	}
	if m.loading[tabPRs] {
		t.Error("the pull requests are still spinning after their own fetch failed")
	}

	m, _ = m.Update(key("tab")) // back to the pull requests
	if got := ansi.Strip(m.View()); !strings.Contains(got, "HTTP 502") {
		t.Errorf("the failure did not land on the tab whose fetch it was:\n%s", got)
	}
}

// The address of an item nothing could open is the only way the user has left
// to reach it. A fetch answers the list, not the browser, so it must not take
// that line away.
func TestAFetchDoesNotClearTheBrowsersNotice(t *testing.T) {
	url := samplePRs()[0].URL
	f := &fakeSource{prs: samplePRs(), webErr: &browser.NoneError{URL: url}}
	m := currentModel(f, 120)
	m.open = f.open

	m, cmd := m.Update(key("o"))
	m, _ = m.Update(cmd())
	if !strings.Contains(ansi.Strip(m.View()), url) {
		t.Fatalf("setup: the address is not on screen:\n%s", ansi.Strip(m.View()))
	}

	m, _ = m.Update(key("r")) // the list is asked again and answers
	m, _ = m.Update(prListMsg{gen: m.gen, prs: f.prs})

	if !strings.Contains(ansi.Strip(m.View()), url) {
		t.Errorf("a fetch took away the address nothing could open:\n%s", ansi.Strip(m.View()))
	}
}

// The notice takes a line, and it has to come out of the table rather than
// out of the terminal: without that the key bar is pushed off the bottom on
// the day something fails.
func TestAListWithANoticeStillFitsTheTerminal(t *testing.T) {
	const height = 24
	prs := make([]domain.Item, 50)
	for i := range prs {
		prs[i] = domain.Item{
			Ref:       domain.ItemRef{Kind: domain.ItemPR, Number: i + 1},
			Title:     fmt.Sprintf("pr number %d", i),
			UpdatedAt: time.Now(),
			Change:    &domain.Change{},
		}
	}
	f := &fakeSource{prs: prs}
	m := New(f, Options{Current: "kukv/octoscope"})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: height})
	m, _ = m.Update(prListMsg{gen: m.gen, prs: prs})
	m, _ = m.Update(fetchFailedMsg{gen: m.gen, err: errors.New("gh: HTTP 502")})

	out := m.View()
	if got := len(strings.Split(out, "\n")); got > height {
		t.Errorf("the list drew %d lines into a terminal %d high", got, height)
	}
	if !strings.Contains(ansi.Strip(out), "HTTP 502") {
		t.Errorf("the notice is not on screen:\n%s", ansi.Strip(out))
	}
}

// A tab that has never been answered must not report an outage as "no open
// pull requests": that is the same picture as a repository with none.
func TestAFailedFirstFetchDoesNotReadAsAnEmptyTab(t *testing.T) {
	m := sized(New(&fakeSource{}, Options{Current: "kukv/octoscope"}), 120)
	m, _ = m.Update(fetchFailedMsg{gen: m.gen, err: errors.New("gh: HTTP 502")})
	if got := ansi.Strip(m.View()); strings.Contains(got, i18n.T("list.no_open_prs")) {
		t.Errorf("a tab GitHub would not answer is drawn as an empty one:\n%s", got)
	}
}

// A repository the cursor moved past can still fail after the move: with
// 20-50 rows in the sidebar this is routine, not rare. Its failure must not
// reach the row now on screen -- neither the full-screen error nor the
// loading spinner the new row's own fetch is using.
func TestAStaleFetchFailureIsDropped(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := sidebarModel(f, 120)
	m, _ = m.Update(key("h"))
	m, cmd := m.Update(key("j")) // now on kukv/koto, loading its own fetch
	if cmd == nil || !m.loading[tabPRs] {
		t.Fatal("setup: moving the sidebar should have started a new fetch")
	}
	stale := m.gen - 1 // the generation kukv/octoscope's own fetch started in
	m, cmd = m.Update(fetchFailedMsg{gen: stale, err: errors.New("gh pr: repository not found")})
	if cmd != nil {
		t.Errorf("a stale error produced a cmd = %v, want nil", cmd)
	}
	if !m.loading[tabPRs] {
		t.Error("a stale error cleared the loading of the row now on screen")
	}
	if m.notice[tabPRs].text != "" {
		t.Errorf("a stale error complained about the row now on screen: %q", m.notice[tabPRs].text)
	}
}

// o belongs to the key that was pressed, not to the row: a browser that would
// not start is still news after the sidebar has moved on, and the address in
// it is the only way left to reach the page.
func TestABrowserFailureSurvivesASidebarMove(t *testing.T) {
	url := samplePRs()[0].URL
	f := &fakeSource{prs: samplePRs(), webErr: &browser.NoneError{URL: url}}
	m := sidebarModel(f, 120)
	m.open = f.open
	m, open := m.Update(key("o"))
	if open == nil {
		t.Fatal("setup: o produced no command")
	}
	m, _ = m.Update(key("h"))
	m, _ = m.Update(key("j")) // the browser answers after the move
	m, _ = m.Update(open())
	view := ansi.Strip(m.View())
	if !strings.Contains(view, i18n.T("notice.open_failed")) || !strings.Contains(view, url) {
		t.Errorf("the browser's failure was dropped by the move:\n%s", view)
	}
}

func TestEnterAsksTheParentForTheDetail(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := loadedModel(f)
	m, _ = m.Update(key("j")) // second PR
	_, cmd := m.Update(key("enter"))
	if cmd == nil {
		t.Fatal("cmd = nil, want nav.OpenDetailMsg cmd")
	}
	msg, ok := cmd().(nav.OpenDetailMsg)
	if !ok {
		t.Fatalf("msg = %T, want nav.OpenDetailMsg", cmd())
	}
	if msg.Ref != (domain.ItemRef{Kind: domain.ItemPR, Number: 2}) {
		t.Errorf("Ref = %+v, want the PR under the cursor", msg.Ref)
	}
}

func TestEnterOnAnIssueCarriesTheIssueKind(t *testing.T) {
	f := &fakeSource{issues: []domain.Item{
		{
			Ref:   domain.ItemRef{Kind: domain.ItemIssue, Number: 3},
			Title: "an issue",
		},
	}}
	m := currentModel(f, 120)
	m, cmd := m.Update(key("tab"))
	m, _ = m.Update(cmd())
	_, cmd = m.Update(key("enter"))
	if cmd == nil {
		t.Fatal("cmd = nil, want nav.OpenDetailMsg cmd")
	}
	msg, ok := cmd().(nav.OpenDetailMsg)
	if !ok {
		t.Fatalf("msg = %T, want nav.OpenDetailMsg", cmd())
	}
	if msg.Ref != (domain.ItemRef{Kind: domain.ItemIssue, Repo: "kukv/octoscope", Number: 3}) {
		t.Errorf("Ref = %+v, want the issue under the cursor", msg.Ref)
	}
}

func TestEnterOnEmptyListDoesNothing(t *testing.T) {
	m := loadedModel(&fakeSource{})
	_, cmd := m.Update(key("enter"))
	if cmd != nil {
		t.Errorf("cmd = non-nil on an empty list, want nil")
	}
}

func TestDAsksForTheDiff(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := loadedModel(f)
	m, _ = m.Update(key("j")) // second PR
	_, cmd := m.Update(key("d"))
	if cmd == nil {
		t.Fatal("d produced no command")
	}
	msg, ok := cmd().(nav.OpenDiffMsg)
	if !ok {
		t.Fatalf("got %T, want nav.OpenDiffMsg", cmd())
	}
	want, _ := m.SelectedRef()
	if msg.Ref != want {
		t.Errorf("d asked for %+v, want the selected row %+v", msg.Ref, want)
	}
}

// TestDDoesNothingOnAnIssue is what stops the diff view opening on something
// that has no diff.
func TestDDoesNothingOnAnIssue(t *testing.T) {
	f := &fakeSource{issues: []domain.Item{
		{
			Ref:   domain.ItemRef{Kind: domain.ItemIssue, Number: 3},
			Title: "an issue",
		},
	}}
	m := currentModel(f, 120)
	m, cmd := m.Update(key("tab"))
	m, _ = m.Update(cmd())
	if _, cmd := m.Update(key("d")); cmd != nil {
		t.Errorf("d on an issue produced %T", cmd())
	}
}

func TestSAsksForTheChecks(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := loadedModel(f)
	m, _ = m.Update(key("j")) // second PR
	_, cmd := m.Update(key("s"))
	if cmd == nil {
		t.Fatal("s produced no command")
	}
	msg, ok := cmd().(nav.OpenChecksMsg)
	if !ok {
		t.Fatalf("got %T, want nav.OpenChecksMsg", cmd())
	}
	want, _ := m.SelectedRef()
	if msg.Ref != want {
		t.Errorf("s asked for %+v, want the selected row %+v", msg.Ref, want)
	}
}

// TestSDoesNothingOnAnIssue is what stops the checks view opening on
// something that has no checks.
func TestSDoesNothingOnAnIssue(t *testing.T) {
	f := &fakeSource{issues: []domain.Item{
		{
			Ref:   domain.ItemRef{Kind: domain.ItemIssue, Number: 3},
			Title: "an issue",
		},
	}}
	m := currentModel(f, 120)
	m, cmd := m.Update(key("tab"))
	m, _ = m.Update(cmd())
	if _, cmd := m.Update(key("s")); cmd != nil {
		t.Errorf("s on an issue produced %T", cmd())
	}
}

// The ref leaves this view for the detail, diff and checks views, and those
// draw the repository in their titles. Leaving it empty put a bare " #1" at
// the top of the checks view. Both tabs hand out refs, so both are checked.
func TestTheSelectedRefCarriesTheRepositoryName(t *testing.T) {
	tests := []struct {
		name     string
		toIssues bool
		wantKind domain.ItemKind
	}{
		{name: "the PRs tab", wantKind: domain.ItemPR},
		{name: "the Issues tab", toIssues: true, wantKind: domain.ItemIssue},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeSource{prs: samplePRs(), issues: []domain.Item{
				{
					Ref:   domain.ItemRef{Kind: domain.ItemIssue, Number: 3},
					Title: "an issue",
				},
			}}
			m := sized(New(f, Options{Current: "kukv/demo"}), 120)
			m, _ = m.Update(prListMsg{prs: f.prs})
			if tt.toIssues {
				var cmd tea.Cmd
				m, cmd = m.Update(key("tab"))
				m, _ = m.Update(cmd())
			}

			ref, ok := m.SelectedRef()
			if !ok {
				t.Fatalf("%s: SelectedRef reported nothing selected", tt.name)
			}
			if ref.Kind != tt.wantKind {
				t.Fatalf("%s: Kind = %v, want %v", tt.name, ref.Kind, tt.wantKind)
			}
			if ref.Repo != "kukv/demo" {
				t.Errorf("%s: Repo = %q, want kukv/demo", tt.name, ref.Repo)
			}
		})
	}
}

// TestKeyBarNamesTheChecksKey pins s alongside d in the list's key bar: a
// key with no hint in the footer is a key nobody can find.
func TestKeyBarNamesTheChecksKey(t *testing.T) {
	m := loadedModel(&fakeSource{prs: samplePRs()})
	if got := m.View(); !strings.Contains(got, "s:checks") {
		t.Errorf("key bar = %q, want it to mention s:checks", got)
	}
}

// TestOOpensTheSelectionsOwnURL pins that o opens the address GitHub gave
// the selected item, rather than one octoscope spelled out itself.
func TestOOpensTheSelectionsOwnURL(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := loadedModel(f)
	m.open = f.open
	_, cmd := m.Update(key("o"))
	if cmd == nil {
		t.Fatal("cmd = nil, want openWeb cmd")
	}
	cmd()
	want := f.prs[0].URL
	if want == "" {
		t.Fatal("the sample pull request has no URL, so this proves nothing")
	}
	if len(f.webCalls) != 1 || f.webCalls[0] != want {
		t.Errorf("webCalls = %v, want [%s]", f.webCalls, want)
	}
}

func TestRefreshRefetchesTheCurrentTab(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := currentModel(f, 120)
	m, cmd := m.Update(key("r"))
	if !m.loading[tabPRs] || cmd == nil {
		t.Fatalf("loading = %v, cmd = %v; want loading with fetch cmd", m.loading[tabPRs], cmd)
	}
	msgs := drain(t, cmd)
	found := false
	for _, msg := range msgs {
		if _, ok := msg.(prListMsg); ok {
			found = true
		}
	}
	if !found {
		t.Errorf("msgs = %v, want a prListMsg among them", msgs)
	}
}

// With no rows there is nothing to fetch, and fetchList("") would fail:
// gh pr list with no --repo reads the working directory, which the root.fail
// screen would then swallow the whole UI for.
func TestRefreshWithNoRowsFetchesNothing(t *testing.T) {
	m := sized(New(&fakeSource{}, Options{}), 120)
	m, cmd := m.Refresh()
	if cmd != nil {
		t.Errorf("cmd = %v, want nil with no rows to refresh", cmd)
	}
	if m.loading[m.tab] {
		t.Error("loading was set with nothing to load")
	}
}

// TestRefreshThenTabSwitchClearsCorrectLoading reproduces the stuck-spinner
// bug: pressing r on the PRs tab, then tab to the already-loaded Issues tab
// before the PR fetch returns, must not leave Issues stuck on "loading..."
// when the late prListMsg finally arrives.
func TestRefreshThenTabSwitchClearsCorrectLoading(t *testing.T) {
	f := &fakeSource{prs: samplePRs(), issues: []domain.Item{
		{
			Ref:   domain.ItemRef{Kind: domain.ItemIssue, Number: 3},
			Title: "an issue",
		},
	}}
	m := currentModel(f, 120)
	m, _ = m.Update(issueListMsg{issues: f.issues}) // Issues tab already loaded once before

	m, refreshCmd := m.Update(key("r")) // refresh PRs; fetch is still "in flight"
	if refreshCmd == nil {
		t.Fatal("cmd = nil, want fetch cmd for r")
	}

	m, tabCmd := m.Update(key("tab")) // switch to Issues before the refresh returns
	if m.tab != tabIssues {
		t.Fatalf("tab = %v, want tabIssues", m.tab)
	}
	if tabCmd != nil {
		t.Fatalf("switching to an already-loaded tab issued cmd = %v, want nil", tabCmd)
	}
	if view := m.View(); strings.Contains(view, "loading...") || !strings.Contains(view, "an issue") {
		t.Errorf("Issues view should render items immediately, got:\n%s", view)
	}

	for _, msg := range drain(t, refreshCmd) { // late messages arrive while Issues is visible
		m, _ = m.Update(msg)
	}
	if view := m.View(); strings.Contains(view, "loading...") || !strings.Contains(view, "an issue") {
		t.Errorf("Issues view got stuck on the loading text after a late prListMsg, got:\n%s", view)
	}

	m, _ = m.Update(key("tab")) // switch back to PRs
	if view := m.View(); strings.Contains(view, "loading...") || !strings.Contains(view, "first pr") {
		t.Errorf("PRs view stuck loading or missing refreshed items, got:\n%s", view)
	}
}

func TestCursorClampsWhenTheListShrinks(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := loadedModel(f)
	m, _ = m.Update(key("j")) // cursor on the second PR
	m, _ = m.Update(prListMsg{prs: samplePRs()[:1]})
	if m.cursors[tabPRs] != 0 {
		t.Errorf("cursor = %d after the list shrank, want 0", m.cursors[tabPRs])
	}
}

// overlongPRs is samplePRs plus an item whose title and author are wider than
// any terminal the width test uses, in both scripts. Without it the fixture's
// longest line is well inside 50 columns and the test would pass even with the
// truncation removed.
func overlongPRs() []domain.Item {
	return append(samplePRs(), domain.Item{
		Ref: domain.ItemRef{Kind: domain.ItemPR, Number: 9},
		Title: "レンダリングのパイプラインをまるごと置き換える " +
			"refactor that nobody asked for",
		Author:    domain.Author{Login: "a-contributor-with-a-very-long-handle"},
		UpdatedAt: time.Now(),
		Change:    &domain.Change{},
	})
}

func overlongIssues() []domain.Item {
	return []domain.Item{
		{
			Ref: domain.ItemRef{Kind: domain.ItemIssue, Number: 9},
			Title: "ラベルの一覧が横に伸びつづける問題 " +
				"and an English clause long enough to run off the screen",
			Author:    domain.Author{Login: "another-contributor-with-a-long-handle"},
			UpdatedAt: time.Now(),
		},
	}
}

// TestNoLineExceedsTheTerminalWidth guards the width across both scripts: a
// Japanese character occupies two columns, so a line that fits in English can
// still run off the screen in Japanese.
func TestNoLineExceedsTheTerminalWidth(t *testing.T) {
	t.Cleanup(func() { i18n.SetLanguage(language.English) })

	for _, lang := range []language.Tag{language.English, language.Japanese} {
		i18n.SetLanguage(lang)
		for _, width := range []int{50, 80, 100, 120} {
			f := &fakeSource{prs: overlongPRs(), issues: overlongIssues()}
			prs := currentModel(f, width)
			issues, cmd := prs.Update(key("tab"))
			issues, _ = issues.Update(cmd())

			for name, view := range map[string]string{
				"prs":     prs.View(),
				"issues":  issues.View(),
				"loading": sized(New(f, Options{}), width).View(),
				"empty":   sized(loadedModel(&fakeSource{}), width).View(),
			} {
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

func sized(m Model, width int) Model {
	m, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: 40})
	return m
}

// drain runs cmd and, if it produced a batch, runs every command in the
// batch too, flattening the result into the messages they returned.
func drain(t *testing.T, cmd tea.Cmd) []tea.Msg {
	t.Helper()
	if cmd == nil {
		return nil
	}
	msg := cmd()
	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		return []tea.Msg{msg}
	}
	var msgs []tea.Msg
	for _, c := range batch {
		msgs = append(msgs, drain(t, c)...)
	}
	return msgs
}

func TestBadgesShowTheCounts(t *testing.T) {
	f := &fakeSource{prs: samplePRs(), counts: []domain.RepoCount{
		{Repo: "kukv/octoscope", PRs: 12, Issues: 3},
		{Repo: "kukv/koto", Unavailable: true},
	}}
	m := sidebarModel(f, 120)
	m, _ = m.Update(repoCountsMsg{counts: f.counts})
	view := m.View()
	if !strings.Contains(view, "12/3") {
		t.Errorf("the badge is missing:\n%s", view)
	}
	if !strings.Contains(view, "—") {
		t.Errorf("a repository that could not be counted lost its row or got a zero:\n%s", view)
	}
}

// The sidebar is a fixed column, and every other fixture's names are short
// enough never to reach its edge. A name past it that is not cut overruns the
// column, pushes its own badge out of view, and shoves the table to the right.
func TestALongRepositoryNameStaysOnOneSidebarLine(t *testing.T) {
	const long = "kukv/a-repository-with-a-name-nobody-would-type-twice"
	f := &fakeSource{prs: samplePRs()}
	m := sized(New(f, Options{Repositories: []string{"kukv/octoscope", long}}), 120)
	m, _ = m.Update(repoCountsMsg{counts: []domain.RepoCount{
		{Repo: "kukv/octoscope", PRs: 12, Issues: 3},
		{Repo: long, PRs: 1, Issues: 2},
	}})

	sawLong := false
	for i, line := range m.sidebar() {
		plain := ansi.Strip(line)
		if w := ansi.StringWidth(plain); w > sidebarWidth {
			t.Errorf("sidebar line %d is %d columns, over the %d it has: %q", i, w, sidebarWidth, plain)
		}
		if strings.HasPrefix(plain, "kukv/a-repository") {
			sawLong = true
			if !strings.Contains(plain, "1/2") {
				t.Errorf("the long name pushed its badge off the line: %q", plain)
			}
		}
	}
	if !sawLong {
		t.Fatalf("setup: the long name has no row in the sidebar:\n%s", strings.Join(m.sidebar(), "\n"))
	}
	for i, line := range strings.Split(m.View(), "\n") {
		if w := ansi.StringWidth(line); w > 120 {
			t.Errorf("line %d is %d columns at width 120: %q", i, w, ansi.Strip(line))
		}
	}
}

// RepoCounts answers positionally and rewrites each name to the spelling
// GitHub resolved. Matching by name would drop the answer for a row the user
// spelled differently.
func TestCountsMatchByPositionAndTakeTheResolvedName(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := sized(New(f, Options{Repositories: []string{"KUKV/Octoscope"}}), 120)
	m, _ = m.Update(repoCountsMsg{counts: []domain.RepoCount{{Repo: "kukv/octoscope", PRs: 1, Issues: 2}}})
	if m.rows[0].name != "kukv/octoscope" {
		t.Errorf("row name = %q, want the spelling GitHub resolved", m.rows[0].name)
	}
}

// RepoCounts usually answers before the fetch it raced against does: a
// settings file spelled "KUKV/Octoscope" gets rewritten to GitHub's own
// spelling before that fetch's own prListMsg lands. Matching by name would
// drop that answer and leave the spinner stuck; matching by generation does
// not care what the row is called.
func TestRenamedRowDoesNotStrandAPendingFetch(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := New(f, Options{Repositories: []string{"KUKV/Octoscope"}})
	m, _ = m.Update(repoCountsMsg{counts: []domain.RepoCount{{Repo: "kukv/octoscope", PRs: 1, Issues: 2}}})
	if m.rows[0].name != "kukv/octoscope" {
		t.Fatalf("setup: row name = %q, want the resolved spelling", m.rows[0].name)
	}
	m, _ = m.Update(prListMsg{gen: m.gen, prs: f.prs})
	if m.loading[tabPRs] {
		t.Error("the spinner is stuck: the answer was dropped because the row's name changed under it")
	}
}

// A shorter or longer answer than there are rows must not panic.
func TestCountsOfADifferentLengthAreIgnored(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := sidebarModel(f, 120)
	before := m.rows
	m, _ = m.Update(repoCountsMsg{counts: []domain.RepoCount{{Repo: "kukv/octoscope"}}})
	if m.rows[0].counted != before[0].counted {
		t.Error("a mismatched answer was taken")
	}
}

func TestCountsAreFetchedOnRefresh(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := sidebarModel(f, 120)
	f.countCalls = nil
	_, cmd := m.Update(key("r"))
	drain(t, cmd)
	if len(f.countCalls) != 1 {
		t.Errorf("RepoCounts called %d times on r, want 1", len(f.countCalls))
	}
	if got := f.countCalls[0]; len(got) != 2 || got[0] != "kukv/octoscope" {
		t.Errorf("RepoCounts got %v, want every row's name", got)
	}
}

// update feeds every message the command produced back into the model, the
// way the runtime would.
func update(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	for _, msg := range drain(t, cmd) {
		m, _ = m.Update(msg)
	}
	return m
}

// A dash on every badge is also what a row not yet counted looks like, so an
// expired login or a rate limit would read as nothing at all without the
// reason on the notice line.
func TestACountsFailureSaysWhyOnTheNoticeLine(t *testing.T) {
	f := &fakeSource{prs: samplePRs(), countErr: errors.New("gh: HTTP 502")}
	m := sidebarModel(f, 120)
	if view := ansi.Strip(m.View()); strings.Contains(view, i18n.T("notice.counts_failed")) {
		t.Fatalf("counts that have not answered yet are reported as failed:\n%s", view)
	}
	m, cmd := m.Update(key("r"))
	m = update(t, m, cmd)
	view := ansi.Strip(m.View())
	if !strings.Contains(view, i18n.T("notice.counts_failed")) || !strings.Contains(view, "HTTP 502") {
		t.Errorf("the notice line does not say the counts failed and why:\n%s", view)
	}
	if !strings.Contains(view, samplePRs()[0].Title) {
		t.Errorf("the list was lost:\n%s", view)
	}
}

func TestAnUnauthenticatedCountsFetchIsFatal(t *testing.T) {
	f := &fakeSource{prs: samplePRs(), countErr: fmt.Errorf("gh api graphql: %w", domain.ErrUnauthenticated)}
	m := sidebarModel(f, 120)
	m, cmd := m.Update(key("r"))
	for _, msg := range drain(t, cmd) {
		var next tea.Cmd
		m, next = m.Update(msg)
		if next == nil {
			continue
		}
		if _, fatal := next().(FatalMsg); fatal {
			return
		}
	}
	t.Error("a counts fetch with no credentials did not reach the full-screen error")
}

// The tab's own failure says why the table is stale, which matters more than
// the badges; the counts' failure is still true once the tab answers.
func TestTheTabsFailureTakesTheLineBeforeTheCounts(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := sidebarModel(f, 120)
	m, _ = m.Update(countsFailedMsg{gen: m.countsGen, err: errors.New("counts broke")})
	m, _ = m.Update(fetchFailedMsg{gen: m.gen, tab: tabPRs, err: errors.New("list broke")})
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "list broke") || strings.Contains(view, "counts broke") {
		t.Errorf("the tab's failure is not the one on the line:\n%s", view)
	}
	m, _ = m.Update(prListMsg{gen: m.gen, prs: f.prs})
	if view := ansi.Strip(m.View()); !strings.Contains(view, "counts broke") {
		t.Errorf("the counts' failure did not come back once the tab answered:\n%s", view)
	}
}

// The counts cover every row at once, so moving to another row says nothing
// about them; only the next answer does.
func TestACountsFailureOutlivesARowMoveButNotTheNextAnswer(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := sidebarModel(f, 120)
	m, _ = m.Update(countsFailedMsg{gen: m.countsGen, err: errors.New("counts broke")})
	m, _ = m.Update(key("h"))
	m, _ = m.Update(key("j"))
	if view := ansi.Strip(m.View()); !strings.Contains(view, "counts broke") {
		t.Errorf("moving to another row cleared the counts' failure:\n%s", view)
	}
	m, _ = m.Update(repoCountsMsg{gen: m.countsGen, counts: []domain.RepoCount{
		{Repo: "kukv/octoscope", PRs: 1, Issues: 2},
		{Repo: "kukv/koto", PRs: 3, Issues: 4},
	}})
	if view := ansi.Strip(m.View()); strings.Contains(view, "counts broke") {
		t.Errorf("the counts' failure outlived the answer that replaced it:\n%s", view)
	}
}

// r pressed twice puts two counts fetches out at once, and they can answer in
// either order. Only the later one's answer says how things stand.
func TestAnEarlierCountsAnswerIsDropped(t *testing.T) {
	counts := []domain.RepoCount{
		{Repo: "kukv/octoscope", PRs: 1, Issues: 2},
		{Repo: "kukv/koto", PRs: 3, Issues: 4},
	}
	for _, tt := range []struct {
		name                string
		firstErr, secondErr error
		wantNotice          bool
		wrong               string
	}{
		{"an earlier failure after a later success", errors.New("counts broke"), nil, false, "an earlier failure overwrote a later success"},
		{"an earlier success after a later failure", nil, errors.New("counts broke"), true, "an earlier success cleared a later failure"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeSource{prs: samplePRs(), counts: counts}
			m := sidebarModel(f, 120)
			m, first := m.Update(key("r"))
			m, second := m.Update(key("r"))
			f.countErr = tt.secondErr
			m = update(t, m, second)
			f.countErr = tt.firstErr
			m = update(t, m, first)
			if got := strings.Contains(ansi.Strip(m.View()), "counts broke"); got != tt.wantNotice {
				t.Errorf("%s:\n%s", tt.wrong, ansi.Strip(m.View()))
			}
		})
	}
}

// Init's counts fetch goes out before the lookup that names the current
// repository answers, and SetCurrent sends another. Init's can answer last;
// its failure says nothing about the rows SetCurrent counted.
func TestInitsCountsFailureAfterSetCurrentsAnswerIsDropped(t *testing.T) {
	f := &fakeSource{prs: samplePRs(), counts: []domain.RepoCount{
		{Repo: "kukv/octoscope", PRs: 1, Issues: 2},
		{Repo: "kukv/koto", PRs: 3, Issues: 4},
	}}
	m := sized(New(f, Options{Repositories: []string{"kukv/octoscope", "kukv/koto"}}), 120)
	initCmd := m.Init()
	m, cmd := m.SetCurrent("kukv/octoscope")
	m = update(t, m, cmd)
	f.countErr = errors.New("counts broke")
	m = update(t, m, initCmd)
	if view := ansi.Strip(m.View()); strings.Contains(view, "counts broke") {
		t.Errorf("Init's failure overwrote SetCurrent's answer:\n%s", view)
	}
}

// The counts' notice takes a line like any other, and it has to come out of
// the table: otherwise the key bar is pushed off the bottom.
func TestACountsFailureStillFitsTheTerminal(t *testing.T) {
	const height = 24
	prs := make([]domain.Item, 50)
	for i := range prs {
		prs[i] = domain.Item{
			Ref:       domain.ItemRef{Kind: domain.ItemPR, Number: i + 1},
			Title:     fmt.Sprintf("pr number %d", i),
			UpdatedAt: time.Now(),
			Change:    &domain.Change{},
		}
	}
	m := New(&fakeSource{prs: prs}, Options{Current: "kukv/octoscope"})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: height})
	m, _ = m.Update(prListMsg{gen: m.gen, prs: prs})
	m, _ = m.Update(countsFailedMsg{gen: m.countsGen, err: errors.New("gh: HTTP 502")})

	lines := strings.Split(ansi.Strip(m.View()), "\n")
	if len(lines) > height {
		t.Errorf("the list drew %d lines into a terminal %d high", len(lines), height)
	}
	if last := lines[min(len(lines), height)-1]; !strings.Contains(last, i18n.T("footer.list.move")) {
		t.Errorf("the key bar is not on the last line on screen: %q", last)
	}
}

func TestSidebarListsEveryRepository(t *testing.T) {
	m := sidebarModel(&fakeSource{prs: samplePRs()}, 120)
	view := m.View()
	for _, want := range []string{"kukv/octoscope", "kukv/koto"} {
		if !strings.Contains(view, want) {
			t.Errorf("the sidebar is missing %q:\n%s", want, view)
		}
	}
}

// Under 100 columns the sidebar folds away and the header keeps
// the name of the repository being shown.
func TestSidebarFoldsAwayWhenNarrow(t *testing.T) {
	m := sidebarModel(&fakeSource{prs: samplePRs()}, 80)
	if strings.Contains(m.View(), "kukv/koto") {
		t.Errorf("the sidebar was drawn at 80 columns:\n%s", m.View())
	}
	if !strings.Contains(m.View(), "kukv/octoscope") {
		t.Errorf("the header lost the current repository:\n%s", m.View())
	}
}

// Every line must fit the terminal: a sidebar that does not subtract itself
// from the table's width runs off the right edge.
func TestEveryLineFitsTheWidth(t *testing.T) {
	for _, w := range []int{80, 100, 120, 160} {
		m := sidebarModel(&fakeSource{prs: samplePRs()}, w)
		for _, line := range strings.Split(m.View(), "\n") {
			if got := ansi.StringWidth(line); got > w {
				t.Errorf("at %d columns a line is %d wide: %q", w, got, line)
			}
		}
	}
}

func TestFocusMovesBetweenPanes(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := sidebarModel(f, 120)
	if m.focus != paneList {
		t.Fatal("the list did not start focused")
	}
	m, _ = m.Update(key("h"))
	if m.focus != paneSidebar {
		t.Error("h did not move the focus to the sidebar")
	}
	m, _ = m.Update(key("j"))
	if m.selected != 1 {
		t.Errorf("selected = %d, want j to move the sidebar's cursor", m.selected)
	}
	if m.cursors[m.tab] != 0 {
		t.Error("j moved the table's cursor while the sidebar had the focus")
	}
	m, _ = m.Update(key("l"))
	if m.focus != paneList {
		t.Error("l did not move the focus back to the list")
	}
}

func TestMovingTheSidebarFetchesThatRepository(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := sidebarModel(f, 120)
	f.prRepos = nil
	m, _ = m.Update(key("h"))
	m, _ = m.Update(key("j"))                     // onto kukv/koto
	_, cmd := m.Update(rowSettledMsg{gen: m.gen}) // and it rests there
	drain(t, cmd)
	if len(f.prRepos) != 1 || f.prRepos[0] != "kukv/koto" {
		t.Errorf("ListItems got %v, want the row the cursor moved onto", f.prRepos)
	}
}

// The rows the previous repository's answer would fill must not be shown
// under the new one's name.
func TestMovingTheSidebarClearsTheOldList(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := sidebarModel(f, 120)
	m, _ = m.Update(key("h"))
	m, _ = m.Update(key("j"))
	if _, ok := m.SelectedRef(); ok {
		t.Error("an item from the previous repository can still be selected")
	}
}

// A fetch outlives the row that started it. Its answer must not land under
// another repository's name.
func TestAnAnswerForAnotherRepositoryIsDropped(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := sidebarModel(f, 120)
	m, _ = m.Update(key("h"))
	m, _ = m.Update(key("j")) // now on kukv/koto
	stale := m.gen - 1        // the generation kukv/octoscope's own fetch started in
	m, _ = m.Update(prListMsg{gen: stale, prs: samplePRs()})
	if strings.Contains(m.View(), "first pr") {
		t.Errorf("a stale answer was shown:\n%s", m.View())
	}
}

// The ref that travels to the detail, diff and checks views names the
// repository the row belongs to, not the one the process started in.
func TestSelectedRefNamesTheSelectedRepository(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := sidebarModel(f, 120)
	m, _ = m.Update(key("h"))
	m, cmd := m.Update(key("j"))
	drain(t, cmd)
	m, _ = m.Update(prListMsg{gen: m.gen, prs: samplePRs()})
	ref, ok := m.SelectedRef()
	if !ok || ref.Repo != "kukv/koto" {
		t.Errorf("ref = %+v, want kukv/koto", ref)
	}
}

// The lookup that names the working directory answers seconds after the
// model was built, and can put a temporary row above the one already loaded.
// What is on screen belongs to the row that was selected, so it must go.
func TestSetCurrentClearsAndRefetches(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := sidebarModel(f, 120) // showing kukv/octoscope's pull requests
	f.prRepos = nil
	m, cmd := m.SetCurrent("kukv/elsewhere")
	drain(t, cmd)
	if _, ok := m.SelectedRef(); ok {
		t.Error("an item from the previous repository can still be selected")
	}
	if len(f.prRepos) != 1 || f.prRepos[0] != "kukv/elsewhere" {
		t.Errorf("ListItems got %v, want the new row", f.prRepos)
	}
}

// SetCurrent rebuilds m.rows from the settings file's strings, which resets
// every row's badge to uncounted. Without a fresh fetchCounts here, a row
// counted before SetCurrent ran stays showing its old numbers forever, or --
// on the ordinary startup path, where RepoCounts usually answers before the
// current-repository lookup does -- every badge stays "—" until r is pressed.
func TestSetCurrentFetchesCounts(t *testing.T) {
	f := &fakeSource{prs: samplePRs()}
	m := sidebarModel(f, 120)
	f.countCalls = nil
	_, cmd := m.SetCurrent("kukv/elsewhere")
	drain(t, cmd)
	if len(f.countCalls) != 1 {
		t.Errorf("RepoCounts called %d times by SetCurrent, want 1", len(f.countCalls))
	}
}

// The key bar must fit ja at 80 columns. FitKeyBar guarantees the
// width on its own -- it drops hints until they fit -- so measuring the width
// would assert nothing (see docs: the seven tests that could not fail). What
// is worth holding is which hints survive the drop.
func TestKeyBarKeepsTheEssentialKeysInJapaneseAt80(t *testing.T) {
	i18n.SetLanguage(language.Japanese)
	t.Cleanup(func() { i18n.SetLanguage(language.English) })
	bar := sidebarModel(&fakeSource{prs: samplePRs()}, 80).keyBar()
	for _, want := range []string{
		i18n.T("footer.list.move"),
		i18n.T("footer.list.open"),
		i18n.T("footer.list.kind"),
		i18n.T("footer.list.quit"),
	} {
		if !strings.Contains(bar, want) {
			t.Errorf("the key bar dropped %q at ja/80: %q", want, bar)
		}
	}
}

// h does nothing while the sidebar is folded away, so its hint only takes the
// room of the hints after it. With no repositories, the one it pushed off at
// ja/80 was g, the way the empty sidebar tells you to fill it.
func TestKeyBarLeavesOutThePaneKeysWithoutASidebar(t *testing.T) {
	i18n.SetLanguage(language.Japanese)
	t.Cleanup(func() { i18n.SetLanguage(language.English) })
	for name, m := range map[string]Model{
		"under 100 columns": sidebarModel(&fakeSource{prs: samplePRs()}, 80),
		"no repositories":   sized(New(&fakeSource{}, Options{}), 120),
	} {
		if bar := m.keyBar(); strings.Contains(bar, i18n.T("footer.list.pane")) {
			t.Errorf("%s: the key bar offers h/l with no sidebar: %q", name, bar)
		}
	}
	empty := sized(New(&fakeSource{}, Options{}), 80)
	if bar := empty.keyBar(); !strings.Contains(bar, i18n.T("footer.list.seed")) {
		t.Errorf("the key bar dropped g at ja/80 with no repositories: %q", bar)
	}
}

// 20-50 repositories is the realistic size of the list. The
// sidebar must scroll rather than run off the bottom of the terminal.
func TestSidebarScrollsRatherThanOverflowing(t *testing.T) {
	var many []string
	for i := range 50 {
		many = append(many, fmt.Sprintf("kukv/repo-%02d", i))
	}
	f := &fakeSource{prs: samplePRs()}
	m := sized(New(f, Options{Repositories: many}), 120)
	if got := len(strings.Split(m.View(), "\n")); got > 40 {
		t.Errorf("the view is %d lines tall in a 40-line terminal", got)
	}
	m, _ = m.Update(key("h"))
	for range 49 {
		m, _ = m.Update(key("j"))
	}
	if !strings.Contains(m.View(), "kukv/repo-49") {
		t.Errorf("the last row is off screen:\n%s", m.View())
	}
}

// TestNoUnresolvedIDsInRenderedViews guards the catalog. It renders each of the
// list's screens in both languages and fails when a message ID the code asked
// for is missing from that language's catalog. Walking i18n.IDs() cannot catch
// this: it only proves the catalog can resolve its own IDs, never that the IDs
// the code spells match them.
func TestNoUnresolvedIDsInRenderedViews(t *testing.T) {
	t.Cleanup(func() { i18n.SetLanguage(language.English) })

	for _, lang := range []language.Tag{language.English, language.Japanese} {
		i18n.SetLanguage(lang)
		for name, view := range renderEveryScreen() {
			t.Run(lang.String()+"/"+name, func(t *testing.T) {
				i18n.AssertNoUnresolvedIDs(t, view)
			})
		}
	}
}

func renderEveryScreen() map[string]string {
	f := &fakeSource{prs: samplePRs(), issues: []domain.Item{
		{
			Ref:   domain.ItemRef{Kind: domain.ItemIssue, Number: 3},
			Title: "an issue",
		},
	}}
	list := currentModel(f, 120)
	issues, cmd := list.Update(key("tab"))
	issues, _ = issues.Update(cmd())
	empty := loadedModel(&fakeSource{})
	counts, _ := list.Update(countsFailedMsg{gen: list.countsGen, err: errors.New("gh: HTTP 502")})

	return map[string]string{
		"list_prs":      list.View(),
		"list_issues":   issues.View(),
		"empty":         empty.View(),
		"loading":       New(f, Options{}).View(),
		"counts_failed": counts.View(),
	}
}

// ?:help is the key bar's last hint; at ja/80 it must survive the drop that
// takes the item-specific keys off the end.
func TestRepoKeyBarKeepsHelp(t *testing.T) {
	i18n.SetLanguage(language.Japanese)
	t.Cleanup(func() { i18n.SetLanguage(language.English) })
	view := ansi.Strip(sidebarModel(&fakeSource{prs: samplePRs()}, 80).View())
	lines := strings.Split(strings.TrimRight(view, "\n"), "\n")
	if last := lines[len(lines)-1]; !strings.Contains(last, i18n.T("footer.help")) {
		t.Errorf("the last line dropped %q at ja/80: %q", i18n.T("footer.help"), last)
	}
}

// The dialog takes every key as text, so ? would type rather than open help.
func TestRepoAddDialogHasNoHelp(t *testing.T) {
	m := sized(New(&fakeSource{}, Options{Repositories: []string{"kukv/octoscope"}}), 120)
	m, _ = m.Update(key("a"))
	view := ansi.Strip(m.View())
	if !strings.Contains(view, i18n.T("dialog.add_repo_hint")) {
		t.Fatalf("setup: the dialog is not open:\n%s", view)
	}
	if strings.Contains(view, i18n.T("footer.help")) {
		t.Errorf("the dialog's key bar offers help while typing:\n%s", view)
	}
}
