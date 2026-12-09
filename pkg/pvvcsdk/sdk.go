// Package pvvcsdk は pvvc の拡張機能を書くための SDK。
//
// 拡張機能は `pvvc-<name>` という実行ファイルと、マニフェスト（pvvc-extension.json）の組。
// 種類は 3 つある。
//
//   - command: `pvvc <name> [args...]` でそのまま実行される（gh extension と同じ）。
//     データが必要なら Get で `pvvc get` を呼ぶ。
//   - notify: `pvvc report --notify=<name>` で呼ばれる通知先。
//   - file:   `pvvc report --<name>[=path]` で呼ばれるファイル出力先。
//
// notify / file は、標準入力に SinkInput の JSON を受け取る。
// 標準出力に書いたものは pvvc の完了表示としてそのまま流れる。
// ただし file で引数が "-" のときは、標準出力が成果物そのものになる。
//
// このパッケージは標準ライブラリだけに依存する。
package pvvcsdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// Protocol は pvvc と拡張機能のやり取りの版。互換性の無い変更をしたら上げる。
const Protocol = 1

// ManifestFile はマニフェストのファイル名。
const ManifestFile = "pvvc-extension.json"

// 拡張機能の種類。
const (
	KindCommand = "command"
	KindNotify  = "notify"
	KindFile    = "file"
)

// 拡張機能に渡す環境変数。
const (
	// EnvBin は呼び出し元の pvvc の実行ファイルのパス。Get が使う。
	EnvBin = "PVVC_BIN"
	// EnvVersion は呼び出し元の pvvc のバージョン。
	EnvVersion = "PVVC_VERSION"
	// EnvProtocol は呼び出し元が話す Protocol。
	EnvProtocol = "PVVC_PROTOCOL"
	// EnvExtensionDir はその拡張機能のインストール先。設定やキャッシュを置いてよい。
	EnvExtensionDir = "PVVC_EXTENSION_DIR"
)

// Manifest は pvvc-extension.json の中身。
type Manifest struct {
	// Protocol は拡張機能が話す版。pvvc の Protocol と一致しないと読み込まれない。
	Protocol int `json:"protocol"`
	// Name は拡張機能の名前。`pvvc <name>` / `--notify=<name>` / `--<name>` になる。
	Name string `json:"name"`
	// Kind は KindCommand / KindNotify / KindFile。
	Kind string `json:"kind"`
	// Version は拡張機能のバージョン（例: "0.1.0"）。`pvvc extension list` に出る。
	Version string `json:"version,omitempty"`
	// Description は help に出る 1 行の説明。
	Description string `json:"description"`
	// RequiredFields は notify / file が受け取りたい field（`pvvc get --schema` の名前）。
	RequiredFields []string `json:"required_fields,omitempty"`
	// Executable は実行ファイル名。省略時は "pvvc-<name>"（Windows では ".exe" 付き）。
	Executable string `json:"executable,omitempty"`
	// Hidden なら command を help や補完に出さない（知っている人だけが打てる隠しコマンド）。
	Hidden bool `json:"hidden,omitempty"`
	// Secrets は受け取りたい pvvc のシークレット（例: "slack.webhook_url"）。
	// インストール時に利用者が許可すると、実行時に pvvc の環境変数名（例: SLACK_WEBHOOK_URL）で渡される。
	// 許可していないシークレットの環境変数は、拡張機能には渡らない。
	Secrets []string `json:"secrets,omitempty"`
}

// SinkInput は notify / file の拡張機能が標準入力で受け取る JSON。
type SinkInput struct {
	Protocol int `json:"protocol"`
	Sink     struct {
		Name string `json:"name"`
		// Arg は `--notify=<name>=<arg>` / `--<name>=<arg>` の arg。省略時は空。
		Arg string `json:"arg"`
	} `json:"sink"`
	// Analysis は analyze のときだけ入る。
	Analysis *Analysis `json:"analysis"`
	Data     Dataset   `json:"data"`
}

// Analysis は AI 分析の結果。
type Analysis struct {
	LLM   string `json:"llm"`
	Model string `json:"model"`
	Body  string `json:"body"`
}

// Dataset は `pvvc get --format json` と同じ形のデータ。
type Dataset struct {
	From   string   `json:"from"`
	To     string   `json:"to"`
	Fields []string `json:"fields"`
	Days   []Day    `json:"days"`
}

// Day は 1 日ぶんのレコード。キーは field 名。
// 値は Decode で好きな型に読み出す（数値は精度を保つため json.Number などで受けるとよい）。
type Day map[string]json.RawMessage

// Decode は field の値を v に読み出す。field が無ければ ErrNoField。
func (d Day) Decode(field string, v any) error {
	raw, ok := d[field]
	if !ok {
		return fmt.Errorf("%w: %s", ErrNoField, field)
	}
	return json.Unmarshal(raw, v)
}

// ErrNoField は Day に要求した field が無いこと。
var ErrNoField = errors.New("pvvcsdk: field not in data")

// TopPage は top_pages の要素。
type TopPage struct {
	Path  string `json:"path"`
	Views int64  `json:"views"`
}

// ServiceCost は cost_by_service の要素。
type ServiceCost struct {
	Service string      `json:"service"`
	CostUSD json.Number `json:"cost_usd"`
}

// ReadSinkInput は標準入力などから SinkInput を読む。Protocol が合わなければエラー。
func ReadSinkInput(r io.Reader) (*SinkInput, error) {
	var in SinkInput
	if err := json.NewDecoder(r).Decode(&in); err != nil {
		return nil, fmt.Errorf("pvvcsdk: read sink input: %w", err)
	}
	if in.Protocol != Protocol {
		return nil, fmt.Errorf("pvvcsdk: protocol %d is not supported (want %d)", in.Protocol, Protocol)
	}
	return &in, nil
}

// Get は呼び出し元の pvvc で `pvvc get --format json --fields <fields> [args...]` を実行して結果を返す。
// command の拡張機能がデータを取るときに使う。args には --from / --to などを渡せる。
func Get(ctx context.Context, fields []string, args ...string) (*Dataset, error) {
	bin := os.Getenv(EnvBin)
	if bin == "" {
		return nil, fmt.Errorf("pvvcsdk: %s is not set (run this extension via pvvc)", EnvBin)
	}

	argv := []string{"get", "--format", "json"}
	if len(fields) > 0 {
		argv = append(argv, "--fields", strings.Join(fields, ","))
	}
	argv = append(argv, args...)

	//nolint:gosec // G204: 呼び出し元の pvvc 自身を実行する
	cmd := exec.CommandContext(ctx, bin, argv...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("pvvcsdk: pvvc get: %w", err)
	}

	var ds Dataset
	if err := json.Unmarshal(out, &ds); err != nil {
		return nil, fmt.Errorf("pvvcsdk: decode pvvc get output: %w", err)
	}
	return &ds, nil
}
