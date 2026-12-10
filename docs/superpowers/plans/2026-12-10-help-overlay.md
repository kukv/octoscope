# ヘルプオーバーレイ（#223）実装計画

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `?` でいまのビューの全キーを一覧するヘルプを開き、キーバーには先頭のヒントと `?:ヘルプ` を必ず残す。

**Architecture:** 各ビューが `Hints() []string`（いまのモードで効くキー）と、文字入力を持つビューは `Capturing() bool` を公開する。root が `?` を 1 か所で受け、開いた時点の `Hints()` を写し取って全画面に列で並べる。キーバーも同じ `Hints()` から `layout.FitKeyBar` で描く。

**Tech Stack:** Go、`charm.land/bubbletea/v2`、`github.com/charmbracelet/x/ansi`、`internal/i18n`、`internal/golden`

**Spec:** `docs/superpowers/specs/2026-12-10-help-overlay-design.md`

## Global Constraints

- 桁は `ansi.StringWidth` で数える。`len` / `utf8.RuneCountInString` を使わない（`.claude/rules/tui.md`）
- 画面の文字列はカタログから引き、`active.en.yaml` と `active.ja.yaml` の両方に足す
- `View()` は副作用を持たない。ヘルプの一覧は開いた時点で写し取り、`View` で各ビューを呼ばない
- UI の状態を並行する bool で持たない。root のヘルプは `help []string`（nil = 閉じている）1 つで表す
- `?:ヘルプ` は文字入力中のキーバーには出さない
- 先頭と `?:ヘルプ` の両方が入らない幅では先頭だけを残して切る
- コードのコメントは英語。計画や設計書への参照を書かない
- 各タスクのコミット前に `make check` が通ること。見た目が変わるタスクは、そのタスクの中で `make golden` で録り直し、差分を目で見てから一緒にコミットする

## Review Focus

1. **ヘルプ中に下のビューへキーが漏れる** — `j` や `enter` を押しても、閉じたあとの画面が開く前と同じであること。Task 6 に `TestHelpSwallowsKeys` を置く
2. **文字入力中の `?`** — search の入力欄と detail のコメント入力で `?` が文字として入ること。Task 6 に `TestQuestionMarkTypesWhileCapturing` を置く
3. **ヘルプ中にエラーが来る** — エラー画面が出て、ヘルプは閉じていること。Task 6 に `TestFailureClosesHelp` を置く
4. **キーを捨てている間の `?`** — detail の送信中に `?` を押しても何も起きないこと。Task 4 に `TestHintsEmptyWhileWorking` を置き、Task 6 の root は空の `Hints()` ではヘルプを開かない
5. **ja・80 桁以下のキーバー** — 先頭と `?:ヘルプ` が両方残ること。Task 1 のテーブルに ja のケースを入れ、Task 7 の golden で全ビューを見る

---

## ファイル構成

| ファイル | 変更 |
|---|---|
| `internal/app/presentation/tui/layout/layout.go` | `FitKeyBar` に `help` を足す |
| `internal/app/presentation/tui/root/help.go` | 新規。ヘルプの描画と、最前面のビューの `Hints` / 文字入力の判定 |
| `internal/app/presentation/tui/root/root.go` | `help` フィールド、`?` の処理、エラー時に閉じる |
| `internal/app/presentation/tui/root/render.go` | ヘルプ中は `helpView` を描く。エラー画面のキーバー |
| `internal/app/presentation/tui/root/mouse.go` | ヘルプ中はマウスを捨てる |
| `internal/app/presentation/tui/{work,repo,search,checks,merge,detail,diff}/` | `Hints()` の公開、キーバーを `FitKeyBar` に |
| `internal/i18n/locales/active.{en,ja}.yaml` | 複合文言の分割、`footer.help` / `help.title` / `help.close` |

---

### Task 1: `FitKeyBar` が `?:ヘルプ` を末尾に残す

**Files:**
- Modify: `internal/app/presentation/tui/layout/layout.go`（`FitKeyBar`）
- Modify: 呼び出し元すべて（`go build ./...` が列挙する）
- Test: `internal/app/presentation/tui/layout/keybar_test.go`

**Interfaces:**
- Produces: `func FitKeyBar(hints []string, help string, width int) string`。`help == ""` は今までどおり。`help != ""` のとき `help` を末尾に置き、`hints[0]` と `help` は落とさず、間（`hints[1:]`）を後ろから落とす。`hints[0] + "  " + help` も入らなければ `ClipLines(hints[0], width)`。`width <= 0` は全部を `"  "` で連結

