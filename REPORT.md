# Hoshobako localStorage 例外の安全化（第86波）REPORT

実測日: 2026-12-18
対象: `shizukutanaka/hoshobako`、worktree ブランチ `lane/hoshobako-storage-guard`、基点 `0c2d5bc`
修正コミット: `ea733f1` `web: degrade language persistence without stopping UI`

## 1. 結論

第85波 REPORT §3 の P-11 は現行基点でも再現した。`web/index.html` が初期化時に `localStorage.getItem` を直接呼び、ストレージアクセスが SecurityError を投げる状態では script 初期化全体が止まり、stats が 0個のままだった。

今回の修正では、言語設定の読み書きだけを小さな `storageGet`／`storageSet` ヘルパーで包み、ストレージが使えない環境では言語設定の永続化を諦める一方、UI 初期化と表示・言語切替自体は継続するようにした。修正後は実ブラウザ probe で、遮断時も stats が5個描画され、正常時には言語設定の保存と再読込後の復元が従来どおり動くことを確認した。

## 2. 負の確認（修正前）

方法: 基点 `0c2d5bc` のままバイナリをビルドし、`HOSHOBAKO_DATA_DIR` を worktree 内の一時領域へ向けて `serve` を起動した。Headless Chromium 158（Chrome for Testing）へ CDP で接続し、第85波と同じく `Page.addScriptToEvaluateOnNewDocument` で `Storage.prototype.getItem`／`setItem` が `DOMException('simulated blocked storage', 'SecurityError')` を投げる状態を再現した。

実測結果:

- 正常系: stats は5個、例外なし。
- ストレージ遮断系: stats は0個、`emptyHidden` は `true` のまま、捕捉されない例外 `SecurityError: simulated blocked storage` が発生。
- つまり、言語設定を読めないだけでなく、その後のイベント登録と `load()` 呼び出しを含む script 初期化全体が止まっていた。

また、回帰テスト `TestWebLanguageStorageAccessIsGuarded` を先に追加して実行したところ、修正前は「guarded storage read/write と安全な呼び出し側が無い」「unguarded な get/set が残っている」という6件の指摘で失敗した。

## 3. 修正内容

変更ファイル:

- `web/index.html`
  - `storageGet(key)`: `localStorage.getItem` を `try`/`catch` で包み、失敗時は `null` を返す。
  - `storageSet(key, value)`: `localStorage.setItem` を `try`/`catch` で包み、失敗時は保存を諦める。
  - 初期言語決定は `storageGet("hoshobako-lang")` を使う。
  - 言語変更時は `storageSet("hoshobako-lang", lang)` を使う。
- `main_test.go`
  - 既存の埋め込み HTML pin テスト体系に沿い、`TestWebLanguageStorageAccessIsGuarded` を追加した。安全な helper と呼び出し側の存在、初期化時・変更時の直接呼び出しが無いことを確認する。

台帳データ本体、JSON trailing data、README、製品約束、version、依存、CI には触れていない。

## 4. 修正後の検証

### 4.1 実ブラウザ probe（Headless Chromium 158 + CDP）

修正後バイナリを実起動し、以下を実測した。

正常系:

- 初期表示: stats 5個、言語は `en`、例外なし。
- 言語選択を `ja` に変更: `localStorage.getItem("hoshobako-lang")` が `"ja"`、tagline が日本語へ切り替わった。
- 同じページへ再遷移: 言語選択が `ja`、保存値が `"ja"`、tagline が日本語、stats 5個。例外なし。

ストレージ遮断系（修正前と同じ SecurityError 再現）:

- 初期表示: stats 5個、`emptyHidden` は `false`、tagline・toolbar・本文の主要表示が出た。捕捉されない例外は0件。
- 遮断下で言語選択を `ja` に変更: 保存はできないが、その場の表示は日本語へ切り替わり、stats は5個のまま。捕捉されない例外は0件。

注意: 遮断系は第85波と同じく Storage メソッドが SecurityError を投げる状態を CDP で再現したもので、各ブラウザの実際のストレージ遮断ポリシーを網羅したものではない。ただし helper は `localStorage` アクセス式全体を `try` の内側で実行している。

### 4.2 Go テストと静的検証

使用ツールチェーン: `go1.24.11 linux/amd64`（`~/tools/go124/bin/go`）。`TMPDIR`／`GOCACHE`／`GOTMPDIR` は worktree 内へ向けた。

- `go test -run '^TestWebLanguageStorageAccessIsGuarded$' .`: 合格。
- `go test -count=1 ./...`: `hoshobako`・`hoshobako/internal/ledger` とも合格。
- `go vet ./...`: 合格。
- `git diff --check`: 合格。

