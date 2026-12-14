# Search: 51 件目以降を取る 実装計画

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Search タブでカーソルが結果の末尾に来たら次の 50 件を取って足し、件数表示を GitHub の総件数から出す。

**Architecture:** `work.graphql` に `$first` / `$after` と `issueCount` / `pageInfo` を足し、`gql.SearchPage` を返す。gateway が 1 ページの件数（50）を持ち、`domain.SearchPage` と不透明な `domain.PageCursor` に変換する。Search タブは `next` カーソルを持ち、j で最後の行に着いたら次ページを取って `items` に足す。

**Tech Stack:** Go / Bubble Tea v2（`charm.land/*/v2`）/ GitHub GraphQL

**Spec:** `docs/superpowers/specs/2026-12-15-search-paging-design.md`

## Global Constraints

- **`make check` が通らない状態でコミットしない。** 各タスクの最後は `make check`
- テストでネットワークもサブプロセスも叩かない（`.claude/rules/testing.md`）。録り直し（Task 1）だけが `gh api` を叩く
- 新しく書いたテストは、検証対象を一時的に壊して落ちることを確認してからコミットする
- `//nolint` を足さない。コードのコメントは英語で、計画・設計書への参照を書かない
- 画面の文字列は `internal/i18n` の en / ja 両カタログに足す
- 1 ページの件数は **50**。定数は gateway に 1 つだけ置き、Work ボードと Search の両方がそれを使う
- `after` が空のときは変数を送らない（GraphQL の null。空文字はカーソルとして不正）
- 表示用の上限定数（`searchCap`）と `search.result_count_capped` は削除する

## Review Focus

1. **新しい検索や `r` を押したあとに古い続きが返ってくる** → 捨てる（`gen` が違う）。Task 3 `TestAnOldPageIsDropped`
2. **続きの取得中にもう一度 j を押す** → 2 本目を投げない。Task 3 `TestTheNextPageIsAskedForOnce`
3. **続きの取得に失敗する** → 取れた行は残し、notice に出し、末尾で j を押すと再試行する。Task 3 `TestAFailedPageKeepsWhatWasShown`
4. **ページの間で項目が動き、同じ項目が 2 ページに出る**（更新日順の検索で起きる）→ 2 回目は足さない。Task 3 `TestAnItemOnTwoPagesIsShownOnce`
5. **`issueCount` が 1000 を超えるが 1000 件目で `hasNextPage` が false** → 「1000 of 5000」で止まり、取りに行かない。Task 3 `TestNoNextPageMeansNoFetch`

---

### Task 1: GitHub アクセス層でページを返す

**Files:**
- Modify: `internal/github/gql/work.graphql`、`internal/github/gql/search.go`
- Modify: `internal/github/gql/testdata/search_items.json`（録り直し）、`internal/github/gql/testdata/README.md`
- Modify: `internal/app/adapter/gateway/gh/backend.go`（`crossRepoLister`）、`internal/app/adapter/gateway/gh/work.go`
- Test: `internal/github/gql/search_test.go`、`internal/github/cli/graphql_test.go`、`internal/app/adapter/gateway/gh/work_test.go`、`errors_test.go`（フェイクの署名）

**Interfaces:**
- Produces:
  - `work.graphql`: `query ($search: String!, $first: Int!, $after: String)`、`search(type: ISSUE, first: $first, after: $after, query: $search) { issueCount pageInfo { hasNextPage endCursor } nodes { ...WorkItem } }`。冒頭のコメント「search is not paged」は今の事情に書き直す
  - `type SearchPage struct { Items []SearchItem; Total int; EndCursor string; HasNextPage bool }`
  - `func (c *Client) SearchItems(ctx context.Context, search string, first int, after string) (SearchPage, error)`
  - gateway の `crossRepoLister.SearchItems` も同じ署名。gateway に `const searchPageSize = 50`（コメントで「Work の列とSearch の 1 ページが同じ数である理由」を書く）。この時点では `Gateway.SearchItems(ctx, query)` の署名は変えず、`searchPageSize, ""` で呼んで `page.Items` を返す

- [ ] **Step 1: 録り直す**（ネットワークを使う唯一の手順）

```bash
gh api graphql -F query=@internal/github/gql/work.graphql \
  -f search='repo:kukv/octoscope' -F first=50 | jq . > internal/github/gql/testdata/search_items.json
```

  `issueCount` が 50 を超え、`hasNextPage: true` と `endCursor` が入っていることを `jq '.data.results | {issueCount, pageInfo}'` で確かめる。README の `search_items.json` 節に、録った日（2026-12-15）・コマンド・件数の内訳を更新する。中身は自分の公開リポジトリだけなので絞り込みは不要だが、本文を一度読む

