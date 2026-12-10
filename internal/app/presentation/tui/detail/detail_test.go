package detail

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/kukv/octoscope/internal/app/domain"
	"github.com/kukv/octoscope/internal/app/presentation/tui/merge"
	"github.com/kukv/octoscope/internal/i18n"
)

type fakeSource struct {
	pr    domain.Item
	issue domain.Item
	err   error

	commentCalls []string // "pr:<repo>:<n>:<body>" / "issue:<repo>:<n>:<body>"
	commentErr   error

	stateCalls []string // action:kind:repo:number, e.g. "close:pr::1"
	stateErr   error

	labels    []domain.Label
	users     []string
	editCalls []string // "pr:labels::1:add=bug:remove=wip"
	labelsErr error
	usersErr  error
	editErr   error

	reviewCtx domain.ReviewContext
	reviewErr error

	submitCalls   []string // "<pending id>:<body>"
	submitTargets []domain.ReviewTarget
	submitErr     error

	mergeCtx domain.MergeContext
	mergeErr error
}

func (f *fakeSource) GetItem(_ context.Context, ref domain.ItemRef) (domain.Item, error) {
	if ref.Kind == domain.ItemPR {
		return f.pr, f.err
	}
	return f.issue, f.err
}

// firstPR is the fixture most of these tests only need to be an open pull
// request: what is under test is the view, not the item.
func firstPR() domain.Item {
	return domain.Item{
		Ref:    domain.ItemRef{Kind: domain.ItemPR, Number: 1},
		Title:  "first pr",
		State:  domain.StateOpen,
		Change: &domain.Change{},
	}
}

// labelledPR is firstPR wearing one label, which the picker tests start from.
func labelledPR() domain.Item {
	it := firstPR()
	it.Labels = []domain.Label{{Name: "bug"}}
	return it
}

func kindName(ref domain.ItemRef) string {
	if ref.Kind == domain.ItemPR {
		return "pr"
	}
	return "issue"
}

func (f *fakeSource) AddComment(_ context.Context, ref domain.ItemRef, body string) error {
	f.commentCalls = append(f.commentCalls, kindName(ref)+":"+ref.Repo+":"+itoa(ref.Number)+":"+body)
	return f.commentErr
}

func (f *fakeSource) SetState(_ context.Context, ref domain.ItemRef, closing bool) error {
	action := "reopen"
	if closing {
		action = "close"
	}
	f.stateCalls = append(f.stateCalls, action+":"+kindName(ref)+":"+ref.Repo+":"+itoa(ref.Number))
	return f.stateErr
}

func (f *fakeSource) ListLabels(ctx context.Context, repo string) ([]domain.Label, error) {
	return f.labels, f.labelsErr
}

func (f *fakeSource) ListAssignees(ctx context.Context, repo string) ([]string, error) {
	return f.users, f.usersErr
}

func (f *fakeSource) EditLabels(_ context.Context, ref domain.ItemRef, add, remove []string) error {
	f.editCalls = append(f.editCalls, kindName(ref)+":labels:"+ref.Repo+":"+itoa(ref.Number)+editSuffix(add, remove))
	return f.editErr
}

func (f *fakeSource) EditAssignees(_ context.Context, ref domain.ItemRef, add, remove []string) error {
	f.editCalls = append(f.editCalls, kindName(ref)+":assignees:"+ref.Repo+":"+itoa(ref.Number)+editSuffix(add, remove))
	return f.editErr
}

func (f *fakeSource) PRReviewContext(ctx context.Context, repo string, n int) (domain.ReviewContext, error) {
	return f.reviewCtx, f.reviewErr
}

func (f *fakeSource) SubmitReview(_ context.Context, t domain.ReviewTarget, event domain.ReviewEvent, body string) error {
	f.submitCalls = append(f.submitCalls, string(t.Pending)+":"+body)
	f.submitTargets = append(f.submitTargets, t)
	return f.submitErr
}

func (f *fakeSource) PRMergeContext(context.Context, string, int) (domain.MergeContext, error) {
	return f.mergeCtx, f.mergeErr
}

func (f *fakeSource) MergePR(context.Context, domain.MergeTarget, domain.MergeMethod) error {
	return nil
}

func (f *fakeSource) EnableAutoMerge(context.Context, domain.MergeTarget, domain.MergeMethod) error {
	return nil
}

func (f *fakeSource) DisableAutoMerge(context.Context, domain.PullRequestHandle) error { return nil }

func editSuffix(add, remove []string) string {
	return ":add=" + strings.Join(add, ",") + ":remove=" + strings.Join(remove, ",")
}

func itoa(n int) string { return string(rune('0' + n)) } // tests only use n < 10

func key(s string) tea.KeyPressMsg {
	switch s {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "ctrl+s":
		return tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace}
	default:
		return tea.KeyPressMsg{Code: []rune(s)[0], Text: s}
	}
}

func prRef() domain.ItemRef    { return domain.ItemRef{Kind: domain.ItemPR, Number: 1} }
func issueRef() domain.ItemRef { return domain.ItemRef{Kind: domain.ItemIssue, Number: 5} }

// loaded returns a model whose item has already arrived. It runs the fetch
// directly rather than through Init, whose batch also holds the spinner tick
// (a command that sleeps a frame before it reports); TestInitStartsTheFetch
// covers Init itself.
func loaded(f *fakeSource, ref domain.ItemRef) Model {
	m := New(f, ref)
	m, _ = m.Update(m.fetch()())
	return m
}

// initFetch picks the fetch out of the batch Init returns.
func initFetch(t *testing.T, m Model) tea.Cmd {
	t.Helper()
	batch, ok := m.Init()().(tea.BatchMsg)
	if !ok {
		t.Fatalf("Init = %T, want a batch of the spinner tick and the fetch", m.Init()())
	}
	if len(batch) != 2 {
		t.Fatalf("Init batched %d commands, want the spinner tick and the fetch", len(batch))
	}
	return batch[1]
}

func TestInitStartsTheFetch(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := New(f, prRef())
	if _, ok := initFetch(t, m)().(itemMsg); !ok {
		t.Errorf("the batched fetch did not produce an itemMsg")
	}
}

func TestDetailRendersBodyAndComments(t *testing.T) {
	f := &fakeSource{pr: domain.Item{
		Ref:    domain.ItemRef{Kind: domain.ItemPR, Number: 1},
		Title:  "first pr",
		Author: domain.Author{Login: "kukv"},
		Body:   "the body text",
		Comments: []domain.Comment{
			{Author: domain.Author{Login: "bob"}, Body: "a comment"},
		},
		Change: &domain.Change{},
	}}
	m := loaded(f, prRef())
	// glamour v2 styles per cell, so the body is checked with the ANSI stripped.
	view := ansi.Strip(m.View())
	for _, want := range []string{"first pr", "the body text", "a comment"} {
		if !strings.Contains(view, want) {
			t.Errorf("detail view missing %q:\n%s", want, view)
		}
	}
}

func TestEscAndQCloseTheView(t *testing.T) {
	for _, k := range []string{"esc", "q"} {
		t.Run(k, func(t *testing.T) {
			f := &fakeSource{pr: firstPR()}
			m := loaded(f, prRef())
			_, cmd := m.Update(key(k))
			if cmd == nil {
				t.Fatalf("cmd = nil after %s, want ClosedMsg cmd", k)
			}
			if _, ok := cmd().(ClosedMsg); !ok {
				t.Errorf("msg = %T, want ClosedMsg", cmd())
			}
		})
	}
}

