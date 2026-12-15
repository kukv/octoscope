# Search: 候補チップを選んで入力欄に入れる（#143）実装計画

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** label / author の入力欄を開いている間に `tab` / `shift+tab` で候補チップを選ぶと、その名前が入力欄に入り、`enter` でフィルタの値になる。

**Architecture:** 新しい mode もフィールドも足さない。選ばれているチップは「入力欄の値と同じ名前の候補」として導く。チップの描画は label / author の 2 関数を 1 つにまとめ、選ばれたチップが必ず見えるように横へ送る。

**Tech Stack:** Go、`charm.land/bubbletea/v2`、`charm.land/bubbles/v2/textinput`

**Spec:** この計画が設計を兼ねる（小さな変更）。背景は Issue #143 と `docs/superpowers/specs/2026-09-08-phase4-design.md` §5。

## 設計

操作は `enter`（入力欄を開く）→ `tab`（次の候補）/ `shift+tab`（前の候補）→ `enter`（確定して検索）。
`esc` は今までどおり、入力欄を開く前の値に戻す。

- 選ばれているチップは入力欄の値から導く。手で `bug` と打っても `bug` のチップに印が付き、打ち足せば消える
- どのチップも選ばれていなければ、`tab` は先頭、`shift+tab` は末尾に入る。端では反対側に回る
- 選ばれたチップは、チップの前の 1 桁の空白を `>` にして示す。背景色は GitHub のラベル色なので、
  選択色で塗ると色が消える。桁は変わらないので、印が付いてもチップは動かない
- 選ばれたチップが 30 桁に入らないときは、入るところまで左のチップを落とす。入りきらずに今まで
  見えなかった候補にも届く
- 先頭に描くチップが 1 つで 30 桁を超えるときは、落とさず切り詰める。落とすと、選べる候補が
  あるのに何も見えない
- キーバーの案内は、選べる候補があるときだけ出す。入力中は `?` のヘルプが開かず、キーバーがキーを
  知る唯一の場所なので、`tab` と `shift+tab` の両方を書く

却下:

- **閲覧中（入力欄を開く前）に選ばせる。** 入力欄と別に「選択中のチップ」の状態が要り、`enter` が
  「入力欄を開く」と「チップを確定する」の 2 つの意味になる。`h` / `l` はペイン移動で埋まっている
- **`textinput` の補完（`ShowSuggestions`）を使う。** 前方一致した候補を薄く出す機能で、
  画面に並んだチップを選ぶ操作にならない

入れないもの: 打った文字での候補の絞り込み、複数ラベル、マウス（Search タブはマウスを持たない）。

## Global Constraints

- 選択の状態を表すフィールドを `Model` に足さない
- 桁は `ansi.StringWidth` で数える。色は `theme` から引く
- 文言は `en` と `ja` の両方のカタログに足す
- コードのコメントは英語。計画への参照を書かない
- コミット前に `make check`

## Review Focus

1. **30 桁に入らない候補**: `tab` で進むと見えるようになる（`TestThePickedChipIsAlwaysOnScreen`）
2. **1 つで 30 桁を超えるラベル、全角のラベル**: ペインの幅を越えない（同上）
3. **候補が無いときの `tab`**（`repo:` 無し、取得中、`org` の欄）: 入力が変わらず、案内も出ない（`TestTabWithoutCandidatesChangesNothing`）
4. **入力欄を開いたまま候補が届く**: その場で選べる（`TestCandidatesArrivingWhileTheFieldIsOpenCanBePicked`）
5. **選んだあとの `esc`**: フィルタは元の値のまま（`TestEscapeAfterPickingKeepsTheFilter`）

---

### Task 1: 候補を選んで入力欄に入れる

**Files:**
- Modify: `internal/app/presentation/tui/search/search.go`（`handleFieldKey`）
- Modify: `internal/app/presentation/tui/search/render.go`（`Hints`、`candidateChips`、`labelChips` / `authorChips` を `chipRow` に）
- Modify: `internal/i18n/locales/active.{en,ja}.yaml`（`footer.search.pick`）
- Modify: `docs/superpowers/specs/2026-09-08-phase4-design.md` §5（選び方を 1 段落）
- Test: `internal/app/presentation/tui/search/search_test.go`、`render_test.go`、`golden_test.go`

**Interfaces:**
- `type chip struct{ name, color string }`
- `func (m Model) candidates() []chip` — カーソル行の候補。`repo:` が取得時と違えば nil
- `func (m Model) pickedChip(chips []chip) int` — 入力欄の値と同じ名前の位置。`modeField` でないか、無ければ -1
- `func (m Model) pickChip(step int) Model` — 入力欄の値を隣の候補に置き換え、カーソルを末尾に置く
- `func chipRow(chips []chip, picked, room int) string`
- `footer.search.pick`: en `tab/shift+tab:candidate`、ja `tab/shift+tab:候補`

- [ ] **Step 1: 失敗するテストを書く** — Review Focus の 5 本と次の 3 本
  - `TestPickingAChipFillsTheFilter`（label と author のテーブル。`enter` `tab` `tab` `enter` で 2 つ目の候補がフィルタに入り、検索のクエリに `label:"good first issue"` / `author:hubot` が入る）
  - `TestPickingWrapsAround`（`tab` は末尾から先頭へ、`shift+tab` は先頭から末尾へ。開いた直後の `shift+tab` は末尾）
  - `TestTheFieldsBarNamesTheCandidateKeys`（ja / 100 桁で候補があるとき `footer.search.pick` がキーバーに出る）
- [ ] **Step 2: 失敗を確かめる** — `go test ./internal/app/presentation/tui/search/`
- [ ] **Step 3: 実装**
- [ ] **Step 4: golden に `search_picking` を足して `make golden`** — 既存の golden に差分が出ないこと。新しい 6 枚を目で見る
- [ ] **Step 5: 壊して確かめる** — `chipRow` の横送りを外すと `TestThePickedChipIsAlwaysOnScreen` が落ちること
- [ ] **Step 6: `make check`、実際に起動して en / ja で見る、コミット**