- [ ] **Step 1: 失敗するテストを書く**（`keybar_test.go`、テーブル駆動）

```go
func TestFitKeyBarKeepsHelpLast(t *testing.T) {
	hints := []string{"esc:back", "j/k:move", "c:comment", "v:review"}
	cases := []struct {
		name  string
		width int
		want  string
	}{
		{"all fit", 80, "esc:back  j/k:move  c:comment  v:review  ?:help"},
		{"middle dropped from the tail", 30, "esc:back  j/k:move  ?:help"},
		{"only first and help", 18, "esc:back  ?:help"},
		{"first alone when both do not fit", 10, "esc:back"},
	}
	// 各ケースで FitKeyBar(hints, "?:help", c.width) == c.want、かつ ansi.StringWidth <= width
}

// ja: 全角の幅で数えていないと、ヒントを落としたつもりで 80 桁を超える。
func TestFitKeyBarKeepsHelpLastInWideCharacters(t *testing.T) {
	// hints = {"esc:戻る", "j/k:移動", "c:コメント"}, help = "?:ヘルプ"
	// width 28 → "esc:戻る  j/k:移動  ?:ヘルプ"（StringWidth 28。全部だと 40）
	// width 18 → "esc:戻る  ?:ヘルプ"
}
```

既存の `TestFitKeyBarNeverDropsTheFirstHint` などは `help` に `""` を渡す形に直す。

- [ ] **Step 2: 失敗を確かめる** — `go test ./internal/app/presentation/tui/layout/` がコンパイルエラーで落ちる

- [ ] **Step 3: `FitKeyBar` を実装し、呼び出し元をすべて `help` に `""` を渡す形に直す**（振る舞いはこのタスクでは変えない）

- [ ] **Step 4: 通ることを確かめる** — `go test ./internal/app/presentation/tui/...` が golden を含めて PASS（まだ見た目は変わらない）

- [ ] **Step 5: コミット** — `feat(layout): keep a help hint at the end of the key bar (#223)`

---

### Task 2: work の `Hints()` と `?:ヘルプ`

**Files:**
- Modify: `internal/app/presentation/tui/work/render.go`（`keyBar`）
- Modify: `internal/i18n/locales/active.{en,ja}.yaml`
- Test: `internal/app/presentation/tui/work/render_test.go`（既存に合わせる）

**Interfaces:**
- Consumes: `layout.FitKeyBar(hints, help, width)`
- Produces: `func (m Model) Hints() []string`。カタログ `footer.help`

カタログ（`footer.work` を消し、子に分ける。並びは今の文字列の順）:

| ID | en | ja |
|---|---|---|
| `footer.work.column` | `h/l:column` | `h/l:列` |
| `footer.work.move` | `j/k:move` | `j/k:移動` |
| `footer.work.open` | `enter:detail` | `enter:詳細` |
| `footer.work.refresh` | `r:refresh` | `r:再取得` |
| `footer.work.diff` | `d:diff` | `d:diff` |
| `footer.work.checks` | `s:checks` | `s:checks` |
| `footer.work.quit` | `q:quit` | `q:終了` |
| `footer.help` | `?:help` | `?:ヘルプ` |

- [ ] **Step 1: 失敗するテストを書く** — `TestWorkHintsListEveryKey`: `Hints()` が上の 7 つを順に返す。`TestWorkKeyBarKeepsHelpAt60`: 幅 60・ja で `View()` の最終行に `h/l:列` と `?:ヘルプ` が両方ある
- [ ] **Step 2: 失敗を確かめる** — `go test ./internal/app/presentation/tui/work/ -run 'Hints|KeyBar'`
- [ ] **Step 3: 実装** — `keyBar` を `theme.Dim().Render(layout.FitKeyBar(m.Hints(), i18n.T("footer.help"), m.width))` に
- [ ] **Step 4: golden を録り直して通す** — `make golden` の後 `git diff -- '*.golden'` で work のキーバーだけが変わったことを見る。`make check` が PASS
- [ ] **Step 5: コミット** — `feat(work): list the board's keys as hints with ?:help (#223)`

---

### Task 3: repo / search / checks / merge の `Hints()` と `?:ヘルプ`

