package gql

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const workJSON = `{"data":{"results":{"nodes":[
  {"__typename":"PullRequest","number":12,"title":"fix the thing",
   "url":"https://github.com/kukv/octoscope/pull/12","isDraft":false,
   "updatedAt":"2026-09-06T12:00:00Z","reviewDecision":"REVIEW_REQUIRED",
   "author":{"login":"someone"},
   "repository":{"nameWithOwner":"kukv/octoscope"},
   "commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"nodes":[
      {"__typename":"CheckRun","conclusion":"SUCCESS","status":"COMPLETED"},
      {"__typename":"CheckRun","conclusion":"","status":"IN_PROGRESS"},
      {"__typename":"CheckRun","conclusion":"FAILURE","status":"COMPLETED"}
   ]}}}}]}},
  {"__typename":"Issue","number":7,"title":"an issue",
   "url":"https://github.com/kukv/octoscope/issues/7",
   "updatedAt":"2026-09-05T12:00:00Z","author":{"login":"kukv"},
   "repository":{"nameWithOwner":"kukv/octoscope"}}
]}}}`

func TestASearchResultParsesIntoSearchItems(t *testing.T) {
	t.Parallel()

	f := &fake{body: []byte(workJSON)}
	c := f.client()

	items, err := c.SearchItems(context.Background(), "is:open is:pr review-requested:@me")
	if err != nil {
		t.Fatalf("SearchItems: %v", err)
	}
	if !slices.Contains(f.vars[0], S("search", "is:open is:pr review-requested:@me")) {
		t.Errorf("vars %v carry no search variable for the query given", f.vars[0])
	}
	if len(items) != 2 {
		t.Fatalf("the result holds %d items, want 2", len(items))
	}

	item := items[0]
	if item.Typename != "PullRequest" {
		t.Errorf("typename: got %q, want PullRequest", item.Typename)
	}
	if item.Repository.NameWithOwner != "kukv/octoscope" {
		t.Errorf("repo: got %q, want kukv/octoscope", item.Repository.NameWithOwner)
	}
	if item.ReviewDecision != "REVIEW_REQUIRED" {
		t.Errorf("review decision: got %q, want REVIEW_REQUIRED", item.ReviewDecision)
	}
	contexts := item.StatusCheckRollup().Contexts
	if len(contexts) != 3 {
		t.Errorf("checks: got %d contexts, want 3", len(contexts))
	}

	if items[1].Typename != "Issue" {
		t.Errorf("second item: got %q, want Issue", items[1].Typename)
	}
}

func TestSearchItemsReportsAFailure(t *testing.T) {
	t.Parallel()

	c := &Client{Do: func(context.Context, string, []Var) ([]byte, error) { return []byte("not json"), nil }}

	if _, err := c.SearchItems(context.Background(), "is:open assignee:@me"); err == nil {
		t.Error("SearchItems accepted a body that is not JSON")
	}
}

