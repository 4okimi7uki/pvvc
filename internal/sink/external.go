package sink

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"

	"github.com/spf13/viper"

	"github.com/4okimi7uki/pvvc/pkg/pvvcsdk"
	"github.com/4okimi7uki/pvvc/v2/internal/extension"
	"github.com/4okimi7uki/pvvc/v2/internal/metrics"
	"github.com/4okimi7uki/pvvc/v2/internal/output"
)

// 拡張機能（kind が notify / file）として入れた Sink。
// 実行ファイルを起動し、標準入力に pvvcsdk.SinkInput の JSON を渡す。

// RegisterExtension は拡張機能を Sink として登録する。組み込みと同名ならエラー。
// version は拡張機能に PVVC_VERSION として渡す pvvc のバージョン。
func RegisterExtension(ext extension.Extension, version string) error {
	var kind Kind
	switch ext.Kind {
	case pvvcsdk.KindNotify:
		kind = KindNotify
	case pvvcsdk.KindFile:
		kind = KindFile
	default:
		return fmt.Errorf("sink: extension %q is not a sink (kind %q)", ext.Name, ext.Kind)
	}

	usage := ext.Description
	if usage == "" {
		usage = "extension " + ext.Name
	}
	return register(Spec{
		Name:  ext.Name,
		Kind:  kind,
		Usage: usage + " (extension)",
		New: func(arg string, v *viper.Viper) (Sink, error) {
			secrets := extension.SecretEnv(ext, v.GetString)
			return &externalSink{ext: ext, kind: kind, arg: arg, version: version, secrets: secrets}, nil
		},
	})
}

type externalSink struct {
	ext     extension.Extension
	kind    Kind
	arg     string
	version string
	// secrets は許可済みのシークレットの環境変数（extension.SecretEnv）。
	secrets []string
}

func (s *externalSink) Name() string { return s.ext.Name }

// RequiredFields はマニフェストの required_fields。省略されていればデフォルトの field。
func (s *externalSink) RequiredFields() []string {
	if len(s.ext.RequiredFields) > 0 {
		return s.ext.RequiredFields
	}
	var out []string
	for _, f := range metrics.Defaults() {
		out = append(out, f.Name)
	}
	return out
}

func (s *externalSink) WritesStdout() bool { return s.kind == KindFile && s.arg == pathStdout }

func (s *externalSink) Run(ctx context.Context, in Input) error {
	fields, err := metrics.Resolve(s.RequiredFields())
	if err != nil {
		return err
	}
	view := *in.Dataset
	view.Fields = fields

	var analysis *output.Analysis
	if in.Analysis.Body != "" {
		analysis = &output.Analysis{LLM: in.Analysis.LLM, Model: in.Analysis.Model, Body: in.Analysis.Body}
	}
	var stdin bytes.Buffer
	if err = output.WriteSinkInput(&stdin, pvvcsdk.Protocol, s.ext.Name, s.arg, analysis, &view); err != nil {
		return err
	}

	cmd := extension.Command(ctx, s.ext, s.version, s.secrets)
	cmd.Stdin = &stdin
	cmd.Stdout = in.Status
	if s.WritesStdout() {
		cmd.Stdout = in.Stdout
	}
	cmd.Stderr = os.Stderr

	err = cmd.Run()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return fmt.Errorf("extension exited with status %d", exitErr.ExitCode())
	}
	return err
}
