package sink

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/spf13/viper"

	"github.com/4okimi7uki/pvvc/v2/internal/metrics"
)

// sampleDataset は n 日分のダミーデータ。API は叩かない。
func sampleDataset(n int) *metrics.Dataset {
	base := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	ds := &metrics.Dataset{From: base, To: base.AddDate(0, 0, n-1)}
	for i := range n {
		ds.Days = append(ds.Days, metrics.Day{
			Date:    base.AddDate(0, 0, i),
			PV:      decimal.NewFromInt(int64(700_000 + i*10_000)),
			CostUSD: decimal.NewFromFloat(120 + float64(i)*3.5),
		})
	}
	return ds
}

func input(ds *metrics.Dataset, stdout io.Writer) Input {
	return Input{Dataset: ds, Stdout: stdout, Status: io.Discard}
}

func mustParse(t *testing.T, spec string) Sink {
	t.Helper()
	sinks, err := Parse([]string{spec}, viper.New())
	if err != nil {
		t.Fatal(err)
	}
	return sinks[0]
}

func TestResolveSVGPath(t *testing.T) {
	var (
		from = time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
		to   = time.Date(2026, 7, 26, 0, 0, 0, 0, time.UTC)
	)
	tests := []struct {
		name, in, want string
	}{
		{"パス省略", "", "pvvc_svg/pvvc-20260501_20260726.svg"},
		{"パス指定", "docs/cost.svg", "docs/cost.svg"},
		{"標準出力", "-", "-"},
		{"絶対パス", "/tmp/a.svg", "/tmp/a.svg"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveSVGPath(tt.in, from, to); got != tt.want {
				t.Errorf("resolveSVGPath(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestChartSinksErrorOnEmptyData(t *testing.T) {
	for _, spec := range []string{"svg=-", "html=-"} {
		if err := mustParse(t, spec).Run(context.Background(), input(&metrics.Dataset{}, io.Discard)); err == nil {
			t.Errorf("%s: データが無いときはエラーを期待したが nil", spec)
		}
	}
}

// --sink svg（パス省略）はカレントではなく pvvc_svg/ 配下に書くこと。
func TestSVGAutoUsesOutputDir(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := mustParse(t, "svg").Run(context.Background(), input(sampleDataset(7), io.Discard)); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(svgAutoDir, "pvvc-20260501_20260507.svg")
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("%s が無い: %v", want, err)
	}
}

// 存在しないディレクトリを含むパスでも掘って書けること。
func TestSVGCreatesNestedDir(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out", "charts", "cost.svg")
	if err := mustParse(t, "svg="+path).Run(context.Background(), input(sampleDataset(7), io.Discard)); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("出力ファイルが読めない: %v", err)
	}
	if !bytes.HasPrefix(b, []byte("<svg")) || !bytes.Contains(b, []byte("<polyline")) {
		t.Errorf("SVG になっていない: %.40s", b)
	}
}

// svg=- は Input.Stdout に SVG 本体だけを書き、完了表示は出さないこと。
func TestSVGToStdout(t *testing.T) {
	var out, status bytes.Buffer
	in := input(sampleDataset(3), &out)
	in.Status = &status
	if err := mustParse(t, "svg=-").Run(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(out.Bytes(), []byte("<svg")) {
		t.Errorf("stdout が SVG で始まらない: %.40s", out.Bytes())
	}
	if status.Len() != 0 {
		t.Errorf("標準出力に流すときは完了表示を出さない: %q", status.String())
	}
}

// 元データが __PVVC_DATA__ に JSON で埋まった HTML を書けていること。
func TestHTMLEmbedsJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out", "chart.html")
	if err := mustParse(t, "html="+path).Run(context.Background(), input(sampleDataset(7), io.Discard)); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("出力ファイルが読めない: %v", err)
	}
	if !bytes.HasPrefix(b, []byte("<!doctype html>")) {
		t.Errorf("HTML になっていない: %.40s", b)
	}
	if !bytes.Contains(b, []byte(`<script id="__PVVC_DATA__" type="application/json">`)) {
		t.Error("__PVVC_DATA__ の JSON が埋め込まれていない")
	}
	if !bytes.Contains(b, []byte(`"days":`)) || !bytes.Contains(b, []byte(`"range":`)) {
		t.Error("JSON の中身が想定と違う")
	}
}

// Slack は Webhook が無ければ API を叩く前（Parse の時点）で止まること。
func TestSlackRequiresWebhook(t *testing.T) {
	if _, err := Parse([]string{"slack"}, viper.New()); err == nil {
		t.Error("Webhook 未設定なのに slack を作れてしまう")
	}
	v := viper.New()
	v.Set("slack.webhook_url", "https://hooks.slack.invalid/x")
	if _, err := Parse([]string{"slack"}, v); err != nil {
		t.Errorf("Webhook があるのにエラー: %v", err)
	}
}
