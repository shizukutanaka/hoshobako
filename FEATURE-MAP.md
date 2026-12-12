# Hoshobako 機能地図

実測日: 2026-12-12（現行 main 83c102f のコード・UI・テストから起こした値。作法は `~/workspace/feature-map-rollout/STANDARD.md`）。

Hoshobako は Go の単一バイナリ。入口は2つ: 127.0.0.1 だけに開く Web UI（`web/index.html` を埋め込み）と、同じバイナリの CLI サブコマンド。データは利用者のデータフォルダにある JSON ファイル1つ（`hoshobako.json`）＋ `photos/` フォルダ。ネットワーククライアントのコードは無い。

## 1. 機能一覧

### 1.1 コマンド（入口は `main.go` の `main()`）

| コマンド | 実装 | 備考 |
|---|---|---|
| （引数なし）／`serve` | `serve()` | Web UI を起動（既定の動作） |
| `add` | `cliAdd()` | フラグ: `-name`（必須）`-category` `-store` `-model` `-price` `-purchased` `-months` `-expires` `-notes` |
| `list` | `cliList()` | 全項目を期限の近い順に表示（`printItems()`） |
| `due` | `cliDue()` | 期限切れ＋30日以内に切れる項目だけ（`ledger.Due`） |
| `export [file]`／`export json\|csv\|ics [file]` | `cliExport()` | 既定は CSV。ファイル名が無ければ標準出力へ |
| `import <file.json>` | `cliImport()` | JSON 書き出しからの復元。既存台帳が空でなければ先に自動バックアップ |
| `version`／`-version`／`--version` | `main()` 内 | `version = "0.1.0"` を表示 |

未知のコマンドは使い方（`printUsage()`）を表示して終了コード1。

### 1.2 Web API（`server.routes()`、`localhostGuard` の内側）

| メソッド・パス | 実装 | 備考 |
|---|---|---|
| `GET /` | `routes()` の `GET /{$}` | 埋め込み `indexHTML`（`web/index.html`）を返す |
| `GET /api/items` | `server.loadViews()` | 期限順に並べた全項目＋状態（`itemView`: `status`／`days_left`／`has_date`／`expires_on`） |
| `POST /api/items` | `Store.Add` | 本文上限 1MiB。`ID` と `Photo` はサーバ側で空にしてから保存（201を返す） |
| `PUT /api/items/{id}` | `Store.Update` | 本文上限 1MiB。写真はこの経路では変えられない（既存値を保持） |
| `DELETE /api/items/{id}` | `Store.Delete` | 写真ファイルも一緒に消す |
| `POST /api/items/{id}/photo` | フォーム名 `photo` | 上限 20MiB。拡張子 `.jpg`／`.jpeg`／`.png`／`.gif`／`.webp` のみ。保存名は `<項目ID><拡張子>` |
| `GET /photos/{name}` | `http.ServeFile` | 名前は `filepath.Base` で素のファイル名に落としてから配信 |
| `GET /api/export.json` | `ledger.ExportJSON` | ダウンロード名 `hoshobako.json` |
| `GET /api/export.csv` | `ledger.ExportCSV` | ダウンロード名 `hoshobako.csv` |
| `GET /api/export.ics` | `ledger.ExportICS` | ダウンロード名 `hoshobako.ics` |
| `POST /api/import` | `backupBeforeImport()`＋`Store.Save` | 本文上限 10MiB。復元前に現台帳を `backup-before-import-<日時>.json` へ退避（同名があれば `-2`、`-3`…と番号を付ける） |

守り（`localhostGuard`）: Host が `127.0.0.1`／`::1`／`localhost` 以外の要求は 403。POST／PUT／PATCH／DELETE は、Origin ヘッダがある場合にその Host が要求の Host と完全一致しないと 403。

### 1.3 Web UI（`web/index.html`、要素 id と関数）

