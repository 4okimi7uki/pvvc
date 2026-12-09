# Extensions

pvvc の拡張機能の仕組みと作り方を説明します。
使い方は [README](../README.md#extensions) を参照してください。

---

## 仕組み

拡張機能は、`pvvc-<name>` という実行ファイルと、マニフェスト `pvvc-extension.json` の組です。
言語は問いません。Go で書く場合は [`pkg/pvvcsdk`](../pkg/pvvcsdk/sdk.go)（標準ライブラリのみ）が使えます。
SDK は本体とは別のモジュールなので、pvvc 本体の依存を引き込みません。

```bash
go get github.com/4okimi7uki/pvvc/pkg/pvvcsdk@latest
```

| 種類      | 呼ばれ方                                  | 入力                         |
| --------- | ----------------------------------------- | ---------------------------- |
| `command` | `pvvc <name> [args...]`                   | 引数はそのまま渡す           |
| `notify`  | `pvvc report --notify=<name>`             | 標準入力に SinkInput の JSON |
| `file`    | `pvvc report --<name>[=path]`             | 標準入力に SinkInput の JSON |

- `notify` / `file` は `report` / `get` / `analyze` のどれからでも呼ばれます。`--sink <name>[=arg]` でも呼べます。
- 終了コードはそのまま pvvc の終了コードになります（`command`）。`notify` / `file` が 0 以外で終わると pvvc はエラーになります。
- インストールしていなくても、`pvvc-<name>` が PATH にあれば `pvvc <name>` で `command` として実行されます。

### 探す場所

インストール先は次の順で決まります。

1. `$PVVC_EXTENSIONS_DIR`
2. `$XDG_DATA_HOME/pvvc/extensions`
3. `%LOCALAPPDATA%\pvvc\extensions`（Windows）
4. `~/.local/share/pvvc/extensions`

組み込みのコマンド・フラグと同じ名前の拡張機能は、警告を出して読み込みません。

---

## マニフェスト

```json
{
  "protocol": 1,
  "name": "echo",
  "kind": "notify",
  "version": "0.1.0",
  "description": "print a summary of the received data",
  "required_fields": ["date", "pv", "cost_usd"]
}
```

| キー              | 必須 | 説明                                                                           |
| ----------------- | :--: | ------------------------------------------------------------------------------ |
| `protocol`        |  ✅  | pvvc とのやり取りの版。現在は `1`                                              |
| `name`            |  ✅  | 名前。英小文字・数字・`-`。`pvvc <name>` / `--notify=<name>` / `--<name>` になる |
| `kind`            |  ✅  | `command` / `notify` / `file`                                                  |
| `description`     |  ✅  | help に出る 1 行の説明                                                         |
| `version`         |  -   | `pvvc extension list` に出るバージョン                                         |
| `required_fields` |  -   | `notify` / `file` が受け取りたい field（`pvvc get --schema` の名前）                 |
| `executable`      |  -   | 実行ファイル名。省略時は `pvvc-<name>`（Windows では `.exe` 付き）             |
| `hidden`          |  -   | `true` なら `command` を help や補完に出さない                                 |
| `secrets`         |  -   | 受け取りたい pvvc のシークレット（例: `["slack.webhook_url"]`）。[シークレット](#シークレット)を参照 |

---

## 受け渡し

### SinkInput（`notify` / `file` の標準入力）

```json
{
  "protocol": 1,
  "sink": { "name": "echo", "arg": "" },
  "analysis": { "llm": "gemini", "model": "gemini-3-flash-preview", "body": "..." },
  "data": {
    "from": "2026-11-22",
    "to": "2026-11-28",
    "fields": ["date", "pv", "cost_usd"],
    "days": [{ "date": "2026-11-22", "pv": 1197570, "cost_usd": 42.123456 }]
  }
}
```

- `sink.arg` は `--<name>=<arg>` / `--sink <name>=<arg>` の値です。`file` で引数が省略されたときは空文字です。
- `analysis` は `pvvc analyze` のときだけ入ります。それ以外は `null` です。
- `data` は `pvvc get --format json` と同じ形で、`required_fields` の field だけが入ります（省略時は `pvvc get` の既定の field）。
- 標準出力に書いたものは、pvvc の完了表示としてそのまま流れます。`file` で引数が `-` のときは、標準出力が成果物そのものになります。

### 環境変数

| 変数                 | 内容                                                       |
| -------------------- | ---------------------------------------------------------- |
| `PVVC_BIN`           | 呼び出し元の pvvc の実行ファイルのパス                     |
| `PVVC_VERSION`       | 呼び出し元の pvvc のバージョン                             |
| `PVVC_PROTOCOL`      | 呼び出し元が話す protocol                                  |
| `PVVC_EXTENSION_DIR` | その拡張機能のインストール先。設定やキャッシュを置いてよい |

`command` がデータを使うときは、`$PVVC_BIN get --format json --fields ...` を呼びます（SDK の `pvvcsdk.Get`）。

### シークレット

拡張機能には、pvvc のシークレット（`vercel.token`、`ga4.credential`、`ai.gemini_key`、`ai.claude_key`、`slack.webhook_url`）は渡りません。
pvvc を呼んだ環境にある `SLACK_WEBHOOK_URL` などの環境変数も外してから起動します。

使いたいときは、マニフェストの `secrets` に書きます。

```json
{ "protocol": 1, "name": "post", "kind": "command", "description": "post a message to Slack", "secrets": ["slack.webhook_url"] }
```

- インストールするときに、求めているシークレットを警告として表示し、利用者に許可を求めます（`Allow? [y/N]`）。断るとインストールしません。
- 端末でない（エージェントや CI の）ときは聞けないので、内容を確かめたうえで `--allow-secrets` を付けます。付けなければ終了コード 2 で止まります。
- 許可は拡張機能のディレクトリの `install.json` に残ります。同じインストール元からの入れ直しやアップグレードでは聞き直しません。求めるシークレットが増えたときは、増えたぶんだけ聞き直します。
- 実行時は、許可したシークレットを pvvc の環境変数名（`slack.webhook_url` なら `SLACK_WEBHOOK_URL`）で渡します。値はキーチェーンなど、pvvc と同じ順で読みます。
- マニフェストの無い PATH 上の `pvvc-<name>` には、シークレットは渡りません。

拡張機能は利用者の権限で動くので、この仕組みは悪意のある拡張機能を止めるものではありません。
どの拡張機能にどのシークレットを渡すかを、利用者が見て決められるようにするためのものです。信頼できる拡張機能だけを許可してください。

---

## 例（Go）

```go
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/4okimi7uki/pvvc/pkg/pvvcsdk"
)

func main() {
	in, err := pvvcsdk.ReadSinkInput(os.Stdin)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, d := range in.Data.Days {
		var date string
		var pv json.Number
		_ = d.Decode("date", &date)
		_ = d.Decode("pv", &pv)
		fmt.Printf("%s pv=%s\n", date, pv)
	}
}
```

動くサンプルは [`examples/extensions/pvvc-echo`](../examples/extensions/pvvc-echo) にあります。

```bash
go build -o examples/extensions/pvvc-echo/pvvc-echo ./examples/extensions/pvvc-echo
pvvc extension install ./examples/extensions/pvvc-echo
pvvc report --notify=echo
```

---

## 配布する

GitHub のリリースに次のファイルを添付すると、`pvvc extension install` でインストールできます。

| ファイル                                 | 内容                                       |
| ---------------------------------------- | ------------------------------------------ |
| `pvvc-extension.json`                    | マニフェスト                               |
| `pvvc-<name>_<GOOS>_<GOARCH>[.exe]`      | 各プラットフォームの実行ファイル           |
| `checksums.txt`                          | 任意。`sha256sum` の形式。あれば検証する   |

リポジトリの分け方は 2 通りあります。

| 形                       | インストール                              | リリースのタグ   |
| ------------------------ | ----------------------------------------- | ---------------- |
| 拡張機能ごとのリポジトリ | `pvvc extension install owner/repo`       | 最新のリリース   |
| 複数をまとめたリポジトリ | `pvvc extension install owner/repo/<name>` | `<name>/vX.Y.Z` |

- `--pin vX.Y.Z` で版を指定できます。`pvvc extension upgrade` は新しいリリースがあれば入れ替えます。
- 非公開リポジトリやレート制限の回避には `GH_TOKEN` / `GITHUB_TOKEN` を使います。
- まとめたリポジトリのリリースの作り方は [4okimi7uki/pvvc-extensions](https://github.com/4okimi7uki/pvvc-extensions) のワークフローが参考になります。