// TestAFailedFetchIsANotice pins that GitHub turning the request down leaves
// the user in the view, where r asks again, rather than on the parent's error
// screen, whose esc closes the view along with it.
func TestAFailedFetchIsANotice(t *testing.T) {
	const boom = "gh pr: no git remotes found"
	f := &fakeSource{err: errors.New(boom)}
	m := New(f, prRef())
	m, cmd := m.Update(initFetch(t, m)())
	if m.phase != phaseIdle {
		t.Errorf("phase = %v after a failed fetch, want the wait to be over", m.phase)
	}
	if cmd != nil {
		t.Fatalf("a failed fetch produced %T, want nothing sent to the parent", cmd())
	}
	view := ansi.Strip(m.View())
	for _, want := range []string{i18n.T("notice.fetch_failed"), boom} {
		if !strings.Contains(view, want) {
			t.Errorf("the view is missing %q:\n%s", want, view)
		}
	}
}

// TestNothingActsOnAnItemThatNeverArrived covers the state a failed first
// fetch leaves: the view waits for r, but the zero item reads as an open pull
// request, and x then y would close one the user never saw.
func TestNothingActsOnAnItemThatNeverArrived(t *testing.T) {
	f := &fakeSource{err: errors.New("HTTP 502: Bad Gateway")}
	m := New(f, prRef())
	m, _ = m.Update(initFetch(t, m)())

	for _, k := range []string{"x", "m"} {
		got, cmd := m.Update(key(k))
		if got.mode != modeView || cmd != nil {
			t.Errorf("%s on an item that never arrived: mode = %v, cmd = %v", k, got.mode, cmd)
		}
	}
	view := ansi.Strip(m.View())
	for _, hint := range []string{i18n.T("footer.close"), i18n.T("footer.detail.merge")} {
		if strings.Contains(view, hint) {
			t.Errorf("the key bar offers %q on an item that never arrived:\n%s", hint, view)
		}
	}
}

// TestAFailedRefetchKeepsTheItem covers the case the notice is for: the item
// was on screen, r failed, and what the user was reading must still be there.
func TestAFailedRefetchKeepsTheItem(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := loaded(f, prRef())
	f.err = errors.New("HTTP 502: Bad Gateway")

	m, cmd := m.Update(key("r"))
	m, cmd = m.Update(cmd())
	if cmd != nil {
		t.Fatalf("a failed refetch produced %T, want nothing sent to the parent", cmd())
	}
	view := ansi.Strip(m.View())
	for _, want := range []string{"first pr", i18n.T("notice.fetch_failed"), "502"} {
		if !strings.Contains(view, want) {
			t.Errorf("the view is missing %q:\n%s", want, view)
		}
	}
}

// TestAnEarlierFetchsLateFailureIsDropped: r can be pressed while a fetch is
// still out, and both are for the same item. The earlier one timing out after
// the later one landed must not put its failure over the newer item.
func TestAnEarlierFetchsLateFailureIsDropped(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := loaded(f, prRef())

	m, first := m.Update(key("r"))
	f.err = errors.New("gh pr: no answer in 16s")
	stale := first()
	f.err = nil
	f.pr.Title = "second pr"
	m, second := m.Update(key("r"))
	m, _ = m.Update(second())
	m, _ = m.Update(stale)

	if m.phase != phaseIdle {
		t.Errorf("phase = %v, want the newer answer to have ended the wait", m.phase)
	}
	view := ansi.Strip(m.View())
	if strings.Contains(view, "16s") || !strings.Contains(view, "second pr") {
		t.Errorf("the earlier fetch's failure landed over the newer item:\n%s", view)
	}
}

// TestAnEarlierFetchsLateItemIsDropped is the same race answered the other
// way: the earlier fetch's item is older than the one already on screen.
func TestAnEarlierFetchsLateItemIsDropped(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := loaded(f, prRef())

	m, first := m.Update(key("r"))
	stale := first()
	f.pr.Title = "second pr"
	m, second := m.Update(key("r"))
	m, _ = m.Update(second())
	m, _ = m.Update(stale)

	if view := ansi.Strip(m.View()); !strings.Contains(view, "second pr") {
		t.Errorf("the earlier fetch's item replaced the newer one:\n%s", view)
	}
}

// TestASuccessfulRefetchClearsTheNotice keeps a stale complaint from
// outliving the failure it described.
func TestASuccessfulRefetchClearsTheNotice(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := loaded(f, prRef())
	f.err = errors.New("HTTP 502: Bad Gateway")
	m, cmd := m.Update(key("r"))
	m, _ = m.Update(cmd())
	if !strings.Contains(ansi.Strip(m.View()), "502") {
		t.Fatalf("precondition: the failed refetch is not on screen:\n%s", ansi.Strip(m.View()))
	}

	f.err = nil
	m, cmd = m.Update(key("r"))
	m, _ = m.Update(cmd())
	if got := ansi.Strip(m.View()); strings.Contains(got, "502") {
		t.Errorf("the notice outlived a successful refetch:\n%s", got)
	}
}

// TestAFatalFetchFailureStillEscalates covers what the notice must not
// swallow: a failure the user has to fix outside octoscope belongs on the
// parent's error screen, which says what to do (see domain.IsFatal).
func TestAFatalFetchFailureStillEscalates(t *testing.T) {
	f := &fakeSource{err: fmt.Errorf("gh pr: %w", domain.ErrUnauthenticated)}
	m := New(f, prRef())
	_, cmd := m.Update(initFetch(t, m)())
	if cmd == nil {
		t.Fatal("cmd = nil after a fatal failure, want ErrorMsg cmd")
	}
	msg, ok := cmd().(ErrorMsg)
	if !ok {
		t.Fatalf("msg = %T, want ErrorMsg", cmd())
	}
	if !errors.Is(msg.Err, domain.ErrUnauthenticated) {
		t.Errorf("Err = %v, want the source's error", msg.Err)
	}
}

// TestAFailedOpenStillEscalates keeps the browser's failure on the parent's
// error screen: that is where the address to open by hand is drawn whole,
// and a one-line notice would cut it short.
func TestAFailedOpenStillEscalates(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	f.pr.URL = "https://github.com/kukv/demo/pull/1"
	m := loaded(f, prRef())
	boom := errors.New("no browser")
	m.open = func(string) error { return boom }

	m, cmd := m.Update(key("o"))
	_, cmd = m.Update(cmd())
	if cmd == nil {
		t.Fatal("cmd = nil after a failed open, want ErrorMsg cmd")
	}
	msg, ok := cmd().(ErrorMsg)
	if !ok {
		t.Fatalf("msg = %T, want ErrorMsg", cmd())
	}
	if !errors.Is(msg.Err, boom) {
		t.Errorf("Err = %v, want the browser's error", msg.Err)
	}
}

func TestDAsksForTheDiff(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := loaded(f, prRef())
	_, cmd := m.Update(key("d"))
	if cmd == nil {
		t.Fatal("d produced no command")
	}
	msg, ok := cmd().(OpenDiffMsg)
	if !ok {
		t.Fatalf("got %T, want OpenDiffMsg", cmd())
	}
	if msg.Ref != prRef() {
		t.Errorf("Ref = %+v, want %+v", msg.Ref, prRef())
	}
}

