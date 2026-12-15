# octoscope: スタンドアローン GitHub TUI への刷新 設計書

- 日付: 2026-09-05
- 対象リポジトリ: `kukv/herdr-plugin-github-dash` → `kukv/octoscope`
- UI モックアップ: https://claude.ai/code/artifact/96b1dad5-ed75-4176-b110-20923b1b565e

## 1. 背景と目的

現在のこのリポジトリは Herdr プラグイン専用の pane プロセスとして作られている。
起動経路が Herdr に固定されており（`HERDR_PLUGIN_CONTEXT_JSON` からの cwd 解決、
`open.sh` / `run.sh` という bash スクリプト、`herdr-plugin.toml` のアクション定義）、
そのため次の制約を抱えている。

- **Windows で使えない。** プラグインの起動経路が bash スクリプトであり、
  `herdr-plugin.toml` の `platforms` も `["linux", "macos"]` に限定されている。
- **単体で起動できない。** Herdr のワークスペース外からは何もできない。
- **機能が少ない。** 単一リポジトリの PR/Issue 一覧・詳細・コメント・
  ラベル/アサイニー編集・close/reopen のみ。レビュー、diff、CI、マージ、
  リポジトリ横断の閲覧はいずれもできない。

本設計はこれを、**Windows / macOS / Linux で動くスタンドアローンの
GitHub ダッシュボード TUI** として作り直すためのものである。
Herdr との統合は完全に廃止する（Herdr からは通常のコマンドとして起動すればよい）。

## 2. 名前の由来

**octoscope** = **Octo**cat + **-scope**。

- **Octo-**: GitHub のマスコットである Octocat から。このツールが見るものが
  GitHub であることを一目で示す。
- **-scope**: telescope（望遠鏡）、periscope（潜望鏡）、microscope（顕微鏡）と
  同じ接尾辞で、ギリシャ語 *skopein*（見る・観察する）に由来する。
  「道具を通して、肉眼では見えないところまで見渡す」という意味を持つ。

つまり **「GitHub を見渡すための望遠鏡」**。
このツールの中心的な価値は「操作」よりも先に「散らばった自分の仕事を
1 画面で見渡せること」にある、という設計思想をそのまま名前にしている。

命名候補として `ghd`（短いが一般名詞的で検索性が低い）と
`gh-dash`（用途は明快だが著名な同名 OSS `dlvhdr/gh-dash` と衝突する）も
検討したが、固有性と意味の両立を理由に `octoscope` を採用した。

- リポジトリ名: `octoscope`
- Go モジュールパス: `github.com/kukv/octoscope`
- バイナリ名: `octoscope`

## 3. 全体アーキテクチャ

> **この節は `2026-09-13-architecture-restructure-design.md` に置き換えられた（2026-09-13）。**

### 3.1 パッケージ構成

凡例: `[Phase 1]` は実装済み、無印は未着手（設計上の置き場所として予約してある）。

```
cmd/octoscope/        エントリポイント、フラグ解析                          [Phase 1]
internal/gh/          GitHub アクセス層が返すドメイン型                     [Phase 1]
  ├ cli/              gh CLI バックエンド（既存 internal/ghcli を移設）     [Phase 1]
  └ api/              go-github + githubv4 バックエンド                    (Phase 4)
internal/config/      設定ファイルの読み込み                                (未着手)
internal/i18n/        メッセージカタログ（en / ja、go:embed）               [Phase 1]
internal/tui/         Bubble Tea モデル群
  ├ app/              ルートモデル、タブ切替、共通キーマップ                [Phase 1]
  ├ work/             「自分に関係する仕事」ビュー                         [Phase 1]
  ├ repo/             Repos タブの右ペイン（1 リポジトリの PR/Issue 一覧） [Phase 1]
  ├ repos/            Repos タブ全体（サイドバー + リポジトリ追加ダイアログ + repo/）(Phase 4)
  ├ search/           クエリビルダーと結果                                  (Phase 4)
  ├ dialog/           ポップアップ（リポジトリ追加、保存クエリ呼び出し）    (Phase 4)
  ├ detail/           PR/Issue 詳細                                        [Phase 1]
  ├ icon/             状態アイコン                                        [Phase 1]
  ├ layout/           表示幅に応じた行の折り返し・切り詰め（`ClipLines`）  [Phase 1]
  ├ diff/             diff ビューア（ファイルサイドバー + 行コメント）      (Phase 2)
  └ review/           レビュー提出のポップアップ                            (Phase 2)
```

`internal/tui/repo`（単数）と `internal/tui/repos`（複数）は綴りが似ているが別のパッケージ。
`repo` は Phase 1 で作った、1 つのリポジトリの PR/Issue 一覧だけを描く右ペイン。
`repos` はサイドバーとリポジトリ追加ダイアログを含む Repos タブ全体で、Phase 4 で新設する。
`repo` を `repos` に改名するのではなく、`repos` が `repo` を右ペインとして内包する形になる。

刷新前の UI は、一覧・詳細・コメント入力・ピッカーの状態が 1 つのモデルに
同居していた。ここにタブ・diff・checks を足すと破綻するため、
刷新の一環としてビュー単位のサブモデルへ分割する。各サブモデルは
「何を表示するか」「どの操作を受け付けるか」を自身の `Update`/`View` に閉じ込め、
親モデルとはメッセージ型のみで通信する。

### 3.2 バックエンド抽象

> **この節は `2026-09-13-architecture-restructure-design.md` に置き換えられた（2026-09-13）。**

`internal/gh` は interface を export しない（`.claude/rules/architecture.md`
「interface は利用側で定義する」）。バックエンドの差し替えは、`internal/gh` 側に
共通の `Client` interface を置くのではなく、両バックエンドが**同じドメイン型を返す
具体型**として実装され、それぞれの利用側（`internal/tui` の各サブモデル）が宣言する
小さな interface を両方とも満たす、という形で成立する。利用側は「自分が呼ぶメソッド」
だけを interface として宣言するため、`cli` と `api` のどちらが裏で動いているかを
知る必要がない。

