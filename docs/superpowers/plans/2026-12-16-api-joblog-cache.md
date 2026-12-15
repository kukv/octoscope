# api: run のログ zip を覚えて、開き直しで落とし直さない（#153）

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or
> superpowers:executing-plans to implement this plan task-by-task.

設計と実装計画を 1 本にまとめている。

## 問題

api バックエンドの `JobLog` は、呼ばれるたびに `actions/jobs/{id}` と `actions/runs/{run_id}/logs`（run 全体の
zip）を取り、何も覚えない。ログを開き直しても、`L` で表示を切り替えても、同じ run の別のジョブを開いても、
同じ zip を落とし直す。gh は `~/.cache/gh` に zip をキャッシュするので、cli バックエンドではこうならない。

## 測ったこと（2026-12-16、`kukv/octoscope`）

対象は CI の run `39896207575` と、security の run `49530214686`・`48602734946`。

- zip の中のジョブ全体のログと `actions/jobs/{id}/logs` は、ログのある 14 ジョブすべてでバイト単位で同じ
- 取得時間は zip が 1.2〜1.6 秒、ジョブ単体が 1.1〜1.8 秒。大きさは CI の run で zip が 170 KB、
  生ログの合計が 896 KB
- 今落とせる zip にはステップ別のエントリが無い。一方、2026-10-18 の実測
  （`2026-10-18-checks-whole-job-label.md`）では、その日の run の zip にあった。同じ日の security の run を
  今落とすと無い。GitHub が時期で返し方を変えたのか、時間がたつと消えるのかは分かっていない

**実装後に分かったこと（同じ日、この変更の PR の CI で確認）。** 終わった直後の run（security `49576991856` と
CI `49576991804`）の zip には、ステップ別のエントリがあった。上の古い run には無いので、時間がたつと消えると
見られる。いつ消えるかは測っていない。実行中の run の zip は、終わったジョブがあっても 404 だった。

## 方式（利用者が決めたこと: B）

| 案 | 良い点 | 悪い点 |
|---|---|---|
| A. `jobs/{id}/logs` に切り替え、ジョブごとに覚える | zip を読むコードが消える。ジョブの多い run で転送量が減る | zip にステップ別のエントリがあるときに、ステップ名と「失敗したステップだけ」の表示を失う。巨大なジョブが 1 つの run では転送量が最大で約 5 倍 |
| **B. zip を run ごとに覚える** | 開き直しも `L` も、同じ run の別のジョブも落とし直さない。覚えるのは圧縮されたまま。今の表示を何も失わない | 最初の 1 回は run 全体を落とす。ジョブの情報（小さな JSON）は毎回取る |
| C. 読み終わったログをジョブごとに覚える | 開き直しの通信が 0 回 | 同じ run の別のジョブで、また zip を落とす |

## 決め事

- **置き場所はメモリ。** プロセスが終われば消える。ディスクに置くと寿命と掃除の決め事が要り、gh で起きた
  「古い zip を使い続ける」問題（`2026-09-13-phase4-actions-followups.md`）を持ち込む
- **鍵は、取得先のパスと `run_attempt`。** 再実行すると、同じ run 番号のまま zip の中身が変わる
- **覚えた zip に目当てのジョブが無ければ、落とし直す。** 実行中の run で先に終わったジョブを開くと、その zip には
  後から終わるジョブのログが無い。もう終わったジョブが抜けていることもある
- **zip にジョブが無く `actions/jobs/{id}/logs` に落ちたときは、run が終わっていればその本文も覚える。** 覚えない
  と、そのジョブだけ開き直すたびに zip とログの両方を取り直す。run の途中で覚えると、あとで zip に入った
  ステップ別のログを隠し続ける（実装後のレビューで見つけて直した）。終わったかどうかは、このときだけ
  `actions/runs/{run_id}` を 1 回聞く
- **読めた zip だけを覚える。** 壊れた zip を覚えると、開き直しても直らない
- **覚える量の合計は `answerLimit`（128 MiB）まで。** 超えるときは全部忘れてから覚える。1 件は必ず
  `answerLimit` 以下なので、最新の 1 件はいつも入る。`highlightCacheMax` と同じ捨て方

## Global Constraints

- 変えるのは `internal/github/api` と、followups の追記だけ。TUI・gateway・cli バックエンドは触らない
- 要求の順序とエラーの出方は、覚えていないときは今と同じ。例外は、ジョブ単体のログに落ちたあとに run の状態を
  聞く 1 回で、要求の数を見る既存のテスト 1 本（`TestAnArchiveWithoutTheJobFallsBackToTheJobsOwnLog`）を
  それに合わせる
- 依存を足さない。`//nolint` を足さない。コードのコメントは英語

## Review Focus

どれも Task 1 のテストで押さえる。

1. 実行中の run で開いた zip に無いジョブを、後から開く → 落とし直して出る
2. 再実行したあとの新しいジョブを開く → 前の回のログではなく、新しい回のログが出る
3. zip が壊れていた・取れなかったあとに開き直す → もう一度取りに行く
4. 失敗したステップだけの表示で開いてから `L` で全部に切り替える → 落とし直さずに全部出る
5. 大きな zip をいくつも開く → 覚える量が上限を超えない

