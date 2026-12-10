package sink

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/viper"

	"github.com/4okimi7uki/pvvc/v2/internal/chart"
	"github.com/4okimi7uki/pvvc/v2/internal/report"
)

// --sink svg / --sink html。
//
// arg が空なら既定の場所、"-" なら標準出力、それ以外はそのパスに書く。
// 標準出力に流すときは、呼び出し側が装飾的な出力を stderr に逃がす。

const (
	// pathStdout は標準出力に書き出す指定。
	pathStdout = "-"
	// svgAutoDir は --sink svg にパスを渡さなかったときの出力ディレクトリ。
	// カレントに直接ばら撒くと散らかるのでここにまとめる。
	svgAutoDir = "pvvc_svg"
)

// htmlAutoPath は --sink html にパスを渡さなかったときの出力先。
var htmlAutoPath = filepath.Join("web", "index.html")

func init() {
	Register(Spec{
		Name:  "svg",
		Kind:  KindFile,
		Usage: "write the cost x PV chart as SVG to this path, or - for stdout (default: pvvc_svg/pvvc-<from>_<to>.svg)",
		New: func(arg string, _ *viper.Viper) (Sink, error) {
			return &svgSink{path: arg}, nil
		},
	})
	Register(Spec{
		Name:  "html",
		Kind:  KindFile,
		Usage: "write the chart as a standalone HTML page to this path, or - for stdout (default: web/index.html)",
		New: func(arg string, v *viper.Viper) (Sink, error) {
			return &htmlSink{
				path:   arg,
				title:  v.GetString("service.name"),
				origin: v.GetString("service.url"),
			}, nil
		},
	})
}

type svgSink struct{ path string }

func (s *svgSink) Name() string             { return "svg" }
func (s *svgSink) RequiredFields() []string { return []string{"date", "pv", "cost_usd"} }
func (s *svgSink) WritesStdout() bool       { return s.path == pathStdout }

func (s *svgSink) Run(_ context.Context, in Input) error {
	ds := in.Dataset
	if len(ds.Days) == 0 {
		return fmt.Errorf("no data to plot")
	}

	path := resolveSVGPath(s.path, ds.From, ds.To)
	opt := report.ChartOptions(ds.Days, time.Now())
	if err := writeOut(path, in.Stdout, func(w io.Writer) error {
		return chart.RenderSVG(w, opt)
	}); err != nil {
		return err
	}

	if path != pathStdout {
		report.FprintSVGBuilt(in.Status, path)
	}
	return nil
}

type htmlSink struct {
	path   string
	title  string
	origin string
}

func (s *htmlSink) Name() string { return "html" }
func (s *htmlSink) RequiredFields() []string {
	return []string{"date", "pv", "cost_usd", "top_pages"}
}
func (s *htmlSink) WritesStdout() bool { return s.path == pathStdout }

func (s *htmlSink) Run(_ context.Context, in Input) error {
	ds := in.Dataset
	if len(ds.Days) == 0 {
		return fmt.Errorf("no data to plot")
	}

	path := s.path
	if path == "" {
		path = htmlAutoPath
	}
	if err := writeOut(path, in.Stdout, func(w io.Writer) error {
		return chart.RenderPage(w, report.PageData(ds.Days), chart.PageOptions{
			// 空文字なら chart 側の既定値になる。
			Title:  s.title,
			Origin: s.origin,
			GeneratedAt: time.Now().In(time.FixedZone("JST", 9*60*60)).
				Format("2006-01-02 15:04 JST"),
		})
	}); err != nil {
		return err
	}

	if path != pathStdout {
		report.FprintHTMLBuilt(in.Status, path)
	}
	return nil
}

// resolveSVGPath は --sink svg の出力先。
// 空（パス省略）は svgAutoDir 配下に期間入りの名前で作る。
func resolveSVGPath(p string, from, to time.Time) string {
	if p != "" {
		return p
	}
	name := fmt.Sprintf("pvvc-%s_%s.svg", from.Format("20060102"), to.Format("20060102"))
	return filepath.Join(svgAutoDir, name)
}

// writeOut は render の出力を path に書く。"-" なら stdout。
func writeOut(path string, stdout io.Writer, render func(io.Writer) error) error {
	if path == pathStdout {
		return render(stdout)
	}

	// out/cost.svg のように掘られたパスでも通るようにする。
	// 出力先はユーザーのカレント配下のグラフで、秘匿情報は含まない。
	if dir := filepath.Dir(path); dir != "." {
		//nolint:gosec // G301: public chart output, not sensitive
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}

	//nolint:gosec // G304: フラグで受け取ったパスに書くのが仕様
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	if err := render(f); err != nil {
		return err
	}
	return f.Close()
}