| 実装 | 手段 | 認証 |
|---|---|---|
| `cli`（既定） | `gh` コマンドの実行（`gh api graphql` を含む） | `gh auth login` に委ねる |
| `api`（フォールバック） | `go-github` / `githubv4` による HTTP 直叩き | `GH_TOKEN` / `GITHUB_TOKEN` |

起動時に `exec.LookPath("gh")` を試み、見つかれば `cli`、見つからなければ
環境変数のトークンで `api` を構築する。どちらも利用できない場合は、TUI を起動する前に、
`gh auth login` の実行かトークンの設定を促す案内を標準エラーに出し、終了コード 1 で終わる。
alt screen に入ってから出すと、画面を消したときに文言が残らないため。

`internal/gh/cli` の `Client` は `run`（`runFunc` 型）を差し替え可能なフィールドとして
持っており、この抽象化はその延長線上にある。

### 3.3 データ取得

主軸は GraphQL（`gh api graphql` もしくは `githubv4`）。
リポジトリ横断の取得では `search(type: ISSUE, query: ...)` を使い、
`review-requested:@me`、`author:@me`、`assignee:@me`、`mentions:@me` といった
検索クエリで各セクションを構成する。リポジトリごとに `gh pr list` を
繰り返し呼ぶ方式に比べ、リクエスト数が桁違いに少ない。

また `reviewDecision` や `isDraft` といった既存コードが依存しているフィールドは
REST では取得できず GraphQL 専用である。この点でも GraphQL を主軸に据える。

### 3.4 対象リポジトリの決定

Herdr のコンテキストに代わり、次の優先順で決定する。

1. `--repo owner/name` フラグ（明示指定）
2. カレントディレクトリの git remote（`gh` と同じ暗黙の挙動）
3. どちらも無い場合はリポジトリ非依存の Work タブから開始

## 4. 画面構成

3 つのタブを並列に持ち、`1` / `2` / `3` で切り替える。
タブごとに役割が違うため、共通のレイアウトを被せず、それぞれに合った形を採る。

**起動直後のタブは、対象リポジトリの決まり方で変わる。**

- `--repo` で明示されているときは **Repos タブ**。フラグを渡すのは
  「このリポジトリを見に来た」という意思表示であり、そこから始めるのが素直である
  （2026-09-07 に利用者と決めた）
- そうでないときは **Work タブ**。カレントディレクトリの git remote は起動後に
  解決されるので、最初のフレームの時点では対象リポジトリが決まっていない。
  あとから解決しても、**タブは移さない** — 利用者が既に見ている画面を奪わないため
- 設定ファイルの `default_tab: repos`（§5）は、カレントディレクトリのリポジトリが解決できたときだけ効く。
  解決した時点で 1 回だけ Repos タブに移る。それまでに利用者が自分でタブを選んでいれば移らない。
  解決できなければ移らず、Work タブのままになる

**タブ行には常に 3 つのタブが並ぶ。** 対象リポジトリが決まっていなくても Repos タブはあり、
サイドバーには設定ファイルの `repositories` が並ぶ。`repositories` が空のときは、カレントの
リポジトリの解決を待つあいだ読み込み中を出し、解決できなければ「リポジトリがまだありません」と、
`g` で自分のリポジトリから選べることを案内する（`repo/render.go`）。

### 4.0 マウス操作

キーボードだけで全機能に届くことを前提としたうえで、マウスも受け付ける。
Bubble Tea v2 では `View.MouseMode = tea.MouseModeCellMotion` を立てて有効化し、
`tea.MouseClickMsg` / `tea.MouseWheelMsg` として受け取る。

| 操作 | 動作 |
|---|---|
| タブ行のクリック | そのタブへ切り替え |
| カード / 行のクリック | 選択 |
| **選択中**のカード / 行の再クリック | 詳細を開く |
| ホイール | ポインタの下の列 / 一覧でカーソルを移動、詳細ビューでは本文をスクロール |

**ダブルクリックは使わない。** Bubble Tea はダブルクリックを報告しないため、
自前で 2 回のクリックの間隔を測る必要があり、`Update` に時計が入る。
「1 回目で選択、選択中をもう 1 回で開く」なら時計もしきい値も要らず、
テストも決定的に書ける。

**ドロワーはスクロールしない。** 表示量が固定（本文 3 行 + checks 5 件）で
スクロール状態を持たないため、ドロワー上のホイールは何もしない。

マウスのメッセージは**ブロードキャストしない。** キー入力と同じく、
表示中のタブ 1 つにだけ配る。ルートモデルは自分が描いたタブ行の高さ分だけ
Y 座標を引いてから子に渡すので、子は自分が画面のどこに置かれたかを知らない。

**当たり判定は描画と同じ関数を読む。** `boardTop`、`columnWidth`、
`cardLineCount`、タブのラベル一覧などを `View` と共有する。
レイアウトを 2 度計算する当たり判定は必ずずれる。

### 4.1 Work タブ — カンバン

セクションを**列**として横に並べる。`h` / `l` で列、`j` / `k` で行を移動する。

| 列 | 検索クエリ |
|---|---|
| Review requested | `is:open is:pr review-requested:@me archived:false` |
| Your PRs | `is:open is:pr author:@me archived:false` |
| Assigned | `is:open assignee:@me archived:false` |
| Mentioned | `is:open mentions:@me archived:false` |

どの列も `archived:false` を付ける。アーカイブ済みリポジトリは読み取り専用で、
PR はマージもレビューもできず Issue も閉じられない。盤面から手を出せないものを
並べても滞留量が読めなくなるだけである。Search タブはユーザーの書いたクエリを
そのまま送るので、この既定は掛けない。

**画面は必ず端末に収まる。** 上から タブ行 / 盤面 / ドロワー / キーバー で、
ドロワーとキーバーの高さは固定。盤面は残りをもらい、**カーソルのある列だけが
スクロールする**（他の列は先頭から）。盤面が伸びて下のものを画面外へ
押し出してはならない。

