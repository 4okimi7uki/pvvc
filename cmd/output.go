package cmd

import (
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/4okimi7uki/pvvc/internal/metrics"
	"github.com/4okimi7uki/pvvc/internal/sink"
)

// 取得したデータの出力先の振り分け。get / analyze の両コマンドが共通で使う。
//
// --sink svg=- / html=- のときは標準出力に成果物そのものが流れるので、
// 装飾的な出力はすべて stderr に逃がす必要がある。その判定をここに集約している。

// stdoutTaken は標準出力が Sink の成果物（SVG / HTML）で占有されているか。
// parseSinks で決まる。
var stdoutTaken bool

// chromeOut はロゴや実行時間などの装飾的な出力先。
// 成果物を標準出力に流すときだけ stderr になる。
func chromeOut() io.Writer {
	if stdoutTaken {
		return os.Stderr
	}
	return os.Stdout
}

// printResult はレポート本文を標準出力に出すべきか。
// --sink svg=- / html=- のときは成果物と混ざるので出さない。
func printResult() bool { return !quiet && !stdoutTaken }

// addSinkFlag は --sink。
func addSinkFlag(cmd *cobra.Command) {
	cmd.Flags().StringArrayVar(&rootOpts.sinks, "sink", nil,
		`send the result to an output: slack, svg[=path|-], html[=path|-] (repeatable)`)
	_ = cmd.RegisterFlagCompletionFunc("sink", cobra.FixedCompletions(sink.Names(), cobra.ShellCompDirectiveNoSpace))
}

// parseSinks は --sink を解釈し、標準出力の占有状況を stdoutTaken に反映する。
func parseSinks() ([]sink.Sink, error) {
	sinks, err := sink.Parse(rootOpts.sinks, cfg)
	if err != nil {
		return nil, newUsageError(err)
	}
	stdoutTaken = sink.WritesStdout(sinks)
	return sinks, nil
}

// withSinkFields は fields に sinks が必要とする field を足したもの（取得用）。
func withSinkFields(fields []metrics.Field, sinks []sink.Sink) ([]metrics.Field, error) {
	names := make([]string, 0, len(fields))
	for _, f := range fields {
		names = append(names, f.Name)
	}
	return metrics.Resolve(append(names, sink.RequiredFields(sinks)...))
}