テスト関数数（`^func Test` の数え上げ）: 修正前 64件 → 修正後 65件。削除・skip・断言削減はしていない。

## 5. 選ばなかった案と理由

1. **汎用ストレージ抽象ライブラリや新しい状態管理層を作る案** — レーン指示どおり、既存の単一 HTML・無依存の作法に揃え、小さな読み書き helper で包む範囲に留めた。
2. **自前の代替 localStorage を作り永続化を装う案** — ブラウザのストレージが使えない環境で本物の永続化は提供できず、見かけだけ永続化される期待を作る。言語設定は補助機能なので、保存できないことを受け入れる落ち方が正しい。
3. **言語設定を台帳 JSON やサーバ側へ移す案** — 言語設定は端末/ブラウザごとの UI 補助であり、台帳データ本体ではない。保存場所の製品意味を変える広い変更になり、今回の1件の欠陥修正を超える。
4. **ストレージ失敗を警告バナーやエラー表示にする案** — 補助設定が保存できないだけで毎回警告を出すと、むしろ閲覧・編集の本体利用を妨げる。今回の欠陥は「黙って全滅する」ことであり、静かに縮退するのは意図した挙動である。
5. **P-02／P-12 を併せて直す案** — どちらも製品判断または約束変更を伴う未判定項目で、本レーンの正の範囲外。再掲に留めた。

## 6. 分離済み項目の再掲（本レーンでは未着手）

- **P-02 timestamp メタデータの検証**: `created_at`／`calendar_changed_at` に不正な文字列を入れると Load が受理し、既存エクスポート時刻との比較で `unreflected=0` になり得る。空欠損許容のレガシーメタデータとして扱うか、非空なら RFC3339 を強制するかは製品判断が必要。
- **P-12 README のデータ場所と実装 `DataDir` のずれ**: README は Linux のデータ場所を `$XDG_DATA_HOME/hoshobako` / `~/.local/share/hoshobako` とするが、実装は `os.UserConfigDir()` 系の場所を返す。README の約束か実装のどちらを変えるかは製品約束の判断。

## 7. 自己レビュー

- 変更は `web/index.html` の localStorage アクセス箇所と `main_test.go` の回帰テストだけ。実コミット `ea733f1` の diff を見直し、台帳 JSON、README、FEATURE-MAP、version、CI、依存へ差分が無いことを確認した。
- 言語変更時は `lang` 変数の更新と `render()` が helper の外側にあるため、保存に失敗してもその場の表示切替は継続する。これはブラウザ probe の遮断系でも確認した。
- helper は失敗理由を UI に出さないが、これは例外を無視するためではなく「永続化できない環境では保存しない」という縮退。初期化・閲覧・編集を止めないことが今回の修正目的である。
- 追加した Go テストは埋め込み HTML の実装 pin であり、JavaScript を実行するものではない。形式変更には脆い一方、実害の再発防止として直接呼び出しへの回帰を検出できる。実行挙動は Headless Chromium probe で補った。
- catch は storage アクセスだけに限定され、fetch や描画処理の例外まで広く飲み込むものではない。
- テスト弱体化はない。テスト関数数は64件から65件へ増え、既存テストは全合格した。

## 8. 未検証・限界

- 実機ブラウザ（Firefox、Safari、Edge、各種プライバシー設定）でのストレージ遮断挙動そのものは未検証。検証は Linux 上の Headless Chromium 158 で、SecurityError を再現注入した。
- `localStorage` プロパティ取得時に例外を投げる個別ポリシーとの完全一致は未検証。ただし helper はプロパティ取得を含む式全体を `try` の内側に置いている。
- 日本語UIの表示内容自体、台帳項目の追加・編集・削除、写真、ICS/CSV/JSON export/import は今回のブラウザ検証範囲外。既存 Go テストは全合格。
- Windows/macOS 実機での起動は未検証。

## 9. ループへの還元

- 「補助設定の保存に失敗しても本体は動くべき」という製品では、localStorage アクセスを初期化の直列経路に裸で置かないことが確認できる。probe は `getItem` だけでなく `setItem` も投げる状態にすると、後置のイベントハンドラ内の欠陥まで分けて見やすい。
- 埋め込み HTML の Go pin テストは JS を実行できないが、直接呼び出しの再導入を CI 相当で早期に止める補助線として有効だった。実挙動は別途ブラウザ probe が必要。
- 今回のように正常系・遮断系の両方で「stats の描画数」「捕捉されない例外」「補助機能の保存/復元」を固定項目にすると、縮退修正が本体を壊していないか短時間で確認できる。