**列見出しには件数を右詰めで置く。** Review requested は 0 件でないとき赤。
列の高さがそのまま滞留量になるのがこのレイアウトの要点だが、スクロールする
以上は数字でも言う必要がある。

**列の区切りは縦罫線。** 見出しの下に横罫線は引かない。罫線は最も長い列の
終わりで止める。空白に枠を描くと、どの列がどこまで伸びているかが見えなくなる。

**各カードは枠付きのボックス**で、中身は 4 行。1 行目に状態アイコン・
リポジトリ名（`owner/name`）・番号、2〜3 行目にタイトル、4 行目に checks の進捗バー・
経過時間・ラベルを置く。checks が無い PR は、バーの代わりに `approved` / `draft` の
語を置く。**選択中のカードは枠の色と背景で示す。**

1 行目が入りきらないときは**リポジトリ名を切り詰め、番号は必ず残す**。
番号がそのカードの識別子であり、切れた番号は何も指さない。

**タイトルの行数は 2 で固定する。** 1 行に収まっても 2 行目は空けたままにする。
カードの高さが可変になると、スクロール窓とマウスの当たり判定が「カードの高さで
割る」計算を使えなくなり、短いタイトルが上にいくつあったかで位置がずれる。
タイトルの 2 行目はインデントしない。狭いカードでは桁が惜しい。

画面下部のドロワーは左右 2 段組。左に本文と
`owner/name #番号 · @作成者 · head → base · +追加 −削除 · ラベル`、
右に checks の一覧。`enter` を押さずに中身を読める。
**Repos タブも同じドロワーを使う**（§4.2）。

タブ行の右端に盤面の要約（要対応 N・CI 失敗 M・更新からの経過）を出す。

### 4.2 Repos タブ — サイドバー + サブタブ

左ペインにリポジトリ一覧、右ペインに選択中リポジトリの中身を置く 2 ペイン構成。

- サイドバーの各行には PR 件数 / Issue 件数のバッジを出し、開く前に状況が分かるようにする
- 右ペインは `tab` で **Pull Requests** / **Issues** のサブタブを切り替える。両者を混ぜない。
  サブタブ名の横に件数を出し、開かずに向こう側の量が分かるようにする
- 右ペインのリストは桁を揃えた表として描く。**状態・番号は固定幅、経過時間は右詰め、
  checks は固定幅、タイトルが残りをもらう。** 日本語のタイトルが後続の桁を押さないこと
- リストの下に選択中アイテムの要約を **固定の高さで**出す。選択が動くたびに
  表が上下してはならない。**この要約は Work のドロワーそのものである**（§4.1）。
  左に本文と `owner/name #番号 · @作成者 · head → base · +追加 −削除 · ラベル`、
  右に checks の一覧。サイドバーも跨いで画面の全幅に敷き、100 桁未満では
  Work と同じく畳む（上記「端末幅が足りない場合」の 3 番目）

リポジトリ一覧は「所有者を切り替える」のではなく、**利用者が育てる一覧**とする。
サイドバー末尾の「＋ リポジトリを追加」ボタン、またはどこからでも `a` で
追加ダイアログをポップアップし、`owner/name` を入力して一覧に足す。
入力中は GitHub 検索で候補を引いて提示する。削除は `x`。
一覧は設定ファイルに永続化する。

初回起動時は一覧が空になるため、自分のリポジトリと所属 Org のリポジトリを
初期投入する導線を用意する。

### 4.3 Search タブ — クエリビルダー

左ペインでフィルタ項目（type / state / org / repo / author / label / review / sort）を
組み立て、右ペインに結果を出す。組み立て結果の生クエリは上段に常時表示し、
`e` で直接編集もできる。label や author は候補をチップとして提示する。
チップは入力欄を開いているときに `tab` / `shift+tab` で選び、選んだ名前が入力欄に入る。

GitHub の検索構文を覚えていなくても絞り込めることがこの形の目的であり、
構文を網羅することは目的としない。網羅が必要な場合は生クエリの直接編集に落とす。

組み立てたクエリは `s` で保存し、保存済みクエリは `Ctrl+O` のポップアップから
呼び出す。Repos の追加ダイアログと同じ「ポップアップで選ぶ」操作に揃える。

### 4.4 詳細ビュー

PR / Issue の詳細からは、diff 閲覧、レビュー提出、checks 一覧、merge 操作へ遷移する。
diff とレビューは Phase 2、checks 一覧と merge は Phase 3 で作る。

モックアップに diff・レビュー・checks・merge の画面は無く、キーバーに
`d` / `v` / `m` が予約されているだけである。以下の 4.4.1〜4.4.4 がその設計であり、
**この 4 節についてはモックアップではなくこの文章が正**である。
checks の入口は `s` とする（`k` は行移動で埋まっている）。

#### 4.4.1 diff ビュー

**左にファイルのサイドバー、右にそのファイルの diff** を置く 2 ペイン構成とし、
Repos タブと骨格を揃える。unified 表示のみとする。左右 2 分割の split は
80 桁で片側 40 桁しか残らず、コードの行がほぼ読めないため採らない。

```
┌─ 1 Work  2 Repos ────────────────────────────────────────┐
│ kukv/koto #128 feat: add relation graph traversal        │
│ feat/graph → main · 4 files +218 −31 · pending · 2       │
├─ Files ────────────┬────────────────────────────────────┤
│ ▸ graph/walk.go    │ @@ -12,7 +12,9 @@ func Walk(...)    │
│     +182 −4     ●2 │  12  12   ctx, cancel := ...       │
│   graph/walk_test  │  13  13   defer cancel()           │
│     +30  −0        │  14     - if depth == 0 {          │
│   cmd/root.go      │      14 + if depth <= 0 {          │
│     +6   −27       │      15 +   depth = defaultDepth   │
│   README.md        │  15  16   }                        │
│     +0   −0        │ ▌ ● kukv: ここは 2 が既定では?      │
└────────────────────┴────────────────────────────────────┘
 j/k 行  [/] ファイル  {/} ハンク  c 行コメント  v レビュー
```