### Task 1: ログの zip を覚える

**Files:**
- Create: `internal/github/api/logcache.go`、`internal/github/api/logcache_test.go`
- Modify: `internal/github/api/joblog.go`（`jobLogLines`、`wholeJobLog`）、
  `internal/github/api/checks.go`（`job`）、`internal/github/api/api.go`（`Client`）
- Test: `internal/github/api/checks_test.go`

**Interfaces:**
- `type logCache struct`（ゼロ値で使える。`sync.Mutex` と `map[string][]byte`）
  - `get(key string) ([]byte, bool)`
  - `put(key string, body []byte)`。同じ鍵の古い値は合計に数えない
- `Client` に `logs logCache`
- `job` に `RunAttempt int`（`json:"run_attempt"`）
- `archiveLines(archive []byte, j job, failedOnly bool) (lines []github.LogLine, ok bool, err error)`。
  今の `jobLogLines` から、zip を開いて `stepLines` → `wholeJobPattern` の順に探す部分を切り出す。`ok` は
  「この zip にこのジョブがある」

`jobLogLines` の順序:

1. 覚えた zip があり、ジョブのログが読めれば、それを返す（読めなければ下へ進み、取り直す）
2. 覚えたジョブ単体のログがあれば、それを返す
3. zip を取る。読めたら覚える。ジョブが入っていれば返す
4. ジョブ単体のログを取り、run が終わっていれば覚えて、返す

- [ ] **Step 1: 失敗するテストを書く。** `JobLog` を続けて呼び、`/logs` で終わる要求の数と、返る行を見る
  - `TestReopeningAJobsLogDoesNotDownloadItAgain`: 同じジョブを 2 回。zip の要求は 1 回、行は 1 回目と同じ
  - `TestShowingEveryStepAfterTheFailedOnesDoesNotDownloadAgain`: `failedOnly` true → false。zip の要求は
    1 回、行は 1 行 → 2 行
  - `TestAnotherJobOfTheSameRunReadsTheSameArchive`: 同じ run の 2 ジョブ。zip の要求は 1 回、行はそれぞれのもの
  - `TestARerunsLogIsNotThePreviousAttempts`: 同じ `run_id` で `run_attempt` が 1 と 2 の別ジョブ。zip の要求は
    2 回、2 つ目は新しい本文
  - `TestAJobThatFinishedAfterTheArchiveWasTakenIsFound`: 1 回目の zip に無いジョブを次に開く。zip の要求は 2 回、
    ステップ名が付く
  - `TestAJobsOwnLogIsNotDownloadedAgainEither`: zip に無いジョブを 2 回。zip もジョブ単体も要求は 1 回ずつ
  - `TestAJobsOwnLogGivesWayOnceTheArchiveHasTheJob`: run の途中は zip に無く、終わると入るジョブ。2 回目は zip の
    ステップ名が付く
  - `TestAnArchiveThatFailedIsAskedForAgain`: 1 回目は zip でない本文か 404 でエラー、2 回目は正しい zip で成功
  - `TestTheLogCacheStaysUnderTheAnswerLimit`（`logcache_test.go`、`limitAnswers` を使う）: 合計が上限ちょうどなら
    両方残る。超えると前のものが消え、最後の 1 件が残る。同じ鍵に入れ直しても二重に数えない
  - 既存の `TestARecordedJobIsDecodedTheWayGitHubSpellsIt` は録った JSON を使う。`run_attempt` の綴りを確かめる
    テストを `TestTheRecordedJobNamesItsAttempt` として足す（録った `job.json` を `job` に読み、`RunAttempt` が 1）
- [ ] **Step 2:** `go test ./internal/github/api/` が、上のテストで落ちることを見る
- [ ] **Step 3: 実装する**
- [ ] **Step 4:** `go test -race ./internal/github/api/` が通る
- [ ] **Step 5: 空振りの確認。** 次を 1 つずつ壊し、対応するテストが落ちることを見て戻す: `get` がいつも無いと
  答える / 鍵から `run_attempt` を外す / 覚えた zip に無いときに落とし直さない / run の途中でも
  ジョブ単体のログを覚える / 上限を見ない
- [ ] **Step 6:** followups の「zip のキャッシュを持たない」「run のログ zip は 1 ジョブ分を読むために run 全体を
  落とす」に、#153 での決着を追記する
- [ ] **Step 7:** `make check` を通し、`perf(api): ...`（`Closes #153`）でコミットする

### Task 2: 実物で確かめる

- [ ] **Step 1:** 変更の前後のバイナリで、run `39896207575` の 4 ジョブの `JobLog`（`failedOnly` の true / false）の
  結果を比べ、全行が一致することを見る
- [ ] **Step 2:** `go run ./cmd/octoscope --api --repo kukv/octoscope` で checks からログを開き、`L` と開き直しが
  すぐ出ることを見る。`--lang ja` でも見る
- [ ] **Step 3:** PR の CI が走っている間に、終わったジョブの zip を落とす。**実行中のジョブの書きかけのログが
  入っていないこと**を見る。入っていたら、書きかけを覚えてしまうので、決め事を見直す。終わった直後の zip に
  ステップ別のエントリがあるかも見て、PR に書く