- [ ] **Step 2: 失敗するテストを書く**
  - gql `TestSearchItemsParsesARecordedSearch` を拡張: `page.Total > len(page.Items)`、`page.HasNextPage`、`page.EndCursor != ""`
  - gql `TestTheFirstPageSendsNoCursor`: フェイクの vars に `N("first", 50)` があり、`after` という名前の変数が無い
  - gql `TestALaterPageSendsTheCursor`: `after="abc"` で呼ぶと vars に `S("after", "abc")` がある
  - gateway `TestWorkColumnsAndSearchAskForTheSamePageSize`: `ListWorkSection` と `SearchItems` がバックエンドに渡した `first` が等しく、50
- [ ] **Step 3: 失敗を確かめる** — `go test ./internal/github/... ./internal/app/adapter/...`（コンパイルエラーで落ちる）
- [ ] **Step 4: 実装**。`schema_test.go` が `issueCount` / `pageInfo` を通すこと（`schema.json` にはすでにある）
- [ ] **Step 5: 通す** — `make check`
- [ ] **Step 6: 壊して確かめる** — `after` を空でも送るようにして `TestTheFirstPageSendsNoCursor` が落ちるのを見て戻す
- [ ] **Step 7: コミット** — `feat(gql): page the issue search and report its total (#178)`

---

### Task 2: port をページに変える

**Files:**
- Modify: `internal/app/domain/work.go`（`SearchPage`）、`internal/app/domain/handle.go`（`PageCursor`）
- Modify: `internal/app/adapter/gateway/gh/work.go`、`internal/app/usecase/search.go`
- Modify: `internal/app/presentation/tui/search/search.go`（`searcher` と `runSearch` を新署名に合わせるだけ。振る舞いは変えない）
- Test: `internal/app/usecase/search_test.go`、`internal/app/adapter/gateway/gh/work_test.go`、`internal/app/presentation/tui/search/search_test.go`、`internal/app/presentation/tui/root/root_test.go`、`scenario_test.go`（フェイクの署名）
- domain の struct タグ検査が公開 struct の一覧を持っているので、`SearchPage` をその一覧に足す（落ちたテストが場所を教える）

**Interfaces:**
- Consumes: Task 1 の `gql.SearchPage`、`searchPageSize`
- Produces:
  - `domain.PageCursor string` — handle.go の型の並びに足す。ゼロ値は「続きなし」と doc に書く
  - `type SearchPage struct { Items []WorkItem; Total int; Next PageCursor }`
  - `func (g *Gateway) SearchItems(ctx context.Context, query string, after domain.PageCursor) (domain.SearchPage, error)` — `HasNextPage` が false なら `Next` は空
  - `usecase.itemSearcher` / `func (u *Usecase) SearchItems(ctx, query string, after domain.PageCursor) (domain.SearchPage, error)`
  - `search.searcher` も同じ署名

- [ ] **Step 1: 失敗するテストを書く**
  - gateway `TestTheLastPageHasNoNext`: バックエンドが `HasNextPage: false, EndCursor: "x"` を返すと `Next == ""`
  - gateway `TestTheCursorGoesBackToTheBackend`: `SearchItems(ctx, q, "abc")` でバックエンドに `after == "abc"` が届き、戻りの `Next` が `EndCursor`、`Total` が `Total`
  - usecase `TestSearchItemsReachesTheGitHubLayer` を新署名で（`after` が素通しされる）
- [ ] **Step 2: 失敗を確かめる** — `go test ./internal/app/...`
- [ ] **Step 3: 実装**。Search タブは `runSearch` で `""` を渡し `page.Items` を使う（Task 3 まで見た目は変わらない）
- [ ] **Step 4: 通す** — `make check`。golden に差分が出ないこと
- [ ] **Step 5: 壊して確かめる** — `HasNextPage` を見ずに `EndCursor` を入れて `TestTheLastPageHasNoNext` が落ちるのを見て戻す
- [ ] **Step 6: コミット** — `refactor(search): return a page of results through the port (#178)`

---

### Task 3: Search タブで続きを取る

**Files:**
- Modify: `internal/app/presentation/tui/search/search.go`、`internal/app/presentation/tui/search/render.go`
- Modify: `internal/i18n/locales/active.en.yaml`、`internal/i18n/locales/active.ja.yaml`
- Test: `internal/app/presentation/tui/search/search_test.go`、`render_test.go`、`golden_test.go`、`testdata/*.golden`

