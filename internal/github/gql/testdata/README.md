# testdata

ここのファイルは**実際の GraphQL の応答を録ったもの**。手で書き足さない。
GitHub の返し方が変わったときに気づけることがこの testdata の目的なので、
テストを通すために中身を編集すると意味がなくなる。

録る対象は自分の公開リポジトリ（`kukv/octoscope`）と、動作確認用の公開リポジトリ
（`bright-room-sandbox/octoscope-test-repository`）に限る。秘密情報を入れない。

## `work_section.json`

`work.graphql` に対する実レスポンス。録った日: 2026-09-11、対象: assigned 列
（`is:open assignee:@me`）。**4 列を 1 リクエストにまとめていた頃の `work.json`
の置き換え**で、文書が 1 列ぶんの `results` だけを返すようになったため録り直した。

2026-09-11 に `state` を選ぶようになったのに合わせて録り直した。

2026-10-23 に `contexts` の状態ごとの件数を選ぶようになったのに合わせて録り直した。
前回の 4 件のうち `bright-room/br-claude-plugins#17` は assigned 列から外れていたので、
残りの 3 件（`bright-room/uniso#121`・`kukv/wsl-setup#113`・`kukv/todo-app#63`）だけにした。
3 件とも公開リポジトリで、本文も読み直した。check を持つ PR は `kukv/todo-app#63`（3 件）だけで、
件数の読み取りはこのノードで確かめている。

2026-12-16 に `issueCount` と `pageInfo` を選ぶようになったときは録り直していない。
ノードの形は変わらず、足した 2 つは `search_items.json` と `search_items_next.json` で確かめている。

assigned 列を選んだのは、この列だけが PR と Issue の両方を返すため。PR しか
返さない列を録ると `toWorkItem` の Issue 側の分岐を一度も通さないテストになる。

`@me` を含む検索なので、**録った人が見えるリポジトリを全部なめる**。守るべきは
「秘密情報が入らないこと」であって「対象が `kukv/octoscope` であること」自体では
ないので、絞り方を**公開リポジトリすべて**に広げてある。ノードの
`repository.nameWithOwner` を集め、`gh repo view <owner/name> --json
nameWithOwner,isPrivate` で 1 つずつ private かどうかを確認し、
`isPrivate: false` のものだけを残す。

```bash
gh api graphql -F query=@internal/github/gql/work.graphql \
  -f search='is:open assignee:@me' > /tmp/work-raw.json
jq -r '[.data.results.nodes[]?.repository.nameWithOwner] | unique[]' /tmp/work-raw.json
# 出てきたリポジトリを 1 つずつ確認する
gh repo view <owner>/<repo> --json nameWithOwner,isPrivate
# isPrivate:false だったものだけを allowlist に入れ、それだけを残す
jq --argjson pub '["kukv/wsl-setup", ...]' \
  '.data.results.nodes |= map(select(.repository.nameWithOwner as $r | $pub | index($r)))' \
  /tmp/work-raw.json > /tmp/work-public.json
```

**ノード自身が公開リポジトリでも、そのタイトルや本文が別の（私有の）リポジトリの
中身を書き写していることがある。** 実際、公開リポジトリの PR 本文の中に、私有の
Terraform リポジトリ名・内部サブネット・1Password のアイテム名が出てきた実例が
あった。`gh repo view` の判定は「ノードがどのリポジトリのものか」しか見ないので、
**残す前に全ノードの `title` と `bodyText` を人間が読む。** インフラ・ホスト名・
IP レンジ・認証情報・私有リポジトリ名が出てくるノードは、公開リポジトリのもの
であっても除外し、次の候補に差し替える。

件数はテストの主張に使わない（録り直すたびに変わる）。使うのは
「`results` エイリアスがあること」と「`__typename` ごとの変換結果が両方出ること」
だけ。それでも testdata は人が読んで確認できる大きさに保つため、**最大 5 件**まで
残し、`kukv/*`（このプロジェクト自身のアカウント）を `bright-room/*` より優先する。

