# Search: 51 件目以降を読む（#178）実装計画

**Goal:** Search の結果の続きを `m` で読み足せるようにし、`50+` の判定を表示側の定数ではなく GitHub の応答から決める。

**Architecture:** `work.graphql` に `$after` と `pageInfo` を足し、`SearchItems` が 1 ページと次のページの位置を返す。位置は `domain.PageCursor`（不透明な文字列）として port を渡り、Search のサブモデルが持って `m` で返す。

**Spec:** この計画が設計を兼ねる。背景は Issue #178、`docs/superpowers/2026-09-11-phase4-search-foundation-followups.md` #1、`docs/superpowers/2026-09-12-phase4-search-tab-followups.md` #2 #3。

## 設計

### 実測（2026-12-16）

- `search` の `pageInfo` は 1000 件目で `hasNextPage: false` になる。`issueCount` が 21964 件の検索でも同じ（`after` に 950 件目の位置を渡して確認）。1000 件を超えて読む方法は無い

### 決めたこと

- **`searchCap` を消す。** 「続きがあるか」は `hasNextPage` が直接答えるので、表示側は件数の上限を知らなくてよい。1 ページの大きさは `work.graphql` の `first:` だけに書かれる。`first:` を変えても表示は食い違わない。ちょうど 50 件で終わる検索が `50+` と出る誤りも消える
- **読み足しは明示のキー `m`。** 結果ペインにフォーカスがあり、続きがあるときだけ効き、そのときだけキーバーに出す。キーバーでは `enter` の次に置き、80 桁でも落ちないようにする
- **読み足しは、いま出ている結果のクエリで行う。** `space` はフィルタを変えても検索しないので、`m.query()` は出ている結果のクエリと食い違い得る。別のクエリに前のクエリの位置を渡すと、無関係な行が混ざる。クエリと次の位置は結果と一緒に届き、一緒に入れ替わる
- **通信状態は enum にする。** `loading bool` に `loadingMore bool` を並べず、`phase`（idle / searching / more）に畳む（`.claude/rules/tui.md`）
- **読み足し中も出ている行は残す。** 見出しの横にスピナーを出す
- **重複を落とす。** GitHub の位置は何件目かを表すだけなので、ページの間に並びが動くと同じ項目が次のページにも入る。すでにある `ItemRef` は足さない

### 却下

- カーソルが末尾に来たら自動で読む: 一番下まで動かしただけで検索 API を使う。検索は 1 回に数秒かかり、レート制限も別枠で厳しい
- 一度に全部取る: 既定の `is:open` は GitHub 全体が対象なので、毎回 20 リクエストになる
- `first: 100` にする: 101 件目で同じ問題になり、1 回の検索も重くなる
- domain に件数の定数を置いて `$first` で渡す: 応答が答えを持っているのに、UI の表示のための値を domain に足すことになる

### 変えないもの

- Work の板（同じ文書の 1 ページ目だけを使う。切り詰めの解消は別件）
- `r` と書き込み後の `Refresh` は 1 ページ目から取り直す

## Global Constraints

- `m` は検索中・読み足し中は何もしない（2 重に送ると同じページが 2 回足される）
- 古い検索の続きは `gen` で捨てる
- 失敗は検索の失敗と同じ行に出し、出ている行と次の位置は残す（もう一度 `m` で引き直せる）
- コミット前に `make check`

## Review Focus

1. フィルタを `space` で変えたあとに `m` — 前のクエリで続きを読むこと
2. 読み足し中に `r` — 古い続きが新しい結果に混ざらないこと
3. ちょうど 50 件で続きが無い検索が `50+` と出ないこと

---

### Task 1: 応答から次の位置を取り出す

**Files:** `internal/github/gql/{work.graphql,search.go,search_test.go}`、`internal/github/gql/testdata/{search_items.json,README.md}`、`internal/github/cli/graphql_test.go`

- [ ] 失敗するテスト: 録った応答から `PageInfo` が読める、`after` を渡すと変数に載る、空なら載らない、文書が `after: $after` を使う
- [ ] `func (c *Client) SearchItems(ctx, search, after string) (SearchPage, error)`
- [ ] `search_items.json` を録り直す（`pageInfo` が入る）

### Task 2: port を通す

**Files:** `internal/app/domain/{handle.go,work.go,tags_test.go}`、`internal/app/adapter/gateway/gh/{backend.go,work.go}` とテスト、`internal/app/usecase/search.go` とテスト

- [ ] `SearchItems(ctx, query string, after domain.PageCursor) (domain.SearchPage, error)`
- [ ] gateway は `hasNextPage` が偽なら `Next` を空にする（GitHub は最後のページでも `endCursor` を返す）

### Task 3: Search タブ

**Files:** `internal/app/presentation/tui/search/{search.go,render.go}` とテスト・golden、`internal/i18n/locales/active.{en,ja}.yaml`、root のフェイク、`README.md`、`README.ja.md`

- [ ] Review Focus の 3 点と Global Constraints をテストにしてから実装
- [ ] golden に「続きあり」「読み足し中」を足す
- [ ] 実際に起動して `m` で 51 件目以降が出ることを en / ja、80 / 120 桁で見る
- [ ] 実装を一時的に壊し、テストが落ちることを見る
