// Package sink は Dataset の出力先（Slack / SVG / HTML など）をまとめる。
//
// 各 Sink は自分が必要とする field を宣言し、呼び出し側はそれを取得対象に足してから Run する。
// 出力先は `--sink name[=arg]` で指定し、ここに登録された名前で引く。
package sink

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/viper"

	"github.com/4okimi7uki/pvvc/internal/metrics"
)

// Analysis は AI 分析の結果。analyze コマンドのときだけ入る。
type Analysis struct {
	Body string
	LLM  string
}

// Input は Sink に渡すもの一式。
type Input struct {
	Dataset  *metrics.Dataset
	Analysis Analysis
	// Stdout は成果物そのものを標準出力に流す Sink（--sink svg=- など）が使う。
	Stdout io.Writer
	// Status は「送信した」「書き出した」など人間向けの完了表示の出力先。
	Status io.Writer
}

type Sink interface {
	Name() string
	// RequiredFields は Run に必要な field 名。
	RequiredFields() []string
	// WritesStdout は成果物を標準出力に書くか。標準出力を使えるのは 1 つの Sink だけ。
	WritesStdout() bool
	Run(ctx context.Context, in Input) error
}

// Factory は `--sink name=arg` の arg（省略時は空）と設定から Sink を作る。
// 設定不足などはここでエラーにして、API を叩く前に止める。
type Factory func(arg string, v *viper.Viper) (Sink, error)

var registry = map[string]Factory{}

// Register は Sink を名前で登録する。各実装の init から呼ぶ。
func Register(name string, f Factory) {
	if _, dup := registry[name]; dup {
		panic("sink: duplicate registration: " + name)
	}
	registry[name] = f
}

// Names は登録済みの Sink 名（昇順）。
func Names() []string {
	out := make([]string, 0, len(registry))
	for n := range registry {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

// Parse は `--sink` の値を Sink にする。
// 返すエラーはすべて指定ミス（未知の名前・設定不足・標準出力の取り合い）。
func Parse(specs []string, v *viper.Viper) ([]Sink, error) {
	var (
		out    []Sink
		stdout string
	)
	for _, spec := range specs {
		name, arg, _ := strings.Cut(spec, "=")
		f, ok := registry[name]
		if !ok {
			return nil, fmt.Errorf("unknown sink: %s (available: %s)", name, strings.Join(Names(), ", "))
		}
		s, err := f(arg, v)
		if err != nil {
			return nil, fmt.Errorf("sink %s: %w", name, err)
		}
		if s.WritesStdout() {
			// 2 つを標準出力に流すと混ざって両方壊れる。
			if stdout != "" {
				return nil, fmt.Errorf("sink %s and %s cannot both write to stdout", stdout, name)
			}
			stdout = name
		}
		out = append(out, s)
	}
	return out, nil
}

// RequiredFields は sinks が必要とする field 名の和集合（出現順）。
func RequiredFields(sinks []Sink) []string {
	var out []string
	for _, s := range sinks {
		for _, f := range s.RequiredFields() {
			if !slices.Contains(out, f) {
				out = append(out, f)
			}
		}
	}
	return out
}

// WritesStdout は sinks のどれかが標準出力を使うか。
func WritesStdout(sinks []Sink) bool {
	return slices.ContainsFunc(sinks, Sink.WritesStdout)
}

// RunAll は sinks を指定順に実行する。最初に失敗したところで止める。
func RunAll(ctx context.Context, sinks []Sink, in Input) error {
	for _, s := range sinks {
		if err := s.Run(ctx, in); err != nil {
			return fmt.Errorf("sink %s: %w", s.Name(), err)
		}
	}
	return nil
}