| 対象 | 識別子 | 役割 |
|---|---|---|
| 言語切替 | `#lang`（選択肢 `en`／`ja`） | 保存キーは localStorage の `hoshobako-lang`。文言表は `I18N` |
| 統計表示 | `#stats` | 総件数／期限切れ／30日以内／有効の4つ（`render()` が集計） |
| 検索 | `#q` | 名前・店・型番を部分一致で絞る（入力のたびに `render()`） |
| 分類の絞り込み | `#fcat` | 分類は `I18N[*].cats` の5種 |
| 追加ボタン | `#addBtn` | `openForm(null)` でダイアログを開く |
| 書き出しボタン | `#icsBtn`／`#csvBtn`／`#jsonBtn` | それぞれ `/api/export.ics`／`.csv`／`.json` へ遷移 |
| 復元ボタン | `#importBtn`＋隠し入力 `#importFile` | 確認ダイアログの後 `POST /api/import` |
| 一覧 | `#list`、空表示 `#empty` | 状態チップの class は `ok`／`expiring`／`expired`／`nodate` |
| 編集ダイアログ | `#dlg`、`#form`、`#dlgTitle` | 入力欄: `#f_id` `#f_name` `#f_category` `#f_store` `#f_model` `#f_price` `#f_purchased` `#f_months` `#f_expires` `#f_photo` `#f_notes`、取消 `#cancelBtn` |
| 起動関数 | `load()` → `render()`、`applyI18n()` | 起動時に `/api/items` を取得して描画 |

サーバ側の同一性マーカーは `HOSHOBAKO-APP`（HTML 内のコメント。`isOurServer()` が既存サーバの判定に使う）。

### 1.4 台帳コア（`internal/ledger`）

| 対象 | 識別子 | 備考 |
|---|---|---|
| 項目の型 | `Item`（`ledger.go`） | 項目フィールドは `id`／`name`／`category`／`store`／`model`／`price`／`purchased`／`months`／`expires`／`photo`／`notes`／`created_at`／`updated_at` |
| 分類 | `Category` と定数 `CategoryWarranty`／`CategoryDocument`／`CategoryFood`／`CategoryContract`／`CategoryOther` | 値は `warranty`／`document`／`food`／`contract`／`other` |
| 期限の決定 | `Item.ExpiryDate()` | 明示の `Expires` が優先。無ければ `Purchased`＋`Months` |
| 状態判定 | `Item.StatusAt(now, warnDays)`、`DaysLeft()`、`Status` 定数 `StatusOK`／`StatusExpiring`／`StatusExpired`／`StatusNoDate` | 値 `ok`／`expiring`／`expired`／`nodate` |
| 入力検証 | `Item.Validate()`、`ParseDate()` | 日付形式は `2006-01-02`（`dateLayout`） |
| 並べ替え・抽出 | `SortByExpiry()`、`Due()` | 期限順（日付なしは最後）／期限切れ＋警告窓内 |
| ID 発行 | `NewID()` | 乱数6バイト＝12桁の16進文字列 |
| 保存 | `Store`（`store.go`）: `OpenStore()`、`Load()`、`Save()`、`Add()`、`Update()`、`Delete()`、`Get()`、`Dir()`、`PhotosDir()` | `Save` は一時ファイル＋リネームの原子書き。書く前に `validateWritable()` で読み戻せる形か検証 |
| データフォルダ | `DataDir()` | 環境変数 `HOSHOBAKO_DATA_DIR` が最優先。無ければ `os.UserConfigDir()`＋`Hoshobako`（下記の看板との差異を参照） |
| 書き出し・復元 | `ExportJSON()`、`ImportJSON()`、`ExportCSV()`、`ExportICS()`（`export.go`） | CSV は数式化け防止の `neutralizeCSVCell()`、ICS は `icsEscape()` を通す |
| ファイル形式 | `fileFormat`（`version`＋`items`） | 形式バージョンは 1 のみ受理。BOM 付きファイルは `trimBOM()` で受理 |

## 2. 核の流れ（最初の成功まで）

最初の成功 = 起動して、最初の項目が一覧に出ること。

### Web UI 経路（設計上の値。ブラウザでの人手の操作数は未検証）

