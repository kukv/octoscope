# Search: 51 件目以降を取れるようにする（#178）実装計画

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Search の結果の最後の行で `j` を押すと、次の 50 件が下に足される。`50+` の `+` は GitHub の「続きがある」から出す。

**Architecture:** `work.graphql` が `$after` と `pageInfo` を持ち、`SearchItems` は 1 ページと次の位置（不透明な文字列。無ければ空）を返す。Search のモデルは次の位置と、表示中の結果を出した検索文字列を持ち、最後の行での `j` で続きを取って足す。画面側の `searchCap` は消す。

**Tech Stack:** Go、`charm.land/bubbletea/v2`、GitHub GraphQL

**Spec:** この計画が設計を兼ねる（小さな変更）。背景は Issue #178。

## 設計

- 問題: `work.graphql` の `first: 50` で切れ、続きを取る手段が無い。画面の `searchCap = 50` は `first` と別に書かれていて、食い違っても気づけない。ちょうど 50 件で終わる検索にも `50+` と出る
- 読み足し方の候補
  - **採用: 最後の行で `j`。** 必要なときだけ取りに行く。失敗しても、もう一度 `j` でやり直せる
  - 専用キー（`m` など）: どの行からでも押せるが、キーが増え、詳細の `m`（マージ）と紛らわしい
  - 末尾に近づいたら自動: 見るつもりの無い 50 件も取る。検索 1 回は数秒から十数秒かかり、502 もあった（`2026-09-11-fetch-failures-design.md`）
  - 却下: 最初に全件取る（最大 20 回の検索）、`first: 100`（打ち切りの位置が変わるだけ）
- `r` と、マージやレビュー提出のあとの自動更新は、最初の 50 件に戻す。カーソルは最後の行までに収める（今と同じ）。読み込み済みのページ数ぶん取り直す案は、更新のたびに待ち時間が延びるので採らない
- `first` と表示の食い違いは、画面が件数の上限を持たないことで無くす。`+` は「次の位置がある」ときだけ付け、件数は読み込んだ行数にする。続きの有無を文書が選び忘れたら落ちるテストを置く
- 変えないもの: Work ボード（1 列 50 件のまま。次の位置は gateway で捨てる）
- 残る制限: GitHub の検索の `endCursor` は先頭からの件数（`cursor:50` の base64）でしかない。読み足す前に、結果に入っていた項目がクローズされるなどして外れると、後ろの項目が前へずれ、その数だけ続きから漏れる。`r` で読み直せば出る。他人の変更でも起きるので、画面側では防げない
- 残る制限: GitHub の検索は 1000 件までしか返さない。1000 件目で `hasNextPage` が false になる（2026-12-16 に `is:open is:pr` で確認）ので、そこまで読むと `1000 results` と出る

## Global Constraints

- コードのコメントは英語。計画への参照を書かない
- port に `cursor` などの GraphQL の語を出さない。次の位置は不透明な `string`
- 並行する bool でモードを表さない（`.claude/rules/tui.md`）。`loading bool` は `phase` に置き換える
- 1 つの `tea.Cmd` で API を 2 回呼ばない
- 文字列は `en` と `ja` の両方に足す
- テストは外部に触らない。新しいテストは、対象を壊して落ちることを確かめる
- コミット前に `make check`

## Review Focus

どれも Task 2 のテストで押さえる。

1. **フィルタを変えて、まだ検索していないときに続きを取る** — 表示中の結果の検索で取る。`TestTheNextPageIsOfTheSearchOnScreen`
2. **新しい検索が失敗して前の結果が残っているときに続きを取る** — 前の結果の続きが取れる。同じテストの 2 つ目のケース
3. **続きの取得が失敗する** — 読み込み済みの行は残り、通知が出て、`j` でやり直せる。`TestAFailedNextPageKeepsTheRows`
4. **続きの取得中に `r` を押す／`j` を連打する** — 遅れて届いた続きは足されない。取得は 1 本だけ。`TestALatePageIsDropped`、`TestOnlyOnePageIsAskedForAtATime`
5. **ページの間に結果がずれ、同じ項目が 2 回返る** — 1 行にする。`TestARepeatedItemIsListedOnce`

---