**Interfaces:**
- Consumes: Task 2 の `domain.SearchPage`、`domain.PageCursor`、`searcher`
- Produces（パッケージ内）:
  - Model のフィールド: `total int`、`next domain.PageCursor`、`more bool`（次ページの取得中）
  - `itemsMsg` に `total int; next domain.PageCursor` を足す。次ページ用に `moreMsg{gen int; page domain.SearchPage}` と `moreErrMsg{gen int; err error}` を分ける（`.claude/rules/tui.md`: 表示場所が違う失敗はメッセージ型を分ける。最初の失敗は結果欄を空にし、続きの失敗は行を残す）
  - `func (m Model) maybeMore() (Model, tea.Cmd)` — `m.sel == len(m.items)-1 && m.next != "" && !m.more` のときだけ `m.more = true` にして次ページの cmd を返す
  - `func runMore(src searcher, query string, after domain.PageCursor, gen int) tea.Cmd`
- 振る舞い:
  - `handleResultKey` の j / down: 移動したあとに `maybeMore()`。すでに末尾で j を押した場合も呼ぶ（再試行になる）
  - `startSearch` は `total` / `next` / `more` を 0 に戻す
  - `moreMsg`: `gen` が違えば捨てる。`items` に足すとき、すでにある `Ref` は足さない。`next` を更新し `more = false`
  - `moreErrMsg`: `gen` が違えば捨てる。`more = false`。致命的なら `FatalMsg`、そうでなければ `notice`。`items` は触らない
  - 描画: `more` のとき、結果表の最後（窓に収まる行数の内側）に `spin.View() + " " + i18n.T("search.loading_more")` の 1 行。`resultRows` の予算を超えないこと
  - 件数: `next == ""` なら今の `search.result_count`。それ以外は `search.result_count_partial`（`{{.Shown}}` / `{{.Total}}`）。バッジは `next == ""` なら `len(items)`、それ以外は `fmt.Sprintf("%d/%d", len(items), total)`
  - `searchCap` と `result_count_capped` とそのカタログのコメントを削除
- カタログの文言:
  - en: `loading_more: "loading more..."`（`common.loading` の `"loading..."` に揃える）、`result_count_partial: "{{.Shown}} of {{.Total}} results"`
  - ja: `loading_more` は `common.loading` の ja の綴りに揃えて「続きを」を前に付ける、`result_count_partial: "{{.Total}} 件中 {{.Shown}} 件"`

- [ ] **Step 1: 失敗するテストを書く**（`fakeSource.SearchItems` を「呼ばれた `after` を記録し、`after` ごとに別のページを返す」形にする）
  - `TestReachingTheLastRowAsksForTheNextPage`: 1 ページ目 2 件・`next="p2"` で、j を 1 回 → cmd を解決すると `after == "p2"` で呼ばれ、3 件目が `View()` に出る
  - `TestTheNextPageIsAskedForOnce`: 末尾で j を 2 回押しても、2 回目の cmd は nil（`searches` が 1 増えるだけ）
  - `TestNoNextPageMeansNoFetch`: `next == ""` なら末尾で j を押しても cmd は nil
  - `TestAnOldPageIsDropped`: 続きを頼んだあとに `r` を押し、古い `moreMsg` を渡しても `items` は新しい 1 ページ目のまま
  - `TestAFailedPageKeepsWhatWasShown`: `moreErrMsg` のあと、`items` は 2 件のまま、notice が `View()` に出て、もう一度 j で cmd が返る
  - `TestAnItemOnTwoPagesIsShownOnce`: 2 ページ目に 1 ページ目と同じ `Ref` が 1 件あると、足されるのは残りだけ
  - render `TestThePartialCountNamesTheTotal`: `total=1234`・`next` あり・50 件で、`View()` に `50 of 1234 results` と `50/1234` が出る。`next` なしでは `50 results` で `/` が出ない（既存の `50+` のテストはこれで置き換える）
  - golden: 状態 `more`（`goldenItems()`・`total=120`・`next` あり・`more=true`）を en / ja × 160 / 120 / 80 で足す。`goldenModel` と同じく、フィールドの代入ではなく `Update` に `itemsMsg` と j を通して作る
- [ ] **Step 2: 失敗を確かめる** — `go test ./internal/app/presentation/tui/search/`
- [ ] **Step 3: 実装**
- [ ] **Step 4: golden を録る** — `make golden`。差分を `cat -v` で見て、ja 80 桁で行が崩れていないこと、`more` 以外の golden の差分が件数表示だけであることを確かめる
- [ ] **Step 5: 通す** — `make check`
- [ ] **Step 6: 壊して確かめる** — `maybeMore` の `!m.more` を外して `TestTheNextPageIsAskedForOnce` が落ちること、`moreMsg` の `gen` 判定を外して `TestAnOldPageIsDropped` が落ちることを見て戻す
- [ ] **Step 7: 動かして見る**（`CLAUDE.md`）— `go run ./cmd/octoscope` で `3` → `repo:kukv/octoscope` のような 50 件を超えるクエリ → j を押し続けて 51 件目以降が出ること、件数表示、読込行。`--lang ja` と 80 桁でも見る
- [ ] **Step 8: コミット** — `feat(search): fetch the next page at the end of the results (#178)`
