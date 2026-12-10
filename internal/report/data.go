package report

import (
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/4okimi7uki/pvvc/v2/internal/datasource/ga4"
	"github.com/4okimi7uki/pvvc/v2/internal/decimalfmt"
	"github.com/4okimi7uki/pvvc/v2/internal/metrics"
)

func Metrics(reports []metrics.Day) (decimal.Decimal, decimal.Decimal, [][]string) {
	var (
		allPv       decimal.Decimal
		allCost     decimal.Decimal
		metricsRows [][]string
	)
	metricsRows = append(metricsRows, []string{"Date", "PV", "Cost(USD)", "Cost(JPY)", "Cost/PV(JPY)", "USD/JPY"})
	dash := func(zero bool, s string) string {
		if zero {
			return "-"
		}
		return s
	}
	for _, r := range reports {
		noCost := r.CostUSD.IsZero()
		allPv = allPv.Add(r.PV)
		allCost = allCost.Add(r.CostUSD)

		metricsRows = append(metricsRows, []string{
			r.Date.Format("01/02 (Mon)"),
			decimalfmt.DecimalCommaf(r.PV, 0),
			dash(noCost, decimalfmt.DecimalCommaf(r.CostUSD, 4)),
			dash(noCost, decimalfmt.DecimalCommaf(r.CostJPY, 2)),
			dash(noCost || r.PV.IsZero(), decimalfmt.DecimalCommaf(r.CostPerPVJPY, 4)),
			decimalfmt.DecimalCommaf(r.USDJPY, 2),
		})

	}
	return allPv, allCost, metricsRows
}

func summary(start, end time.Time, reports []metrics.Day, llm string, allPv, allCost decimal.Decimal) []Row {
	var period strings.Builder
	if start.Equal(end) {
		fmt.Fprintf(&period, "%s", start.Format("2006/01/02"))
	} else {
		fmt.Fprintf(&period, "%s → %s", start.Format("2006/01/02"), end.Format("2006/01/02"))
	}
	reportsLen := decimal.NewFromInt(int64(len(reports)))
	var summaryRows []Row
	if llm != "" {
		summaryRows = append(summaryRows, Row{"LLM", llm}, Row{"", ""})
	}
	summaryRows = append(summaryRows, []Row{
		{"Period", period.String()},
		{"PV", ""},
		{" ⋅ total", decimalfmt.DecimalCommaf(allPv, 0)},
		{" ⋅ avg", decimalfmt.DecimalCommaf(allPv.Div(reportsLen), 0)},
		{"Cost Avg", "$" + decimalfmt.DecimalCommaf(allCost.Div(reportsLen), 4)},
	}...)

	return summaryRows
}

// for slack
var weekdaysJa = [...]string{"日", "月", "火", "水", "木", "金", "土"}

func LatestDaySummary(reports []metrics.Day) []Row {
	otherReports := reports[:len(reports)-1]
	latest := reports[len(reports)-1]

	date := Row{"Date", latest.Date.Format("2006/01/02") + fmt.Sprintf(" (%s)", weekdaysJa[latest.Date.Weekday()])}
	// 比較対象の日が無い（1 日だけの期間）ときは平均との比較を出さない。
	if len(otherReports) == 0 {
		return []Row{
			date,
			{"PV", decimalfmt.DecimalCommaf(latest.PV, 0)},
			{"Cost", "$" + decimalfmt.DecimalCommaf(latest.CostUSD, 2)},
		}
	}

	var sumPV decimal.Decimal
	var sumCost decimal.Decimal
	for _, r := range otherReports {
		sumPV = sumPV.Add(r.PV)
		sumCost = sumCost.Add(r.CostUSD)
	}
	otherReportsLen := decimal.NewFromInt(int64(len(otherReports)))
	avgPV := sumPV.Div(otherReportsLen)
	avgCost := sumCost.Div(otherReportsLen)

	changePct := func(v, avg decimal.Decimal) decimal.Decimal {
		if avg.IsZero() {
			return decimal.Zero
		}
		return v.Sub(avg).Div(avg).Mul(decimal.NewFromInt(100))
	}
	pvChangePct := changePct(latest.PV, avgPV)
	costChangePct := changePct(latest.CostUSD, avgCost)

	formatPct := func(pct decimal.Decimal) string {
		if pct.Sign() >= 0 {
			return fmt.Sprintf("+%s%%", decimalfmt.DecimalCommaf(pct, 1))
		}
		return fmt.Sprintf("%s%%", decimalfmt.DecimalCommaf(pct, 1))
	}

	return []Row{
		date,
		{"PV", fmt.Sprintf("%s   ----------   %s 　vs 7d avg", decimalfmt.DecimalCommaf(latest.PV, 0), formatPct(pvChangePct))},
		{"Cost", fmt.Sprintf("$%s   ----------   %s 　vs 7d avg", decimalfmt.DecimalCommaf(latest.CostUSD, 2), formatPct(costChangePct))},
	}
}

func LatestServiceCosts(reports []metrics.Day) []Row {
	var (
		totalCostByService decimal.Decimal
		costByService      []Row
	)
	costByService = append(costByService, Row{"SERVICE NAME", "BILLED COST"})
	for _, cs := range reports[len(reports)-1].CostByService {
		totalCostByService = totalCostByService.Add(cs.EffectiveCost)
		costByService = append(costByService,
			Row{cs.ServiceName, "$" + decimalfmt.DecimalCommaf(cs.EffectiveCost, 4)})
	}
	costByService = append(costByService,
		Row{"---", "---"},
		Row{"TOTAL", "$" + decimalfmt.DecimalCommaf(totalCostByService, 4)},
	)

	return costByService
}

func FormatTopPage(topPages []ga4.PagePathRank) []Row {
	var formattedTopPage []Row
	for _, topPage := range topPages {
		views := decimal.NewFromInt(topPage.Views)
		formattedTopPage = append(formattedTopPage,
			Row{topPage.PagePath, decimalfmt.DecimalCommaf(views, 0)},
		)
	}

	return formattedTopPage
}