- サイドバーの各行はパス、`+追加 −削除`、その ファイルに付いたスレッドの件数バッジ
- diff の行は `旧行番号 新行番号 記号 本文`。**両側の行番号を各行が持つ。**
  行コメントの投稿には行番号と、それが旧側か新側かの区別が要る
- 行の本文はシンタックスハイライトする（4.5 の「装飾は最大限」）
- レビューのスレッドは該当行の直下に `▌` 付きで展開する。
  **解決済み（resolved）と outdated のスレッドは畳んで件数だけ出し、
  その行で `enter` を押したときに開く。** 既に片付いた議論が diff を押し流さないため
- 自分の未提出コメントは既存スレッドと同じ場所に、色で区別して並べる
- 同じファイルのスレッドでも、行が動いたり消えたりして今の diff の行に載らないものは、
  ファイルの末尾に見出し付きでまとめて出す。捨てると、誰にも見えないコメントに誰も返事をしなくなる

入口は Work のカード、Repos タブの行、詳細ビューのいずれからも `d`。

| キー | 動作 |
|---|---|
| `j` / `k` | 行 |
| `[` / `]` | ファイル |
| `{` / `}` | ハンク |
| `h` / `l` | ペイン |
| `c` | この行にコメントを書く |
| `enter` | 畳まれたスレッドを開く |
| `v` | レビューを提出する |
| `X` | 未提出のレビューを破棄する（`y` 確定 / `n` 中止） |
| `r` | 取り直す |
| `esc` / `q` | 戻る |

マウスはサイドバーの行のクリックでファイル選択、ホイールで diff のスクロール
（4.0 に従い、当たり判定は描画と同じ関数を読む）。

サイドバーの幅は 22 桁。ガター（行番号 2 つと記号）は 11 桁を床とし、
9999 行を超えるファイルではその分だけ広がる（4.6）。

**Phase 2 の既知の限界。** 既存スレッドは、diff に載っているファイルの行にしか
描けない。フォースプッシュ後などでスレッドの対象ファイルが今の diff に
1 つも無い場合、そのスレッドはどこにも描かれず利用者からは見えない
（スレッドへの返信・解決も範囲外。下の Phase 2 の項を参照）。

`reviewThreads` は全ページ取る。各スレッドの `comments`（50 件）は
ページングしていないので、それを超えるスレッドではコメントが黙って欠ける。
**`statusCheckRollup.contexts`（100 件）も同じ穴で**、4.4.3 がそこを読む。
どちらも Phase 3 で対応する。

#### 4.4.2 レビューの提出

**未提出のレビューは GitHub 側の pending review として持つ。** 行コメントを
octoscope のメモリに溜めて提出時に一括で送る方式と比べ、エンドポイントは増えるが、
**octoscope を閉じても書きかけが消えず、GitHub の Web UI とも同じものを見る。**

GraphQL の 4 つの mutation で足りる。

| したいこと | mutation |
|---|---|
| 未提出のレビューを始める | `addPullRequestReview` |
| 行コメントを 1 件足す | `addPullRequestReviewThread` |
| 提出する | `submitPullRequestReview` |
| 書きかけが無い状態でそのまま提出する | `addPullRequestReview`（`event` と `body` を付ければ 1 回で済む） |
| 破棄する | `deletePullRequestReview` |

diff を開いた時点で `pullRequest.reviews(states: [PENDING])` を引き、
**既にあれば黙って引き継ぐ**。ヘッダに `pending · N` と出して、
書きかけが存在することを隠さない。

`v` で提出のポップアップを開く。event（approve / request changes / comment）を
選び、本文を書いて `ctrl+s` で提出する。提出後は PR を取り直し、
一覧のレビュー状態を更新する。

**書きかけが無くても `v` は開く。** diff を読んで何も言うことがなく approve する、
というのがレビューで最も多い形であり、そこに未提出レビューを先に作らせる理由が無い。
書きかけが無いときは `addPullRequestReview` に `event` を付けて 1 回で送る。

**提出のポップアップは詳細ビューからも開く。** diff を読まずに approve したい
場面はあり、そのために diff を経由させる理由が無い。

#### 4.4.3 checks ビュー

**左に check の一覧、右に選択中の check のログ**を置く 2 ペイン構成とし、
diff ビューと骨格を揃える。入口は詳細ビュー・Work のカード・Repos タブの行から `s`。

```
┌─ kukv/octoscope #61 ─────────────────────────────────────┐
│ CI #88 · 2 failing · 1 running                           │
├─ Checks ───────────┬─────────────────────────────────────┤
│ CI                 │ Run osv-scanner-action              │
│  ✗ test      2m14s │ ##[group]Run google/osv-scanner...  │
│  ✓ lint      1m02s │   scan-args: --recursive            │
│ security           │ ##[error]Process completed with ... │
│  ✗ sca       0m48s │                                     │
│ その他             │                                     │
│  ● ci/circleci     │                                     │
└────────────────────┴─────────────────────────────────────┘
 j/k 行  enter ログ  L 全ログ  R 再実行  o ブラウザ  r 取り直す
```

- 一覧はワークフロー名（`checkSuite.workflowRun.workflow.name`）でグループし、
  **失敗したワークフローを先頭に置く**
- 再実行できるワークフローの run を持たない check は、**「その他」の見出しで
  まとめて末尾に置く**。そこに入るのは 2 種類。外部 CI の StatusContext と、
  **GitHub App が作った check run**（`checkSuite.workflowRun` が `null` で返る。
  Codecov や Sonar がこれ）
- **見出しは群の名前であって、「再実行できる」の印ではない。** 再実行とログは
  check ごとの性質で、run を持たない check では `R` と `enter` が理由を出して断る
- 各行は状態のグリフ、名前、`completedAt - startedAt` の所要時間。
  グリフは 4.5 のアイコンセットから引く（Nerd Font 依存の文字を直接書かない）
