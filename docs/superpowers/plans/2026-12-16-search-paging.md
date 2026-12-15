# Search: 51 件目以降を取れるようにする（#178）実装計画

**Goal:** Search の結果の末尾まで下りると次の 50 件が足され、`50+` の `+` が「まだ続きがある」という GitHub の答えから決まる。

**Architecture:** `work.graphql` に `$after` と `pageInfo` を足し、検索 1 回の答えを「項目と次のページのカーソル」（`domain.SearchPage`）で上の層に返す。search タブは最後の行に着いたときに次のページを取り、`searchCap` は消す。

**Spec:** この計画が設計を兼ねる（小さな変更）。背景は Issue #178。

## 設計

- 問題: `work.graphql` は `first: 50` で、続きを取る手段が無い。表示側の `searchCap = 50` は別の層の数字の写しで、片方だけ変えても誰も気づかない。ちょうど 50 件のときも `50+` と描く
- 方針:
  - **続きの取り方:** 結果ペインの `j` / `down` を処理したあと、カーソルが最後の行にあり、続きがあり、通信中でなければ次のページを取る。新しいキーは足さない。失敗したときは通知行に出し、`j` をもう一度押せば取り直せる
  - **`+` の出どころ:** 続きのカーソルがあるかどうか。件数は手元の項目数（`50+`、`100+`、読み切れば `132`）。1 ページの件数を知っているのは `work.graphql` だけになり、食い違う相手が無くなる
  - **次のページのクエリ:** 今のフィルタや生クエリではなく、**表示中の結果を出したクエリ**で取る。`space` はフィルタを変えるだけで検索しないので、`query()` を使うと別の検索の 2 ページ目が混ざる
  - カーソルは不透明な値なので `domain.SearchCursor` にする（`.claude/rules/architecture.md`）。空は「次が無い」
  - 通信の状態は `loading bool` を `phase` の enum に置き換える。bool を 2 つ並べない（`.claude/rules/tui.md`）
- 却下:
  - `first` を 100 に増やす。100 件で同じことが起きるうえ、Work 板の 4 本まで重くなる
  - 全ページを最初に取る。1 回の検索で最大 20 リクエストになる
  - 「もっと読む」専用のキー。キーバーは 80 桁で既に溢れている
  - 定数を domain に置いて `first` に渡す。`+` は「50 件ちょうど」と「続きがある」を区別できないまま残る
- 変えないもの: Work 板は今までどおり 1 ページだけ
- 分かっている限界:
  - GitHub の検索は 1000 件までしか返さない（実測: 1000 件目のページは `hasNextPage: false`、`issueCount` は 1099）。1000 件まで読むと `+` は消える
  - 取り直し（`r`、書き込み後の更新）は 1 ページ目に戻る。カーソルは残った最後の行に寄る

## Global Constraints

- 1 つの `tea.Cmd` に API 呼び出しは 1 つ
- 既存の golden は変わらない。増えるのは「続きを取っている最中」だけ
- コードのコメントは英語。計画への参照を書かない
- コミット前に `make check`

## Review Focus

1. フィルタを `space` で変えたあとに末尾まで下りても、元のクエリの続きが来る — `TestTheNextPageBelongsToTheQueryOnShow`
2. 続きを待つ間に別の検索を始めたら、届いた続きは捨てる — `TestANextPageOfAnOldSearchIsDropped`
3. 続きを待つ間に `j` を連打しても 1 回しか取らない — `TestOneNextPageAtATime`
4. 続きの取得に失敗しても、手元の結果は残り、取り直せる — `TestAFailedNextPageKeepsTheResultsAndCanBeRetried`

---

### Task 1: GitHub アクセス層から usecase までページを通す

**Files:** `internal/github/gql/{work.graphql,search.go}`、`internal/app/domain/{handle,query}.go`、`internal/app/adapter/gateway/gh/{backend,work}.go`、`internal/app/usecase/search.go` と各テスト、`internal/github/gql/testdata/`

- `gql.Client.SearchItems(ctx, search, after string) (SearchPage, error)`。`after` が空なら変数ごと送らない
- `domain.SearchPage{ Items []WorkItem; Next SearchCursor }`
- `SearchItems(ctx, query string, after domain.SearchCursor) (domain.SearchPage, error)`（gateway / usecase）

- [ ] 失敗するテスト: カーソルが `after` として届く、最初のページは `after` を送らない、録った応答から続きの有無とカーソルが読める、gateway が `hasNextPage: false` の `endCursor` を `Next` にしない
- [ ] 実装。続きがあるページを `search_page.json` に録る

### Task 2: Search タブが続きを取る

**Files:** `internal/app/presentation/tui/search/{search,render}.go` と各テスト、`internal/i18n/locales/active.en.yaml`（コメント）、root のフェイク

- [ ] 失敗するテスト: 上の Review Focus の 4 つ、末尾で次のページが足される、続きが無ければ取らない、50 件ちょうどで続きが無ければ `50`、2 ページ読んで続きがあれば `100+`
- [ ] 実装。`searchCap` を消す
- [ ] golden に「続きを取っている最中」を足す
- [ ] 壊して確かめる: ガードを 1 つずつ外して、対応するテストが落ちること
- [ ] `make check`、実際に起動して en / ja、80 / 120 桁で確認
