package report

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/4okimi7uki/pvvc/internal/decimalfmt"
	"github.com/4okimi7uki/pvvc/internal/metrics"
	"github.com/4okimi7uki/pvvc/internal/ui"
)

const barWidth = 100

func StrLen(s string) int { return len(s) }

func WriteTableFn(w io.Writer, rows [][]string, widthFn func(string) int) {
	writeTable(w, rows, widthFn, false)
}

// writeHeaderTable は 1 行目を見出しとして書く WriteTableFn（大文字 + グレーの下線）。
// 端末向けのレポートだけで使う（Slack には色の制御文字を送らない）。
func writeHeaderTable(w io.Writer, rows [][]string) {
	writeTable(w, rows, StrLen, true)
}

func writeTable(w io.Writer, rows [][]string, widthFn func(string) int, header bool) {
	if header {
		h := make([]string, len(rows[0]))
		for i, cell := range rows[0] {
			h[i] = strings.ToUpper(cell)
		}
		rows = append([][]string{h}, rows[1:]...)
	}
	colWidths := make([]int, len(rows[0]))

	for _, row := range rows {
		for i, cell := range row {
			if widthFn(cell) > colWidths[i] {
				colWidths[i] = widthFn(cell) + 3
			}
		}
	}

	for r, row := range rows {
		_, _ = fmt.Fprint(w, " ")
		for i, cell := range row {
			padding := max(colWidths[i]-widthFn(cell), 0)
			if header && r == 0 {
				_, _ = fmt.Fprintf(w, "%s  ", ui.Header(cell+strings.Repeat(" ", padding)))
				continue
			}
			_, _ = fmt.Fprintf(w, "%s%s  ", cell, strings.Repeat(" ", padding))
		}
		_, _ = fmt.Fprintln(w)
	}
}

func RowsToCells(rows []Row) [][]string {
	cells := make([][]string, len(rows))
	for i, r := range rows {
		cells[i] = []string{r.Label, r.Value}
	}
	return cells
}

func PrintSection(label string) {
	FprintSection(os.Stdout, label)
}

// FprintSection は見出しの出力先を選べる PrintSection。
// SVG を標準出力に流すときに stderr へ逃がすために使う。
func FprintSection(w io.Writer, label string) {
	line := strings.Repeat(ui.MossGray("─"), barWidth-len(label))
	_, _ = fmt.Fprintf(w, "\n%s %s\n", label, line)
}

// FprintSlackSent は Slack 送信完了のセクション。
// slack.Send は送信だけを担うので、表示はここが持つ。
func FprintSlackSent(w io.Writer) {
	FprintSection(w, "Notification")
	_, _ = fmt.Fprintln(w)
	_, _ = fmt.Fprintln(w, " Sent the analysis result to Slack 🔔")
	_, _ = fmt.Fprintln(w)
}

// FprintSVGBuilt はチャート書き出し完了のセクション。
func FprintSVGBuilt(w io.Writer, path string) {
	FprintSection(w, "SVG")
	_, _ = fmt.Fprintln(w)
	_, _ = fmt.Fprintln(w, " Built the traffic-and-cost chart 📊")
	_, _ = fmt.Fprintf(w, " %s %s\n", "::file::", path)
	_, _ = fmt.Fprintln(w)
}

// FprintHTMLBuilt はチャートを埋め込んだ HTML 書き出し完了のセクション。
func FprintHTMLBuilt(w io.Writer, path string) {
	FprintSection(w, "HTML")
	_, _ = fmt.Fprintln(w)
	_, _ = fmt.Fprintln(w, " Built the standalone chart page 🖼️")
	_, _ = fmt.Fprintf(w, " %s %s\n", "::file::", path)
	_, _ = fmt.Fprintln(w)
}

// FprintSomeDayReports は期間ぶんの詳細レポート（Summary / Metrics / グラフ / 内訳 / 上位ページ）を w に書く。
// ds は全 field を取得済みである前提。aiResponse / llm は AI 分析を伴わないときは空。
func FprintSomeDayReports(w io.Writer, ds *metrics.Dataset, aiResponse string, llm string) {
	var (
		start, end, reports         = ds.From, ds.To, ds.Days
		topPagesLimit               = ds.TopPagesLimit
		allPv, allCost, metricsRows = Metrics(reports)
		summaryRows                 = summary(start, end, reports, llm, allPv, allCost)
		costByService               = LatestServiceCosts(reports)
		topPath                     = FormatTopPage(ds.Latest().TopPages)
		endStr                      = end.Format("2006-01-02")
	)

	FprintSection(w, "Summary")
	_, _ = fmt.Fprintln(w)
	WriteTableFn(w, RowsToCells(summaryRows), StrLen)

	FprintSection(w, "Metrics")
	_, _ = fmt.Fprintln(w)
	writeHeaderTable(w, metricsRows)

	FprintSection(w, "Graph of CostJPY/PV")
	_, _ = fmt.Fprintln(w)
	printGraph(w, reports)

	FprintSection(w, fmt.Sprintf("Service Costs on %s", endStr))
	_, _ = fmt.Fprintln(w)
	WriteTableFn(w, RowsToCells(costByService), StrLen)

	FprintSection(w, fmt.Sprintf("Top %d Page Paths on %s", topPagesLimit, endStr))
	_, _ = fmt.Fprintln(w)
	WriteTableFn(w, RowsToCells(topPath), StrLen)

	if aiResponse != "" {
		FprintSection(w, "AI Analytics")
		_, _ = fmt.Fprintln(w)
		_, _ = fmt.Fprintln(w, aiResponse)
	}
}

func printGraph(w io.Writer, reports []metrics.Day) {
	const _maxWidth = 55
	maxWidth := decimal.NewFromInt(int64(_maxWidth))
	var maxCostPerPVJPY, minCostPerPVJPY decimal.Decimal
	initialized := false

	for _, r := range reports {
		if r.PV.IsZero() {
			continue
		}
		c := r.CostPerPVJPY
		if !initialized {
			maxCostPerPVJPY = c
			minCostPerPVJPY = c
			initialized = true
			continue
		}

		if c.GreaterThan(maxCostPerPVJPY) {
			maxCostPerPVJPY = c
		}
		if c.LessThan(minCostPerPVJPY) {
			minCostPerPVJPY = c
		}
	}
	if !initialized || maxCostPerPVJPY.IsZero() {
		_, _ = fmt.Fprintln(w, "no data")
		return
	}

	allSame := maxCostPerPVJPY.Equal(minCostPerPVJPY)

	for _, r := range reports {
		if r.PV.IsZero() {
			_, _ = fmt.Fprintf(w, " %s ▏  %s\n", r.Date.Format("01/02 (Mon)"), ui.MossGray("no data"))
			continue
		}
		var legend string

		c := r.CostPerPVJPY
		barLen := c.Div(maxCostPerPVJPY).Mul(maxWidth).IntPart()
		costPerPVJPYStr := "¥" + decimalfmt.DecimalCommaf(c, 4)

		switch {
		case allSame:
			legend = ui.LightGray(costPerPVJPYStr)
		case c.Equal(maxCostPerPVJPY):
			legend = ui.Red(costPerPVJPYStr)
		case c.Equal(minCostPerPVJPY):
			legend = ui.Blue(costPerPVJPYStr)
		default:
			legend = ui.LightGray(costPerPVJPYStr)
		}

		_, _ = fmt.Fprintf(w, " %s ▏ %s  %s\n", r.Date.Format("01/02 (Mon)"), strings.Repeat("━", int(barLen)), legend)
	}
}