- ログは既定で**失敗したステップのみ**（`gh run view --job <id> --log-failed`）。
  `L` で全ログ（`--log`）に切り替える。知りたいのはほぼ常に失敗箇所であり、
  全ログは取得も描画も重い（実測で失敗ジョブ 1 件が 28 行に対し全体 251 行）
- **成功したジョブに `--log-failed` を投げると出力が空で終了コードは 0 になる。**
  これはエラーではないので、そのときは「失敗したステップはありません」と出す
- `gh run view --log` の各行は `ジョブ名 \t ステップ名 \t タイムスタンプ 本文` の
  タブ区切りである。**ジョブ名とステップ名は剥がし**、ステップ名は区切りの見出しに使う。
  タイムスタンプは残す（ログから時刻を落とすと読む意味が減る）。
  タイムスタンプを持たない継続行がある
- **長い行は折り返さず切り、`h` / `l` で横スクロールする。** ログは 1 行が長く、
  折り返すと画面が段落で埋まって流れが追えなくなる
- 更新は `r` の手動のみ。進行中の run を自動で追いかけない
  （4.0 と同じ理由で `Update` に時計を持ち込まない。必要になったら改めて設計する）

| キー | 動作 |
|---|---|
| `j` / `k` | 行 |
| `h` / `l` | ペイン、ログの横スクロール |
| `enter` | 選択中の check のログを出す |
| `L` | 全ログと失敗ステップのみを切り替える |
| `R` | 再実行（失敗ジョブのみ / ワークフロー全体をポップアップで選ぶ） |
| `o` | ブラウザで開く |
| `r` | 取り直す |
| `esc` / `q` | 戻る |

**ログと再実行は GitHub Actions の check にしか無い。** 外部 CI の StatusContext は
`targetUrl` を持つだけなので、`o` でそれを開く。`L` や `R` を押したときは
無言で無視せず、4.4.1 と同じ `declined` の 1 行で理由を出す。

必要な id は GraphQL から取れる（実測で確認した）。

| 欲しいもの | フィールド | 渡す先 |
|---|---|---|
| ジョブ id | `CheckRun.databaseId` | `gh run view --job <id>` |
| run id | `CheckRun.checkSuite.workflowRun.databaseId` | `gh run rerun [--failed] <id>` |
| ワークフロー名 / 実行番号 | `...workflowRun.workflow.name` / `runNumber` | 見出し |
| 外部 CI のリンク | `StatusContext.targetUrl` | `o` |

`gh run rerun --job` は Web の URL に出る番号ではなく `databaseId` を要る、と
`gh` 自身が注意している。ここで使う `CheckRun.databaseId` はその `databaseId` と
同じ値である（`detailsUrl` の `.../job/<databaseId>` と一致することを確認した）。

#### 4.4.4 merge

`m` でポップアップを開く。方式の選択、オプション、実行の 3 段を 1 つの画面に置く。

```
┌─ Merge #61 ─────────────────────────────┐
│ ○ Squash and merge                      │
│ ○ Create a merge commit                 │
│ ○ Rebase and merge                      │
│                                         │
│ ブランチはマージ後に削除される          │
│ [ ] auto-merge（checks の通過後に）     │
│                                         │
│ ⚠ レビューが承認されていません          │
│   enter マージ  esc 中止                │
└─────────────────────────────────────────┘
```

- 方式は**リポジトリが許したものだけ**出す（`squashMergeAllowed` /
  `mergeCommitAllowed` / `rebaseMergeAllowed`）。選べない項目を並べて
  押させてから断らない
- **ブランチ削除はトグルできない。** `mergePullRequest` に削除の入力が無い
  （2026-09-08 に introspection で実測）。削除はリポジトリの `deleteBranchOnMerge` に
  従って GitHub 側が行うので、その値を**読み取り専用の 1 行で見せる**
- auto-merge は `autoMergeAllowed && viewerCanEnableAutoMerge` のときだけ選べる。
  **`mergeStateStatus` が `CLEAN` のときも選べない**——待つものが残っていない PR への
  有効化を GitHub が断るからである。選べないときは理由を 1 行出す
  （リポジトリで有効化されていない、など）。
  **`BLOCKED` と `BEHIND` のときは選べる**——保護ルールが checks やベースへの追従を
  待たせている状態で、それを待つのが auto-merge の用途である。admin が保護ルールを無視してマージできる
  状態と同じ 2 つであり、draft / `CONFLICTING` / `DIRTY` / 計算中は
  「待てば解ける」ものではないので選べない。直接マージの `enter` は下のとおり
  従来どおり塞ぐ。
  `autoMergeRequest` が既にあるときは、`m` は**解除**を提案する
- **`mergeable: UNKNOWN` はエラーではない。** GitHub がマージ可能性を計算中の
  ふつうの状態であり、実測でも普通に返る。「計算中」と出して `r` で取り直す。
  **計算中の `enter` は塞ぐ**——マージできるか分かっていない状態で送るのは、
  確認 1 段だけという下の方針と噛み合わない。
  `CONFLICTING` や `mergeStateStatus` の `BLOCKED` / `BEHIND` / `DIRTY`、
  そして draft（`isDraft`。`mergePullRequest` が断る）も `enter` を塞ぎ、理由を出す
- **確認はこのポップアップ 1 段だけ。** 方式を選んで `enter`、`esc` で中止。
  `X`（レビューの破棄）と同じ流儀に揃える
- 成功したら詳細ビューを閉じて Work に戻り、再取得する。マージ済みの
  カードは一覧から消える
- 失敗（他人が先にマージした、保護ルールに当たった）は GitHub のメッセージを
  そのまま出す

mutation は 3 つ。

| したいこと | mutation |
|---|---|
| マージする | `mergePullRequest` |
| auto-merge を有効にする | `enablePullRequestAutoMerge` |
| auto-merge を解除する | `disablePullRequestAutoMerge` |

