# Search: 候補チップを選んで入力欄に入れる（#143）実装計画

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Search タブの label / author の入力欄で、候補チップを `tab` で選ぶとその値が入力欄に入る。

**Architecture:** 選択中のチップは「今の値と同じ名前の候補」として求め、選択位置の欄は持たない。`tab` は入力欄の値を隣の候補に置き換えるだけで、確定（`enter`）と取消（`esc`）は今の `handleFieldKey` のまま使う。

**Tech Stack:** Go、`charm.land/bubbletea/v2`、`charm.land/bubbles/v2/textinput`

**Spec:** この計画が設計を兼ねる（小さな変更）。背景は Issue #143 と `docs/superpowers/specs/2026-09-05-octoscope-standalone-design.md` §4.3、`docs/superpowers/specs/2026-09-08-phase4-design.md` §5。

## 設計

- 問題: label / author の行で候補チップは出るが、選ぶキーが無い。幅 30 桁に入りきらない候補は見ることもできない
- 方針: 入力欄を開いている間、`tab` / `↓` で次の候補、`shift+tab` / `↑` で前の候補の値を入力欄に入れる。
  Repos の追加ダイアログ（`tui/dialog`）が候補へ移るキーと同じである
  - 入力欄の値と同じ候補が無ければ、`tab` は先頭に入り、`shift+tab` は何もしない。両端では止まる
  - 途中まで打った文字は候補で置き換わる。`esc` で編集前の値に戻る
- 選択中のチップは、左の空白を `▸` に替えて示す。ラベルは自前の背景色を持ち、行の背景色では見分けられない。桁数は変わらない。
  入力欄を閉じたあとも、フィルタの値と同じチップに付く
- 選択中のチップが入るように、描く範囲をずらす。1 つで行を超える名前は切り詰める
- 入力中のキーバーに、候補があるときだけ `tab:候補へ`（en は `tab:candidates`）を足す
- 却下:
  - `space` で候補を切り替える案。一方向にしか進めず、候補が多い（最大 100 件）と行き過ぎたときに 1 周する
  - 選ぶための mode を足す案。キーと mode が増え、得られるものが変わらない
- 範囲外: マウス、複数ラベル、入力途中の文字での絞り込み、幅 100 桁未満（フィルタペインごと畳まれる）

## Global Constraints

- `Model` に新しいフィールドを足さない
- `View()` は副作用を持たない。桁数は `ansi.StringWidth` で数える
- 文言は en / ja の両方のカタログに足す
- コードのコメントは英語。計画への参照を書かない
- コミット前に `make check`

## Review Focus

1. **30 桁に入りきらない候補** — 選ぶと見えるところまで表示がずれる。`TestAChosenCandidateIsAlwaysOnScreen`
2. **1 つで行を超える名前**（全角を含む）— 切り詰めて描き、ペインからはみ出さない。`TestALongCandidateIsCutToThePane`
3. **候補が無い入力欄**（org / repo、取得前、`repo:` なし）— `tab` は値を変えず、キーバーにも出ない。`TestTabWithoutCandidatesKeepsWhatWasTyped`
4. **空白を含むラベル**（`good first issue`）— クエリで引用符が付く。`TestAChosenLabelReachesTheQuery`
5. **選んだあとの `esc`** — フィルタは編集前の値のまま。`TestEscapeAfterChoosingKeepsTheFilter`

---

### Task 1: 候補を選ぶ

**Files:**
- Modify: `internal/app/presentation/tui/search/search.go`（`handleFieldKey`）
- Modify: `internal/app/presentation/tui/search/render.go`（`candidateChips`、`labelChips` / `authorChips`、`Hints`）
- Modify: `internal/i18n/locales/active.en.yaml`、`active.ja.yaml`（`footer.search.candidates`）
- Test: `search_test.go`、`render_test.go`、`golden_test.go`

**Interfaces:**
- Produces:
  - `func (m Model) candidates() []domain.Label` — カーソルの行が提示する候補。`repo:` が取得時と違えば nil。author は色の無い `domain.Label` にする（`theme.Badge("")` が今と同じ淡い色に落ちる）
  - `func (m Model) stepCandidate(by int) Model` — 入力欄の値を隣の候補に置き換え、カーソルを末尾に置く
  - `func (m Model) chosenCandidate(cs []domain.Label) int` — 今の値（`modeField` なら入力欄、それ以外はフィルタ）と同じ候補の位置。無ければ -1
  - `func chips(cs []domain.Label, chosen, room int) string` — `labelChips` / `authorChips` を置き換える

- [ ] **Step 1: 失敗するテストを書く**
  - `TestAChosenLabelReachesTheQuery`: ラベル `bug` / `good first issue`。label の行で `enter` → `tab` → `tab` → `enter` し、走った検索のクエリに `label:"good first issue"` が入る
  - `TestAChosenAuthorReachesTheQuery`: `octocat` を選んで `author:octocat` が入る
  - `TestChoosingStopsAtBothEnds`: 表で、キー列と入力欄の値を見る（`tab`×3 で末尾、`tab tab shift+tab` で先頭、`shift+tab` だけなら空のまま、`down` / `up` も同じ）
  - `TestEscapeAfterChoosingKeepsTheFilter`
  - `TestTabWithoutCandidatesKeepsWhatWasTyped`: repo の行で打ってから `tab`。値が変わらず、`tab:candidates` が出ない
  - `TestTheFieldBarNamesTheCandidateKey`: 候補のある入力欄で `Hints()` が `esc` / `enter` / `tab` の順
  - `TestAChosenCandidateIsAlwaysOnScreen`: 行に収まらない数の候補を 1 つずつ進み、毎回 `▸ 名前` が出て、全行がペイン幅に収まる
  - `TestALongCandidateIsCutToThePane`: 全角 40 字のラベルでチップの行が `filterPaneWidth` 以下で、空でない
  - golden: `search_choosing`（label の入力欄を開いて `tab` を 2 回。en / ja × 80 / 120 / 160）
- [ ] **Step 2: 失敗を確かめる** — `go test ./internal/app/presentation/tui/search/`
- [ ] **Step 3: 実装**
  - 描く範囲の先頭は、選択中のチップまでが `room` に収まる最小の位置
- [ ] **Step 4: 通す** — `make golden` の差分が `search_choosing_*` の追加だけであることを見てから `make check`
- [ ] **Step 5: 壊して確かめる** — 範囲のずらし、`tab` の処理、端で止まる処理をそれぞれ外し、対応するテストが落ちることを見て戻す
- [ ] **Step 6: 起動して見る** — `go run ./cmd/octoscope` と `--lang ja` を 120 桁と 80 桁で
- [ ] **Step 7: コミット** — `feat(search): put a chosen candidate into the filter's field (#143)`