```bash
jq '.data.results.nodes |= map(select("\(.repository.nameWithOwner)#\(.number)" as $k
  | ["kukv/wsl-setup#113", <採用したもの...>] | index($k)))' \
  /tmp/work-public.json > internal/github/gql/testdata/work_section.json
```

**これは秘密情報の除去であって、「テストを通すための編集」ではない。**
前者は必須、後者は禁止。allowlist と件数の絞り込みは、その都度 `gh repo view` の
結果と本文の実読で判断する。「動くから入れる」「テストが通るから残す」は禁止の側。

## `schema.json`

`internal/github/gql/*.graphql` が選んでいるフィールドが実在するかを
`schema_test.go` が突き合わせるための、GraphQL スキーマの抜粋。

`{ 型名: { kind, possibleTypes, fields: { フィールド名: 型名 } } }` の形。

**新しい型を選ぶクエリを書いたら、下の `--argjson types` に型名を足して録り直す。**
足し忘れると `type X is not in testdata/schema.json` でテストが落ちる。

```bash
gh api graphql -f query='
{ __schema { types { name kind
  possibleTypes { name }
  fields(includeDeprecated:true) {
    name type { kind name ofType { kind name ofType { kind name ofType { kind name } } } }
  }
} } }' > /tmp/schema-full.json

cat > /tmp/trim.jq <<'JQ'
def named: if .name != null then .name else (.ofType | named) end;
[ .data.__schema.types[]
  | select(.name as $n | $types | index($n))
  | { key: .name,
      value: {
        kind: .kind,
        possibleTypes: [ (.possibleTypes // [])[].name ],
        fields: ( [ (.fields // [])[] | { key: .name, value: (.type | named) } ] | from_entries )
      } } ]
| from_entries
JQ

jq --argjson types '["Query","Mutation","Repository","PullRequest","Issue","Actor","Label","LabelConnection","PullRequestReviewConnection","PullRequestReview","PullRequestReviewThreadConnection","PullRequestReviewThread","PullRequestReviewCommentConnection","PullRequestReviewComment","SearchResultItemConnection","SearchResultItem","PullRequestCommitConnection","PullRequestCommit","Commit","StatusCheckRollup","StatusCheckRollupContextConnection","StatusCheckRollupContext","CheckRun","StatusContext","CheckSuite","WorkflowRun","Workflow","AddPullRequestReviewPayload","AddPullRequestReviewThreadPayload","SubmitPullRequestReviewPayload","DeletePullRequestReviewPayload","Node","PageInfo","AutoMergeRequest","MergePullRequestPayload","EnablePullRequestAutoMergePayload","DisablePullRequestAutoMergePayload","PullRequestConnection","IssueConnection","IssueComment","IssueCommentConnection","User","UserConnection","CheckRunStateCount","StatusContextStateCount"]' \
  -f /tmp/trim.jq /tmp/schema-full.json > internal/github/gql/testdata/schema.json
```

`PullRequestConnection` と `IssueConnection` は 2026-09-08 に `repo_counts.graphql`
（`repository.pullRequests` / `repository.issues` の `totalCount`）のために追加した。

`IssueComment`、`IssueCommentConnection`、`User`、`UserConnection` は 2026-09-12 に
`pr.graphql` / `issue.graphql`（`comments` と `assignees`）のために追加した。

`CheckRunStateCount` と `StatusContextStateCount` は 2026-10-23 に
`work.graphql` / `pr.graphql` / `repo_prs.graphql`（`contexts` の状態ごとの件数）のために追加した。
このとき録り直したので、それ以外の型にも GitHub 側のスキーマの変化（フィールドの増減）が入っている。