**`gh pr merge` は使わない。** ローカルの作業ツリーに触れうるうえ、対象 PR を
cwd から推測する経路が混ざる。mutation ならレビュー（4.4.2）と同じく
GitHub 側だけで完結する。再実行にはこれに当たる mutation が存在しないため、
そちらは `gh run rerun` を使う。

### 4.5 装飾

装飾の強度は**最大限**とする。具体的には次を含む。

- 行内の checks 進捗バー（`▰▰▰▰▰▱▱`）
- GitHub ラベルの実色を再現した塗りつぶしバッジ
- 状態アイコン（成功 / 失敗 / 実行中 / draft / approved）
- diff のシンタックスハイライト（Phase 2）

変更量の推移スパークライン（`▁▃▅▇▅▂`）も候補に挙げたが、利用者の選択で見送った。

シンタックスハイライトは chroma で行う。`.claude/rules/tui.md` は
「色は `internal/tui/theme` にだけ書く」としているが、chroma のスタイルは
配色そのものであり、ビューに持たせるとこの規約が崩れる。
**chroma のスタイル名を `theme` に置き、`theme` がハイライト済みの文字列を返す。**
ビューは chroma を import しない。実装時に rules も同じ内容へ更新する。

アイコンは 3 つのセットを持つ。`unicode`（既定）、`nerd`、`ascii`。

**自動判定はしない。** 端末は使用中のフォントもその収録範囲も報告せず、
`TERM_PROGRAM` はパッチ済みフォントの有無について何も言わないため、
「Nerd Font が使えるか」を検出する信頼できる手段が無い。
推測して外すと、盤面が豆腐で埋まって読めなくなる。

したがって選択は利用者が行い、既定はフォントを要求しないセットとする。

| 指定方法 | 内容 |
|---|---|
| `--icons unicode\|nerd\|ascii` | その場限りの上書き |
| 環境変数 `OCTOSCOPE_ICONS` | 恒久的な指定 |
| 設定ファイルの `icons`（§5） | 環境変数の下に置く |

候補はフラグ → 環境変数 → 設定ファイルの順に見る。`auto`・空・未知の値は指定が無いものとして飛ばし、
次の候補へ進む。どれでも決まらなければ `unicode` になる。
タイプミスで盤面が描けなくなるより、既定に落ちるほうがよい。

**どのセットのグリフも表示幅は 1 桁でなければならない。** Nerd Font の
グリフは私用領域にあり、幅は前提にできない（§6.4）。
`TestEveryGlyphIsOneColumn` がこれを縛っている。

### 4.6 幅への対応

端末幅が足りない場合は、次の順に段階的に劣化させる。

1. サイドバーを畳む（Repos / Search / diff。diff は 100 桁未満で畳み、
   現在のファイル名だけをヘッダに残す）
2. Work のカンバンを 2 列にする（120 桁未満）。4 列のままだと 1 枚のカードの内側が
   18 桁ほどにしかならず、1 行目の `owner/name #番号` が読めない
3. ドロワー・詳細ペインを畳む（100 桁未満。Work / Repos）
4. Work タブのカンバンを 1 列ずつのページングに切り替える（80 桁未満）

**カードの枠はどの幅でも外さない。** 列数が幅に追従するので、枠の 2 桁が致命的に
なるほど細い列は生じない。いちばん細いのは 80 桁の 2 列で、1 枚 38 桁・内側 34 桁ある。

Work の列数は 1 / 2 / 4 の 3 段。セクションが 4 つなので、どの段でもページが
きれいに割れる。3 列は割れず、最後のページが 1 列だけになるので入れない。
`h` / `l` はどの段でも 4 列の間を動き、カーソルのいる列を含むページが表示される。

ドロワーのしきい値は列数と別に持つ。結果として 100〜119 桁は「2 列 + ドロワー」になる。

## 5. 設定ファイル

`$XDG_CONFIG_HOME`（未設定なら `~/.config`）配下の `octoscope/config.yaml` を読む。
Windows だけは `%AppData%` 配下。カタログと同じ形式に揃え、YAML のパーサを 1 つに保つ。

**macOS も `~/.config` に置く。** `os.UserConfigDir()` は macOS で
`~/Library/Application Support` を返すが、dotfiles で設定を持ち回る利用者にとって、
そこは空白を含むうえに OS ごとの分岐を強いる場所である。Unix の側を 1 つの規則に
まとめ、分岐を「Windows かどうか」だけに留める（2026-09-16 に変更。v0.7.0）。

保持する内容は次に留める。設定が無くても全機能が動くことを前提とする。

| 項目 | 内容 |
|---|---|
| `repositories` | Repos タブに表示する `owner/name` の一覧 |
| `saved_queries` | Search タブで保存したクエリ（名前とクエリ文字列） |
| `default_tab` | 起動時に開くタブ（`repos` の扱いは §4） |
| `icons` | グリフの集合（`unicode` / `nerd` / `ascii`、既定は `unicode`） |
| `language` | 表示言語（`en` / `ja`、既定は自動判定） |

### 5.1 フラグと設定の関係

コマンドラインのフラグは**その場限りの上書き**に限る。恒久的な設定は設定ファイルに置く。

Phase 1 の追補で `--icons` が加わり、フラグは `--repo` / `--lang` / `--icons` /
`--version` の 4 つになった。恒久的な指定は環境変数 `OCTOSCOPE_ICONS` と設定ファイル
（`icons`）のどちらでもでき、優先順は `--icons` → `OCTOSCOPE_ICONS` → 設定ファイルの
`icons` → 自動判定である。**次にフラグを足すときは、設定ファイル側に置けないかを
先に検討する。**
設定項目の名前を `icons` としたのは、真偽値の名前（`nerd_font` のような）では
`ascii` を指定できないためである。

Phase 0 時点のフラグは `--repo` / `--lang` / `--version` の 3 つで、
フラグ定義はエントリポイントに直接書いてよい。ただしフェーズが進んでフラグが増える場合、
**4 つを超えた時点で設定ファイル側に寄せられないかを先に検討する**。
「毎回変える値」だけがフラグに残り、それ以外は設定ファイルへ移す。