// TestDDoesNothingOnAnIssue is what stops the diff view opening on something
// that has no diff.
func TestDDoesNothingOnAnIssue(t *testing.T) {
	f := &fakeSource{issue: domain.Item{
		Ref:   domain.ItemRef{Kind: domain.ItemIssue, Number: 5},
		Title: "an issue",
	}}
	m := loaded(f, issueRef())
	if _, cmd := m.Update(key("d")); cmd != nil {
		t.Errorf("d on an issue produced %T", cmd())
	}
}

func TestSAsksForTheChecks(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := loaded(f, prRef())
	_, cmd := m.Update(key("s"))
	if cmd == nil {
		t.Fatal("s produced no command")
	}
	msg, ok := cmd().(OpenChecksMsg)
	if !ok {
		t.Fatalf("got %T, want OpenChecksMsg", cmd())
	}
	if msg.Ref != prRef() {
		t.Errorf("Ref = %+v, want %+v", msg.Ref, prRef())
	}
}

// TestSDoesNothingOnAnIssue is what stops the checks view opening on
// something that has no checks.
func TestSDoesNothingOnAnIssue(t *testing.T) {
	f := &fakeSource{issue: domain.Item{
		Ref:   domain.ItemRef{Kind: domain.ItemIssue, Number: 5},
		Title: "an issue",
	}}
	m := loaded(f, issueRef())
	if _, cmd := m.Update(key("s")); cmd != nil {
		t.Errorf("s on an issue produced %T", cmd())
	}
}

// TestKeyBarNamesTheChecksKey pins s alongside d in the footer: a key with
// no hint is a key nobody can find. It only shows on a pull request, the
// same way d does.
func TestKeyBarNamesTheChecksKey(t *testing.T) {
	pr := loaded(&fakeSource{pr: firstPR()}, prRef())
	if got := pr.View(); !strings.Contains(got, "s:checks") {
		t.Errorf("key bar = %q, want it to mention s:checks", got)
	}

	issue := loaded(&fakeSource{issue: domain.Item{
		Ref:   domain.ItemRef{Kind: domain.ItemIssue, Number: 5},
		Title: "an issue",
	}}, issueRef())
	if got := issue.View(); strings.Contains(got, "s:checks") {
		t.Errorf("key bar = %q, an issue has no checks to hint at", got)
	}
}

// TestOOpensTheShownItemsOwnURL pins that o opens the address GitHub gave
// the item, rather than one octoscope spelled out itself.
func TestOOpensTheShownItemsOwnURL(t *testing.T) {
	const want = "https://github.com/kukv/demo/pull/1"
	f := &fakeSource{pr: domain.Item{
		Ref:    domain.ItemRef{Kind: domain.ItemPR, Number: 1},
		Title:  "first pr",
		URL:    want,
		Change: &domain.Change{},
	}}
	m := loaded(f, prRef())
	var got string
	m.open = func(url string) error { got = url; return nil }
	_, cmd := m.Update(key("o"))
	if cmd == nil {
		t.Fatal("cmd = nil, want openWeb cmd")
	}
	cmd()
	if got != want {
		t.Errorf("open got %q, want %q", got, want)
	}
}

// TestODoesNothingBeforeTheItemLands guards the other half: with no item
// there is no URL, and opening the empty string would take the browser
// nowhere.
func TestODoesNothingBeforeTheItemLands(t *testing.T) {
	m := New(&fakeSource{}, prRef())
	if _, cmd := m.Update(key("o")); cmd != nil {
		t.Errorf("o before the item arrived produced %T", cmd())
	}
}

func TestDetailRefetchesOnR(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := loaded(f, prRef())
	m, cmd := m.Update(key("r"))
	if m.phase != phaseLoading || cmd == nil {
		t.Errorf("phase = %v, cmd = %v; want a fetch in flight", m.phase, cmd)
	}
}

func TestCEntersCompose(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := loaded(f, prRef())
	m, _ = m.Update(key("c"))
	if m.mode != modeCompose {
		t.Errorf("mode = %v, want the composer after c", m.mode)
	}
}

func TestComposeEmptyBodyNotSent(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := loaded(f, prRef())
	m, _ = m.Update(key("c"))
	m, cmd := m.Update(key("ctrl+s")) // the textarea is empty
	if cmd != nil {
		t.Errorf("cmd = non-nil, want nil for empty body")
	}
	if m.mode != modeCompose {
		t.Errorf("mode = %v, want the composer to stay open", m.mode)
	}
	if len(f.commentCalls) != 0 {
		t.Errorf("commentCalls = %v, want none", f.commentCalls)
	}
}

func TestComposeSubmitPostsAndRefetches(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := loaded(f, prRef())
	m, _ = m.Update(key("c"))
	m.textarea.SetValue("looks good")
	m, cmd := m.Update(key("ctrl+s"))
	if m.phase != phaseWorking || cmd == nil {
		t.Fatalf("phase = %v, cmd = %v; want the post in flight", m.phase, cmd)
	}
	msg := cmd()
	if _, ok := msg.(commentPostedMsg); !ok {
		t.Fatalf("msg = %T, want commentPostedMsg", msg)
	}
	if len(f.commentCalls) != 1 || f.commentCalls[0] != "pr::1:looks good" {
		t.Fatalf("commentCalls = %v, want [pr::1:looks good]", f.commentCalls)
	}
	m, cmd = m.Update(msg)
	if m.mode != modeView || m.phase != phaseLoading || cmd == nil {
		t.Errorf("after posted: mode/phase = %v/%v, cmd = %v; want the body reloading",
			m.mode, m.phase, cmd)
	}
}

func TestComposeEscCancels(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := loaded(f, prRef())
	m, _ = m.Update(key("c"))
	m.textarea.SetValue("draft")
	m, cmd := m.Update(key("esc"))
	if m.mode != modeView {
		t.Errorf("mode = %v after esc, want the body back", m.mode)
	}
	if cmd != nil {
		t.Errorf("cmd = non-nil after esc, want nil (esc cancels compose, it does not close the view)")
	}
}

func TestComposePostErrorKeepsDraft(t *testing.T) {
	f := &fakeSource{
		pr:         firstPR(),
		commentErr: errors.New("gh pr: HTTP 403 forbidden"),
	}
	m := loaded(f, prRef())
	m, _ = m.Update(key("c"))
	m.textarea.SetValue("hello")
	m, cmd := m.Update(key("ctrl+s"))
	m, _ = m.Update(cmd()) // commentErrorMsg
	if m.mode != modeCompose || m.phase != phaseIdle {
		t.Errorf("mode/phase = %v/%v, want the composer open and no longer sending",
			m.mode, m.phase)
	}
	if !strings.Contains(m.errText, "403") {
		t.Errorf("errText = %q, want to contain 403", m.errText)
	}
	if m.textarea.Value() != "hello" {
		t.Errorf("draft lost: textarea = %q, want hello", m.textarea.Value())
	}
}

func TestComposeViewShowsTextareaAndHelp(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := loaded(f, prRef())
	m, _ = m.Update(key("c"))
	m.textarea.SetValue("my comment")
	view := m.View()
	for _, want := range []string{"my comment", "ctrl+s:send", "esc:cancel"} {
		if !strings.Contains(view, want) {
			t.Errorf("compose view missing %q:\n%s", want, view)
		}
	}
}