いずれもヒントの関数は既にあるので、公開して `?:ヘルプ` を付ける。

**Files:**
- Modify: `repo/render.go`、`search/render.go`、`checks/render.go`、`merge/render.go`
- Test: 各パッケージの既存テストファイル

**Interfaces:**
- Produces:
  - `func (m repo.Model) Hints() []string` — `modeAdd` なら今の `addDialogHints()`、それ以外は今の `footerHints()`
  - `func (m search.Model) Hints() []string` — 今の `footerHints()` を改名
  - `func (m checks.Model) Hints() []string` — 今の `checksHints()`（rerun 確認のモードがあればそのモードのキーも。`checks/rerun.go` を読んで今描いているものに合わせる）
  - `func (m merge.Model) Hints() []string` — 今の `hints()` を改名。送信中は nil のまま

キーバーの `help` 引数は、`Capturing()` が true のビューでは `""`、それ以外は `i18n.T("footer.help")`。merge の箱の中のバーにも付ける（`merge` は文字入力を持たない）。

- [ ] **Step 1: 失敗するテストを書く** — パッケージごとに 1 つ:
  - `TestRepoKeyBarKeepsHelp`: 幅 80・ja の一覧で、最終行に `?:ヘルプ` がある
  - `TestRepoAddDialogHasNoHelp`: 追加ダイアログ中のキーバーに `?:help` が無い
  - `TestSearchFieldHasNoHelp`: `modeField` 中のキーバーに `?:help` が無い。ブラウズ中にはある
  - `TestChecksKeyBarKeepsHelp`、`TestMergeKeyBarKeepsHelp`: 幅 80・ja で `?:ヘルプ` がある
  - `TestMergeHintsEmptyWhileSending`: 送信中の `Hints()` が空
- [ ] **Step 2: 失敗を確かめる**
- [ ] **Step 3: 実装**
- [ ] **Step 4: golden を録り直して通す** — `make golden`、差分を目で見る、`make check` が PASS
- [ ] **Step 5: コミット** — `feat(tui): expose each tab's hints and keep ?:help on its key bar (#223)`

---

### Task 4: detail の `Hints()` / `Capturing()`

**Files:**
- Modify: `detail/render.go`（`footer`、`submitView`、ピッカー、確認、`composeView` のキーバー）、`detail/detail.go`
- Modify: `internal/i18n/locales/active.{en,ja}.yaml`
- Test: `detail/` の既存テストファイル

**Interfaces:**
- Consumes: `merge.Model.Hints()`
- Produces:
  - `func (m Model) Capturing() bool` — `mode == modeCompose || mode == modeSubmit`
  - `func (m Model) Hints() []string`:
    - `mode != modeView && phase == phaseLoading`、または `phase == phaseWorking` → nil
    - `modeView` → 今の `footerHints()`
    - `modeCompose` → `footer.compose.send`, `footer.compose.cancel`
    - `modeConfirm` → `footer.confirm.yes`, `footer.confirm.no`
    - `modePick` → `footer.picker.toggle`, `footer.picker.apply`, `footer.picker.cancel`
    - `modeSubmit` → `footer.submit.event`, `footer.submit.send`, `footer.submit.cancel`
    - `modeMerge` → `m.merge.Hints()`

カタログ（`footer.picker` / `footer.compose` / `footer.submit` を消して子に分ける）:

| ID | en | ja |
|---|---|---|
| `footer.picker.toggle` | `space:toggle` | `space:選択` |
| `footer.picker.apply` | `enter:apply` | `enter:適用` |
| `footer.picker.cancel` | `esc:cancel` | `esc:中止` |
| `footer.compose.send` | `ctrl+s:send` | `ctrl+s:送信` |
| `footer.compose.cancel` | `esc:cancel` | `esc:中止` |
| `footer.submit.event` | `tab:event` | `tab:種別` |
| `footer.submit.send` | `ctrl+s:submit` | `ctrl+s:提出` |
| `footer.submit.cancel` | `esc:cancel` | `esc:取消` |
| `footer.confirm.yes` | `y:yes` | `y:はい` |
| `footer.confirm.no` | `n:no` | `n:いいえ` |

`footer.confirm.*` はヘルプにだけ出る。確認画面の `(y/n)` の表示は変えない。`handleConfirmKey` が `y` 以外をすべて取り消しとして扱うなら、`n` の文言はそのままでよい。

