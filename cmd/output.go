package cmd

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/4okimi7uki/pvvc/v2/internal/metrics"
	"github.com/4okimi7uki/pvvc/v2/internal/sink"
)

// 取得したデータの出力先の振り分け。get / analyze の両コマンドが共通で使う。
//
// --sink svg=- / html=- のときは標準出力に成果物そのものが流れるので、
// 装飾的な出力はすべて stderr に逃がす必要がある。その判定をここに集約している。

// stdoutTaken は標準出力が Sink の成果物（SVG / HTML）で占有されているか。
// parseSinks で決まる。
var stdoutTaken bool

// machineOutput は標準出力にプログラム向けのデータ（JSON）を出すか。
// このときはロゴや実行時間を出さず、完了表示は stderr に出す。
var machineOutput bool

// chromeOut はロゴや実行時間などの装飾的な出力先。
// 成果物やデータを標準出力に流すときは stderr になる。
func chromeOut() io.Writer {
	if stdoutTaken || machineOutput {
		return os.Stderr
	}
	return os.Stdout
}

// printResult はレポート本文を標準出力に出すべきか。
// --sink svg=- / html=- のときは成果物と混ざるので出さない。
func printResult() bool { return !quiet && !stdoutTaken }

// sinkFlagAnnotation はファイルの Sink のために作ったフラグに付ける目印。
// --from など、名前が同じでも別物のフラグを Sink と取り違えないために使う。
const sinkFlagAnnotation = "pvvc_sink"

// fileFlagNoValue は --svg のように値なしで渡されたときに入る歩哨値。
// pflag の NoOptDefVal に設定しているので、パスとしては扱わない。
const fileFlagNoValue = "auto"

// defaultNotify は値なしの --notify の通知先（v1 の --notify と同じ意味）。
const defaultNotify = "slack"

// sinkCommands は出力先のフラグを持つコマンド。フラグは Execute で拡張機能を読み込んでから付ける。
var sinkCommands []*cobra.Command

func setupSinkFlags() {
	for _, cmd := range sinkCommands {
		addSinkFlags(cmd)
	}
}

// addSinkFlags は出力先のフラグ。
//
//   - --notify[=slack,mail]: 通知の Sink（値なしなら slack）
//   - --svg[=path] / --html[=path]: ファイルの Sink。登録内容から自動で生える
//   - --sink name[=arg]: すべての Sink を指定できる汎用の書き方（スクリプト・エージェント向け）
func addSinkFlags(cmd *cobra.Command) {
	notify := sink.NamesOf(sink.KindNotify)
	cmd.Flags().StringSlice("notify", nil,
		"send a notification: "+strings.Join(notify, ", ")+" (comma-separated; --notify alone means "+defaultNotify+"; use = for a value, e.g. --notify="+strings.Join(notify, ",")+")")
	cmd.Flags().Lookup("notify").NoOptDefVal = defaultNotify
	_ = cmd.RegisterFlagCompletionFunc("notify", cobra.FixedCompletions(notify, cobra.ShellCompDirectiveNoSpace))

	for _, spec := range sink.Specs() {
		if spec.Kind != sink.KindFile {
			continue
		}
		// 拡張機能の名前が既存のフラグ（--from など）とぶつかったら、--sink でだけ使えるようにする。
		// --from / --quiet などは PersistentFlags にあり、cmd.Flags() からは実行するまで見えない。
		if flagTaken(cmd, spec.Name) {
			warnFlagConflict(spec.Name)
			continue
		}
		cmd.Flags().String(spec.Name, "", spec.Usage)
		f := cmd.Flags().Lookup(spec.Name)
		f.NoOptDefVal = fileFlagNoValue
		f.Annotations = map[string][]string{sinkFlagAnnotation: {spec.Name}}
	}

	cmd.Flags().StringArrayVar(&rootOpts.sinks, "sink", nil,
		`send the result to any output: `+strings.Join(sink.Names(), ", ")+` (repeatable, e.g. --sink svg=out.svg)`)
	_ = cmd.RegisterFlagCompletionFunc("sink", cobra.FixedCompletions(sink.Names(), cobra.ShellCompDirectiveNoSpace))

	// 出力先のコマンドは位置引数を取らない。--notify slack のように = を忘れると
	// 値が位置引数に流れるので、それだけは分かるように案内する。
	cmd.Args = func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return nil
		}
		if f := cmd.Flags().Lookup("notify"); f != nil && f.Changed {
			return newUsageError(fmt.Errorf("unexpected argument %q: pass notification targets with =, e.g. --notify=%s", args[0], args[0]))
		}
		return newUsageError(fmt.Errorf("unexpected argument %q", args[0]))
	}
}

// warnedConflicts は警告済みの名前（コマンドの数だけ同じ警告を出さないため）。
var warnedConflicts = map[string]bool{}

func warnFlagConflict(name string) {
	if warnedConflicts[name] {
		return
	}
	warnedConflicts[name] = true
	_, _ = fmt.Fprintf(os.Stderr, "warning: extension %q has the same name as the built-in --%s flag; use --sink %s instead\n", name, name, name)
}

// flagTaken は cmd にすでに name のフラグがあるか（自分の PersistentFlags と、親から継承するものも含む）。
func flagTaken(cmd *cobra.Command, name string) bool {
	return cmd.Flags().Lookup(name) != nil ||
		cmd.PersistentFlags().Lookup(name) != nil ||
		cmd.InheritedFlags().Lookup(name) != nil ||
		name == "help"
}

// sinkSpecs は --sink / --notify / ファイルのフラグを `name[=arg]` の並びにまとめる。
func sinkSpecs(cmd *cobra.Command) ([]string, error) {
	specs := append([]string(nil), rootOpts.sinks...)
	flags := cmd.Flags()

	if f := flags.Lookup("notify"); f != nil && f.Changed {
		targets, _ := flags.GetStringSlice("notify")
		for _, t := range targets {
			name, _, _ := strings.Cut(t, "=")
			if spec, ok := sink.Lookup(name); ok && spec.Kind != sink.KindNotify {
				return nil, fmt.Errorf("%s is not a notification target; use --%s instead", name, name)
			}
			specs = append(specs, t)
		}
	}

	for _, spec := range sink.Specs() {
		if spec.Kind != sink.KindFile {
			continue
		}
		// 目印の無いフラグは、名前が同じだけの別物（--from など）。
		f := flags.Lookup(spec.Name)
		if f == nil || !f.Changed || f.Annotations[sinkFlagAnnotation] == nil {
			continue
		}
		if v, _ := flags.GetString(spec.Name); v == fileFlagNoValue {
			specs = append(specs, spec.Name)
		} else {
			specs = append(specs, spec.Name+"="+v)
		}
	}
	return specs, nil
}

// parseSinks は出力先のフラグを解釈し、標準出力の占有状況を stdoutTaken に反映する。
func parseSinks(cmd *cobra.Command) ([]sink.Sink, error) {
	specs, err := sinkSpecs(cmd)
	if err != nil {
		return nil, newUsageError(err)
	}
	sinks, err := sink.Parse(specs, cfg)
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