フラグを増やすかどうかの判定は「利用者が起動ごとに変える値か」。
変えないならフラグではなく設定である。

### 5.2 リリースと保護ルール

配布は GoReleaser で行う。GoReleaser 自身は**コミットもタグも作らない**。
既に存在するタグを読んで GitHub Release を作り、成果物を添付するだけである。
タグを作るのは、ローカルで `git tag` して push する人間。

`kukv/structure` のリポジトリモジュールはタグに対する保護ルールセット
（作成・更新・削除を禁止）を張っており、bypass できるのは管理者ロールと
`kita_chan_bot` の GitHub App だけである。したがって:

- **タグを push できるのはリポジトリ管理者本人。** これは現在の運用と一致する
- リリースワークフローの `GITHUB_TOKEN` は Release の作成にしか使わないので、
  タグ保護には抵触しない
- **将来 CI からタグを作る形にする場合**（release-please のような自動化を入れる、
  Homebrew tap へ push するなど）は、`GITHUB_TOKEN` が bypass 対象でないため
  必ず弾かれる。そのときは `kita_chan_bot` の App トークンに切り替える。
  `GITHUB_TOKEN` で作った Release やタグは後続のワークフローを起動しない、
  という別の制約もある

## 6. 多言語対応

英語と日本語に対応する。既定は英語とし、日本語は環境または設定から選ばれたときに使う。

### 6.1 翻訳の対象と対象外

翻訳するのは**このツール自身が書く文字列**に限る。

| 対象 | 例 |
|---|---|
| ラベル・見出し | `Review requested` / `レビュー依頼` |
| キーバインドの説明 | `move` / `移動` |
| 状態語 | `draft`、`approved`、`running` |
| エラーメッセージ | `gh CLI not found...` |
| 相対時刻 | `2h ago` / `2 時間前` |
| 日時 | ロケールに応じた書式 |

翻訳しないもの:

- GitHub から取得した内容（タイトル、本文、コメント、ラベル名、ユーザー名、
  ブランチ名、checks のジョブ名）
- GitHub の検索構文（`is:open`、`label:` など）。Search タブのクエリビルダーでは、
  **項目名は翻訳するが、生成されるクエリ文字列は翻訳しない**
- コマンドラインの `--help` 出力。`--lang` 自体がフラグである以上、
  フラグを解析し終えるまで言語が決まらないため、英語固定とする
- タブ名（`Work` / `Repos` / `Search`）。キー `1` / `2` / `3` と対で
  覚える画面上の識別子であるため

### 6.2 実装方針

- カタログは `nicksnyder/go-i18n/v2` を使い、`internal/i18n` に置く
- 翻訳ファイルは YAML（`active.en.yaml`、`active.ja.yaml`）とし、`go:embed` で
  バイナリに埋め込む。3 OS でファイル配置を気にしなくて済む。
  メッセージ ID は `list.no_open_prs` のように階層を持つため、
  ネストで表現できる YAML の方が読み書きしやすい
- コード側はメッセージ ID で参照する（`i18n.T("work.review_requested")`）。
  日本語・英語のどちらもハードコードしない
- 複数形は go-i18n の plural 機能に任せる。日本語には複数形が無いため
  `other` のみを定義する

### 6.3 言語の決定順

1. `--lang en` / `--lang ja` フラグ
2. 設定ファイルの `language`
3. OS のロケール。Unix 系は `LC_ALL` → `LC_MESSAGES` → `LANG`、
   Windows はユーザー既定ロケールを参照する（`jeandeaual/go-locale` を使う。
   Windows では `LANG` が未設定なのが通常のため、環境変数だけでは判定できない）
4. 上記で決まらなければ英語

### 6.4 表示上の注意

日本語は多くが全角で、ターミナル上では 1 文字 2 桁を占める。
既存コードは `github.com/charmbracelet/x/ansi` で表示幅を計算しており、
この方針を全ビューで守る。`len()` や `utf8.RuneCountInString()` で
桁を数える実装を混入させない。特に次の箇所で桁ずれが出やすい。

- Repos タブ・Search タブの桁揃えテーブル
- Work タブのカンバンのカード（1 列あたり 30 桁前後しかない）
- キーバインドを並べるフッター

### 6.5 テスト

各ビューの golden test を `en` と `ja` の両方で回し、
桁揃えが崩れないことを検証する。翻訳漏れ（カタログに無い ID）は
テストで検出できるようにする。

## 7. フェーズ分割

各フェーズが単独で「動いて使える」状態になるように切る。
フェーズごとに spec → 実装計画 → 実装のサイクルを回す。

### Phase 0: スタンドアローン化とリネーム

- GitHub 上でリポジトリ名を `octoscope` に変更（旧 URL はリダイレクトされる）
- `structure` リポジトリ側の Terraform を追従させる（別 PR、詳細は §9）
- `go.mod` を `github.com/kukv/octoscope` に変更し、全 import を更新
- Herdr 資産の削除: `internal/herdrctx`、`herdr-plugin.toml`、`open.sh`、`run.sh`、
  および `GITHUB_DASH_URL` によるリンクハンドラ経路
- `main.go` を `cmd/octoscope/main.go` へ移動
- `--repo` フラグと cwd の git remote による対象リポジトリ解決を実装
- `internal/i18n` の土台を作り、既存の全文字列をカタログへ移す（§6）。
  以降のフェーズでは、文字列を足すときに必ず両言語のカタログへ足す
- GoReleaser 設定とリリースワークフローを追加（GitHub Actions は
  full-length commit SHA でピンする org ポリシーに従う）
- README を全面的に書き換える。英語版（`README.md`）と日本語版（`README.ja.md`）を
  用意し、相互にリンクする。ツール自身が両言語に対応する以上、
  入り口のドキュメントも揃える

**検証**: `GOOS=windows/darwin/linux` のクロスコンパイルが通ること。
`octoscope --repo kukv/octoscope` で既存の PR/Issue ビューが従来どおり動くこと。
`--lang ja` と `--lang en` の両方で golden test が通ること。

