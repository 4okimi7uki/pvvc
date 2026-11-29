package cmd

import (
	"testing"
)

func withAnalyzeOpts(t *testing.T, format string, fields ...string) {
	t.Helper()
	prev := analyzeOpts
	t.Cleanup(func() { analyzeOpts = prev })
	analyzeOpts.format, analyzeOpts.fields = format, fields
}

func TestAnalyzeOutput(t *testing.T) {
	withAnalyzeOpts(t, "json", "date", "pv")
	format, fields, err := analyzeOutput()
	if err != nil || format != analyzeFormatJSON || len(fields) != 2 {
		t.Errorf("got %q %v %v", format, fields, err)
	}
}

// 指定ミスはどれも exit 2 になること。
func TestAnalyzeOutputUsageErrors(t *testing.T) {
	tests := []struct {
		name   string
		format string
		fields []string
	}{
		{"report に --fields", "report", []string{"pv"}},
		{"未知の field", "json", []string{"nope"}},
		{"未知の format", "csv", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withAnalyzeOpts(t, tt.format, tt.fields...)
			if _, _, err := analyzeOutput(); exitCode(err) != exitUsage {
				t.Errorf("exitCode = %d, want %d (%v)", exitCode(err), exitUsage, err)
			}
		})
	}
}

func TestNewAnalyzerUnknownLLM(t *testing.T) {
	if _, err := newAnalyzer("gpt"); exitCode(err) != exitUsage {
		t.Errorf("未知の LLM が指定ミスにならない: %v", err)
	}
}
