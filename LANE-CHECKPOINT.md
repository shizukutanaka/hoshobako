状態: 完了

済んだこと:
- worktree `lane/hoshobako-storage-guard` と基点 0c2d5bc を確認した。
- 第85波 REPORT の P-11 実測内容と probe 手順を確認した。
- 現行基点で負の確認をした: Headless Chromium + CDP で `Storage.prototype.getItem/setItem` が SecurityError を投げる状態を再現すると、正常系 stats 5個に対し遮断系は stats 0個・未捕捉例外 `SecurityError: simulated blocked storage` だった。
- 回帰テスト `TestWebLanguageStorageAccessIsGuarded` を先に追加し、修正前に失敗することを確認した。
- `web/index.html` の言語設定読み書きを `storageGet`/`storageSet` で包み、実コミット `ea733f1` として積んだ。
- 修正後の実ブラウザ probe で、遮断時も stats 5個・主要表示あり・未捕捉例外なし、言語切替もその場では効くことを確認した。正常時は `ja` の保存と再読込後復元を確認した。
- `go test -count=1 ./...` 全合格、`go vet ./...` 合格、`git diff --check` 合格。テスト関数数は64→65。
- REPORT.md を作成し、コミット `419a544` として積んだ。
- ブランチ `lane/hoshobako-storage-guard` を origin へ push し、`git ls-remote` で remote 更新を確認した。PR は作っていない。

次:
- レーン作業は完了。取り込み判断は本体へ委ねる。
- 分離済みの未着手項目は REPORT.md §6 に再掲: P-02 timestamp メタデータ検証、P-12 README のデータ場所と実装 DataDir のずれ。