同じ 2026-09-12 の録り直しで `Mutation.updateEnterpriseProofOfPresenceRequiredSetting`
が消えた。このプロジェクトが選ばない enterprise 専用の mutation で、GitHub 側の
スキーマ変更による自然な削除。録り直すたびにこの種の削除は起こり得る。

## `review_context.json`

`review.graphql` に対する実レスポンス。録った日: 2026-09-07、対象: `kukv/octoscope#55`。

未送信（pending）のレビューが 1 つと、RIGHT / LEFT に 1 本ずつのスレッドが入っている。
`PullRequestReviewComment` に `diffSide` が無いことが分かったときの実測で作ったもので、
**録り終えたあと pending レビューは削除済み**（`deletePullRequestReview`）。

```bash
gh api graphql -F query=@internal/github/gql/review.graphql \
  -f owner=kukv -f name=octoscope -F number=55 | jq . \
  > internal/github/gql/testdata/review_context.json
```

同じ内容を録り直すには pending レビューを作る必要がある。

```bash
# id は gh api graphql で pullRequest { id } を引く
gh api graphql -f query='mutation($prid:ID!){addPullRequestReview(input:{pullRequestId:$prid}){pullRequestReview{id}}}' -f prid=<PR node id>
gh api graphql -f query='mutation($rid:ID!){addPullRequestReviewThread(input:{pullRequestReviewId:$rid,path:"...",line:1,side:RIGHT,body:"..."}){thread{id}}}' -f rid=<review id>
# 録り終えたら消す
gh api graphql -f query='mutation($rid:ID!){deletePullRequestReview(input:{pullRequestReviewId:$rid}){pullRequestReview{id}}}' -f rid=<review id>
```

## `review_context_discarding.json`

`review.graphql` に対する実レスポンスで、**pending レビューを破棄している途中**の応答。
録った日: 2026-10-18、対象: `bright-room-sandbox/octoscope-test-repository#2`。

`deletePullRequestReview` が返ってからおよそ 1 秒のあいだ、`reviews(states: [PENDING])` は
もう空なのに、破棄したスレッドが `reviewThreads` に残り、そのコメントの `pullRequestReview` が
`null` で返る。この応答はその窓に当たったもので、スレッド 2 本のコメントがどちらも
`pullRequestReview: null` になっている。

窓は 1 秒ほどしかないので、破棄と並行して繰り返し問い合わせ、`reviews.nodes` が空で
`reviewThreads.nodes` が残っている応答を選ぶ。

```bash
# pending レビューを作り、スレッドを付ける（review_context.json の手順と同じ）
# 別のシェルで 0.5 秒おきに問い合わせ続ける
while :; do
  gh api graphql -F query=@internal/github/gql/review.graphql \
    -f owner=bright-room-sandbox -f name=octoscope-test-repository -F number=2 \
    > /tmp/poll_$(date +%s%N).json
done
# その間に破棄する
gh api graphql -F query=@internal/github/gql/discard_review.graphql -f reviewId=<review id>
# reviews.nodes が空で reviewThreads.nodes が残っているものを選ぶ
jq . <選んだファイル> > internal/github/gql/testdata/review_context_discarding.json
```

## `add_thread.json`

`add_thread.graphql`（`addPullRequestReviewThread`）に対する実レスポンス。録った日: 2026-10-18、
対象: `bright-room-sandbox/octoscope-test-repository#2`。

返事に作ったスレッドの中身を選んでいて、diff ビューはこれを取り直しの代わりに画面に足す。
作ったばかりのスレッドなので、コメントは 1 件で `pullRequestReview.state` は `PENDING`。
**録り終えたあと pending レビューは削除済み**。

```bash
# pending レビューを作る（review_context.json の手順と同じ）
gh api graphql -F query=@internal/github/gql/add_thread.graphql \
  -f reviewId=<review id> -f path=sample2.txt -F line=2 -f side=RIGHT \
  -f body='a pending comment, as the thread mutation answers it' | jq . \
  > internal/github/gql/testdata/add_thread.json
# 録り終えたら消す
gh api graphql -F query=@internal/github/gql/discard_review.graphql -f reviewId=<review id>
```