func TestComposeViewShowsPostError(t *testing.T) {
	f := &fakeSource{
		pr:         firstPR(),
		commentErr: errors.New("gh pr: HTTP 403 forbidden"),
	}
	m := loaded(f, prRef())
	m, _ = m.Update(key("c"))
	m.textarea.SetValue("hello")
	m, cmd := m.Update(key("ctrl+s"))
	m, _ = m.Update(cmd())
	if !strings.Contains(m.View(), "403") {
		t.Errorf("compose view missing error text:\n%s", m.View())
	}
}

func TestComposeIgnoresKeysWhilePosting(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := loaded(f, prRef())
	m, _ = m.Update(key("c"))
	m.textarea.SetValue("hello")
	m, _ = m.Update(key("ctrl+s")) // the post cmd is deliberately not run
	if m.phase != phaseWorking {
		t.Fatalf("precondition: phase = %v, want the post in flight", m.phase)
	}
	m, cmd := m.Update(key("esc"))
	if cmd != nil {
		t.Errorf("cmd = non-nil while posting, want nil")
	}
	if m.mode != modeCompose || m.phase != phaseWorking {
		t.Errorf("mode/phase = %v/%v, want compose/working while the post is in flight",
			m.mode, m.phase)
	}
	if m.textarea.Value() != "hello" {
		t.Errorf("draft changed while posting: %q", m.textarea.Value())
	}
}

func TestXEntersConfirmWhenOpen(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := loaded(f, prRef())
	m, _ = m.Update(key("x"))
	if m.mode != modeConfirm {
		t.Errorf("mode = %v, want the confirmation after x on an open item", m.mode)
	}
}

func TestXIgnoredWhenMerged(t *testing.T) {
	f := &fakeSource{pr: domain.Item{
		Ref:    domain.ItemRef{Kind: domain.ItemPR, Number: 1},
		Title:  "first pr",
		State:  domain.StateMerged,
		Change: &domain.Change{},
	}}
	m := loaded(f, prRef())
	m, cmd := m.Update(key("x"))
	if m.mode != modeView {
		t.Errorf("mode = %v, want the body untouched for a merged item", m.mode)
	}
	if cmd != nil {
		t.Errorf("cmd = non-nil, want nil for merged item")
	}
}

func TestConfirmYClosesAndRefetches(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := loaded(f, prRef())
	m, _ = m.Update(key("x"))
	m, cmd := m.Update(key("y"))
	if m.phase != phaseWorking || cmd == nil {
		t.Fatalf("phase = %v, cmd = %v; want the state change in flight", m.phase, cmd)
	}
	msg := cmd()
	if _, ok := msg.(stateChangedMsg); !ok {
		t.Fatalf("msg = %T, want stateChangedMsg", msg)
	}
	if len(f.stateCalls) != 1 || f.stateCalls[0] != "close:pr::1" {
		t.Fatalf("stateCalls = %v, want [close:pr::1]", f.stateCalls)
	}
	m, cmd = m.Update(msg)
	if m.mode != modeView || m.phase != phaseLoading || cmd == nil {
		t.Errorf("after changed: mode/phase = %v/%v, cmd = %v; want the body reloading",
			m.mode, m.phase, cmd)
	}
}

func TestConfirmReopenRoutesToReopen(t *testing.T) {
	f := &fakeSource{pr: domain.Item{
		Ref:    domain.ItemRef{Kind: domain.ItemPR, Number: 1},
		Title:  "first pr",
		State:  domain.StateClosed,
		Change: &domain.Change{},
	}}
	m := loaded(f, prRef())
	m, _ = m.Update(key("x"))
	_, cmd := m.Update(key("y"))
	if cmd == nil {
		t.Fatal("cmd = nil, want reopen cmd")
	}
	if _, ok := cmd().(stateChangedMsg); !ok {
		t.Fatalf("msg = %T, want stateChangedMsg", cmd())
	}
	if len(f.stateCalls) != 1 || f.stateCalls[0] != "reopen:pr::1" {
		t.Errorf("stateCalls = %v, want [reopen:pr::1]", f.stateCalls)
	}
}

func TestConfirmNCancels(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := loaded(f, prRef())
	m, _ = m.Update(key("x"))
	m, cmd := m.Update(key("n"))
	if m.mode != modeView {
		t.Errorf("mode = %v after n, want the body back", m.mode)
	}
	if cmd != nil {
		t.Errorf("cmd = non-nil after n, want nil")
	}
	if len(f.stateCalls) != 0 {
		t.Errorf("stateCalls = %v, want none", f.stateCalls)
	}
}

func TestConfirmEscCancels(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := loaded(f, prRef())
	m, _ = m.Update(key("x"))
	m, cmd := m.Update(key("esc"))
	if m.mode != modeView {
		t.Errorf("mode = %v after esc, want the body back", m.mode)
	}
	if cmd != nil {
		t.Errorf("cmd = non-nil after esc, want nil (esc cancels the confirmation, it does not close the view)")
	}
}

func TestStateErrorStaysOnDetail(t *testing.T) {
	f := &fakeSource{
		pr:       firstPR(),
		stateErr: errors.New("gh pr: HTTP 403 forbidden"),
	}
	m := loaded(f, prRef())
	m, _ = m.Update(key("x"))
	m, cmd := m.Update(key("y"))
	m, cmd = m.Update(cmd()) // stateErrorMsg
	if m.mode != modeView || m.phase != phaseIdle {
		t.Errorf("mode/phase = %v/%v, want the body back and nothing in flight",
			m.mode, m.phase)
	}
	if cmd != nil {
		t.Errorf("cmd = non-nil, want nil (a state failure stays inline, it is not the parent's error screen)")
	}
	if !strings.Contains(m.errText, "403") {
		t.Errorf("errText = %q, want to contain 403", m.errText)
	}
	if !strings.Contains(m.View(), "403") {
		t.Errorf("detail view missing inline error:\n%s", m.View())
	}
}

func TestConfirmViewShowsPrompt(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := loaded(f, prRef())
	m, _ = m.Update(key("x"))
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "Close") {
		t.Errorf("confirm view missing the question:\n%s", view)
	}
}

// TestConfirmKeyBarKeepsHelp: the confirmation takes no text, so it opens
// the help like the other sub-modes, and its bar says so the same way --
// through the hints, with ?:help last.
func TestConfirmKeyBarKeepsHelp(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := loaded(f, prRef())
	m, _ = m.Update(key("x"))
	lines := strings.Split(strings.TrimRight(ansi.Strip(m.View()), "\n"), "\n")
	bar := lines[len(lines)-1]
	for _, want := range []string{i18n.T("footer.confirm.yes"), i18n.T("footer.confirm.no"), i18n.T("footer.help")} {
		if !strings.Contains(bar, want) {
			t.Errorf("the confirm bar %q lacks %q", bar, want)
		}
	}
}

func TestConfirmViewReopenWording(t *testing.T) {
	f := &fakeSource{pr: domain.Item{
		Ref:    domain.ItemRef{Kind: domain.ItemPR, Number: 1},
		Title:  "first pr",
		State:  domain.StateClosed,
		Change: &domain.Change{},
	}}
	m := loaded(f, prRef())
	m, _ = m.Update(key("x"))
	if !strings.Contains(m.View(), "Reopen") {
		t.Errorf("confirm view missing Reopen wording:\n%s", m.View())
	}
}