### Phase 1: Work タブと GraphQL バックエンド

- **翻訳漏れ検出ガード**（§6.5）。Phase 0 で入れたテストは `i18n.IDs()` を
  回しておりカタログ自身の ID しか見ないため、コード側の ID のタイポを検出できない。
  各ビューのレンダリング結果を en / ja で走査し、未解決 ID（`!` 前置き）が
  混ざっていないことを確認する形に置き換える
- 日時書式のカタログ化（§6.1 の「日時 — ロケールに応じた書式」）
- `internal/gh` をドメイン型のみのパッケージへ整理し、`ghcli` を `internal/gh/cli` として移設
- GraphQL search によるリポジトリ横断取得
- Work タブのカンバン（4 列 + ドロワー）の実装、タブ切替を持つルートモデル

**検証**: 複数リポジトリにまたがる自分関連の PR/Issue が 1 画面に表示される。

### Phase 2: PR レビュー

- `internal/gh` に diff とレビューのドメイン型を足す
  （`FileDiff` / `Hunk` / `DiffLine` / `ReviewThread` / `ReviewEvent`）
- `gh pr diff --color=never` の unified diff をパースする（`internal/gh/cli`）。
  **各行が旧側・新側の両方の行番号を持つ。** 行コメントの投稿がそれを要求する
- diff ビューア（4.4.1）。ファイルサイドバー、ハンク単位の移動、
  シンタックスハイライト、既存レビュースレッドの表示
- レビューの提出と行コメント（4.4.2）。GitHub 側の pending review として持ち、
  GraphQL の `addPullRequestReview` / `addPullRequestReviewThread` /
  `submitPullRequestReview` / `deletePullRequestReview` を使う
- ルートモデルのナビゲーションを `showingDetail bool` からビューのスタックに変える

**Phase 2 の範囲外**: スレッドへの返信、スレッドの解決。既存スレッドは読むだけ。
4.4.1 に書いた既知の限界（diff に無いファイルのスレッドは描かれない）とあわせて、
どちらも次のフェーズの持ち物とする。

**検証**: 実際の PR に対して TUI からレビューを提出できる。
**この検証は TTY と実在の PR が要るため、TTY の無い環境では代行できない。**
自動で確かめられるのは golden までであり、最後は人手で確認する。

### Phase 3: checks / merge / ページング

実装計画を 3 本に割り、checks → merge → ページングの順に 1 本ずつ PR にする。
互いにデータの依存は無い。Phase 2 を 1 本の計画で進めて膨らませ、
立て直しに 2 本を要した反省による。

- **checks**（4.4.3）: 一覧、失敗ジョブのログ閲覧、ワークフローの再実行。
  ログと再実行は `gh run view` / `gh run rerun`（これに当たる mutation が無い）。
  `statusCheckRollup.contexts` のページングはこの計画に含める
- **merge**（4.4.4）: `mergePullRequest` / `enablePullRequestAutoMerge` /
  `disablePullRequestAutoMerge`。`gh pr merge` は使わない
- **ページング**: `reviewThreads` / 各スレッドの `comments` / pending review の
  `comments`。Phase 2 の積み残しで、既存機能が黙って欠ける穴を塞ぐ

**検証**: 実際の PR を TUI からマージでき、失敗した check のログを TUI で読める。
**この検証は TTY と実在の PR が要るため、TTY の無い環境では代行できない**
（Phase 2 と同じ。`docs/superpowers/2026-09-06-phase2-handoff.md` の形で
受け渡しの手順を書く）。

### Phase 4: Repos タブ / Search タブ / API フォールバック

- Repos タブ（サイドバー + サブタブ + 追加ダイアログ）
- Search タブ（クエリビルダー、保存クエリのポップアップ）
- `internal/gh/api` の実装（go-github + githubv4 + トークン管理）

**検証**: `gh` を PATH から外した状態で、`GH_TOKEN` のみで全機能が動作する。

API フォールバックを最後に置いたのは、バックエンドを 2 系統とも最初から
並走させると Phase 0〜3 のすべてで二重実装の負担が生じるためである。
Phase 0〜3 は `gh` を前提に進め、interface の境界だけを先に確定させておく。

## 8. テスト方針

既存の `runFunc` 差し替えによるテストパターンを踏襲する。

- fake は `internal/gh` に一元化せず、`internal/tui` の各サブモデルが自分の宣言した
  interface に対して自分の `_test.go` に書く。`internal/gh/cli` 自身は `run` フィールドの
  差し替えでテストする
- TUI は `tea.Model` の `Update` / `View` を golden test で検証する
  （既存の `internal/ui/ui_test.go` と同じ形）。golden は `en` / `ja` の両方で持つ
- ネットワークを実際に叩くテストは書かない

## 9. リネーム作業の注意点

`structure` リポジトリの `terraform/repository_herdr-plugin-github-dash.tf` は
モジュールラベル `repository_herdr_plugin_github_dash` でリソースを管理している。
これをリネームする際、`moved {}` ブロックを伴わずにラベルだけ変更すると
Terraform はリポジトリの destroy / recreate を計画してしまう。

手順:

1. GitHub 上でリポジトリ名を先に変更する（旧 URL は自動でリダイレクトされる）
2. `structure` 側でファイル名とモジュールラベルを変更し、`moved {}` を追加する
3. `terraform plan` の結果が `~ update in-place` であること（`-/+` でないこと）を
   確認してから適用する

この作業は `structure` リポジトリ側の独立した PR として行う。

## 10. 廃止するもの

| 対象 | 理由 |
|---|---|
| `internal/herdrctx` | Herdr のコンテキスト解決が不要になる |
| `herdr-plugin.toml` | プラグイン定義が不要になる |
| `open.sh` / `run.sh` | bash 依存の起動経路が不要になる（Windows 対応の妨げでもある） |
| `GITHUB_DASH_URL` 経路 | Herdr のリンクハンドラ専用の入口 |
