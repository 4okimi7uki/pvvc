package metrics

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/4okimi7uki/pvvc/v2/internal/datasource/ga4"
	"github.com/4okimi7uki/pvvc/v2/internal/datasource/vercel"
)

// Day は 1 日ぶんのレコード。
// 要求されなかった field に対応する値はゼロ値のまま残る。
type Day struct {
	Date          time.Time
	PV            decimal.Decimal
	CostUSD       decimal.Decimal
	CostJPY       decimal.Decimal
	CostPerPVJPY  decimal.Decimal
	USDJPY        decimal.Decimal
	TopPages      []ga4.PagePathRank
	CostByService []vercel.ServiceCost
}

// Dataset は期間ぶんの Day と、取得時に要求された field の組。
// ターミナル・Slack・chart・AI はすべてこの型を入力にする。
type Dataset struct {
	From   time.Time
	To     time.Time
	Fields []Field
	Days   []Day
	// TopPagesLimit は top_pages の取得件数。Slack などの見出しに使う。
	TopPagesLimit int64
}

// Latest は期間の最終日。Days が空ならゼロ値。
func (d *Dataset) Latest() Day {
	if d == nil || len(d.Days) == 0 {
		return Day{}
	}
	return d.Days[len(d.Days)-1]
}