キーバーの描き方: ピッカー・提出・コメント入力のバーを `layout.FitKeyBar(m.Hints(), help, m.width)` に置き換える。`help` は `Capturing()` なら `""`、それ以外は `i18n.T("footer.help")`。

- [ ] **Step 1: 失敗するテストを書く**
  - `TestDetailHintsPerMode`（テーブル）: 各モードで `Hints()` の先頭が上の表の 1 つ目になる
  - `TestHintsEmptyWhileWorking`: ピッカーで `enter` を押して `phaseWorking` になったら `Hints()` が空
  - `TestDetailCapturingOnlyWhileTyping`: compose / submit で true、view / confirm / pick / merge で false
  - `TestDetailKeyBarKeepsHelpAtJa80`: 幅 80・ja の PR 詳細で、最終行に `esc:戻る` と `?:ヘルプ` がある
- [ ] **Step 2: 失敗を確かめる**
- [ ] **Step 3: 実装**
- [ ] **Step 4: golden を録り直して通す** — `make golden`、差分を目で見る、`make check` が PASS
- [ ] **Step 5: コミット** — `feat(detail): expose hints per mode and whether it is typing (#223)`

---

### Task 5: diff の `Hints()` / `Capturing()`

**Files:**
- Modify: `diff/render.go`（`keyBar`、`diffHints`）、`diff/diff.go`
- Modify: `internal/i18n/locales/active.{en,ja}.yaml`
- Test: `diff/` の既存テストファイル

**Interfaces:**
- Consumes: `footer.submit.*`（Task 4）
- Produces:
  - `func (m Model) Capturing() bool` — `mode == modeCompose || mode == modeSubmit`
  - `func (m Model) Hints() []string`: `modeCompose` → `footer.diff_comment.send`, `footer.diff_comment.cancel`。`modeSubmit` → `footer.submit.*`。`modeDiscard` → `footer.discard.yes`, `footer.discard.no`。`modeView` → 今の `diffHints()`

カタログ（`footer.diff_comment` / `footer.discard` を子に分ける）:

| ID | en | ja |
|---|---|---|
| `footer.diff_comment.send` | `ctrl+s:send` | `ctrl+s:送信` |
| `footer.diff_comment.cancel` | `esc:cancel` | `esc:取消` |
| `footer.discard.yes` | `y:discard` | `y:破棄` |
| `footer.discard.no` | `n:keep` | `n:やめる` |

`keyBar` は 4 つのモードすべてを `layout.FitKeyBar(m.Hints(), help, m.width)` にまとめる（`help` は Task 4 と同じ規則）。破棄確認のバーには `?:ヘルプ` が付く。

- [ ] **Step 1: 失敗するテストを書く** — `TestDiffHintsPerMode`（テーブル）、`TestDiffCapturingOnlyWhileTyping`、`TestDiffDiscardBarKeepsHelp`
- [ ] **Step 2: 失敗を確かめる**
- [ ] **Step 3: 実装**
- [ ] **Step 4: golden を録り直して通す** — `make golden`、差分を目で見る、`make check` が PASS
- [ ] **Step 5: コミット** — `feat(diff): expose hints per mode and whether it is typing (#223)`

---

### Task 6: root のヘルプ

**Files:**
- Create: `internal/app/presentation/tui/root/help.go`
- Modify: `root/root.go`（`Model`、`handleKey`、`showError`）、`root/render.go`（`View`、`errorView`）、`root/mouse.go`（`handleMouse`）
- Modify: `internal/i18n/locales/active.{en,ja}.yaml`
- Test: `root/help_test.go`（新規、`package root`）、`root/scenario_test.go`

**Interfaces:**
- Consumes: 各ビューの `Hints()`、`detail.Model.Capturing()`、`diff.Model.Capturing()`、既存の `m.capturing()`
- Produces（すべて `root` の非公開）:
  - `Model.help []string` — 開いた時点の一覧。nil は閉じている
  - `func (m Model) activeHints() []string` — `errText != ""` → `errorHints()`。最前面が detail / diff / checks → その `Hints()`。それ以外は今のタブの `Hints()`
  - `func (m Model) activeCapturing() bool` — `errText != ""` → false。最前面が detail / diff → その `Capturing()`。checks → false。それ以外は `m.capturing()`
  - `func helpView(hints []string, width, height int) string`

カタログ:

| ID | en | ja |
|---|---|---|
| `help.title` | `Keys` | `キー一覧` |
| `help.close` | `?/esc:close` | `?/esc:閉じる` |

