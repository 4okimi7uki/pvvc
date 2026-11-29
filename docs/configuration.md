# Configuration Reference

設定値の読み込み優先度（高い順）:

1. 環境変数（カレントディレクトリの `.env` を含む）
2. OS のキーチェーン（シークレット）/ `ga4.credential_file` の JSON ファイル（GA4 のサービスアカウント）
3. `~/.config/pvvc/config.toml`

シークレット（`vercel.token`、`ga4.credential`、`ai.gemini_key`、`ai.claude_key`、`slack.webhook_url`）は
OS のキーチェーン（macOS キーチェーン / Windows 資格情報マネージャー / Linux Secret Service）に保存し、`config.toml` には書きません。
GA4 のサービスアカウントの JSON はキーチェーンには大きすぎるので、`~/.config/pvvc/ga4-credential.json`（0600）に置きます。

| コマンド                         | 内容                                                       |
| -------------------------------- | ---------------------------------------------------------- |
| `pvvc init`                      | 対話形式でまとめて設定する                                 |
| `pvvc config status`             | 各項目がどこから読まれているか（シークレットの値は出さない） |
| `pvvc config set <key> [value]`  | 1 項目を保存する。シークレットは標準入力で渡す             |
| `pvvc config unset <key>`        | 1 項目を消す                                               |
| `pvvc config migrate`            | v1 の `config.toml` の平文のシークレットをキーチェーンに移す |

v1 から移行する場合は [migration-v2.md](./migration-v2.md) を参照してください。
CI などキーチェーンの無い環境では、環境変数で渡してください。

「必須」は、その API を使うときに必要という意味です。
pvvc は取得する field に必要な API の設定だけをチェックします（例: `pvvc get --fields date,pv` なら GA4 の設定だけで動きます）。
どの field がどの API を使うかは `pvvc get --schema` で確認できます。

---

## 設定項目一覧

### Vercel

| 環境変数       | config.toml キー     | 必須 | 説明                                                                                                             |
| -------------- | -------------------- | :--: | ---------------------------------------------------------------------------------------------------------------- |
| `VERCEL_TOKEN` | `vercel.token`       |  ✅  | Vercel のアクセストークン                                                                                        |
| `TEAM_ID`      | `vercel.team_id`     |  ⚠️  | チーム ID。未設定の場合は個人アカウントのみ対象                                                                  |
| `PROJECT_ID`   | `vercel.project_id`  |  ⚠️  | 単一プロジェクトの ID。未設定だとコストが $0 になる                                                              |
| `PROJECT_IDS`  | `vercel.project_ids` |  ⚠️  | 複数プロジェクトをまとめて集計する場合はカンマ区切りで指定（例: `prj_aaa,prj_bbb`）。`PROJECT_ID` より優先される |

> `PROJECT_ID` と `PROJECT_IDS` の両方を設定した場合は `PROJECT_IDS` が優先されます。  
> どちらも未設定の場合、Vercel コストは全日 $0 になります。

### GA4

| 環境変数                      | config.toml キー  | 必須 | 説明                                            |
| ----------------------------- | ----------------- | :--: | ----------------------------------------------- |
| `PROPERTY_ID`                 | `ga4.property_id` |  ✅  | GA4 プロパティ ID（数値文字列）                 |
| `GOOGLE_ANALYTICS_CREDENTIAL` | `ga4.credential`  |  ✅  | サービスアカウントの JSON（環境変数では 1 行の文字列） |
| `GOOGLE_ANALYTICS_CREDENTIAL_FILE` | `ga4.credential_file` | - | サービスアカウントの JSON ファイルのパス。`ga4.credential` の代わりに使える |

### AI

| 環境変数         | config.toml キー | 必須 | 説明                                                        |
| ---------------- | ---------------- | :--: | ----------------------------------------------------------- |
| `GEMINI_API_KEY` | `ai.gemini_key`  |  -   | Gemini API キー。`--llm gemini`（デフォルト）時に使用       |
| `CLAUDE_API_KEY` | `ai.claude_key`  |  -   | Claude API キー。`--llm claude` 時に使用                    |

