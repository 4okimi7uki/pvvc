package output

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/4okimi7uki/pvvc/pkg/pvvcsdk"
	"github.com/4okimi7uki/pvvc/v2/internal/datasource/ga4"
	"github.com/4okimi7uki/pvvc/v2/internal/metrics"
)

func sample(t *testing.T, names ...string) *metrics.Dataset {
	t.Helper()
	fields, err := metrics.Resolve(names)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC)
	return &metrics.Dataset{
		From:   base,
		To:     base.AddDate(0, 0, 1),
		Fields: fields,
		Days: []metrics.Day{
			{
				Date:     base,
				PV:       decimal.NewFromInt(1197570),
				CostUSD:  decimal.RequireFromString("312.9699"),
				TopPages: []ga4.PagePathRank{{PagePath: "/a,b", Views: 10}},
			},
			{
				Date:    base.AddDate(0, 0, 1),
				PV:      decimal.NewFromInt(1151918),
				CostUSD: decimal.RequireFromString("215.8858"),
			},
		},
	}
}

func TestWriteJSONKeepsFieldOrderAndPrecision(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteDataset(&buf, FormatJSON, sample(t, "pv", "date", "cost_usd")); err != nil {
		t.Fatal(err)
	}
	out := buf.String()

	// --fields で指定した順にキーが並ぶこと
	if i, j := strings.Index(out, `"pv"`), strings.Index(out, `"date": "2026-11-22"`); i < 0 || j < 0 || i > j {
		t.Errorf("キー順が --fields と違う:\n%s", out)
	}
	// decimal が float64 経由で丸まらないこと
	if !strings.Contains(out, `"cost_usd": 312.9699`) {
		t.Errorf("cost_usd の精度が落ちている:\n%s", out)
	}

	var back struct {
		From string           `json:"from"`
		Days []map[string]any `json:"days"`
	}
	if err := json.Unmarshal(buf.Bytes(), &back); err != nil {
		t.Fatalf("JSON として読めない: %v\n%s", err, out)
	}
	if back.From != "2026-11-22" || len(back.Days) != 2 || len(back.Days[0]) != 3 {
		t.Errorf("中身が期待と違う: %+v", back)
	}
}

func TestWriteNDJSON(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteDataset(&buf, FormatNDJSON, sample(t, "date", "pv")); err != nil {
		t.Fatal(err)
	}
	want := `{"date":"2026-11-22","pv":1197570}` + "\n" + `{"date":"2026-11-23","pv":1151918}` + "\n"
	if buf.String() != want {
		t.Errorf("got %q\nwant %q", buf.String(), want)
	}
}

// 配列の列は JSON 文字列でセルに入り、カンマを含んでもクォートされること。
func TestWriteCSVArrayCell(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteDataset(&buf, FormatCSV, sample(t, "date", "top_pages")); err != nil {
		t.Fatal(err)
	}
	want := "date,top_pages\n" +
		`2026-11-22,"[{""path"":""/a,b"",""views"":10}]"` + "\n" +
		"2026-11-23,[]\n"
	if buf.String() != want {
		t.Errorf("got %q\nwant %q", buf.String(), want)
	}
}

func TestParseFormat(t *testing.T) {
	if f, err := ParseFormat("", FormatJSON); err != nil || f != FormatJSON {
		t.Errorf("空なら fallback: got %v, %v", f, err)
	}
	if _, err := ParseFormat("yaml", FormatJSON); err == nil || !strings.Contains(err.Error(), "ndjson") {
		t.Errorf("未知の format で候補つきエラーにならない: %v", err)
	}
}

func TestWriteFieldsJSON(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteFields(&buf, FormatJSON, metrics.All()); err != nil {
		t.Fatal(err)
	}
	var back []metrics.Field
	if err := json.Unmarshal(buf.Bytes(), &back); err != nil {
		t.Fatal(err)
	}
	if len(back) != len(metrics.All()) || back[0].Name != "date" {
		t.Errorf("field 一覧が復元できない: %+v", back)
	}
}

// 配列の列は 1 要素 1 行に展開され、スカラーはその日の先頭行にだけ出ること。
func TestTableRowsExpandsArrays(t *testing.T) {
	ds := sample(t, "date", "pv", "top_pages")
	ds.Days[0].TopPages = []ga4.PagePathRank{{PagePath: "/a", Views: 1200}, {PagePath: "/b", Views: 3}}

	got := tableRows(ds)
	want := [][]string{
		{"date", "pv", "page_path", "page_views"},
		{"2026-11-22", "1,197,570", "/a", "1,200"},
		{"", "", "/b", "3"},
		{"2026-11-23", "1,151,918", "", ""}, // 要素が無い日も 1 行は出す
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// analyze の JSON は analysis と、get と同じ形の data を持つこと。
func TestWriteAnalysis(t *testing.T) {
	var buf bytes.Buffer
	a := Analysis{LLM: "gemini", Model: "gemini-3-flash-preview", Body: "PV は横ばい"}
	if err := WriteAnalysis(&buf, a, sample(t, "date", "pv")); err != nil {
		t.Fatal(err)
	}
	var back struct {
		Analysis Analysis `json:"analysis"`
		Data     struct {
			Fields []string         `json:"fields"`
			Days   []map[string]any `json:"days"`
		} `json:"data"`
	}
	if err := json.Unmarshal(buf.Bytes(), &back); err != nil {
		t.Fatalf("JSON として読めない: %v\n%s", err, buf.String())
	}
	if back.Analysis != a || len(back.Data.Days) != 2 || len(back.Data.Fields) != 2 {
		t.Errorf("中身が期待と違う: %+v", back)
	}
}

// 本体が書いた SinkInput を SDK でそのまま読めること（形式のずれを検出する）。
func TestWriteSinkInputRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	a := &Analysis{LLM: "claude", Model: "m", Body: "b"}
	if err := WriteSinkInput(&buf, pvvcsdk.Protocol, "mail", "ops@example.com", a, sample(t, "date", "cost_usd", "top_pages")); err != nil {
		t.Fatal(err)
	}
	in, err := pvvcsdk.ReadSinkInput(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if in.Sink.Name != "mail" || in.Sink.Arg != "ops@example.com" || in.Analysis == nil || in.Analysis.Model != "m" {
		t.Errorf("sink / analysis が読めない: %+v", in)
	}
	var (
		cost  json.Number
		pages []pvvcsdk.TopPage
	)
	day := in.Data.Days[0]
	if err := day.Decode("cost_usd", &cost); err != nil || cost.String() != "312.9699" {
		t.Errorf("cost_usd = %v, %v", cost, err)
	}
	if err := day.Decode("top_pages", &pages); err != nil || len(pages) != 1 || pages[0].Path != "/a,b" {
		t.Errorf("top_pages = %+v, %v", pages, err)
	}
}
