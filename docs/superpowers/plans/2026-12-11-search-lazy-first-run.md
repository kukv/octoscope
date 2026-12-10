# Search: 開くまで検索しない（#179）実装計画

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Search タブを初めて開いたとき（または `default_tab: search` で起動したとき）だけ初回の検索を走らせる。

**Architecture:** search が「まだ一度も検索していない」を既存の `gen == 0` で判断し、`Open()` で初回だけ検索を始める。`Refresh()` は一度も検索していなければ何もしない。root は起動時の `m.search.Init()` をやめ、Search がアクティブになった時点で `Open()` を呼ぶ。

**Tech Stack:** Go、`charm.land/bubbletea/v2`

**Spec:** この計画が設計を兼ねる（小さな変更）。背景は Issue #179。

## 設計

- 問題: root の初回サイズ受信（`root/root.go` `resize` の `!m.started`）が `m.search.Init()` を呼び、起動直後に GitHub 全体への検索が 1 本走る。書き込みのあとの `refreshLists` も、一度も開いていない Search の検索を走らせる
- 方針: Search の初回検索は、Search が画面に出る時点まで遅らせる
- 却下: root に `searchOpened bool` を持つ。search の内部状態（`gen`）と二重になり、食い違い得る
- 変えないもの: Search を一度開いたあとの振る舞い（`r`、書き込み後の `Refresh`、フィルタ操作）

## Global Constraints

- 新しいフィールドを足さない（「一度も検索していない」は `gen == 0`）
- `View()` は副作用を持たない
- コードのコメントは英語。計画への参照を書かない
- テストは外部に触らない（`fakeSource` の呼び出し回数で見る）
- コミット前に `make check`。見た目は変わらない想定なので golden に差分が出たら理由を確かめる

## Review Focus

1. **`default_tab: search` で起動した画面が空のまま** — 起動直後に検索が走り、結果が出ること。Task 1 の `TestDefaultTabSearchRunsTheFirstSearch`
2. **`--repo` 付きで起動した場合**（Repos で始まる）— Search は開くまで走らないこと。Task 1 の `TestStartUpDoesNotSearch` に `--repo` のケースを入れる
3. **Search を 2 回開く** — 2 回目は検索しないこと。`TestOpeningSearchTwiceSearchesOnce`

---

### Task 1: 初回検索を Search を開くまで遅らせる

**Files:**
- Modify: `internal/app/presentation/tui/search/search.go`（`Init` を `Open` に、`Refresh`）
- Modify: `internal/app/presentation/tui/root/root.go`（`resize`、`selectTab` とその呼び出し元、`refreshLists` は変更不要のはず）
- Modify: `internal/app/presentation/tui/root/mouse.go`（`selectTab` の戻り値）
- Test: `internal/app/presentation/tui/search/search_test.go`、`internal/app/presentation/tui/root/root_test.go`（既存に合わせる）

**Interfaces:**
- Produces:
  - `func (m search.Model) Open() (search.Model, tea.Cmd)` — `gen == 0` なら `startSearch()` とスピナーの tick を返す。それ以外は `m, nil`
  - `func (m search.Model) Refresh() (search.Model, tea.Cmd)` — `gen == 0` なら `m, nil`。それ以外は今までどおり
  - `search.Model.Init` は消す（呼び出し元が無くなる）
  - `func (m root.Model) selectTab(t tabID) (root.Model, tea.Cmd)` — `t == tabSearch` なら `m.search.Open()` の cmd を返す
- root の `resize` の初回: `m.search.Init()` を外し、`m.tab == tabSearch` のときだけ `m.search.Open()` の cmd を足す

- [ ] **Step 1: 失敗するテストを書く**
  - search: `TestRefreshBeforeOpenDoesNotSearch`（`New` 直後の `Refresh()` の cmd が nil）、`TestOpenSearchesOnce`（`Open()` の cmd を実行すると `SearchItems` が 1 回、もう一度 `Open()` すると cmd が nil）
  - root: `TestStartUpDoesNotSearch`（テーブル: オプション無し / `Repo: "kukv/demo"`。初回の `WindowSizeMsg` の cmd をすべて解決しても `SearchItems` が 0 回）
  - root: `TestOpeningSearchTwiceSearchesOnce`（`3` → `1` → `3` で 1 回。タブのクリックで開いても 1 回）
  - root: `TestDefaultTabSearchRunsTheFirstSearch`（`DefaultTab: "search"` で起動すると 1 回、結果が `View()` に出る）
  - root: `TestWritesDoNotSearchAnUnopenedTab`（Search を開く前に `refreshLists` を起こすメッセージ — 既存テストでマージ完了などを起こしている方法に合わせる — を送っても 0 回）
- [ ] **Step 2: 失敗を確かめる** — `go test ./internal/app/presentation/tui/search/ ./internal/app/presentation/tui/root/`
- [ ] **Step 3: 実装**
- [ ] **Step 4: 通す** — `make check`。golden に差分が出ないこと（出たら理由を確かめる）
- [ ] **Step 5: 壊して確かめる** — `resize` に `m.search.Init()` 相当を戻して `TestStartUpDoesNotSearch` が落ちることを見て戻す
- [ ] **Step 6: コミット** — `fix(search): wait for the tab to open before the first search (#179)`