// TestVFetchesReviewContextAndOpensThePopup: unlike the diff view, detail
// never has a review context already on the model, so v always fetches
// first.
func TestVFetchesReviewContextAndOpensThePopup(t *testing.T) {
	f := &fakeSource{
		pr:        firstPR(),
		reviewCtx: domain.ReviewContext{PullRequest: "PR_1"},
	}
	m := loaded(f, prRef())
	m, cmd := m.Update(key("v"))
	if m.mode != modeSubmit || m.phase != phaseLoading || cmd == nil {
		t.Fatalf("mode/phase = %v/%v, cmd = %v; want the review context in flight",
			m.mode, m.phase, cmd)
	}
	msg := cmd()
	if _, ok := msg.(reviewContextMsg); !ok {
		t.Fatalf("msg = %T, want reviewContextMsg", msg)
	}
	m, _ = m.Update(msg)
	if m.mode != modeSubmit || m.phase != phaseIdle {
		t.Errorf("mode/phase = %v/%v; want the popup open", m.mode, m.phase)
	}
}

// TestVDoesNothingOnAnIssue mirrors d's own guard: an issue has no review.
func TestVDoesNothingOnAnIssue(t *testing.T) {
	f := &fakeSource{issue: domain.Item{
		Ref:   domain.ItemRef{Kind: domain.ItemIssue, Number: 5},
		Title: "an issue",
	}}
	m := loaded(f, issueRef())
	if _, cmd := m.Update(key("v")); cmd != nil {
		t.Errorf("v on an issue produced %T", cmd())
	}
}

// TestReviewContextFailureStaysInline is the same rule as a state-change
// failure: the fetch's own error is shown inline, not escalated to the
// parent's error screen.
func TestReviewContextFailureStaysInline(t *testing.T) {
	f := &fakeSource{
		pr:        firstPR(),
		reviewErr: errors.New("gh pr: HTTP 403 forbidden"),
	}
	m := loaded(f, prRef())
	m, cmd := m.Update(key("v"))
	m, cmd = m.Update(cmd())
	if m.mode != modeView {
		t.Errorf("mode = %v after a failed review-context fetch, want the body back", m.mode)
	}
	if cmd != nil {
		t.Errorf("cmd = non-nil, want nil (a fetch failure stays inline)")
	}
	if !strings.Contains(m.errText, "403") {
		t.Errorf("errText = %q, want to contain 403", m.errText)
	}
}

// TestSubmitEscCancelsThePopup checks that esc from inside the popup takes it
// away without closing the whole view.
func TestSubmitEscCancelsThePopup(t *testing.T) {
	f := &fakeSource{
		pr:        firstPR(),
		reviewCtx: domain.ReviewContext{PullRequest: "PR_1"},
	}
	m := loaded(f, prRef())
	m, cmd := m.Update(key("v"))
	m, _ = m.Update(cmd())
	if m.mode != modeSubmit {
		t.Fatalf("precondition: mode = %v, want the popup open", m.mode)
	}
	m, cmd = m.Update(key("esc"))
	m, cmd = m.Update(cmd())
	if m.mode != modeView {
		t.Error("esc did not close the submit popup")
	}
	if cmd != nil {
		t.Errorf("cmd = non-nil after CancelledMsg, want nil (esc cancels the popup, it does not close the view)")
	}
}

// TestSubmitSuccessRefetches checks the other exit from the popup: a
// successful submit reloads the item, so an approval's new review state
// shows up.
func TestSubmitSuccessRefetches(t *testing.T) {
	f := &fakeSource{
		pr:        firstPR(),
		reviewCtx: domain.ReviewContext{PullRequest: "PR_1"},
	}
	m := loaded(f, prRef())
	m, cmd := m.Update(key("v"))
	m, _ = m.Update(cmd())
	m, cmd = m.Update(key("ctrl+s"))
	msg := cmd()
	m, cmd = m.Update(msg)
	if m.mode != modeView || m.phase != phaseLoading || cmd == nil {
		t.Errorf("mode/phase = %v/%v, cmd = %v; want the body reloading", m.mode, m.phase, cmd)
	}
	if len(f.submitCalls) != 1 {
		t.Errorf("submitCalls = %v, want one submission", f.submitCalls)
	}
}

func TestDetailFooterShowsStateAndPickerKeys(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := loaded(f, prRef())
	view := m.View()
	for _, want := range []string{"x:close", "l:labels", "a:assign"} {
		if !strings.Contains(view, want) {
			t.Errorf("detail footer missing %q:\n%s", want, view)
		}
	}
}

// TestActionErrClearedOnReload guards against a stale error surviving a
// successful reload.
func TestActionErrClearedOnReload(t *testing.T) {
	f := &fakeSource{
		pr:       firstPR(),
		stateErr: errors.New("gh pr: HTTP 403 forbidden"),
	}
	m := loaded(f, prRef())
	m, _ = m.Update(key("x"))
	m, cmd := m.Update(key("y"))
	m, _ = m.Update(cmd()) // stateErrorMsg
	if !strings.Contains(m.errText, "403") {
		t.Fatalf("precondition: errText = %q, want to contain 403", m.errText)
	}

	m, cmd = m.Update(key("r"))
	if m.phase != phaseLoading || cmd == nil {
		t.Fatalf("phase = %v, cmd = %v; want a fetch in flight", m.phase, cmd)
	}
	m, _ = m.Update(cmd())
	if m.errText != "" {
		t.Errorf("errText = %q after reload, want empty", m.errText)
	}
	if strings.Contains(m.View(), "403") {
		t.Errorf("view still shows stale error after reload:\n%s", m.View())
	}
}

// TestOpeningTheComposerTakesTheBodysErrorWithIt pins what one error string
// costs: a failed close leaves its text under the body, and c clears it
// rather than draw it inside the composer.
func TestOpeningTheComposerTakesTheBodysErrorWithIt(t *testing.T) {
	f := &fakeSource{
		pr:       firstPR(),
		stateErr: errors.New("gh pr: HTTP 403 forbidden"),
	}
	m := loaded(f, prRef())
	m, _ = m.Update(key("x"))
	m, cmd := m.Update(key("y"))
	m, _ = m.Update(cmd()) // stateErrorMsg
	if !strings.Contains(m.View(), "403") {
		t.Fatalf("precondition: the failed close is not on the body:\n%s", m.View())
	}

	m, _ = m.Update(key("c"))
	if strings.Contains(m.View(), "403") {
		t.Errorf("the close failure is drawn inside the composer:\n%s", m.View())
	}
	m, _ = m.Update(key("esc"))
	if strings.Contains(m.View(), "403") {
		t.Errorf("the close failure came back after leaving the composer:\n%s", m.View())
	}
}

func TestConfirmIgnoresKeysWhileWorking(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := loaded(f, prRef())
	m, _ = m.Update(key("x"))
	m, _ = m.Update(key("y")) // the state cmd is deliberately not run
	if m.phase != phaseWorking {
		t.Fatalf("precondition: phase = %v, want the change in flight", m.phase)
	}
	m, cmd := m.Update(key("esc"))
	if cmd != nil {
		t.Errorf("cmd = non-nil while working, want nil")
	}
	if m.mode != modeConfirm || m.phase != phaseWorking {
		t.Errorf("mode/phase = %v/%v, want confirm/working while the change is in flight",
			m.mode, m.phase)
	}
}

// spinnerFrame is the first frame of spinner.Dot, which is what a freshly
// built model draws.
const spinnerFrame = "⣾"

func TestLoadingShowsSpinnerAndText(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := New(f, prRef())
	view := m.View()
	if !strings.Contains(view, "loading...") {
		t.Errorf("view missing the loading text before the fetch resolves:\n%s", view)
	}
	if !strings.Contains(view, spinnerFrame) {
		t.Errorf("view missing the spinner frame while loading:\n%s", view)
	}
}

