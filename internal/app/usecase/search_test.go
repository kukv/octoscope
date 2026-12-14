package usecase

import (
	"context"
	"slices"
	"testing"

	"github.com/kukv/octoscope/internal/app/domain"
)

type fakeSearcher struct {
	searchQuery string
	searchAfter string
	err         error
}

func (f *fakeSearcher) SearchPage(_ context.Context, query, after string) (domain.WorkPage, error) {
	f.searchQuery, f.searchAfter = query, after
	return domain.WorkPage{}, f.err
}

func TestSearchPageReachesTheGitHubLayer(t *testing.T) {
	t.Parallel()

	f := &fakeSearcher{}
	u := &Usecase{search: f}
	if _, err := u.SearchPage(t.Context(), "is:open is:pr", "CUR"); err != nil {
		t.Fatalf("SearchItems: %v", err)
	}
	if f.searchQuery != "is:open is:pr" {
		t.Errorf("the query reached the layer as %q", f.searchQuery)
	}
	if f.searchAfter != "CUR" {
		t.Errorf("the cursor reached the layer as %q", f.searchAfter)
	}
}

type fakeQueryStore struct {
	saved []domain.SavedQuery
	err   error
}

func (f *fakeQueryStore) SaveQueries(queries []domain.SavedQuery) error {
	f.saved = queries
	return f.err
}

func TestSaveQueriesReachesTheStore(t *testing.T) {
	t.Parallel()

	store := &fakeQueryStore{}
	u := &Usecase{queryStore: store}
	want := []domain.SavedQuery{{Name: "mine", Query: "is:open author:@me"}}
	if err := u.SaveQueries(want); err != nil {
		t.Fatalf("SaveQueries: %v", err)
	}
	if !slices.Equal(store.saved, want) {
		t.Errorf("store holds %+v, want %+v", store.saved, want)
	}
}
