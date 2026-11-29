# Architecture

pvvc のパッケージ構成とデータフローを説明します。

コアは「取得 → 指標の計算 → 構造化した出力 → AI 分析」です。
Slack やグラフのような出力先は Sink として分け、拡張機能で外から足せるようにしています。

---

## Directory Structure

```
pvvc/
├── cmd/                  # CLI コマンド定義（cobra）
│   ├── root.go           # ルートコマンド・共通フラグ・Execute（拡張機能の読み込み）
│   ├── get.go            # pvvc get
│   ├── report.go         # pvvc report
│   ├── analysis.go       # pvvc analyze
│   ├── extension.go      # pvvc extension（install / list / upgrade / remove）と拡張コマンドの実行
│   ├── output.go         # 出力先フラグ（--notify / --svg / --html / --sink）の組み立て
│   ├── errors.go         # 終了コードと JSON のエラー出力
│   ├── config.go         # pvvc config（status / set / unset / migrate）
│   └── init.go           # pvvc init
├── internal/
│   ├── metrics/          # field レジストリ・Fetcher・Dataset（コア）
│   ├── output/           # Dataset を table / json / ndjson / csv で書く
│   ├── sink/             # 出力先のレジストリ（slack / svg / html / 拡張機能）
│   ├── extension/        # 拡張機能の読み込み・インストール（ローカル / GitHub リリース）
│   ├── app/              # コマンドのオーケストレーション・pvvc init のフォーム
│   ├── config/           # 設定の読み込み（環境変数 / キーチェーン / config.toml）・移行
│   ├── datasource/
│   │   ├── ga4/          # GA4 Data API クライアント
│   │   ├── vercel/       # Vercel Billing API クライアント
│   │   └── fx/           # 為替レート取得（Frankfurter API）
│   ├── ai/               # AI 分析
│   │   ├── ai.go         # Analyzer interface
│   │   ├── prompt.go     # プロンプトのビルド（テンプレート処理）
│   │   ├── templates/    # 既定のプロンプトテンプレート（analyze.tmpl）
│   │   ├── gemini/       # Gemini クライアント実装
│   │   └── claude/       # Claude クライアント実装
│   ├── report/           # pvvc report のターミナル表示・グラフ用データ
│   ├── chart/            # SVG / HTML グラフの描画
│   ├── slack/            # Slack メッセージの組み立てと送信
│   ├── ui/               # ターミナル UI（カラー・スピナー・ロゴ・TTY 判定）
│   ├── retry/            # 指数バックオフによるリトライ
│   └── gh/               # GitHub リリース確認（バージョンチェック）
├── pkg/
│   └── pvvcsdk/          # 拡張機能を書くための SDK（標準ライブラリのみ）
├── examples/extensions/  # 拡張機能のサンプル（pvvc-echo）
├── skills/pvvc/          # AI エージェント向けの skill
├── assets/               # ロゴ等
├── lefthook.yml          # Git フック設定
└── Makefile
```

---

## Data Flow

```mermaid
flowchart TD
    CLI["pvvc get / report / analyze"]
    PLAN["① 必要な field を決める\n--fields + 出力先の required fields"]
    CV["② config.Require()\n使う API の設定だけをチェック"]
    subgraph fetch["③ Fetcher.Fetch()（必要な API だけ並列）"]
        direction LR
        GA4["GA4 API"]
        Vercel["Vercel API"]
        FX["FX API"]
    end
    DS["metrics.Dataset"]
    OUT["④ 標準出力\nget: table / json / ndjson / csv\nreport: ターミナルのレポート"]
    AI["④ AI 分析（analyze のみ）\nAnalyzer.Analyze()"]
    SINK["⑤ Sink\nslack / svg / html / 拡張機能"]

    CLI --> PLAN --> CV --> fetch --> DS
    DS --> OUT
    DS --> AI --> OUT
    DS --> SINK
    AI --> SINK
```

使い方の誤り（不明な field・形式・出力先、AI の設定不足など）は、API を呼ぶ前に終了コード 2 で止めます。

---

## Key Packages

### `internal/metrics`

field レジストリと、必要なデータソースだけを呼ぶ Fetcher です。

- `Field` は名前・型・単位・説明と、値を出すのに必要な `Source`（`ga4.pv` / `ga4.top_pages` / `vercel.cost` / `fx.usdjpy`）を持ちます
- `Resolve()` で名前から field を引き、`Fetcher.Fetch()` は field が必要とするソースだけを `errgroup` で並列に取得します
- 取得結果は `Dataset`（期間・field・日ごとの `Day`）です。CLI の出力・AI・Sink はすべて `Dataset` を受け取ります

