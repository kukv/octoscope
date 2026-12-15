package gql

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"time"
)

//go:embed work.graphql
var workQuery string

type workResponse struct {
	Data struct {
		Results searchConnection `json:"results"`
	} `json:"data"`
}

// searchConnection is what work.graphql selects on the search itself, around
// the nodes.
type searchConnection struct {
	IssueCount int `json:"issueCount"`
	PageInfo   struct {
		HasNextPage bool   `json:"hasNextPage"`
		EndCursor   string `json:"endCursor"`
	} `json:"pageInfo"`
	Nodes []SearchItem `json:"nodes"`
}

// SearchResults is one page of a search. IssueCount is every match, which
// can run past what GitHub lets a search page through; HasNextPage says
// whether EndCursor can be asked for again.
type SearchResults struct {
	Items       []SearchItem
	IssueCount  int
	HasNextPage bool
	EndCursor   string
}

// SearchItem is one row of a GitHub issue search, as work.graphql selects it.
type SearchItem struct {
	Typename       string    `json:"__typename"`
	Number         int       `json:"number"`
	Title          string    `json:"title"`
	State          string    `json:"state"`
	URL            string    `json:"url"`
	IsDraft        bool      `json:"isDraft"`
	BodyText       string    `json:"bodyText"`
	UpdatedAt      time.Time `json:"updatedAt"`
	ReviewDecision string    `json:"reviewDecision"`
	HeadRefName    string    `json:"headRefName"`
	BaseRefName    string    `json:"baseRefName"`
	Additions      int       `json:"additions"`
	Deletions      int       `json:"deletions"`
	Author         Author    `json:"author"`
	Repository     struct {
		NameWithOwner string `json:"nameWithOwner"`
	} `json:"repository"`
	Labels struct {
		Nodes []Label `json:"nodes"`
	} `json:"labels"`
	Commits lastCommit `json:"commits"`
}

// lastCommit is the commits(last: 1) the list and item documents select:
// GitHub hangs the roll-up off the head commit, not the pull request.
type lastCommit struct {
	Nodes []struct {
		Commit struct {
			StatusCheckRollup *struct {
				Contexts struct {
					TotalCount                 int            `json:"totalCount"`
					CheckRunCountsByState      []StateCount   `json:"checkRunCountsByState"`
					StatusContextCountsByState []StateCount   `json:"statusContextCountsByState"`
					Nodes                      []CheckContext `json:"nodes"`
				} `json:"contexts"`
			} `json:"statusCheckRollup"`
		} `json:"commit"`
	} `json:"nodes"`
}

// CheckRollup is a commit's roll-up. Contexts holds only the first page; the
// counts and TotalCount cover every context, the ones past that page too.
type CheckRollup struct {
	Contexts            []CheckContext
	CheckRunCounts      []StateCount
	StatusContextCounts []StateCount
	TotalCount          int
}

// StateCount is how many contexts are in one state. A CheckRun's state is
// its conclusion once it has completed and its status until then.
type StateCount struct {
	State string `json:"state"`
	Count int    `json:"count"`
}

func (c lastCommit) rollup() CheckRollup {
	var r CheckRollup
	for _, commit := range c.Nodes {
		if rollup := commit.Commit.StatusCheckRollup; rollup != nil {
			r.Contexts = append(r.Contexts, rollup.Contexts.Nodes...)
			r.CheckRunCounts = append(r.CheckRunCounts, rollup.Contexts.CheckRunCountsByState...)
			r.StatusContextCounts = append(r.StatusContextCounts, rollup.Contexts.StatusContextCountsByState...)
			r.TotalCount += rollup.Contexts.TotalCount
		}
	}
	return r
}

type CheckContext struct {
	Typename   string `json:"__typename"`
	Name       string `json:"name"`
	Context    string `json:"context"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	State      string `json:"state"`
}

// SearchItems runs one GitHub issue search and returns its first page: the
// Work board's columns, which never ask for a second.
func (c *Client) SearchItems(ctx context.Context, search string) ([]SearchItem, error) {
	page, err := c.SearchPage(ctx, search, "")
	if err != nil {
		return nil, err
	}
	return page.Items, nil
}

// SearchPage runs one GitHub issue search and returns the page that starts
// at after, the EndCursor of the page before; empty asks for the first. The
// query is the user's, so a rejected one is an ordinary failure to report
// rather than a broken document.
//
// There is no partial body worth salvaging, unlike RepoCounts: a search has
// one result set, and half of one would be read as "that is all there is".
// The error carries what GitHub said, which is what a user has to act on.
func (c *Client) SearchPage(ctx context.Context, search, after string) (SearchResults, error) {
	vars := []Var{S("search", search)}
	// after is left out rather than sent empty: null is what asks for the
	// first page, and "" is a cursor GitHub never handed out.
	if after != "" {
		vars = append(vars, S("after", after))
	}
	out, err := c.Read(ctx, workQuery, vars...)
	if err != nil {
		return SearchResults{}, err
	}
	var resp workResponse
	if err := json.Unmarshal(out, &resp); err != nil {
		return SearchResults{}, fmt.Errorf("parse search: %w", err)
	}
	r := resp.Data.Results
	return SearchResults{
		Items:       r.Nodes,
		IssueCount:  r.IssueCount,
		HasNextPage: r.PageInfo.HasNextPage,
		EndCursor:   r.PageInfo.EndCursor,
	}, nil
}

func (n SearchItem) StatusCheckRollup() CheckRollup {
	return n.Commits.rollup()
}