func TestStatusCheckContextsWithNoRollupIsEmpty(t *testing.T) {
	t.Parallel()

	const noRollupJSON = `{"data":{"results":{"nodes":[
	  {"__typename":"PullRequest","number":1,"title":"no checks yet",
	   "url":"https://github.com/kukv/octoscope/pull/1","isDraft":false,
	   "updatedAt":"2026-09-06T12:00:00Z","reviewDecision":"",
	   "author":{"login":"someone"},
	   "repository":{"nameWithOwner":"kukv/octoscope"},
	   "commits":{"nodes":[{"commit":{"statusCheckRollup":null}}]}}
	]}}}`

	c := &Client{Do: func(context.Context, string, []Var) ([]byte, error) { return []byte(noRollupJSON), nil }}

	items, err := c.SearchItems(context.Background(), "is:open is:pr review-requested:@me")
	if err != nil {
		t.Fatalf("SearchItems: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("the result holds %d items, want 1", len(items))
	}
	if got := items[0].StatusCheckRollup().Contexts; len(got) != 0 {
		t.Errorf("contexts = %+v, want none", got)
	}
}

// TestStatusCheckContextsKeepsEachShapesOwnFields covers the field the two
// rollup shapes spell differently: a CheckRun calls its name "name", a
// StatusContext calls it "context". Reading only one of them leaves half the
// drawer's list blank once the gateway names each check.
func TestStatusCheckContextsKeepsEachShapesOwnFields(t *testing.T) {
	t.Parallel()

	const namedJSON = `{"data":{"results":{"nodes":[
	  {"__typename":"PullRequest","number":1,"title":"named checks",
	   "url":"https://github.com/kukv/octoscope/pull/1","isDraft":false,
	   "bodyText":"the body","updatedAt":"2026-09-06T12:00:00Z","reviewDecision":"",
	   "author":{"login":"someone"},
	   "repository":{"nameWithOwner":"kukv/octoscope"},
	   "commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"nodes":[
	      {"__typename":"CheckRun","name":"build","conclusion":"SUCCESS","status":"COMPLETED"},
	      {"__typename":"StatusContext","context":"ci/legacy","state":"FAILURE"}
	   ]}}}}]}}
	]}}}`

	c := &Client{Do: func(context.Context, string, []Var) ([]byte, error) { return []byte(namedJSON), nil }}

	items, err := c.SearchItems(context.Background(), "is:open is:pr review-requested:@me")
	if err != nil {
		t.Fatalf("SearchItems: %v", err)
	}
	item := items[0]
	want := []CheckContext{
		{Typename: "CheckRun", Name: "build", Status: "COMPLETED", Conclusion: "SUCCESS"},
		{Typename: "StatusContext", Context: "ci/legacy", State: "FAILURE"},
	}
	if got := item.StatusCheckRollup().Contexts; !reflect.DeepEqual(got, want) {
		t.Errorf("contexts = %+v, want %+v", got, want)
	}
	if item.BodyText != "the body" {
		t.Errorf("body = %q, want the body the drawer shows", item.BodyText)
	}
}

// querySelections is the query document with its comments stripped. A field
// name mentioned only in prose must not count as selected.
var querySelections = regexp.MustCompile(`(?m)#.*$`).ReplaceAllString(workQuery, "")

// asksFor reports whether the query document selects the field name, as a
// whole word: "status" must not be satisfied by "statusCheckRollup".
func asksFor(name string) bool {
	return regexp.MustCompile(`(^|\W)` + regexp.QuoteMeta(name) + `(\W|$)`).MatchString(querySelections)
}

// jsonNames collects the JSON field names of t and of every struct reachable
// through it.
func jsonNames(t reflect.Type) []string {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}
	var names []string
	for i := range t.NumField() {
		f := t.Field(i)
		if tag := f.Tag.Get("json"); tag != "" {
			names = append(names, tag)
		}
		names = append(names, jsonNames(f.Type)...)
	}
	return names
}

// TestTheQueryAsksForEveryFieldWeParse ties work.graphql to the structs
// SearchPage unmarshals into. A field the query stops selecting still parses,
// as a zero value that looks like real data -- an empty title, a draft that
// is never a draft -- and no other test notices.
func TestTheQueryAsksForEveryFieldWeParse(t *testing.T) {
	t.Parallel()

	names := jsonNames(reflect.TypeOf(searchConnection{}))
	names = append(names, jsonNames(reflect.TypeOf(CheckContext{}))...)
	if len(names) < 15 {
		t.Fatalf("walked only %d fields (%v); the walk is not reaching the nested structs", len(names), names)
	}
	for _, name := range names {
		if !asksFor(name) {
			t.Errorf("the query never selects %q, so it always parses as a zero value", name)
		}
	}
}

// TestTheQueryCarriesTheAliasWeReadBack guards the other seam:
// ListWorkSection reads the column out of "results", and a document that
// aliased the search differently would read back empty rather than failing.
func TestTheQueryCarriesTheAliasWeReadBack(t *testing.T) {
	t.Parallel()

	if !strings.Contains(workQuery, "results: search(") {
		t.Errorf("the query has no search aliased %q:\n%s", "results", workQuery)
	}
}

