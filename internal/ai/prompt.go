package ai

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"text/template"
	"time"

	"github.com/shopspring/decimal"

	"github.com/4okimi7uki/pvvc/v2/internal/decimalfmt"
	"github.com/4okimi7uki/pvvc/v2/internal/httpclient"
	"github.com/4okimi7uki/pvvc/v2/internal/metrics"
)

// vercelBillingCutoffUTCHour はVercelの課金データが確定するUTC時刻です。
// ref: https://vercel.com/docs/billing
const vercelBillingCutoffUTCHour = 7

var newsURLList = []string{
	"https://www.pgatour.com/news",
	"https://www.lpga.com/news",
	"https://www.livgolf.com/news",
	"https://www.lpga.or.jp/news/news_and_topics/",
	"https://www.alba.co.jp/tour/category/next/schedule/",
	"https://golf.com/",
	"https://news.golfdigest.co.jp/search/",
	"https://www.alba.co.jp/",
}

func detectAnomaly(reports []metrics.Day) bool {
	if len(reports) < 2 {
		return false
	}
	// 直近2日のコスト比較で1.3倍以上なら異常
	var anomalyCriteria = decimal.NewFromFloat(float64(1.3))
	latest := reports[len(reports)-1]
	prev := reports[len(reports)-2]
	if prev.CostUSD.Sign() == 0 {
		return false
	}
	return latest.CostUSD.Div(prev.CostUSD).GreaterThanOrEqual(anomalyCriteria)
}

const rowFmt = "%-7s  %-12s  %-12s  %-14s  %-12s  %s"
const serviceRowFmt = "%-40s %s"

var weekdaysJa = [...]string{"日", "月", "火", "水", "木", "金", "土"}

func BuildPromptData(ds *metrics.Dataset, serviceName string) PromptData {
	reports := ds.Days
	rows := make([]ReportRow, len(reports))
	var serviceTableRows []ReportRow
	serviceTableHeader := fmt.Sprintf(serviceRowFmt, "SERVICE NAME", "BILLED COST")
	for i, r := range reports {
		date := r.Date.Format("01/02") + fmt.Sprintf("(%s)", weekdaysJa[r.Date.Weekday()])
		pv := decimalfmt.DecimalCommaf(r.PV, 0)
		cost := "$" + decimalfmt.DecimalCommaf(r.CostUSD, 2)
		costJPY := "¥" + decimalfmt.DecimalCommaf(r.CostJPY, 0)
		costPerPV := "¥" + decimalfmt.DecimalCommaf(r.CostPerPVJPY, 4)
		rate := decimalfmt.DecimalCommaf(r.USDJPY, 2)

		rows[i] = ReportRow{
			Line: fmt.Sprintf(rowFmt, date, pv, cost, costJPY, costPerPV, rate),
		}

		serviceTableRows = append(serviceTableRows, ReportRow{Line: "---\n" + date + "\n"})
		serviceTableRows = append(serviceTableRows, ReportRow{Line: serviceTableHeader})
		for _, l := range r.CostByService {
			serviceTableRows = append(serviceTableRows,
				ReportRow{Line: fmt.Sprintf(serviceRowFmt, l.ServiceName, "$"+decimalfmt.DecimalCommaf(l.EffectiveCost, 4))})
		}
		serviceTableRows = append(serviceTableRows, ReportRow{Line: ""})
	}

	return PromptData{
		ServiceName:      serviceName,
		Today:            time.Now().Format("2006年01月02日"),
		TableHeader:      fmt.Sprintf(rowFmt, "日付", "PV", "Cost(USD)", "Cost(JPY)", "Cost/PV", "USD/JPY"),
		Rows:             rows,
		ServiceTableRows: serviceTableRows,
		NewsURLs:         newsURLList,
		IsBeforeCutoff:   time.Now().UTC().Hour() < vercelBillingCutoffUTCHour,
		HasAnomaly:       detectAnomaly(reports),
	}
}

//go:embed "templates/analyze.tmpl"
var defaultPrompt embed.FS

func BuildPrompt(ctx context.Context, tmplPath string, data PromptData) (string, error) {
	var tmplBytes []byte
	var resp *http.Response
	var err error

	switch {
	case strings.HasPrefix(tmplPath, "http://") || strings.HasPrefix(tmplPath, "https://"):

		req, fetchErr := http.NewRequestWithContext(ctx, http.MethodGet, tmplPath, nil)

		//   integrity is protected by GitHub account access controls and PR review.
		if fetchErr != nil {
			return "", fmt.Errorf("failed to fetch template: %w", fetchErr)
		}
		resp, err = httpclient.New().Do(req)
		if err != nil {
			return "", fmt.Errorf("fetch template: %w", err)
		}
		defer func() {
			_ = resp.Body.Close()
		}()
		// 404 などのエラーページをテンプレートとして読み込まないようにする。
		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("fetch template: unexpected status %d from %s", resp.StatusCode, tmplPath)
		}

		tmplBytes, err = io.ReadAll(resp.Body)
	case tmplPath != "":
		//nolint:gosec // G394
		tmplBytes, err = os.ReadFile(tmplPath)
	default:
		tmplBytes, err = defaultPrompt.ReadFile("templates/analyze.tmpl") // fallback
	}
	if err != nil {
		return "", fmt.Errorf("failed to read file: %w", err)
	}

	tmpl, err := template.New("prompt").Parse(string(tmplBytes))
	if err != nil {
		return "", fmt.Errorf("failed to parse template: %w", err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("failed to render template: %w", err)
	}

	return buf.String(), nil
}
