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

	"github.com/4okimi7uki/pvvc/v2/internal/metrics"
)

// Analysis は AI 分析の結果。analyze コマンドのときだけ入る。
type Analysis struct {
	Body  string
	LLM   string
	Model string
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

// Kind は Sink の種類。CLI での指定のしかたが変わる。
type Kind int

const (
	// KindNotify は人に知らせる Sink（slack など）。`--notify=slack,mail` で選ぶ。
	KindNotify Kind = iota
	// KindFile は成果物を書き出す Sink（svg / html）。`--<name>[=path]` のフラグが生える。
	KindFile
)

// Spec は登録する Sink の定義。KindFile の Name はそのままフラグ名にもなる。
type Spec struct {
	Name  string
	Kind  Kind
	Usage string
	New   Factory
}

// Lookup は名前から Sink の定義を引く。
func Lookup(name string) (Spec, bool) {
	spec, ok := registry[name]
	return spec, ok
}

// NamesOf は kind の Sink 名（昇順）。
func NamesOf(kind Kind) []string {
	var out []string
	for _, spec := range Specs() {
		if spec.Kind == kind {
			out = append(out, spec.Name)
		}
	}
	return out
}

var registry = map[string]Spec{}

// Register は Sink を登録する。各実装の init から呼ぶ。
func Register(spec Spec) {
	if err := register(spec); err != nil {
		panic(err)
	}
}

func register(spec Spec) error {
	if _, dup := registry[spec.Name]; dup {
		return fmt.Errorf("sink: %q is already registered", spec.Name)
	}
	registry[spec.Name] = spec
	return nil
}

// Specs は登録済みの Sink 定義（名前の昇順）。
func Specs() []Spec {
	out := make([]Spec, 0, len(registry))
	for _, spec := range registry {
		out = append(out, spec)
	}
	slices.SortFunc(out, func(a, b Spec) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// Names は登録済みの Sink 名（昇順）。
func Names() []string {
	specs := Specs()
	out := make([]string, len(specs))
	for i, spec := range specs {
		out[i] = spec.Name
	}
	return out
}

// Parse は `--sink` の値を Sink にする。
// 返すエラーはすべて指定ミス（未知の名前・設定不足・標準出力の取り合い）。
func Parse(specs []string, v *viper.Viper) ([]Sink, error) {
	var (
		out    []Sink
		stdout string
	)
	for _, raw := range specs {
		name, arg, _ := strings.Cut(raw, "=")
		spec, ok := registry[name]
		if !ok {
			return nil, fmt.Errorf("unknown sink: %s (available: %s)", name, strings.Join(Names(), ", "))
		}
		s, err := spec.New(arg, v)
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
