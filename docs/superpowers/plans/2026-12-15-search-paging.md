# Search: 51 件目以降を取れるようにする（#178）実装計画

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Search タブで `m` を押すと次の 50 件が一覧の下に足される。「まだある」の表示は GitHub の返答から決め、UI は 1 ページの件数を知らない。

**Architecture:** `work.graphql` が `after` を受け取り `issueCount` と `pageInfo` を選ぶ。gateway が続きの位置を不透明な `domain.SearchHandle` にして `domain.SearchPage` で返す。search はそれを持っておき、`m` で次のページを頼んで `items` に足す。`searchCap` は消す。

**Tech Stack:** Go、GitHub GraphQL、`charm.land/bubbletea/v2`、`internal/golden`

**Spec:** この計画が設計を兼ねる（小さな変更）。背景は Issue #178。

## 実測（2026-12-15、`repo:cli/cli is:issue`、`first: 50`）

| `after` | 件数 | `hasNextPage` | `issueCount` |
|---|---|---|---|
| 無し | 50 | true | 6838 |
| `cursor:950`（base64） | 50 | **false** | 6838 |
| `cursor:1000`（base64） | 0 | false | 6838 |

- 検索は 1000 件で終わる。そこで `hasNextPage` は false になるが、一致はまだ残っている
- カーソルは「先頭からの位置」である。ページの間に並びが動くと、同じ項目がもう一度返る

## 設計

- **明示のキー `m` で 1 ページずつ足す。** どちらのペインでも効く（検索の直後はフィルタ側にフォーカスがある）。続きが無いときと取得中は何もせず、キーバーとヘルプにも出さない
  - 却下: 全ページを自動で取る。検索 1 回に数秒かかり 502 も出る（`specs/2026-09-11-fetch-failures-design.md`）うえ、`is:open` だけのクエリは必ず 20 リクエストになる
  - 却下: 末尾で `j` を押したら取る。数秒かかる取得が移動のキーで黙って始まる
- **件数の `+` は「GitHub が言う総数 > 手元の件数」または「続きがある」で出す。** 1 ページの件数は `work.graphql` の `first: 50` だけが持ち、表示側に写しを置かない。受け入れ条件 2 はこれで満たす
  - 却下: `len(items) >= 50` の推測を残して定数を共有する。ちょうど 50 件のときに嘘をつき、2 ページ目以降には使えない
  - `hasNextPage` だけで決めない。1000 件の壁で `1000` と言い切ってしまう
- **続きは「今の一覧を出したクエリ」で取る。** 一覧が出たあとに `space` でフィルタを動かすと `query()` は変わるが、カーソルは元のクエリのものである。一覧と一緒にクエリを覚える
- 足すときは既にある項目を飛ばす（上の実測の 2 つ目）
- 続きの取得中も一覧は残し、見出しの件数の右にスピナーを出す。`loading bool` は `fetch`（idle / search / more）の enum にする（`.claude/rules/tui.md`）
- 続きの取得が失敗したら通知行に出し、一覧と続きの位置を残す。もう一度 `m` で取り直せる
- `r` と書き込み後の再取得は 1 ページ目からやり直す（今までと同じ形）
- **変えないもの:** Work 板は同じ文書の 1 ページ目だけを使う

## Global Constraints

- `View()` は副作用を持たない。文字列は en / ja の両カタログに足す
- コードのコメントは英語。計画への参照を書かない
- テストは外部に触らない
- コミット前に `make check`。既存の golden は動かない

## Review Focus

1. **フィルタを動かしてから `m`** — 元のクエリで続きを取る。`TestMoreContinuesTheQueryOnScreen`
2. **続きの取得中に別の検索** — 遅れて届いた続きが新しい一覧に混ざらない。`TestALatePageDoesNotJoinANewSearch`
3. **1000 件の壁** — 続きは無いが `+` は残る。`TestTheCountSaysWhenThereIsMore`
4. **拒まれたクエリのあと** — 前の一覧が残り、`m` はその一覧の続きを取る。`TestMoreAfterARejectedQueryContinuesTheListOnScreen`

---

### Task 1: 1 ページずつ取れるようにする（gql → gateway → usecase）

**Files:**
- Modify: `internal/github/gql/{work.graphql,search.go,search_test.go}`、`internal/github/cli/graphql_test.go`
- Modify: `internal/app/domain/{handle.go,work.go,tags_test.go}`
- Modify: `internal/app/adapter/gateway/gh/{backend.go,work.go,work_test.go,errors_test.go}`
- Modify: `internal/app/usecase/{search.go,search_test.go}`
- 録り直し: `internal/github/gql/testdata/search_items.json`、追加: `search_items_next.json`、`README.md`

**Interfaces:**
- `gql.SearchPage{IssueCount int; PageInfo PageInfo; Nodes []SearchItem}`
- `func (c *gql.Client) SearchItems(ctx, search, after string) (SearchPage, error)` — `after` が空なら変数を送らない
- `domain.SearchHandle string`、`domain.SearchPage{Items []WorkItem; Next SearchHandle; Total int}` — `Next` は続きが無ければ空
- `SearchItems(ctx, query string, after domain.SearchHandle) (domain.SearchPage, error)`（gateway / usecase / search の port）

- [ ] 失敗するテスト: 2 ページを録った応答で、2 回目の要求が 1 回目の `endCursor` を運び、項目が重ならないこと。1 回目は `after` を送らないこと。gateway が `hasNextPage: false` のとき `endCursor` があっても `Next` を空にすること
- [ ] 実装して通す

### Task 2: Search タブの `m`

**Files:**
- Modify: `internal/app/presentation/tui/search/{search.go,render.go}` とテスト・golden
- Modify: `internal/app/presentation/tui/root/{root_test.go,scenario_test.go}`
- Modify: `internal/i18n/locales/active.{en,ja}.yaml`（`footer.search.more`）

- [ ] 失敗するテスト: Review Focus の 4 つ、続きが下に足されて選択が動かないこと、重複を飛ばすこと、取得中の 2 度押しで 1 回しか頼まないこと、失敗後に取り直せること、80 桁のキーバーに `m` が出ること、root からキー入力だけで 2 ページ目が出ること
- [ ] 実装して通す。golden に「続きがある」「続きの取得中」を足す
- [ ] 壊して確かめる。実際に起動して en / ja で見る
