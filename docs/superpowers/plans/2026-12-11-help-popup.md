# ヘルプをポップアップにする（#223 の続き）実装計画

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `?` のヘルプを全画面ではなく、今の画面の中央に重ねる枠つきの箱で出す。

**Architecture:** root の `View` は今までどおり下の画面（エラー画面・overlay・タブ）を組み立て、`helpOpen` のときだけ、その上に `helpPopup` の箱を、箱が掛かる行への差し込み（`ansi.Truncate` / `ansi.TruncateLeft`）で重ねる。lipgloss v2 の `Canvas.Render` は全行の末尾の空白を削り、箱の周りの画面を変えてしまうため使わない。開閉・キーの扱い・一覧の中身（`activeHints()`）は変えない。

**Tech Stack:** Go、`charm.land/lipgloss/v2`（枠）、`github.com/charmbracelet/x/ansi`（`Truncate` / `TruncateLeft`）、`internal/golden`

**Spec:** `docs/superpowers/specs/2026-12-10-help-overlay-design.md` §3.3

## Global Constraints

- 桁は `ansi.StringWidth` で数える
- `View()` は副作用を持たない
- 色・枠は `theme` から引く（`theme.Popup()`、`theme.Heading()`、`theme.Dim()`）。ビューのファイルに色を書かない
- ヘルプを閉じている間の描画は 1 バイトも変えない（ヘルプ以外の golden が動かないこと）
- コードのコメントは英語。計画や設計書への参照を書かない
- コミット前に `make check` が通ること。golden は `make golden` で録り直し、差分を目で見てから一緒にコミットする

## Review Focus

1. **下の画面が崩れる** — 箱の外側の行・桁が、閉じているときの画面と同じであること。全角文字が箱の縁で半分に割れたときも桁がずれないこと。Task 1 の `TestHelpPopupLeavesTheScreenAroundIt` で確かめる
2. **狭い端末** — 幅 40 でも箱が端末幅を超えないこと。Task 1 の `TestHelpPopupFitsNarrowTerminals`
3. **高さが足りない** — 高さ 10 でも箱が画面からはみ出さないこと。同上のテーブルに入れる

---

### Task 1: ヘルプを中央の箱で重ねる

**Files:**
- Modify: `internal/app/presentation/tui/root/help.go`（`helpView` を `helpPopup` に置き換え、重ね描きを足す）
- Modify: `internal/app/presentation/tui/root/render.go`（`View`）
- Modify: `internal/app/presentation/tui/root/help_test.go`
- Modify: `internal/app/presentation/tui/root/testdata/app_help_*.golden`

**Interfaces:**
- Produces:
  - `func helpPopup(hints []string, maxWidth, maxHeight int) string` — 枠を含めた箱。列は最大 3。幅は中身に合わせ、`maxWidth` を超えない（超える分は列を減らす。1 列でも超えるヒントは切る）。高さは `maxHeight` を超えない
  - `func overlayCentre(base, box string, width, height int) string` — `base`（下の画面）の中央に `box` を重ねた文字列。`width <= 0` または `height <= 0` のときは `box` だけを返す
- `View`: 今の `switch` から `helpOpen` の case を外して下の画面を `content` に作り、`helpOpen` なら `content = overlayCentre(content, helpPopup(m.activeHints(), max(m.width-4, minPopup), m.height), m.width, m.height)`。`minPopup` は見出しと閉じ方が並ぶ幅（`ansi.StringWidth(title)+2+ansi.StringWidth(close)` + 枠と padding の 4）で、`m.width` を超えない

- [ ] **Step 1: 失敗するテストを書く**（`help_test.go`。既存の `TestHelpViewColumns` は `helpPopup` に合わせて直す）
  - `TestHelpPopupLeavesTheScreenAroundIt`: work（幅 120・高さ 40・ja）で `?` を押す前と後の `View()` を ANSI を落として行ごとに比べる。箱の上と下の行は同じ。箱のある行は、左端から箱の左端までの桁が同じ
  - `TestHelpPopupIsCentred`: 同じ画面で、箱の左上の角（`╭`）の行と桁が `((高さ−箱の高さ)/2, (幅−箱の幅)/2)`
  - `TestHelpPopupFitsNarrowTerminals`（テーブル: 幅 40・高さ 24 / 幅 80・高さ 10、en と ja）: どの行も `ansi.StringWidth <= 幅`、行数は高さ以下、見出し `help.title` がある
- [ ] **Step 2: 失敗を確かめる** — `go test ./internal/app/presentation/tui/root/ -run 'HelpPopup|HelpView'`
- [ ] **Step 3: 実装**
- [ ] **Step 4: golden を録り直して通す** — `make golden`。変わるのは `app_help_*` だけであることを `git diff --stat -- '*.golden'` で確かめ、`cat -v` で ja_80 を見る。`make check` が PASS
- [ ] **Step 5: 壊して確かめる** — `overlayCentre` の x を 0 に固定して `TestHelpPopupIsCentred` が落ちることを見て戻す
- [ ] **Step 6: コミット** — `feat(root): draw the help as a popup over the screen (#223)`