// TestBusyStatesShowTheSpinner keeps the spinner on every screen that waits:
// the detail fetch, a comment being posted, a close being applied and a label
// edit being applied all animate, as they do in internal/ui today.
func TestBusyStatesShowTheSpinner(t *testing.T) {
	newPR := func() *fakeSource {
		return &fakeSource{
			pr:     labelledPR(),
			labels: []domain.Label{{Name: "bug"}, {Name: "wip"}},
		}
	}
	cases := map[string]func(t *testing.T) Model{
		"loading": func(*testing.T) Model { return New(newPR(), prRef()) },
		"posting": func(*testing.T) Model {
			m := loaded(newPR(), prRef())
			m, _ = m.Update(key("c"))
			m.textarea.SetValue("hello")
			m, _ = m.Update(key("ctrl+s")) // the post cmd is deliberately not run
			return m
		},
		"working": func(*testing.T) Model {
			m := loaded(newPR(), prRef())
			m, _ = m.Update(key("x"))
			m, _ = m.Update(key("y")) // the state cmd is deliberately not run
			return m
		},
		"applying": func(t *testing.T) Model {
			m := openPicker(t, newPR(), prRef(), "l")
			m, _ = m.Update(key("space"))
			m, _ = m.Update(key("enter")) // the edit cmd is deliberately not run
			return m
		},
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			if view := build(t).View(); !strings.Contains(view, spinnerFrame) {
				t.Errorf("%s view missing the spinner frame:\n%s", name, view)
			}
		})
	}
}

func TestSpinnerTickAdvancesTheFrame(t *testing.T) {
	m := New(&fakeSource{}, prRef())
	before := m.spin.View()
	m, cmd := m.Update(m.spin.Tick())
	if cmd == nil {
		t.Fatal("a tick produced no follow-up command; the animation would stop")
	}
	if m.spin.View() == before {
		t.Errorf("the spinner frame did not advance: still %q", before)
	}
}

// TestAnAnswerForAnotherItemIsDropped covers what happens when the user opens
// one item, leaves it and opens another quickly: the first request is still
// running, and its answer must not put the wrong item on the screen.
func TestAnAnswerForAnotherItemIsDropped(t *testing.T) {
	other := domain.ItemRef{Kind: domain.ItemPR, Number: 99}
	m := New(&fakeSource{}, prRef())

	next, _ := m.Update(itemMsg{ref: other, item: domain.Item{
		Ref:    domain.ItemRef{Kind: domain.ItemPR, Number: 99},
		Title:  "the previous one",
		Change: &domain.Change{},
	}})
	if next.phase != phaseLoading {
		t.Error("an answer for another item ended the wait for this one")
	}
	if next.title != "" {
		t.Errorf("the view took the other item's title: %q", next.title)
	}

	issue := New(&fakeSource{}, issueRef())
	next, _ = issue.Update(itemMsg{ref: other, item: domain.Item{
		Ref:   domain.ItemRef{Kind: domain.ItemIssue, Number: 99},
		Title: "the previous one",
	}})
	if next.phase != phaseLoading || next.title != "" {
		t.Errorf("an issue answer for another item was accepted: %q", next.title)
	}
}

// TestTheWheelDoesNotScrollWhatTheSpinnerHides fixes a deliberate change:
// while the picker's candidates are in flight the view draws a spinner, not
// the body, so the wheel has nothing to move.
func TestTheWheelDoesNotScrollWhatTheSpinnerHides(t *testing.T) {
	f := &fakeSource{pr: longPR(), labels: []domain.Label{{Name: "bug"}}}
	m := loaded(f, prRef())
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m, _ = m.Update(key("l")) // the candidates are now in flight

	before := m.body.YOffset()
	m, _ = m.Update(wheelDown())

	if m.body.YOffset() != before {
		t.Errorf("the body scrolled to %d while the fetch was in flight, want %d",
			m.body.YOffset(), before)
	}
}

// TestAStaleCommentOrStateAnswerIsDropped pins the ref guard on the four
// answers c and x produce. Both ways out end in a refetch, so an answer for
// the item the user has left would pull that item's body onto the screen and
// leave the reader looking at something they did not open.
func TestAStaleCommentOrStateAnswerIsDropped(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	other := domain.ItemRef{Kind: domain.ItemPR, Repo: "kukv/koto", Number: 999}

	t.Run("commentPostedMsg", func(t *testing.T) {
		m := loaded(f, prRef())
		m, _ = m.Update(key("c"))
		m, cmd := m.Update(commentPostedMsg{ref: other})
		if m.mode != modeCompose || cmd != nil {
			t.Errorf("mode = %v, cmd = %v; want the composer untouched", m.mode, cmd)
		}
	})

	t.Run("commentErrorMsg", func(t *testing.T) {
		m := loaded(f, prRef())
		m, _ = m.Update(commentErrorMsg{ref: other, err: errors.New("boom")})
		if m.errText != "" {
			t.Errorf("errText = %q after a stale failure, want empty", m.errText)
		}
	})

	t.Run("stateChangedMsg", func(t *testing.T) {
		m := loaded(f, prRef())
		m, cmd := m.Update(stateChangedMsg{ref: other})
		if m.phase != phaseIdle || cmd != nil {
			t.Errorf("phase = %v, cmd = %v; want no refetch for another item", m.phase, cmd)
		}
	})

	t.Run("stateErrorMsg", func(t *testing.T) {
		m := loaded(f, prRef())
		m, _ = m.Update(key("x")) // the confirmation is up
		m, _ = m.Update(stateErrorMsg{ref: other, err: errors.New("boom")})
		if m.mode != modeConfirm || m.errText != "" {
			t.Errorf("mode = %v, errText = %q; want the confirmation untouched",
				m.mode, m.errText)
		}
	})
}

// TestKeysDeclinedWhileLoadingSayWhy covers the report that c does nothing:
// the item can still be on its way seconds later, and until it lands the screen is a
// spinner with no footer, so a key that is ignored looks like a key that is
// broken. Every key that needs the item has to say so.
func TestKeysDeclinedWhileLoadingSayWhy(t *testing.T) {
	want := i18n.T("detail.decline_loading")
	for _, k := range []string{"c", "x", "v", "l", "a"} {
		t.Run(k, func(t *testing.T) {
			f := &fakeSource{pr: firstPR()}
			m := New(f, prRef()) // the fetch is deliberately not run
			m, _ = m.Update(key(k))
			if got := ansi.Strip(m.View()); !strings.Contains(got, want) {
				t.Errorf("%s while loading said nothing:\n%s", k, got)
			}
		})
	}
}

// TestTheDeclineGoesAwayWithTheWait is the other half: the note explains a
// key that came too early, so it must not outlive the wait it was about.
func TestTheDeclineGoesAwayWithTheWait(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := New(f, prRef())
	m, _ = m.Update(key("c"))
	if m.declined == "" {
		t.Fatal("precondition: c while loading left no note")
	}

	m, _ = m.Update(m.fetch()())
	if m.declined != "" {
		t.Errorf("declined = %q after the item arrived, want empty", m.declined)
	}
}