field を追加するときは `field.go` のレジストリに足します。`get --schema`、`get --help`、補完はレジストリから自動で生成されます。

### `internal/output`

`Dataset` を `table` / `json` / `ndjson` / `csv` で書きます。
`top_pages` のような配列の field は、`table` / `csv` では 1 要素 1 行に展開します。
`pvvc analyze --format json` と拡張機能への入力（SinkInput）もここで組み立てます。

### `internal/sink`

出力先のレジストリです。Sink は種類（`notify` / `file`）と、必要な field を宣言します。

- `notify`: `--notify[=name,...]` で選ぶ通知先（`slack`、拡張機能）
- `file`: `--<name>[=path]` で選ぶファイル出力（`svg`、`html`、拡張機能）
- どちらも `--sink name[=arg]` でも指定できます

CLI のフラグと help はレジストリから生成するので、拡張機能を入れると `--notify=<name>` や `--<name>` がそのまま使えるようになります。

### `internal/extension`

拡張機能の読み込みとインストールです。仕組みは [extensions.md](./extensions.md) を参照してください。

### `internal/ai`

プロンプトのビルドと AI クライアントの通信を分離しています。

- `ai.go` — `Analyzer` interface を定義。`Analyze(ctx, dataset, update)` を満たす実装であればどの LLM でも差し替え可能
- `prompt.go` — テンプレートファイル（ローカルパスまたは URL）を読み込み、`PromptData` を埋め込んで文字列を生成
- `gemini/client.go` — Gemini API の呼び出し。レートリミット（429/503）時は次のモデルへフォールバックし、各モデルで最大3回リトライ
- `claude/client.go` — Claude API の呼び出し。同様にモデルフォールバックとリトライに対応

使用する LLM は `pvvc analyze --llm` フラグで切り替えます（デフォルト: `gemini`）。
実際に応答したモデルは `pvvc analyze --format json` の `analysis.model` に入ります。

**Gemini モデルのフォールバック順:**

```
gemini-3-flash-preview
  → (rate limit) gemini-3.1-flash-lite-preview
    → (rate limit) gemini-2.5-flash
```

**Claude モデルのフォールバック順:**

```
claude-sonnet-4-6
  → (rate limit) claude-opus-4-7
```

新しいモデルが追加されたら各クライアントのモデル一覧を更新してください。

### `internal/config`

設定値の優先度は以下の通りです（高い順）:

1. 環境変数（`.env` ファイルを godotenv で読み込む）
2. OS のキーチェーン（zalando/go-keyring）/ GA4 のサービスアカウントの JSON ファイル
3. `~/.config/pvvc/config.toml`

- `keys.go` — 設定項目のレジストリ（名前・環境変数・保存先）。`pvvc config` の補完や status はここから作る
- `resolve.go` — 値と出どころの解決。`LoadSecrets()` は `get` / `report` / `analyze` の実行前に、キーチェーンにあるシークレットを viper に入れる（環境変数があるものはキーチェーンを読まない）
- `ops.go` — `pvvc config set / unset / migrate` の処理
- `config.Require()` は、実際に呼ぶ API に必要な設定だけをチェックします

Vercel のプロジェクト ID は `GetProjectIDs()` で解決されます。  
`PROJECT_IDS`（カンマ区切り）→ `PROJECT_ID`（単一）の順で参照し、どちらも未設定の場合は `nil` を返します。  
複数 ID を指定するとそれらのコストが合算されてレポートに反映されます。

### `internal/ai/templates/analyze.tmpl`

Go の `text/template` 形式のプロンプトテンプレートです。  
`--prompt` フラグでローカルファイルパスまたは HTTPS URL を指定することで差し替え可能です。  
指定しなければ、バイナリに埋め込んだ `analyze.tmpl` を使います。

利用できるテンプレート変数:

| 変数                | 型          | 内容                                         |
| ------------------- | ----------- | -------------------------------------------- |
| `.ServiceName`      | string      | サービス名（`service.name` の値）            |
| `.Today`            | string      | 本日の日付（`2006年01月02日` 形式）          |
| `.TableHeader`      | string      | データテーブルのヘッダー行                   |
| `.Rows`             | []ReportRow | 日別データ行（`.Line` フィールドを持つ）     |
| `.ServiceTableRows` | []ReportRow | 日別のサービス別コストの行                   |
| `.NewsURLs`         | []string    | ゴルフニュースソースの URL 一覧              |
| `.IsBeforeCutoff`   | bool        | Vercel 課金データ確定前（UTC 7:00 より前）か |
| `.HasAnomaly`       | bool        | 直近コストが前日比 1.3 倍以上の異常値か      |