**振る舞い**（`handleKey` の `ctrl+c` の直後、`errText` の分岐より前）:
1. `m.help != nil` なら、`?` と `esc` で `m.help = nil`。それ以外のキーは何もしない
2. `msg.String() == "?"` で、`!m.activeCapturing()` かつ `len(m.activeHints()) > 0` なら `m.help = m.activeHints()`
3. それ以外は今の処理

- `handleMouse` の先頭: `m.help != nil` なら何もしない
- `showError`: `m.help = nil`
- `View`: `m.help != nil` ならほかより先に `helpView(m.help, m.width, m.height)`
- `errorView` のキーバー: `layout.FitKeyBar(m.errorHints(), i18n.T("footer.help"), m.width)`

**`helpView` の形**: 1 行目は左に `theme.Heading()` の `help.title`、右端に `theme.Dim()` の `help.close`。2 行目は空行。3 行目から、ヒントを `ansi.StringWidth` の最大値 + 4 桁の列幅で左から右・上から下に並べ、行頭に 2 桁の字下げを入れる。列数は `max((width-2)/colWidth, 1)`。各行は `layout.ClipLines` で幅に切り、`height` を超える行は捨てる。`width <= 0` のときは 1 行に 1 つずつ並べる。

- [ ] **Step 1: 失敗するテストを書く**（`help_test.go`）
  - `TestQuestionMarkOpensHelpOnEveryView`（テーブル: work / repo / search / detail / diff / checks / merge / エラー画面）: そのビューを開き、`?` を押すと `View()` に `help.title` とそのビューの `Hints()[0]` がある。`esc` で元の画面の `View()` に戻る
  - `TestHelpSwallowsKeys`: work でヘルプを開き、`j` → `enter` → `esc` を押すと、閉じたあとの `View()` が開く前と同じ
  - `TestQuestionMarkTypesWhileCapturing`: search の入力欄で `?` を押すと、ヘルプは出ず入力欄に `?` が入る。detail のコメント入力でも同じ
  - `TestFailureClosesHelp`: ヘルプ中に `m.fail(errors.New("boom"))` を呼ぶと `View()` がエラー画面になり `help.title` が無い
  - `TestMouseIgnoredWhileHelpOpen`: ヘルプ中に work の行をクリックしても、閉じたあとの選択が変わらない
  - `TestHelpViewColumns`: `helpView` に ja のヒント 6 つを幅 40 で渡すと、どの行も `ansi.StringWidth <= 40` で、2 列に並ぶ
- [ ] **Step 2: 失敗を確かめる** — `go test ./internal/app/presentation/tui/root/ -run 'Help|QuestionMark|Failure|Mouse'`
- [ ] **Step 3: 実装**
- [ ] **Step 4: golden を録り直して通す** — `make golden`（エラー画面のキーバーが変わる）、`make check` が PASS
- [ ] **Step 5: 壊して確かめる** — `handleKey` の手順 1 を一時的に消し、`TestHelpSwallowsKeys` が落ちることを見てから戻す（`.claude/rules/testing.md`）
- [ ] **Step 6: コミット** — `feat(root): open a list of every key with ? (#223)`

---

### Task 7: ヘルプの golden と実機確認

**Files:**
- Modify: `internal/app/presentation/tui/*/testdata/*.golden`
- Modify: `root/golden_test.go`（ヘルプの golden を足す）

- [ ] **Step 1: ヘルプの golden を足す** — `TestGolden` に `app_help_<lang>_<w>` を足す。work（`--repo` なし）で `?` を押した画面
- [ ] **Step 2: 録り直す** — `make golden`
- [ ] **Step 3: 差分を目で見る** — 増えたのが `app_help_*` だけであること。`cat -v` で `*_ja_80.golden` を数ファイル開き、最終行に先頭のヒントと `?:ヘルプ` があり、80 桁を超えていないこと
- [ ] **Step 4: 起動して見る** — `go run ./cmd/octoscope` と `go run ./cmd/octoscope --lang ja` を 80 桁の端末で起動し、work → `?` → `esc`、detail → `?`、diff → `?`、search の入力欄で `?` が文字として入ることを確かめる
- [ ] **Step 5: `make check`** — 全部 PASS
- [ ] **Step 6: コミット** — `test: re-record golden files for the help hint (#223)`