### Task 1: 検索が 1 ページと次の位置を返す

**Files:**
- Modify: `internal/github/gql/work.graphql`、`internal/github/gql/search.go`
- Modify: `internal/app/domain/work.go`（`SearchPage`）、`internal/app/domain/tags_test.go`（`exported` に足す）
- Modify: `internal/app/adapter/gateway/gh/backend.go`、`internal/app/adapter/gateway/gh/work.go`
- Modify: `internal/app/usecase/search.go`、`internal/app/presentation/tui/search/search.go`（署名に合わせるだけ。`after` は `""`）
- Create: `internal/github/gql/testdata/search_page.json`、Modify: `internal/github/gql/testdata/README.md`
- Test: 上の各パッケージの既存テスト（署名に合わせる）と `internal/github/gql/search_test.go`、`internal/app/adapter/gateway/gh/work_test.go`、`internal/app/usecase/search_test.go`

**Interfaces:**
- Produces:
  - `type gql.SearchPage struct { Items []SearchItem; Next string }`
  - `func (c *gql.Client) SearchItems(ctx context.Context, search, after string) (SearchPage, error)`
  - `type domain.SearchPage struct { Items []WorkItem; Next string }` — `Next` は次のページを名指す不透明な値。最後のページでは空
  - gateway / usecase / search の `searcher`: `SearchItems(ctx context.Context, query, after string) (domain.SearchPage, error)`
  - `ListWorkSection` の署名は変えない

- [ ] **Step 1: 実物を録る** — 変更後の `work.graphql` を `repo:kukv/koto is:pr`（公開、50 件超）に投げ、`nodes` を先頭 2 件に絞って `search_page.json` に置く。`title` と `bodyText` を読み、`testdata/README.md` に録り方と日付を書く
- [ ] **Step 2: 失敗するテストを書く**
  - gql `TestASearchSaysWhereTheNextPageStarts`: `search_page.json` を読み、`Next` が空でないこと
  - gql `TestTheLastPageHasNoNext`: `hasNextPage:false` で `endCursor` がある応答（最後のページの実際の形）で `Next == ""`
  - gql `TestANextPageIsAskedForFromWhereTheLastEnded`（テーブル）: `after` が `"C50"` なら変数に `S("after","C50")` がある。`""` なら `after` という変数を送らない
  - gql `TestTheQueryAsksForEveryFieldWeParse`: 見る名前に `pageInfo` と `PageInfo` のフィールドを足す
  - gateway `TestSearchItemsCarriesTheNextPage`: `after` がそのまま backend に届き、`Next` がそのまま返る
  - usecase `TestSearchItemsReachesTheGitHubLayer`: `after` も届くこと
- [ ] **Step 3: 失敗を確かめる** — `go test ./internal/...`（コンパイルエラーで落ちる）
- [ ] **Step 4: 実装** — 文書は `query ($search: String!, $after: String)`、`search(type: ISSUE, first: 50, after: $after, query: $search)` と `pageInfo { hasNextPage endCursor }`。「search is not paged」のコメントは事実でなくなるので、Search タブはページを追い、Work は 1 ページ目だけ使うことと 1000 件の上限に書き換える。既存の `PageInfo` 型を使う
- [ ] **Step 5: 通す** — `make check` が PASS
- [ ] **Step 6: 壊して確かめる** — `work.graphql` の `hasNextPage` を消して `TestTheQueryAsksForEveryFieldWeParse` が落ちることを見て戻す
- [ ] **Step 7: コミット** — `feat(search): return where the next page of a search starts (#178)`

### Task 2: 最後の行の `j` で続きを足す

**Files:**
- Modify: `internal/app/presentation/tui/search/search.go`、`internal/app/presentation/tui/search/render.go`
- Modify: `internal/i18n/locales/active.en.yaml`、`internal/i18n/locales/active.ja.yaml`
- Test: `internal/app/presentation/tui/search/search_test.go`、`render_test.go`、`golden_test.go`、`testdata/search_more_*.golden`、`testdata/search_fetching_more_*.golden`