// GitHub caps a labels connection's first at 100; asking for less silently
// drops labels past that count.
func TestWorkQueryAsksForAsManyLabelsAsGitHubAllows(t *testing.T) {
	t.Parallel()

	if strings.Contains(workQuery, "labels(first: 10)") {
		t.Error("work.graphql still asks for 10 labels; GitHub allows 100")
	}
	if n := strings.Count(workQuery, "labels(first: 100)"); n != 2 {
		t.Errorf("labels(first: 100) appears %d times, want 2 (PullRequest and Issue)", n)
	}
}

// 101 is refused outright with EXCESSIVE_PAGINATION, failing the whole
// document.
func TestNoConnectionAsksForMoreThanGitHubAllows(t *testing.T) {
	t.Parallel()

	docs := map[string]string{
		"work.graphql":   workQuery,
		"checks.graphql": checksQuery,
		"review.graphql": reviewContextQuery,
	}
	re := regexp.MustCompile(`first:\s*(\d+)`)
	for name, doc := range docs {
		for _, m := range re.FindAllStringSubmatch(doc, -1) {
			n, err := strconv.Atoi(m[1])
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if n > 100 {
				t.Errorf("%s: %s exceeds GitHub's cap of 100", name, m[0])
			}
		}
	}
}

// A recording is the only way to know the alias the query declares still
// matches the key the answer carries.
func TestSearchItemsParsesARecordedResponse(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile("testdata/work_section.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	var doc struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal recording: %v", err)
	}
	gotAliases := make([]string, 0, len(doc.Data))
	for k := range doc.Data {
		gotAliases = append(gotAliases, k)
	}
	slices.Sort(gotAliases)
	if !slices.Equal(gotAliases, []string{"results"}) {
		t.Errorf("recorded aliases = %v, want [results]", gotAliases)
	}

	c := fileClient(t, "testdata/work_section.json")
	// The recording was taken with the assigned column's own query.
	items, err := c.SearchItems(context.Background(), "is:open assignee:@me")
	if err != nil {
		t.Fatalf("SearchItems: %v", err)
	}
	if len(items) == 0 {
		t.Fatal("no items parsed out of the recording")
	}
	typenames := map[string]bool{}
	for _, item := range items {
		typenames[item.Typename] = true
		if item.Repository.NameWithOwner == "" {
			t.Errorf("%q has no repo; the card cannot be opened", item.Title)
		}
		if item.Number == 0 {
			t.Errorf("%q has no number", item.Title)
		}
		if item.URL == "" {
			t.Errorf("%q has no url", item.Title)
		}
		// The recording is is:open assignee:@me, so anything else means the
		// fixture predates the state field and was not re-recorded.
		if item.State != "OPEN" {
			t.Errorf("%q came back %q; re-record work_section.json", item.Title, item.State)
		}
	}
	// The assigned column is the one recorded because it mixes the two
	// shapes: a recording of pull requests alone never runs the Issue branch.
	if !typenames["PullRequest"] || !typenames["Issue"] {
		t.Errorf("the recording holds only %v; it must exercise both branches", typenames)
	}
}

// The Work board's cards are summed from the counts by state, because the
// contexts are one page of a hundred. A count that stops decoding leaves
// every card at zero checks while the drawer still names them.
func TestTheSearchRollupCountsCoverEveryContext(t *testing.T) {
	t.Parallel()

	c := fileClient(t, "testdata/work_section.json")
	items, err := c.SearchItems(context.Background(), "is:open assignee:@me")
	if err != nil {
		t.Fatalf("SearchItems: %v", err)
	}
	var sawChecks bool
	for _, item := range items {
		r := item.StatusCheckRollup()
		if len(r.Contexts) == 0 {
			continue
		}
		sawChecks = true
		sum := 0
		for _, s := range slices.Concat(r.CheckRunCounts, r.StatusContextCounts) {
			sum += s.Count
		}
		if sum != r.TotalCount || sum < len(r.Contexts) {
			t.Errorf("#%d: counts by state add up to %d of %d contexts (%d named), want all of them",
				item.Number, sum, r.TotalCount, len(r.Contexts))
		}
	}
	if !sawChecks {
		t.Error("no pull request in the recording has checks; re-record work_section.json with one that does")
	}
}