// TestEveryStateNamesItself catches a state dropped from String: every
// assertion in this package reports mode and phase with %v, and an unnamed
// one is printed as a number nobody can read.
func TestEveryStateNamesItself(t *testing.T) {
	for m := modeView; m <= modeMerge; m++ {
		if got := fmt.Sprintf("%v", m); strings.Contains(got, "?") {
			t.Errorf("mode %d prints as %q", uint8(m), got)
		}
	}
	for p := phaseIdle; p <= phaseWorking; p++ {
		if got := fmt.Sprintf("%v", p); strings.Contains(got, "?") {
			t.Errorf("phase %d prints as %q", uint8(p), got)
		}
	}
}

// TestMOpensTheMergePopup covers the key that opens it. The size comes first
// because the popup draws nothing until it has a width.
func TestMOpensTheMergePopup(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := loaded(f, prRef())
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m, cmd := m.Update(key("m"))
	if cmd == nil {
		t.Fatal("m returned no command: the popup never fetches")
	}
	if m.mode != modeMerge || m.phase != phaseIdle {
		t.Fatalf("mode/phase = %v/%v, want the popup open", m.mode, m.phase)
	}
	if !strings.Contains(ansi.Strip(m.View()), i18n.T("merge.loading")) {
		t.Errorf("the merge popup is not on screen:\n%s", ansi.Strip(m.View()))
	}
}

// TestTheMergePopupGetsItsOwnAnswer: the popup fetches for itself, and its
// answer is a message type this view cannot name. Without forwarding, the
// popup would sit on "asking GitHub" forever.
func TestTheMergePopupGetsItsOwnAnswer(t *testing.T) {
	f := &fakeSource{
		pr: firstPR(),
		mergeCtx: domain.MergeContext{
			PullRequest: "PR_1",
			Methods:     []domain.MergeMethod{domain.MergeSquash},
		},
	}
	m := loaded(f, prRef())
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m, cmd := m.Update(key("m"))
	m, _ = m.Update(cmd())
	view := ansi.Strip(m.View())
	if strings.Contains(view, i18n.T("merge.loading")) {
		t.Errorf("the popup is still asking GitHub after its answer arrived:\n%s", view)
	}
	if !strings.Contains(view, i18n.T("merge.method_squash")) {
		t.Errorf("the popup does not show what the repository allows:\n%s", view)
	}
}

// TestMDoesNothingOnAnIssue mirrors v's and d's own guard: an issue has
// nothing to merge.
func TestMDoesNothingOnAnIssue(t *testing.T) {
	f := &fakeSource{issue: domain.Item{
		Ref:   domain.ItemRef{Kind: domain.ItemIssue, Number: 5},
		Title: "an issue",
	}}
	m := loaded(f, issueRef())
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	before := m.View()
	m, cmd := m.Update(key("m"))
	if cmd != nil {
		t.Errorf("m sent %T on an issue, which has no merge", cmd())
	}
	if m.View() != before {
		t.Error("m changed the screen on an issue")
	}
}

// TestAMergeClosesTheDetailView: a merged pull request leaves the view, and
// the refetch of the board is the root's. The view must not send the merge
// message on again, or the root would refresh twice.
func TestAMergeClosesTheDetailView(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := loaded(f, prRef())
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m, _ = m.Update(key("m"))
	m, cmd := m.Update(merge.MergedMsg{Merged: true})
	if cmd == nil {
		t.Fatal("MergedMsg produced no command: the view stays open on a merged pull request")
	}
	if msg := cmd(); msg != tea.Msg(ClosedMsg{}) {
		t.Errorf("cmd() = %#v, want ClosedMsg{}: the root is what refetches", msg)
	}
	if m.merge.Active() {
		t.Error("the popup is still active after the merge")
	}
}

// TestAnAutoMergeChangeKeepsTheDetailViewOpen: closing the view is what a
// merge does. Joining or leaving the queue leaves the pull request open, and
// the user was reading it.
func TestAnAutoMergeChangeKeepsTheDetailViewOpen(t *testing.T) {
	f := &fakeSource{
		pr: firstPR(),
		mergeCtx: domain.MergeContext{
			PullRequest:              "PR_1",
			Methods:                  []domain.MergeMethod{domain.MergeSquash},
			AutoMergeAllowed:         true,
			ViewerCanEnableAutoMerge: true,
		},
	}
	m := loaded(f, prRef())
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m, cmd := m.Update(key("m"))
	m, _ = m.Update(cmd())

	m, cmd = m.Update(merge.MergedMsg{})
	if m.mode != modeMerge || !m.merge.Active() {
		t.Fatalf("mode = %v, want the popup still up on a pull request that was only queued", m.mode)
	}
	if cmd == nil {
		t.Fatal("nothing refetched: the popup would show the queue the pull request had before")
	}
	if msg := cmd(); msg == tea.Msg(ClosedMsg{}) {
		t.Error("the view closed on a pull request that was only queued")
	}
}

// TestEscFromTheMergePopupLeavesTheBody is the way back out, the same shape
// TestSubmitEscCancelsThePopup pins for the review popup.
func TestEscFromTheMergePopupLeavesTheBody(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := loaded(f, prRef())
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m, cmd := m.Update(key("m"))
	m, _ = m.Update(cmd())
	m, cmd = m.Update(key("esc"))
	if cmd == nil {
		t.Fatal("esc in the merge popup produced no command")
	}
	m, _ = m.Update(cmd())
	if m.mode != modeView {
		t.Errorf("mode = %v after esc, want the body back", m.mode)
	}
	if m.merge.Active() {
		t.Error("the popup is still active after esc")
	}
}

// TestAFailedMergeStaysUnderThePopup is the same rule as a failed review
// submission: GitHub's message is drawn at footer level and the popup stays
// up with what the user chose.
func TestAFailedMergeStaysUnderThePopup(t *testing.T) {
	f := &fakeSource{
		pr:       firstPR(),
		mergeErr: errors.New("gh: HTTP 405 not mergeable"),
	}
	m := loaded(f, prRef())
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m, cmd := m.Update(key("m"))
	m, _ = m.Update(cmd())
	if m.mode != modeMerge {
		t.Errorf("mode = %v after a failed merge, want the popup still up", m.mode)
	}
	if !strings.Contains(m.errText, "405") {
		t.Errorf("errText = %q, want GitHub's message", m.errText)
	}
}

// TestAClosedPopupsFailureDoesNotReachTheFooter: the fetch a popup started
// outlives the popup. Its failure must not clear a second popup's loading
// flag, nor put a message about a request nobody made under it.
func TestAClosedPopupsFailureDoesNotReachTheFooter(t *testing.T) {
	f := &fakeSource{
		pr:       firstPR(),
		mergeErr: errors.New("gh: HTTP 500"),
	}
	m := loaded(f, prRef())
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m, cmd := m.Update(key("m"))
	stale := cmd()
	m, cmd = m.Update(key("esc"))
	m, _ = m.Update(cmd())
	m, _ = m.Update(key("m"))

	m, _ = m.Update(stale)
	if m.errText != "" {
		t.Errorf("errText = %q, want empty: the failure belongs to the popup that was closed", m.errText)
	}
	if !strings.Contains(ansi.Strip(m.View()), i18n.T("merge.loading")) {
		t.Errorf("the second popup stopped waiting for its own answer:\n%s", ansi.Strip(m.View()))
	}
}

