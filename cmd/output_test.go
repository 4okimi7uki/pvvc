package cmd

import (
	"bytes"
	"os"
	"reflect"
	"testing"

	"github.com/4okimi7uki/pvvc/internal/metrics"
	"github.com/4okimi7uki/pvvc/internal/report"
)

// withSinks は rootOpts.sinks / stdoutTaken を差し替えてテスト後に戻す。
func withSinks(t *testing.T, specs ...string) {
	t.Helper()
	prevSinks, prevTaken := rootOpts.sinks, stdoutTaken
	t.Cleanup(func() { rootOpts.sinks, stdoutTaken = prevSinks, prevTaken })
	rootOpts.sinks = specs
}

// 標準出力を使う Sink があるときだけ、装飾的な出力が stderr に逃げること。
func TestParseSinksRoutesChrome(t *testing.T) {
	tests := []struct {
		specs     []string
		wantTaken bool
	}{
		{nil, false},
		{[]string{"svg=out.svg"}, false},
		{[]string{"svg=-"}, true},
		{[]string{"html=-", "svg=out.svg"}, true},
	}
	for _, tt := range tests {
		t.Run(join(tt.specs), func(t *testing.T) {
			withSinks(t, tt.specs...)
			if _, err := parseSinks(); err != nil {
				t.Fatal(err)
			}
			if stdoutTaken != tt.wantTaken {
				t.Errorf("stdoutTaken = %v, want %v", stdoutTaken, tt.wantTaken)
			}
			wantOut := os.Stdout
			if tt.wantTaken {
				wantOut = os.Stderr
			}
			if got := chromeOut(); got != wantOut {
				t.Errorf("chromeOut() = %v, want %v", got, wantOut)
			}
		})
	}
}

// 2 つの Sink が標準出力を取り合ったら、指定ミスとして exit 2 で止めること。
func TestParseSinksRejectsTwoStdoutSinks(t *testing.T) {
	withSinks(t, "svg=-", "html=-")
	_, err := parseSinks()
	if err == nil {
		t.Fatal("svg=- と html=- の併用がエラーにならない")
	}
	if exitCode(err) != exitUsage {
		t.Errorf("exitCode = %d, want %d", exitCode(err), exitUsage)
	}
}

func TestParseSinksUnknown(t *testing.T) {
	withSinks(t, "teams")
	if _, err := parseSinks(); err == nil || exitCode(err) != exitUsage {
		t.Errorf("未知の Sink が指定ミスにならない: %v", err)
	}
}

func TestPrintResult(t *testing.T) {
	tests := []struct {
		quiet, taken, want bool
	}{
		{false, false, true},
		{true, false, false},
		{false, true, false},
	}
	for _, tt := range tests {
		prevQ, prevT := quiet, stdoutTaken
		quiet, stdoutTaken = tt.quiet, tt.taken
		if got := printResult(); got != tt.want {
			t.Errorf("quiet=%v taken=%v: printResult() = %v, want %v", tt.quiet, tt.taken, got, tt.want)
		}
		quiet, stdoutTaken = prevQ, prevT
	}
}

// Sink が必要とする field が取得対象に足されること（重複はしない）。
func TestWithSinkFields(t *testing.T) {
	withSinks(t, "html=out.html")
	sinks, err := parseSinks()
	if err != nil {
		t.Fatal(err)
	}
	fields, _ := metrics.Resolve([]string{"date", "cost_jpy"})
	got, err := withSinkFields(fields, sinks)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range got {
		names = append(names, f.Name)
	}
	if want := []string{"date", "cost_jpy", "pv", "cost_usd", "top_pages"}; !reflect.DeepEqual(names, want) {
		t.Errorf("got %v, want %v", names, want)
	}
}

// ステータス表示が chromeOut() を通っていること。
// 直接 os.Stdout を掴むコードが戻ってきたらここで落ちる。
func TestDecorationsDoNotTouchStdoutInPipeMode(t *testing.T) {
	withSinks(t)
	stdoutTaken = true

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()

	orig := os.Stdout
	os.Stdout = w
	report.FprintSlackSent(chromeOut())
	os.Stdout = orig
	_ = w.Close()

	var buf bytes.Buffer
	if _, err := buf.ReadFrom(r); err != nil {
		t.Fatal(err)
	}
	if buf.Len() != 0 {
		t.Errorf("標準出力に %d バイト漏れている: %q", buf.Len(), buf.String())
	}
}

func join(ss []string) string {
	if len(ss) == 0 {
		return "none"
	}
	var b bytes.Buffer
	for i, s := range ss {
		if i > 0 {
			b.WriteByte('+')
		}
		b.WriteString(s)
	}
	return b.String()
}