## `pr_checks.json`

`checks.graphql` に対する実レスポンス。録った日: 2026-09-07、対象:
`kukv/octoscope#61`。1 ページで終わる（`hasNextPage: false`）応答で、
フィールドの読み取りだけを確かめる。ページングの仕組みは録りものではなく
`checks_test.go` 内のインライン JSON で確かめる。

```bash
D=internal/github/gql/testdata
gh api graphql -F query=@internal/github/gql/checks.graphql \
  -f owner=kukv -f name=octoscope -F number=61 | jq . > $D/pr_checks.json
```

## `merge_context.json`

`merge.graphql` に対する実レスポンス。録った日: 2026-09-08、対象:
`kukv/octoscope#61`。録った時点で `kukv/octoscope` に開いている PR が無かった
ため、**マージ済みの #61** に対して録っている。読みたいのはリポジトリの
`squashMergeAllowed` / `mergeCommitAllowed` / `rebaseMergeAllowed` /
`deleteBranchOnMerge` / `autoMergeAllowed` と、PR の node id（マージ済みでも
値は変わらない）で、これはマージ済みの PR でも問題なく返る。`mergeable` /
`mergeStateStatus` / `reviewDecision` / `autoMergeRequest` はマージ済みの PR
だと意味のある値を返さない（`UNKNOWN` / `UNKNOWN` / `REVIEW_REQUIRED` /
`null`）ので、この録りものでは主張しない。enum の変換は
`TestPRMergeContextTranslatesTheEnums` のインライン JSON で確かめる。

`kukv/octoscope` は squash / merge commit / rebase をすべて許可し、
`deleteBranchOnMerge` を有効にしており、`autoMergeAllowed` は無効。

```bash
D=internal/github/gql/testdata
gh api graphql -F query=@internal/github/gql/merge.graphql \
  -f owner=kukv -f name=octoscope -F number=61 | jq . > $D/merge_context.json
```

## `repo_counts.json` / `repo_counts_partial.json`

`RepoCounts` に対する実レスポンス。録った日: 2026-09-08、対象:
`kukv/octoscope` と `cli/cli`（`repo_counts.json`）、`kukv/octoscope` と
`kukv/no-such-repository-xyz`（`repo_counts_partial.json`、後者は存在しない
リポジトリ名）。組み立てた文書は 2 リポジトリ分の alias（`r0`、`r1`）を持つ。

`repo_counts_partial.json` は終了コード 1 で終わる（存在しないリポジトリを
`errors` に載せる）ので、`gh` の出力をファイルに落としてから `jq` に渡す。
パイプにすると `gh` の非 0 終了で `jq` に何も渡らず失敗する。

```bash
D=internal/github/gql/testdata
cat > /tmp/counts.graphql <<'EOF'
query ($o0: String!, $n0: String!, $o1: String!, $n1: String!) {
  r0: repository(owner: $o0, name: $n0) { nameWithOwner pullRequests(states: OPEN) { totalCount } issues(states: OPEN) { totalCount } }
  r1: repository(owner: $o1, name: $n1) { nameWithOwner pullRequests(states: OPEN) { totalCount } issues(states: OPEN) { totalCount } }
}
EOF
gh api graphql -F query=@/tmp/counts.graphql \
  -f o0=kukv -f n0=octoscope -f o1=cli -f n1=cli | jq . > $D/repo_counts.json

gh api graphql -F query=@/tmp/counts.graphql \
  -f o0=kukv -f n0=octoscope -f o1=kukv -f n1=no-such-repository-xyz > /tmp/counts_partial_raw.json
jq . /tmp/counts_partial_raw.json > $D/repo_counts_partial.json
```

## `search_items.json`