// TestMDoesNothingOnAMergedPullRequest: GitHub answers UNKNOWN for a merged
// pull request, so the popup would say it is still working the answer out and
// r would never change it.
func TestMDoesNothingOnAMergedPullRequest(t *testing.T) {
	f := &fakeSource{pr: domain.Item{
		Ref:    domain.ItemRef{Kind: domain.ItemPR, Number: 1},
		Title:  "first pr",
		State:  domain.StateMerged,
		Change: &domain.Change{},
	}}
	m := loaded(f, prRef())
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	before := m.View()
	m, cmd := m.Update(key("m"))
	if cmd != nil {
		t.Errorf("m sent %T on a merged pull request, which has nothing to merge", cmd())
	}
	if m.mode != modeView {
		t.Errorf("mode = %v, want the body: a merged pull request has no merge popup", m.mode)
	}
	if m.View() != before {
		t.Error("m changed the screen on a merged pull request")
	}
	if strings.Contains(before, "m:merge") {
		t.Errorf("a merged pull request's footer offers a merge:\n%s", before)
	}
}

// TestTheMergeKeyIsInTheFooterOnAPullRequestOnly: an issue has no merge, so
// its key bar must not offer one.
func TestTheMergeKeyIsInTheFooterOnAPullRequestOnly(t *testing.T) {
	f := &fakeSource{pr: firstPR()}
	m := loaded(f, prRef())
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	if !strings.Contains(m.View(), "m:merge") {
		t.Errorf("detail footer missing m:merge:\n%s", m.View())
	}

	i := loaded(&fakeSource{issue: domain.Item{
		Ref:   domain.ItemRef{Kind: domain.ItemIssue, Number: 5},
		Title: "an issue",
	}}, issueRef())
	i, _ = i.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	if strings.Contains(i.View(), "m:merge") {
		t.Errorf("an issue's footer offers a merge:\n%s", i.View())
	}
}

// TestTheModelKeepsTheItem is what the meta pane will read. Until now the
// view kept only what it had already turned into a string.
func TestTheModelKeepsTheItem(t *testing.T) {
	f := &fakeSource{pr: domain.Item{
		Ref:    domain.ItemRef{Kind: domain.ItemPR, Number: 1},
		Title:  "first pr",
		Author: domain.Author{Login: "kukv"},
		Change: &domain.Change{
			Head:      "feat/x",
			Base:      "main",
			Additions: 10,
			Deletions: 2,
		},
	}}
	m := loaded(f, prRef())
	if m.item.Change == nil {
		t.Fatal("the model did not keep the pull request")
	}
	if got := m.item.Change.Head; got != "feat/x" {
		t.Errorf("Head = %q, want %q", got, "feat/x")
	}
}

// TestResizeKeepsThePlaceInTheBody covers the re-render a resize now needs:
// the body is laid out for a width that changed, and the reader should not be
// thrown back to the top of a long description.
func TestResizeKeepsThePlaceInTheBody(t *testing.T) {
	m := loaded(&fakeSource{pr: longPR()}, prRef())
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 20})
	m, _ = m.Update(wheelDown())
	before := m.body.YOffset()
	if before == 0 {
		t.Fatal("the wheel did not scroll the body")
	}

	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})

	if got := m.body.YOffset(); got != before {
		t.Errorf("YOffset = %d after a resize, want the place to be kept at %d", got, before)
	}
}

// inEveryMode opens each mode the detail view has, the way a user reaches it.
func inEveryMode(t *testing.T) map[mode]Model {
	t.Helper()
	f := &fakeSource{
		pr:        labelledPR(),
		labels:    []domain.Label{{Name: "bug"}, {Name: "wip"}},
		reviewCtx: domain.ReviewContext{PullRequest: "PR_1"},
	}
	view := loaded(f, prRef())
	view, _ = view.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	compose, _ := view.Update(key("c"))
	confirm, _ := view.Update(key("x"))
	opening, cmd := view.Update(key("v"))
	submit, _ := opening.Update(cmd())
	merging, _ := view.Update(key("m"))
	picking, cmd := view.Update(key("l"))
	picking, _ = picking.Update(cmd())
	ms := map[mode]Model{
		modeView:    view,
		modeCompose: compose,
		modeConfirm: confirm,
		modePick:    picking,
		modeSubmit:  submit,
		modeMerge:   merging,
	}
	for want, m := range ms {
		if m.mode != want || m.phase != phaseIdle {
			t.Fatalf("precondition: mode/phase = %v/%v, want %v/idle", m.mode, m.phase, want)
		}
	}
	return ms
}

// TestDetailHintsPerMode: the help lists the keys of the mode on screen, so a
// mode that answered with another mode's keys would teach keys that do
// nothing there. Every key the mode takes is listed, and the way out leads:
// layout.FitKeyBar never drops the first hint. The view and the merge popup
// are only checked for their lead; their own lists vary with the item.
func TestDetailHintsPerMode(t *testing.T) {
	want := map[mode][]string{
		modeView:    {"esc:back"},
		modeCompose: {"esc:cancel", "ctrl+s:send"},
		modeConfirm: {"y:yes", "n/esc:no"},
		modePick:    {"esc:cancel", "space:toggle", "enter:apply", "j/k:move"},
		modeSubmit:  {"esc:cancel", "tab:event", "ctrl+s:submit"},
		modeMerge:   {"esc:cancel"},
	}
	for md, m := range inEveryMode(t) {
		got := m.Hints()
		if len(got) < len(want[md]) || !slices.Equal(got[:len(want[md])], want[md]) {
			t.Errorf("%v: Hints() = %q, want it to start with %q", md, got, want[md])
		}
		if md != modeView && md != modeMerge && len(got) != len(want[md]) {
			t.Errorf("%v: Hints() = %q, want exactly %q", md, got, want[md])
		}
	}
}

// TestHintsEmptyWhileWorking: while an edit is in flight every key is
// ignored, so there is nothing to list and no help to open over it.
func TestHintsEmptyWhileWorking(t *testing.T) {
	f := &fakeSource{
		pr:     labelledPR(),
		labels: []domain.Label{{Name: "bug"}, {Name: "wip"}},
	}
	m := openPicker(t, f, prRef(), "l")
	m, _ = m.Update(key("space"))
	m, _ = m.Update(key("enter")) // the edit cmd is deliberately not run
	if m.phase != phaseWorking {
		t.Fatalf("precondition: phase = %v, want the edit in flight", m.phase)
	}
	if hints := m.Hints(); len(hints) != 0 {
		t.Errorf("Hints() = %q while the edit is in flight, want none", hints)
	}
}

// TestDetailCapturingOnlyWhileTyping: only the composer and the review popup
// take text. Anywhere else, claiming the keys would leave ? and the root's
// keys dead; in those two, not claiming them would make ? open the help
// mid-sentence.
func TestDetailCapturingOnlyWhileTyping(t *testing.T) {
	for md, m := range inEveryMode(t) {
		want := md == modeCompose || md == modeSubmit
		if got := m.Capturing(); got != want {
			t.Errorf("%v: Capturing() = %v, want %v", md, got, want)
		}
	}
}

// TestTypingBarsLeaveHelpOff: ? is a character while the user types, so a
// bar that offered it there would promise a key that types instead.
func TestTypingBarsLeaveHelpOff(t *testing.T) {
	ms := inEveryMode(t)
	help := i18n.T("footer.help")
	for _, md := range []mode{modeCompose, modeSubmit} {
		if view := ansi.Strip(ms[md].View()); strings.Contains(view, help) {
			t.Errorf("%v offers %q while taking text:\n%s", md, help, view)
		}
	}
	if view := ansi.Strip(ms[modePick].View()); !strings.Contains(view, help) {
		t.Errorf("the picker's bar dropped %q:\n%s", help, view)
	}
}