> `--llm` フラグで使用する LLM を切り替えられます（デフォルト: `gemini`）。対応するAPIキーが未設定の場合はエラーになります。

### Slack

| 環境変数             | config.toml キー    | 必須 | 説明                                            |
| -------------------- | ------------------- | :--: | ----------------------------------------------- |
| `SLACK_WEBHOOK_URL`  | `slack.webhook_url` |  -   | Incoming Webhook URL。`--notify`（`--notify=slack`）使用時のみ必要 |
| `VERCEL_PROJECT_URL` | `vercel.project_url`|  -   | Vercel プロジェクトの URL。設定すると Slack 通知にUsage・Logsへのリンクが追加される |

### Service

| 環境変数              | config.toml キー | 必須 | 説明                                                |
| --------------------- | ---------------- | :--: | --------------------------------------------------- |
| `TARGET_WEBSITE_NAME` | `service.name`   |  -   | サービス名。レポートや Slack メッセージに表示される |

---

## config.toml の例

シークレットは書きません（`pvvc config set` / `pvvc init` がキーチェーンに保存します）。

```toml
[vercel]
team_id = "team_xxxxxxxx"
project_ids = "prj_aaa,prj_bbb"   # カンマ区切り。1 つでもよい
project_url = "https://vercel.com/your-team/your-project"  # optional: Slack リンク用

[ga4]
property_id = "123456789"
credential_file = "/Users/you/.config/pvvc/ga4-credential.json"  # `pvvc config set ga4.credential` が書く（手で書くなら ~/ も可）

[service]
name = "Your Site Name"
```

---

## .env の例

```env
VERCEL_TOKEN=your_vercel_token
TEAM_ID=team_xxxxxxxx
PROJECT_ID=prj_xxxxxxxx              # 単一プロジェクトの場合
PROJECT_IDS=prj_aaa,prj_bbb       # 複数プロジェクトをまとめて集計する場合

PROPERTY_ID=123456789
GOOGLE_ANALYTICS_CREDENTIAL={"type":"service_account",...}

GEMINI_API_KEY=AIza...
CLAUDE_API_KEY=sk-ant-...  # Claude を使う場合

SLACK_WEBHOOK_URL=https://hooks.slack.com/services/...

TARGET_WEBSITE_NAME=Your Site Name
VERCEL_PROJECT_URL=https://vercel.com/your-team/your-project  # optional
```

---

## GA4 サービスアカウントの取得

1. [Google Cloud Console](https://console.cloud.google.com/) でプロジェクトを選択
2. 「IAM と管理」→「サービスアカウント」でアカウントを作成
3. 「Google Analytics Data API」を有効化
4. サービスアカウントに **閲覧者** ロールを付与
5. GA4 管理画面でサービスアカウントのメールアドレスをプロパティに追加（「管理」→「プロパティのアクセス管理」）
6. キーを JSON 形式でダウンロードし、pvvc に保存する

```bash
pvvc config set ga4.credential < service-account.json   # ~/.config/pvvc/ga4-credential.json（0600）にコピー
```

環境変数で渡す場合は、ファイルのパスを `GOOGLE_ANALYTICS_CREDENTIAL_FILE` に設定するか、
JSON を 1 行に圧縮して `GOOGLE_ANALYTICS_CREDENTIAL` に設定します。

```bash
# JSON ファイルを1行に圧縮する例
tr -d '\n' < service-account.json
```

> 詳細は [Google Analytics Data API ドキュメント](https://developers.google.com/analytics/devguides/reporting/data/v1/quickstart-client-libraries) を参照してください。

---

## Vercel トークンの取得

1. Vercel ダッシュボード → 「Settings」→「Tokens」
2. 「Create Token」でトークンを発行

> スコープの設定については各自で最新の [Vercel ドキュメント](https://vercel.com/docs/rest-api/authentication) を確認してください。Billing API へのアクセスに必要なスコープは Vercel のプランや仕様変更によって異なる場合があります。

**Team ID / Project ID の確認方法:**

- Team ID: チームの「Settings」→「General」→ `Team ID`
- Project ID: プロジェクトの「Settings」→「General」→ `Project ID`