`work.graphql` を利用者のクエリで叩いた実レスポンスの 1 ページ目。録った日:
2026-12-16、対象: `repo:kukv/koto`（公開リポジトリ。一致は 91 件で、2 ページに分かれる）。

renovate の本文が長く、50 件のままだと 800 KB を超えて人が読めないので、ノードは
OPEN / CLOSED / MERGED の 3 状態が揃う 5 件（#89〜#85）だけ残した。`issueCount` と
`pageInfo` は応答のままである。**件数はテストの主張に使わない。**

`kukv/octoscope` から対象を変えたのは、文書が `issueCount` と `pageInfo` を選ぶように
なって録り直すときに、2 ページに分かれてそれより小さい公開リポジトリを選んだため。

```bash
D=internal/github/gql/testdata
gh api graphql -F query=@internal/github/gql/work.graphql -f search='repo:kukv/koto' \
  | jq '.data.results.nodes |= .[3:8]' > $D/search_items.json
```

## `search_items_next.json`

同じ検索の 2 ページ目（`hasNextPage: false`）。録った日と対象は `search_items.json` と同じ。
Issue（#9）が入る 5 件だけ残した。`after` は 1 ページ目の `endCursor` である。

```bash
gh api graphql -F query=@internal/github/gql/work.graphql -f search='repo:kukv/koto' \
  -f after="$(jq -r .data.results.pageInfo.endCursor $D/search_items.json)" \
  | jq '.data.results.nodes |= .[28:33]' > $D/search_items_next.json
```

## `repo_prs.json`

`repo_prs.graphql` に対する実レスポンス。録った日: 2026-10-23、対象:
`kukv/koto`。開いている PR は 3 件（#47・#39・#37、renovate）で、どれも review decision
（`REVIEW_REQUIRED`）・ラベル・check roll-up（11 件、状態ごとの件数つき）・additions/deletions・
`bodyText` が埋まっている。

**`kukv/portfolio` から対象を変えた理由**: 文書が `contexts` の件数
（`totalCount`・`checkRunCountsByState`・`statusContextCountsByState`）を選ぶようになったので
録り直す必要があったが、その時点で portfolio に開いている PR が 1 件も無かった。
公開リポジトリのうち review decision・ラベル・check roll-up がそろうものを選んだ
（`gh repo view kukv/koto --json isPrivate` で公開を確認済み）。

**`kukv/octoscope` から対象を変えた理由**: 文書が `bodyText` を選ぶように
なったので録り直す必要があったが、その時点で octoscope に開いている PR が
1 件も無く、ノードが空のレスポンスしか録れなかった。公開リポジトリのうち
review decision と check roll-up が両方埋まっているものを選んだ
（`gh repo view kukv/<name> --json isPrivate` で公開を確認済み）。

renovate が書いた PR 本文が長くても、GitHub がそう返すものであり、**短くするための編集はしない**。

```bash
D=internal/github/gql/testdata
gh api graphql -F query=@internal/github/gql/repo_prs.graphql \
  -f owner=kukv -f name=koto | jq '.data.repository.pullRequests.nodes |= .[0:5]' > $D/repo_prs.json
```

## `repo_issues.json`

`repo_issues.graphql` に対する実レスポンス。録った日: 2026-09-20、対象:
`kukv/octoscope`。開いている Issue が #50 と #14（renovate の Dependency
Dashboard）の 2 件で、両方をそのまま残している。

2026-09-20 に文書が `bodyText` を選ぶようになったのに合わせて録り直した。

```bash
D=internal/github/gql/testdata
gh api graphql -F query=@internal/github/gql/repo_issues.graphql \
  -f owner=kukv -f name=octoscope | jq '.data.repository.issues.nodes |= .[0:5]' > $D/repo_issues.json
```

## `repo_prs_empty.json` / `repo_issues_empty.json`