// The Work board is always is:open, but the same document answers the Search
// tab, whose results carry closed and merged items.
func TestTheSearchDocumentSelectsTheState(t *testing.T) {
	t.Parallel()

	prBlock, issueBlock := onTypeBlocks(t, workQuery)
	if !strings.Contains(prBlock, "state") {
		t.Errorf("the PullRequest selection does not ask for state:\n%s", prBlock)
	}
	if !strings.Contains(issueBlock, "state") {
		t.Errorf("the Issue selection does not ask for state:\n%s", issueBlock)
	}
}

func TestAMergedPullRequestComesBackMerged(t *testing.T) {
	t.Parallel()

	const merged = `{"data":{"results":{"nodes":[
	  {"__typename":"PullRequest","number":9,"title":"merged one","state":"MERGED",
	   "url":"https://github.com/kukv/octoscope/pull/9",
	   "updatedAt":"2026-09-06T12:00:00Z","author":{"login":"kukv"},
	   "repository":{"nameWithOwner":"kukv/octoscope"}}
	]}}}`

	c := &Client{Do: func(context.Context, string, []Var) ([]byte, error) { return []byte(merged), nil }}
	items, err := c.SearchItems(context.Background(), "is:open assignee:@me")
	if err != nil {
		t.Fatalf("SearchItems: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("got %d items, want 1", len(items))
	}
	if items[0].State != "MERGED" {
		t.Errorf("State = %q, want MERGED", items[0].State)
	}
}

// onTypeBlocks cuts the document into what it selects for a pull request and
// what it selects for an issue. Searching the whole document for "state"
// would pass while only one of the two branches asked for it.
func onTypeBlocks(t *testing.T, doc string) (pr, issue string) {
	t.Helper()

	prAt := strings.Index(doc, "... on PullRequest")
	issueAt := strings.Index(doc, "... on Issue")
	if prAt < 0 || issueAt < 0 || prAt > issueAt {
		t.Fatalf("the document does not hold a PullRequest block before an Issue block:\n%s", doc)
	}
	// The fragments below the query select a field called "state" of their
	// own (StatusContext). An Issue block that ran to the end of the
	// document would find it and pass whatever the Issue itself selects.
	end := strings.Index(doc[issueAt:], "\nfragment ")
	if end < 0 {
		t.Fatalf("the document has no fragment after the Issue block:\n%s", doc)
	}
	return doc[prAt:issueAt], doc[issueAt : issueAt+end]
}

// The recording exercises a user's own query, not the fixed board searches.
func TestSearchItemsParsesARecordedSearch(t *testing.T) {
	t.Parallel()

	c := fileClient(t, "testdata/search_items.json")
	items, err := c.SearchItems(context.Background(), "repo:kukv/octoscope")
	if err != nil {
		t.Fatalf("SearchItems: %v", err)
	}
	if len(items) == 0 {
		t.Fatal("no items parsed out of the recording")
	}
	states := map[string]bool{}
	for _, item := range items {
		states[item.State] = true
		if item.Repository.NameWithOwner == "" {
			t.Errorf("%q has no repo; the row cannot be opened", item.Title)
		}
	}
	// The recording was taken with no state qualifier, so it holds more than
	// open ones. A recording that lost that would stop testing the state.
	if len(states) < 2 {
		t.Errorf("the recording holds only %v; re-record it over open and closed items", states)
	}
}

const pagedJSON = `{"data":{"results":{
  "issueCount":123,
  "pageInfo":{"hasNextPage":true,"endCursor":"Y3Vyc29yOjUw"},
  "nodes":[
    {"__typename":"Issue","number":7,"title":"an issue","state":"OPEN",
     "url":"https://github.com/kukv/octoscope/issues/7",
     "updatedAt":"2026-09-05T12:00:00Z","author":{"login":"kukv"},
     "repository":{"nameWithOwner":"kukv/octoscope"}}
]}}}`

// The Search tab's count and its "there is more" both come from the answer:
// issueCount is every match, pageInfo says whether another page can be asked
// for. Losing either puts a guess back on screen.
func TestASearchPageCarriesTheTotalAndTheNextCursor(t *testing.T) {
	t.Parallel()

	f := &fake{body: []byte(pagedJSON)}
	page, err := f.client().SearchPage(t.Context(), "is:open", "")
	if err != nil {
		t.Fatalf("SearchPage: %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].Number != 7 {
		t.Errorf("items = %+v, want the one node", page.Items)
	}
	if page.IssueCount != 123 {
		t.Errorf("IssueCount = %d, want 123", page.IssueCount)
	}
	if !page.HasNextPage || page.EndCursor != "Y3Vyc29yOjUw" {
		t.Errorf("page info = %v %q, want the next page and its cursor", page.HasNextPage, page.EndCursor)
	}
}

// null is what asks GitHub for the first page; an empty after is a cursor
// it never handed out.
func TestTheFirstPageSendsNoCursor(t *testing.T) {
	t.Parallel()

	f := &fake{body: []byte(pagedJSON)}
	if _, err := f.client().SearchPage(t.Context(), "is:open", ""); err != nil {
		t.Fatalf("SearchPage: %v", err)
	}
	for _, v := range f.vars[0] {
		if v.Name == "after" {
			t.Errorf("the first page sent after=%q", v.Str)
		}
	}
}

// A page past the first starts where the one before it ended. Sending the
// search without the cursor would answer with the first page again, and the
// tab would append the same fifty items a second time.
func TestALaterPageSendsTheCursorItWasGiven(t *testing.T) {
	t.Parallel()

	f := &fake{body: []byte(pagedJSON)}
	if _, err := f.client().SearchPage(t.Context(), "is:open", "Y3Vyc29yOjUw"); err != nil {
		t.Fatalf("SearchPage: %v", err)
	}
	if !slices.Contains(f.vars[0], S("after", "Y3Vyc29yOjUw")) {
		t.Errorf("vars %v carry no after for the cursor given", f.vars[0])
	}
	if !slices.Contains(f.vars[0], S("search", "is:open")) {
		t.Errorf("vars %v lost the search itself", f.vars[0])
	}
}

// The variable the Go side sends has to be one the document declares and
// hands to search(): an undeclared $after is a validation error, and a
// declared one search() never reads pages nothing.
func TestTheSearchDocumentPagesWithAfter(t *testing.T) {
	t.Parallel()

	if !regexp.MustCompile(`query\s*\([^)]*\$after:\s*String[^!]`).MatchString(querySelections) {
		t.Errorf("work.graphql does not declare a nullable $after:\n%s", workQuery)
	}
	if !regexp.MustCompile(`search\([^)]*after:\s*\$after`).MatchString(querySelections) {
		t.Errorf("work.graphql does not pass $after to search():\n%s", workQuery)
	}
}

// The Work board still reads one page: SearchItems is the first page's
// items, whatever else the answer carries.
func TestSearchItemsIsTheFirstPage(t *testing.T) {
	t.Parallel()

	f := &fake{body: []byte(pagedJSON)}
	items, err := f.client().SearchItems(t.Context(), "is:open")
	if err != nil {
		t.Fatalf("SearchItems: %v", err)
	}
	if len(items) != 1 {
		t.Errorf("items = %+v, want the page's one node", items)
	}
	for _, v := range f.vars[0] {
		if v.Name == "after" {
			t.Errorf("the Work board's search sent after=%q", v.Str)
		}
	}
}
