# Migrating from v1 to v2

v1 から v2 への移行手順です。人が読んでも、AI エージェントに渡してそのまま作業させても使えるように書いています。

---

## TL;DR

```bash
pvvc config migrate --dry-run   # 何が変わるかを確認
pvvc config migrate             # シークレットを OS のキーチェーンに移す
pvvc config status              # どこから読んでいるかを確認
rm ~/.config/pvvc/config.toml.v1-*.bak   # 問題なければバックアップ（平文のシークレット入り）を消す
```

v1 のコマンドとフラグ（`pvvc report --notify --quiet`、`--svg` / `--html`、`pvvc analyze --llm claude --notify` など）はそのまま動きます。
GitHub Actions のワークフローは、環境変数で設定を渡していれば変更不要です。

---

## 設定

### 何が変わったか

| 項目                    | v1                                          | v2                                                           |
| ----------------------- | ------------------------------------------- | ------------------------------------------------------------ |
| シークレットの保存先    | `config.toml` に平文（権限 0644）           | OS のキーチェーン（macOS キーチェーン / Windows 資格情報マネージャー / Linux Secret Service） |
| GA4 のサービスアカウント | `config.toml` の `ga4.credential` に 1 行の JSON | `~/.config/pvvc/ga4-credential.json`（0600）。`config.toml` には `ga4.credential_file` でパスを書く |
| Vercel のプロジェクト   | `vercel.project_id`（単一）                 | `vercel.project_ids`（カンマ区切り）                         |
| `config.toml` の権限    | 0644                                        | 0600                                                         |
| 読み込み順              | 環境変数 → `.env` → `config.toml`           | 環境変数 / `.env` → キーチェーン / GA4 の JSON ファイル → `config.toml` |

シークレットは `vercel.token`、`ga4.credential`、`ai.gemini_key`、`ai.claude_key`、`slack.webhook_url` です。

`config.toml` に平文のシークレットが残っていても v2 は動きます。そのときは `get` / `report` / `analyze` を実行するたびに警告を出します。

### `pvvc config migrate`

1. `config.toml` を `config.toml.v1-<日時>.bak`（0600）にコピーする
2. 平文のシークレットをキーチェーンに保存し、読み戻して一致を確かめる（GA4 の JSON はファイルに書く）
3. すべて保存できたら、`config.toml` からシークレットを消し、`vercel.project_id` を `vercel.project_ids` に移し、0600 で書き直す

- どれか 1 つでも保存に失敗したら `config.toml` は書き換えず、バックアップも消します。
- 2 回目以降は何もしません（変更が無ければ「Nothing to migrate」）。
- 環境変数と `.env` は変更しません。
- `--format json` で結果を JSON で受け取れます（端末でなければ既定で JSON）。

### キーチェーンが無い環境

GitHub Actions のような CI や、Secret Service の無い Linux では、これまでどおり環境変数（または `.env`）で渡してください。
キーチェーンが無いことでは警告を出しません。`pvvc config migrate` / `pvvc config set` はエラーになり、何も変更しません。

GA4 のサービスアカウントは、JSON の文字列（`GOOGLE_ANALYTICS_CREDENTIAL`）のほかに、ファイルのパス（`GOOGLE_ANALYTICS_CREDENTIAL_FILE`）でも渡せます。

### 個別に設定する

```bash
pvvc config set service.name "My Site"
pvvc config set vercel.token                          # 端末ではエコーせずに入力
printf %s "$VERCEL_TOKEN" | pvvc config set vercel.token
pvvc config set ga4.credential < service-account.json
pvvc config unset slack.webhook_url
```

シークレットは引数では渡せません（シェルの履歴に残るため）。標準入力で渡してください。

---

## コマンド

v1 の使い方はそのまま動きます。v2 で増えたもの・変わったものは次のとおりです。

| v1                                        | v2                                                               |
| ----------------------------------------- | ---------------------------------------------------------------- |
| `pvvc report`（表を読み取る）             | `pvvc get --fields ... --format json`（スクリプトやエージェント向け） |
| -                                         | `pvvc get --schema`（使える field の一覧）                       |
| `pvvc analyze`                            | 変更なし。`--format json` で分析結果と元データを JSON で出力     |
| `--notify`（Slack のみ）                  | `--notify` / `--notify=slack,<拡張機能>`                         |
| `--svg[=path]` / `--html[=path]`          | 変更なし。汎用の書き方として `--sink svg=path` も使える          |
| `--from` と `--to` に同じ日は指定できない | 同じ日を指定できる（1 日だけの期間）                             |
| -                                         | `pvvc extension install / list / upgrade / remove`               |
| -                                         | `pvvc config status / set / unset / migrate`                     |

### 動きが変わったところ

- **端末でないとき**: `pvvc get` は JSON、`pvvc analyze` は `--format json` が既定になります。v1 のように人向けの出力をパイプで受けたいときは、`pvvc report` を使うか、`pvvc analyze --format report` を付けてください。
- **エラー**: 標準エラー出力が端末でないときは、エラーを 1 行の JSON（`{"error":{"code":"usage|runtime","message":"..."}}`）で出します。
- **終了コード**: 使い方の誤り（不明な field・形式・フラグ・出力先）は `2`、それ以外のエラーは `1` です。
- **設定のチェック**: 取得する field に必要な API の設定だけをチェックします（`pvvc get --fields date,pv` なら GA4 の設定だけで動きます）。

---

## GitHub Actions

v1 のワークフロー（`daily-report.yml` / `daily-report-summary.yml`）は、設定を環境変数で渡しているので変更不要です。

```yaml
# v1 のまま動く
- run: pvvc report --notify --quiet --top-pages 15
- run: pvvc report --quiet --from "$from" --html=web/index.html
- run: pvvc analyze --llm "$LLM" --prompt prompt.tmpl --notify --quiet
```

GA4 のサービスアカウントをファイルで渡したい場合は、次のようにも書けます。

```yaml
- run: printf %s "$GA4_KEY" > "$RUNNER_TEMP/ga4.json"
  env:
    GA4_KEY: ${{ secrets.GOOGLE_ANALYTICS_CREDENTIAL }}
- run: pvvc report --notify --quiet
  env:
    GOOGLE_ANALYTICS_CREDENTIAL_FILE: ${{ runner.temp }}/ga4.json
```

---

## AI エージェントに移行を任せる場合

次の手順をそのまま実行させてください。シークレットの値はエージェントに読ませずに移行できます。

1. `pvvc --version` が v2 であることを確認する。
2. `pvvc config migrate --dry-run --format json` を実行し、`changes` の内容を利用者に見せる。
3. 利用者の了承を得てから `pvvc config migrate --format json` を実行する。
   - 終了コードが 0 以外なら、`error.message` を利用者に伝えて止める（`config.toml` は変更されていない）。
4. `pvvc config status --format json` を実行し、`plaintext_secrets` が空で、使うシークレットの `source` が `keychain` / `credential_file` / `env` / `.env` のどれかであることを確かめる。
5. 動作確認として `pvvc get --fields date,pv --format json` を実行する。
6. 結果の `backup` にあるファイルを消してよいか利用者に確認し、了承を得たら消す（平文のシークレットが入っている）。
7. リポジトリにワークフローやスクリプトがあれば、上の「コマンド」の表を見て、端末でない場面で `pvvc analyze` の出力を読んでいる箇所を探す。あれば `--format report` を付けるか、`--format json` の出力を読むように直す。

してはいけないこと:

- `config.toml`、バックアップ、`ga4-credential.json` の中身を読む・表示する
- シークレットをコマンドの引数に書く（`pvvc config set` には標準入力で渡す）