`repo_prs.graphql` / `repo_issues.graphql` に対する実レスポンス。録った日: 2026-11-13、対象:
`kukv/test-repo`（公開）。開いている PR も Issue も 0 件で、`nodes` が空の配列になる。

**0 件であることがこの fixture の意味である。** 録り直すときに対象が 0 件でなくなっていたら、
件数を削って 0 件にするのではなく、開いている PR / Issue が 0 件の別の公開リポジトリを探して録る。

```bash
D=internal/github/gql/testdata
gh api graphql -F query=@internal/github/gql/repo_prs.graphql \
  -f owner=kukv -f name=test-repo > $D/repo_prs_empty.json
gh api graphql -F query=@internal/github/gql/repo_issues.graphql \
  -f owner=kukv -f name=test-repo > $D/repo_issues_empty.json
```

## `pr.json`

`pr.graphql` に対する実レスポンス。録った日: 2026-09-13、対象:
`kukv/octoscope#59`。ラベル 1 件・assignee 1 人・コメント 3 件
（`octocov` の Code Metrics Report 2 件と短い手書き 1 件）が入っている。

**#61 から録り直した理由**: #61 は labels と assignees が両方とも空で、
`prNode` の `labels` / `assignees` の json タグを壊してもどのテストも落ちなかった。
詳細画面はこの 2 つをそのまま描くので、空のまま描かれても誰も気づかない状態だった。

2026-09-13 に `comments` の `pageInfo` を選ぶようになったのに合わせて録り直した。
2026-10-23 に `contexts` の状態ごとの件数を選ぶようになったのに合わせて録り直した（check は 3 件）。
`kukv/octoscope#59` のコメントは 3 件で 1 ページに収まるため、この録りものが
確かめるのはフィールドの読み取りだけである。**`pr_comments.graphql` による
ページングの仕組みは録りものではなく `comments_test.go` 内のインライン JSON で
確かめる**（`pr_checks.json` と同じ方針）。2 ページ以上ある会話を録るには
コメントが 100 件を超える実在の PR が要り、それはこのリポジトリには無い。

```bash
D=internal/github/gql/testdata
gh api graphql -F query=@internal/github/gql/pr.graphql \
  -f owner=kukv -f name=octoscope -F number=59 | jq . > $D/pr.json
```

## `issue.json`

`issue.graphql` に対する実レスポンス。録った日: 2026-09-13、対象:
`kukv/octoscope#54`。ラベル 2 件・assignee 1 人・コメント 1 件が入っている。

**#50 から録り直した理由**: #50 は labels も assignees もコメントも空で、
`issueNode` のそれらの json タグや `toComments` の呼び出しを壊しても
どのテストも落ちなかった。Issue の会話は詳細画面の中身そのものである。

2026-09-13 に `comments` の `pageInfo` を選ぶようになったのに合わせて録り直した。

```bash
D=internal/github/gql/testdata
gh api graphql -F query=@internal/github/gql/issue.graphql \
  -f owner=kukv -f name=octoscope -F number=54 | jq . > $D/issue.json
```

## `repo_name.json`

`repo_name.graphql` に対する実レスポンス。録った日: 2026-09-12、対象:
`kukv/octoscope`。

```bash
D=internal/github/gql/testdata
gh api graphql -F query=@internal/github/gql/repo_name.graphql \
  -f owner=kukv -f name=octoscope | jq . > $D/repo_name.json
```

## `labels.json`

`labels.graphql` に対する実レスポンス。録った日: 2026-10-23、対象:
`bright-room-sandbox/octoscope-test-repository`（テスト用の公開リポジトリ。ラベル 19 件）。
並びは同じ日の `gh label list --limit 100` と一致した。

```bash
D=internal/github/gql/testdata
gh api graphql -F query=@internal/github/gql/labels.graphql \
  -f owner=bright-room-sandbox -f name=octoscope-test-repository | jq . > $D/labels.json
```
