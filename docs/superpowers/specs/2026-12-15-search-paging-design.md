# Search: 51 件目以降を取る 設計

Issue: #178

## 目的

Search タブは任意のクエリを投げるので、`work.graphql` の `first: 50` で結果が切れやすい。
今は 50 件で止まり、`50+` と描くだけで続きを取る手段が無い。表示側の `searchCap` と
GraphQL の `first` が一致している前提も、どのテストも守っていない。

## ゴール / 非ゴール

- ゴール: カーソルが結果の末尾に来たら、次のページを自動で取って後ろに足す
- ゴール: 件数表示が推測（`50+`）ではなく、GitHub が返した総件数から来る。
  表示用の上限定数を無くし、食い違いの元そのものを消す
- 非ゴール: Work ボードの列を 50 件より先まで見せること（列の見た目は変えない）
- 非ゴール: GitHub 検索の 1000 件上限を超えること（API の制約で不可能）
- アンチゴール: タブを開いただけで複数ページを取りに行くこと。取るのは利用者が末尾まで来たときだけ

## 検討した方法

| 方法 | 得るもの | 失うもの |
|---|---|---|
| **A. 末尾で自動取得**（採用） | キーが増えない。j/k で送るだけで続きが出る | 末尾に着くたびに 1 リクエスト。読込中の行を描く必要がある |
| B. 「もっと読む」キー | 取りに行く時点が明示的 | キーが 1 つ増え、キーバーが狭くなる |
| C. 最初に全ページ取る | 実装が最も単純 | 広いクエリだと最大 20 リクエストで、表示まで待たされる |

利用者が A を選んだ。

## 設計

### GitHub アクセス層（`internal/github/gql`）

- `work.graphql` の検索に `$first: Int!` と `$after: String` を足し、`issueCount` と
  `pageInfo { hasNextPage endCursor }` を選ぶ。Work ボードと共有のまま
- `Client.SearchItems(ctx, search, first, after)` は `SearchPage{Items, Total, EndCursor, HasNextPage}` を返す。
  `after` が空なら変数を送らない（GraphQL では null になる。空文字はカーソルとして不正）

### gateway / domain / usecase

- `domain.SearchPage{Items []WorkItem, Total int, Next domain.PageCursor}`。`Next` は
  不透明なハンドル（`.claude/rules/architecture.md` の「識別子は不透明な string ハンドル」）。
  ゼロ値は「続きなし」
- `Gateway.SearchItems(ctx, query, after domain.PageCursor) (domain.SearchPage, error)`。
  1 ページの件数（50）は gateway が持つ。`ListWorkSection` も同じ 50 を渡し、戻り値の型は変えない
- usecase の `itemSearcher` と `SearchItems` も同じ形にする

### Search タブ

- 状態に `total int`、`next domain.PageCursor`、`more bool`（次ページの取得中）を足す
- **j でカーソルが最後の行に来たとき**（すでに末尾で j を押したときも含む）に、`next` があり
  取得中でなければ次ページを取りに行く。カーソルを末尾へ動かす操作は j / down だけである
- 次ページの結果は `gen` が一致するときだけ `items` の後ろに足す。新しい検索、`r`、
  `Refresh` で `gen` が進むので、古い続きは捨てられる。`Refresh` は 1 ページ目からやり直す
- 取得中は結果表の最後にスピナーつきの 1 行（`search.loading_more`）を描く
- 次ページの失敗は notice 行に出し、取得済みの行は残す。末尾で j を押せば再試行になる。
  致命的なエラーは今までどおり `FatalMsg`
- 件数表示: 全部取れていれば今の `result_count`。残りがあれば新しい `result_count_partial`
  （「50 of 1,234 results」/「1,234 件中 50 件」）。バッジは `50/1234`
- `searchCap` と `result_count_capped` は削除する

### 受け入れ条件との対応

1. 51 件目以降を取れる → 末尾で次ページを取り、後ろに足す
2. 表示の上限と取得件数が同じ定義から来る → 表示は応答の `issueCount` と `hasNextPage` だけを見る。
   表示用の上限定数が無くなるので、食い違いようがない。1 ページの件数は gateway の定数 1 つ

## 実装者に任せること

- `PageCursor` の正確な型名、`SearchPage` のフィールド名
- 読込中の行の描き方の細部（golden で確認する）
- 録ったレスポンス（testdata）に `issueCount` / `pageInfo` を含める録り直し

## 注意

- GitHub は `issueCount` に 1000 を超える数を返すが、1000 件目で `hasNextPage` が false になる。
  そのときは「1000 of 5000」と出て、それ以上は取りに行かない。表示としては正しい