**Interfaces:**
- Consumes: Task 1 の `SearchItems(ctx, query, after)` と `domain.SearchPage`
- Produces（すべて非公開）:
  - `type phase uint8`: `phaseIdle` / `phaseSearching`（新しい検索。一覧の代わりにスピナー）/ `phaseMore`（続きの取得。一覧は残す）。`Model.loading` を置き換える。`New` の初期値は `phaseSearching`
  - `Model.found string` — `items` を出した検索文字列。`Model.next string` — 次の位置
  - `itemsMsg{gen int; query string; page domain.SearchPage}` と、続き用の `moreMsg{gen int; page domain.SearchPage}`。失敗は今の `errMsg` を使う
  - `func (m Model) canLoadMore() bool` — `phaseIdle` で、`next` があり、カーソルが最後の行にある
  - `func (m Model) loadMore() (Model, tea.Cmd)` — `gen` は進めない（`r` が進めると古い続きが捨てられる）。`notice` を消す

表示:
- 件数は `len(m.items)`。`m.next != ""` なら `+` を付ける（クエリ行と見出しの両方）。`searchCap` は消す
- `phaseMore` の間、見出しの件数の後ろに `m.spin.View()` と `common.loading` を出す。行は増やさない
- `canLoadMore()` のとき、結果ペインのヒントの先頭に `footer.search.more`（en `j:load more`、ja `j:続きを取得`）。先頭は幅が足りなくても落ちない
- カタログの `result_count_capped` のコメントを「続きがあるとき」に直す

続きが届いたら、既にある `Ref` を除いて足し、`next` と `fetchedAt` を更新する。カーソルは動かさない。

- [ ] **Step 1: 失敗するテストを書く**（`fakeSource` は `after` を記録し、ページごとの応答を返せるようにする）
  - `TestJOnTheLastRowBringsTheNextPage`: 2 件 + `Next:"P2"` の最後の行で `j` → `after=="P2"` で呼ばれ、届くと行が増え、カーソルは同じ行。次の `j` で新しい行に進む
  - `TestJOnTheLastRowOfTheLastPageAsksForNothing`: `Next==""` なら cmd が nil
  - `TestJAboveTheLastRowOnlyMoves`: `Next` があっても cmd が nil
  - Review Focus の 6 テスト
  - `TestRefreshGoesBackToTheFirstPage`: 2 ページ読んで `Refresh()` → `after==""`、行は 1 ページ目だけ、カーソルは最後の行までに収まる
  - render `TestThePlusMeansGitHubHasMore`（テーブル。今の `TestAFullPageSaysItMayHaveBeenCutShort` と `TestTheCappedCountComesFromOneString` を置き換える）: 50 件で続き無し → `50 results` で `50+` が無い、50 件で続き有り → `50+ results`、3 件で続き有り → `3+ results`
  - render `TestTheLastRowOffersMore`: 続きがある最後の行でだけ `footer.search.more` が出る。en / ja の 80 桁でも出る
  - render `TestFetchingMoreKeepsTheRows`: 取得中も行が見え、`common.loading` が出て、行数が 40 のまま
  - golden: `search_more`（最後の行にいて続きがある）と `search_fetching_more`（取得中）を en / ja × 80 / 120 / 160
- [ ] **Step 2: 失敗を確かめる** — `go test ./internal/app/presentation/tui/search/`
- [ ] **Step 3: 実装**
- [ ] **Step 4: golden を録って通す** — `make golden`。既存の golden に差分が出ないこと。新しい 12 枚を `cat -v` で見る。`make check` が PASS
- [ ] **Step 5: 壊して確かめる** — `loadMore` の検索文字列を `m.query()` に変えて `TestTheNextPageIsOfTheSearchOnScreen` が、重複の除外を外して `TestARepeatedItemIsListedOnce` が、`moreMsg` の `gen` の照合を外して `TestALatePageIsDropped` が落ちることを見て戻す
- [ ] **Step 6: 起動して見る** — 疑似端末で `go run ./cmd/octoscope --repo kukv/koto` を 80 桁と 120 桁、`--lang ja` でも開き、Search で `repo:kukv/koto is:pr` を検索して最後の行で `j` を押す。`50+` → 取得中 → `100+` と変わり、桁がずれないこと
- [ ] **Step 7: コミット** — `feat(search): load the next page from the last row (#178)`
