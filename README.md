# P.V.V.C

<div align="center">
    <img alt="pvvc logo" src="assets/pvvc.svg" height="150" />
    <h3 align="center">Page Views Vercel Cost</h3>

![Go Version](https://img.shields.io/badge/Go-1.25-00ADD8?logo=go&logoColor=white)
[![CI](https://github.com/4okimi7uki/pvvc/actions/workflows/lint.yml/badge.svg)](https://github.com/4okimi7uki/pvvc/actions/workflows/lint.yml)
[![Latest Release](https://img.shields.io/github/v/release/4okimi7uki/pvvc?color=ce1484)](https://github.com/4okimi7uki/pvvc/releases)
![CLI](https://img.shields.io/badge/type-CLI-7A3EFF)

GA4のページビューとVercelのホスティングコストを取得・比較し、
**トラフィックとコストのバランスを可視化・分析する** CLIツール

</div>

---

## Overview

**P.V.V.C** は、GA4のPVとVercelのホスティングコストを並べて見ながら、
日々のトラフィック推移とコスト効率を把握するためのCLIツールです。

- **人が読む**: `pvvc report` で日別の表・グラフ・内訳をターミナルに表示
- **スクリプトや AI エージェントが読む**: `pvvc get` で必要な列だけを JSON / CSV で取得
- **AI に読ませる**: `pvvc analyze` で Gemini / Claude による分析コメントを生成
- **どこかに送る**: Slack 通知、SVG / HTML のグラフ出力。拡張機能で出力先やコマンドを追加できる

---

## Features

- 直近7日分の **GA4 PV / Vercel Cost / USDJPY** を取得（`--from` / `--to` で期間変更可能）
- **Cost per PV** を算出し、コスト効率を可視化
- **必要な field だけを取得**: 指定された列に必要な API だけを呼ぶ（`pv` だけなら GA4 のみ）
- **エージェント向けの出力**: 端末でなければ既定で JSON、エラーも JSON、終了コードは固定
- **GA4 アクセスランキング** と **Vercel サービス別コスト** の内訳
- **Gemini / Claude** によるトレンド分析コメント（`--llm` で切り替え、`--prompt` でプロンプト差し替え）
- **Slack 通知**、**SVG / HTML グラフ** の出力
- **拡張機能**: `pvvc extension install owner/repo` で通知先・ファイル出力・コマンドを追加
- `pvvc init` による **インタラクティブな初期設定**

---

## Architecture

```mermaid
flowchart LR
    GA4[GA4 Data API]
    Vercel[Vercel API]
    Exchange[Exchange API]

    Fetch["Fetch only the\nrequired sources"]
    Get["pvvc get\nJSON / CSV"]
    Report["pvvc report\nterminal"]
    AI["pvvc analyze\nGemini / Claude"]
    Sinks["Outputs\nSlack / SVG / HTML\n+ extensions"]

    GA4 --> Fetch
    Vercel --> Fetch
    Exchange --> Fetch
    Fetch --> Get
    Fetch --> Report
    Fetch --> AI
    Get --> Sinks
    Report --> Sinks
    AI --> Sinks
```

詳しくは [docs/architecture.md](docs/architecture.md) を参照してください。

---

## Install

[Releases](https://github.com/4okimi7uki/pvvc/releases) から OS に合ったバイナリをダウンロードしてください。

```bash
gh release download --repo 4okimi7uki/pvvc --pattern "pvvc_mac_arm64" -O /usr/local/bin/pvvc
chmod +x /usr/local/bin/pvvc
```

Go がある場合は `go install` でも入れられます（v2 からモジュールパスが `/v2` 付きになりました）。

```bash
go install github.com/4okimi7uki/pvvc/v2@latest
```

---

## Configuration

### 推奨: pvvc init

インタラクティブな初期設定コマンドで、認証情報を対話形式で入力できます。
シークレット（トークン・API キー・Webhook URL）は **OS のキーチェーン** に、
GA4 のサービスアカウントは `~/.config/pvvc/ga4-credential.json`（0600）に、
それ以外は `~/.config/pvvc/config.toml` に保存されます。

```bash
pvvc init
pvvc config status        # どこから読んでいるかを確認（シークレットの値は出さない）
```

1 項目ずつ設定する場合は `pvvc config set` を使います。シークレットは標準入力で渡します。

```bash
pvvc config set service.name "My Site"
pvvc config set ga4.credential < service-account.json
printf %s "$VERCEL_TOKEN" | pvvc config set vercel.token
```

> **v1 から移行する場合:** `pvvc config migrate` で、`config.toml` に平文で書かれたシークレットをキーチェーンに移せます。
> 詳しくは [docs/migration-v2.md](docs/migration-v2.md) を参照してください。

### 手動設定: 環境変数 / .env

プロジェクトルートに `.env` を作成するか、環境変数として設定してください。
必要なのは使う field に関係する設定だけです（例: `pv` だけなら GA4 の設定だけで動きます）。

```env
# Vercel
VERCEL_TOKEN=<Vercel API Token>
TEAM_ID=<Vercel Team ID>
PROJECT_ID=<Vercel Project ID>        # 単一プロジェクトの場合
PROJECT_IDS=<id1,id2,id3>             # 複数プロジェクトを集計する場合（カンマ区切り）
VERCEL_PROJECT_URL=<https://vercel.com/your-team/your-project>   # 任意: Slack 通知に Usage・Logs へのリンクを追加

# Google Analytics 4
PROPERTY_ID=<GA4 Property ID>
GOOGLE_ANALYTICS_CREDENTIAL=<Service Account JSON string>

# AI
GEMINI_API_KEY=<Gemini API Key>
CLAUDE_API_KEY=<Claude API Key>

# Slack
SLACK_WEBHOOK_URL=<Incoming Webhook URL>

# site name
TARGET_WEBSITE_NAME=<Website Name>

# site base URL (任意: Slack 通知のGA4ページリンクに使用)
BASE_URL=<https://www.example.com>
```

> **設定の優先度:** 環境変数 / `.env` > OS のキーチェーン > `~/.config/pvvc/config.toml`
>
> CI などキーチェーンの無い環境では、環境変数で渡してください。

設定項目の詳細は [docs/configuration.md](docs/configuration.md) を参照してください。

---

## Usage

### レポートを見る

```bash
pvvc report                                  # 直近7日分
pvvc report --from 2026-11-01 --to 2026-11-30
```

サマリー、日別のメトリクス、Cost per PV のグラフ、サービス別コスト、アクセスランキングを表示します。

### データを取得する（スクリプト・AI エージェント向け）

```bash
pvvc get --fields date,pv,cost_per_pv_jpy    # 必要な列だけ
pvvc get --fields date,top_pages --top-pages 5 --format ndjson
pvvc get --from 2026-11-01 --to 2026-11-30 --format csv > november.csv
```

| field             | 内容                                            | 呼ぶ API          |
| ----------------- | ----------------------------------------------- | ----------------- |
| `date`            | 対象日（YYYY-MM-DD）                            | -                 |
| `pv`              | GA4 の PV 合計                                  | GA4               |
| `cost_usd`        | Vercel の日次コスト（USD）                      | Vercel            |
| `cost_jpy`        | `cost_usd` を当日の USD/JPY で換算              | Vercel + FX       |
| `cost_per_pv_jpy` | `cost_jpy / pv`                                 | GA4 + Vercel + FX |
| `usdjpy`          | USD/JPY レート                                  | FX                |
| `top_pages`       | アクセス上位ページ `[{path, views}]`（既定では出さない） | GA4               |
| `cost_by_service` | サービス別コスト `[{service, cost_usd}]`（既定では出さない） | Vercel            |

`--fields` を省略すると、`top_pages` と `cost_by_service` 以外の field を出力します。
`--format` は `table` / `json` / `ndjson` / `csv` から選べます。
`pvvc get --schema --format json` で、field の型・単位・呼ぶ API を JSON で取得できます。
標準出力が端末なら `table`、パイプやファイルなら `json` が既定です。

```json
{
  "from": "2026-11-27",
  "to": "2026-11-28",
  "fields": ["date", "pv", "cost_per_pv_jpy"],
  "days": [
    { "date": "2026-11-27", "pv": 1287736, "cost_per_pv_jpy": 0.033461 },
    { "date": "2026-11-28", "pv": 792287, "cost_per_pv_jpy": 0.052201 }
  ]
}
```

AI エージェントから使う場合は [skills/pvvc/SKILL.md](skills/pvvc/SKILL.md) も参照してください。

### AI で分析する

```bash
pvvc analyze                                 # Gemini（デフォルト）
pvvc analyze --llm claude
pvvc analyze --prompt ./prompts/weekly.tmpl  # プロンプトの差し替え（ローカルパス / HTTPS URL）
pvvc analyze --format json --fields date,pv,cost_usd
```

`--format json` では、分析結果と元データをまとめて出力します。

```json
{
  "analysis": { "llm": "gemini", "model": "gemini-3-flash-preview", "body": "..." },
  "data": { "from": "...", "to": "...", "fields": [...], "days": [...] }
}
```

### 通知・ファイル出力

`report` / `get` / `analyze` のどれにも付けられます。出力に必要な field は自動で取得されます。

```bash
pvvc report --notify                         # Slack に通知（--notify=slack と同じ）
pvvc analyze --llm claude --notify --quiet
pvvc report --svg                            # ./pvvc_svg/pvvc-<from>_<to>.svg
pvvc report --svg=docs/cost.svg
pvvc report --html=web/index.html
pvvc report --svg=- > chart.svg              # 標準出力に流す
```

| 出力                | 内容                                                                  |
| ------------------- | --------------------------------------------------------------------- |
| `--notify[=slack]`  | Slack に通知（サマリー・コスト内訳・AI 分析・アクセスランキング）     |
| `--svg[=path]`      | 日次コスト（棒）と PV（折れ線）の二軸グラフを SVG で書き出す          |
| `--html[=path]`     | 上記グラフを埋め込んだ HTML を書き出す（既定: `web/index.html`）      |
| `--sink name[=arg]` | どの出力にも使える汎用の書き方（例: `--sink svg=out.svg`）。繰り返し指定できる |

- 値はスペース区切りでは渡せません（`--svg out.svg` ではなく `--svg=out.svg`）。
- `-` を指定すると標準出力に書き出し、ターミナル向けの表示は標準エラー出力に回ります。標準出力を使う出力は 1 つだけです。
- 拡張機能の通知先は `--notify=<name>`、ファイル出力は `--<name>[=path]` で使えます。

---

## Extensions

拡張機能で、通知先・ファイル出力・コマンドを追加できます（gh extension と同じ方式）。

```bash
pvvc extension install 4okimi7uki/pvvc-extensions/echo   # GitHub のリリースからインストール
pvvc extension install ./path/to/pvvc-foo                # ローカルのディレクトリから
pvvc extension list
pvvc extension upgrade --all
pvvc extension remove echo
```

| 種類      | 使い方                    | 説明                                                  |
| --------- | ------------------------- | ----------------------------------------------------- |
| `command` | `pvvc <name> [args...]`   | 独自のサブコマンド                                    |
| `notify`  | `--notify=<name>`         | 通知先。データを JSON で標準入力に受け取る            |
| `file`    | `--<name>[=path]`         | ファイル出力。データを JSON で標準入力に受け取る      |

公式の拡張機能は [4okimi7uki/pvvc-extensions](https://github.com/4okimi7uki/pvvc-extensions) にあります。
自作する場合は [docs/extensions.md](docs/extensions.md) を参照してください。

---

## Commands

| Command                 | Description                                     |
| ----------------------- | ----------------------------------------------- |
| `pvvc init`             | 認証情報をインタラクティブに設定                |
| `pvvc report`           | PV・コストのレポートをターミナルに表示          |
| `pvvc get`              | 日別のメトリクスを JSON / CSV などで出力        |
| `pvvc analyze`          | AI によるトラフィック・コスト分析を実行         |
| `pvvc extension` (`ext`) | 拡張機能のインストール・一覧・更新・削除       |
| `pvvc config`           | 設定の確認・保存・削除・v1 からの移行           |

## Flags

| Flag          | Short | Default  | Description                                                 |
| ------------- | ----- | -------- | ----------------------------------------------------------- |
| `--from`      | -     | 8日前    | 対象期間の開始日 (e.g. `2006-01-02`)                        |
| `--to`        | -     | 昨日     | 対象期間の終了日 (e.g. `2006-01-03`)                        |
| `--top-pages` | -     | `20`     | アクセスランキングの件数                                    |
| `--quiet`     | `-q`  | `false`  | 標準出力への結果出力を抑制（通知・ファイル出力は実行する）  |
| `--fields`    | -     | -        | 出力する field（`get`、`analyze --format json`）            |
| `--format`    | -     | 自動     | `get`: `table`/`json`/`ndjson`/`csv`、`analyze`: `report`/`json` |
| `--llm`       | -     | `gemini` | 使用するLLM (`gemini` / `claude`) (`analyze`のみ)           |
| `--prompt`    | `-p`  | -        | プロンプトテンプレートのパスか HTTPS URL (`analyze`のみ)    |

## Exit codes

| Code | 意味                                                   |
| ---- | ------------------------------------------------------ |
| `0`  | 成功                                                   |
| `1`  | 実行時のエラー（設定の不足、API・ネットワーク・通知の失敗など） |
| `2`  | 使い方の誤り（不明な field・形式・フラグ・出力先など） |

標準エラー出力が端末でないときは、エラーを `{"error":{"code":"...","message":"..."}}` の 1 行の JSON で出力します。

---

<small>2026 Aoki Mizuki – Developed with 🍭 and a sense of fun.</small>
