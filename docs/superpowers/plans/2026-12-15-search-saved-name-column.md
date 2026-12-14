# Search: 保存クエリの名前を列で揃える（#185）実装計画

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 保存クエリのポップアップで、名前の長さ（全角を含む）によらずクエリの開始桁を揃える。

**Architecture:** `pickerView` が保存クエリ全件の名前の表示幅から名前列の幅を一度だけ決め、`savedRow` に渡す。`savedRow` は `layout.Pad` で名前をその幅に揃え、残りにクエリを出す。

**Tech Stack:** Go、`github.com/charmbracelet/x/ansi`

**Spec:** この計画が設計を兼ねる（小さな変更）。背景は Issue #185（出典: phase4-saved-queries-followups #1）。

## 設計

- 問題: `savedRow` は `q.Name + " " + query` の単純な連結。名前の長さが違うとクエリの開始桁がずれ、全角の名前ではさらにずれる
- 方針: 名前列の幅 `nameCol = min(最長の名前の表示幅 + 1, 上限)`。名前は `layout.Pad(q.Name, nameCol)` で、上限を超える名前は `…` で切られる
- 上限: `min(savedNameColumn, content/2)`。`savedNameColumn = 20`（`repoColumn = 16` と同じく固定の定数）。ポップアップは 20〜60 桁なので、狭いときは content の半分までにしてクエリの居場所を残す
- 最長は **表示中の窓ではなく `m.saved` 全件** から取る。窓で取るとスクロールのたびにクエリの桁が動く
- クエリが入らない（`width - nameCol <= 0`）ときは今までどおり名前だけ
- 却下: 長い名前は切らずにその行だけクエリを後ろにずらす。揃えるという目的に反する
- 変えないもの: 選択行の `layout.Fill`、非選択行の `layout.Clip`、ポップアップの幅と高さ

## Global Constraints

- 変更は `search/saved_render.go` と、そのテスト・golden に留める
- コードのコメントは英語。計画への参照を書かない
- 開始桁は表示幅で測る（`ansi.Strip` 後の `ansi.StringWidth`。バイト位置は使わない）
- コミット前に `make check`。golden の差分は `search_picker_*` の 6 枚だけのはず。他に出たら理由を確かめる

## Review Focus

1. **全角の名前で揃うか** — `search_picker_ja_*` の golden で `urgent` と `自分のPR` の行のクエリが同じ桁から始まる
2. **上限を超える名前** — `…` で切られ、他の行とクエリの開始桁が揃う（golden の fixture は短いので単体テストで押さえる）
3. **スクロールしても桁が動かない** — 最長を全件から取っていること

---

### Task 1: 名前列を揃える

**Files:**
- Modify: `internal/app/presentation/tui/search/saved_render.go`（`pickerView`、`savedRow`、定数と `savedNameWidth` を追加）
- Test: `internal/app/presentation/tui/search/render_test.go`
- Modify: `internal/app/presentation/tui/search/testdata/search_picker_*.golden`（再録）

**Interfaces:**
- `func (m Model) savedNameWidth(content int) int` — 上の `nameCol`
- `func (m Model) savedRow(q domain.SavedQuery, i, nameCol, width int) string`

- [ ] **Step 1: 失敗するテストを書く**
  - `TestSavedQueriesStartInOneColumn`: 名前が `a`、`自分のPR`、`x` のように長さと全角が違う 3 件を保存し、ポップアップの各行で `ansi.Strip` 後のクエリより前の表示幅がすべて等しい
  - `TestALongSavedNameIsClipped`: 上限を超える名前（例: 40 桁）と短い名前を保存し、長い名前は `…` で切られ、両行のクエリの開始桁が等しい
- [ ] **Step 2: 失敗を確かめる** — `go test ./internal/app/presentation/tui/search/`
- [ ] **Step 3: 実装**
- [ ] **Step 4: golden を録り直して目で見る** — `make golden`、`git diff --stat` で差分が `search_picker_*` だけか確かめ、`cat -v` で ja_80 と en_160 を見る
- [ ] **Step 5: 壊して確かめる** — `savedRow` を単純連結に戻して Step 1 のテストが落ちることを見て戻す
- [ ] **Step 6: 動かして見る** — `go run ./cmd/octoscope` と `--lang ja` で、名前の長さが違う保存クエリを 2 件以上作り `ctrl+o`
- [ ] **Step 7: コミット** — `make check` を通して `fix(search): line up saved query names in the picker (#185)`