| # | 操作 | 識別子 |
|---|---|---|
| 1 | バイナリを引数なしで起動する | `serve()` が 8771 から空きポートを探し、`openBrowser()` でブラウザを開く |
| 2 | 「Add item」ボタンを押す | `#addBtn` → `openForm(null)` → `#dlg` |
| 3 | 名前と、購入日＋保証月数（または期限日）を入れる | `#f_name`、`#f_purchased`＋`#f_months`（または `#f_expires`） |
| 4 | 「Save」を押す | `#form` の submit → `POST /api/items` → `Store.Add` → `load()` で一覧に表示 |

必須の画面操作は 2クリック＋入力（ステップ2と4）。ステップ1で既に自サーバが動いていれば、ブラウザを開くだけで同じ画面に着く（`isOurServer()`）。

### CLI 経路（設計上の値）

| # | 操作 | 識別子 |
|---|---|---|
| 1 | 登録する | `hoshobako add -name "..." -purchased 2025-04-01 -months 60`（`cliAdd()` → `Store.Add`） |
| 2 | 確認する | `hoshobako list`（期限順に表示） |

経路自体（ハンドラ経由の追加・取得・復元）はテストで自動検証されている（`main_test.go`、`internal/ledger/*_test.go`）。実機ブラウザでの人手の操作数の実測は未検証。

## 3. 上限と定数

| 項目 | 値 | 出典 |
|---|---|---|
| 警告窓（期限が近いとみなす日数） | 30日 | `warnDays`（`main.go`）。`due`・状態判定・UI の「30日以内」が共通で使う |
| 待ち受けポート | 127.0.0.1 の 8771〜8780（最初に空いたもの） | `serve()` |
| 項目の追加・更新の本文上限 | 1MiB（`1<<20`） | `POST /api/items`、`PUT /api/items/{id}` |
| 写真アップロード上限 | 20MiB（`20<<20`） | `POST /api/items/{id}/photo`（`http.MaxBytesReader`） |
| 復元（import）の本文上限 | 10MiB（`10<<20`） | `POST /api/import` |
| 保証月数の上限 | 1200か月（100年） | `maxMonths`（`ledger.go`、`Item.Validate()`） |
| ID の割り当て再試行 | 既存 ID と衝突したら作り直し、試行カウンタが10に達したらエラー | `Store.Add` |
| 既存サーバ判定の応答待ち | 800ミリ秒、読み取り上限 1MiB | `isOurServer()` |
| ICS の事前通知 | 期限の30日前と7日前（`TRIGGER:-P30D`／`-P7D`） | `ExportICS()` |
| CSV の列 | `name, category, store, model, price, purchased, warranty_months, expires, notes`（9列固定） | `ExportCSV()` |
| データファイル・写真フォルダの権限 | ファイル 0o644、フォルダ 0o755 | `Store.Save()`、`OpenStore()` |
| データファイル形式 | `{"version": 1, "items": [...]}` | `fileFormat` |

看板と実効の差異（データフォルダ）: README の表は Linux では `$XDG_DATA_HOME/hoshobako/` または `~/.local/share/hoshobako/` と書いているが、実装の `DataDir()` は `os.UserConfigDir()` を使うため、Linux の実効は `$XDG_CONFIG_HOME/Hoshobako` または `~/.config/Hoshobako`。Windows（`%APPDATA%\Hoshobako\`）と macOS（`~/Library/Application Support/Hoshobako/`）は README と一致する。環境変数 `HOSHOBAKO_DATA_DIR` を指定すればどちらでも上書きできる。

## 4. 確かめ方

- テスト全走: `go test ./...`（対象は `main_test.go` と `internal/ledger/` の3ファイル。2026-12-12 実測でテスト関数47件・全合格）
- コマンドと経路: `main.go` の `main()` の分岐と `server.routes()` の `mux.HandleFunc` を数える
- 上限値: `main.go` の `1<<20`／`20<<20`／`10<<20`、`internal/ledger/ledger.go` の `maxMonths` を grep する
- UI の識別子: `web/index.html` の `id="..."` を grep する
- 分類・状態の値: `internal/ledger/ledger.go` の `Category`／`Status` 定数を grep する
