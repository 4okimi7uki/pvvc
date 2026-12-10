package metrics

import (
	"context"
	"fmt"
	"time"

	"cloud.google.com/go/auth/credentials"
	"github.com/shopspring/decimal"
	"github.com/spf13/viper"
	"golang.org/x/sync/errgroup"
	analyticsdata "google.golang.org/api/analyticsdata/v1beta"

	"github.com/4okimi7uki/pvvc/v2/internal/config"
	"github.com/4okimi7uki/pvvc/v2/internal/datasource/fx"
	"github.com/4okimi7uki/pvvc/v2/internal/datasource/ga4"
	"github.com/4okimi7uki/pvvc/v2/internal/datasource/vercel"
	"github.com/4okimi7uki/pvvc/v2/internal/ui"
)

// Request は Fetch に渡す取得条件。
type Request struct {
	From          time.Time
	To            time.Time
	Fields        []Field
	TopPagesLimit int64
}

// Fetcher は要求された field に必要な Source だけを並列で取得する。
// 使わなかった API のクライアントは作らないので、認証情報も要求しない。
type Fetcher struct {
	v   *viper.Viper
	Raw bool

	// GA4 / Vercel は Fetch 後に --raw のダンプで参照する。使わなかった Source は nil。
	GA4    *ga4.Client
	Vercel *vercel.Client
}

func NewFetcher(v *viper.Viper, raw bool) *Fetcher {
	return &Fetcher{v: v, Raw: raw}
}

// requirements は Source ごとに必要な設定キー。
var requirements = map[Source][]config.Requirement{
	SourceGA4PV: {
		{Key: "ga4.property_id", Name: "GA4 property ID"},
		{Key: "ga4.credential", Name: "GA4 credential"},
	},
	SourceGA4TopPages: {
		{Key: "ga4.property_id", Name: "GA4 property ID"},
		{Key: "ga4.credential", Name: "GA4 credential"},
	},
	SourceVercel: {
		{Key: "vercel.token", Name: "Vercel token"},
	},
}

func (f *Fetcher) validate(sources map[Source]bool) error {
	var reqs []config.Requirement
	seen := make(map[string]bool)
	// 表示順を安定させるため registry の Source 順に並べる
	for _, s := range []Source{SourceGA4PV, SourceGA4TopPages, SourceVercel, SourceFX} {
		if !sources[s] {
			continue
		}
		for _, r := range requirements[s] {
			if !seen[r.Key] {
				seen[r.Key] = true
				reqs = append(reqs, r)
			}
		}
	}
	return config.Require(f.v, reqs...)
}

func (f *Fetcher) setup(ctx context.Context, sources map[Source]bool) error {
	if sources[SourceGA4PV] || sources[SourceGA4TopPages] {
		creds, err := credentials.NewCredentialsFromJSON(
			credentials.ServiceAccount,
			[]byte(f.v.GetString("ga4.credential")),
			&credentials.DetectOptions{Scopes: []string{analyticsdata.AnalyticsReadonlyScope}},
		)
		if err != nil {
			return fmt.Errorf("load ga4 credentials: %w", err)
		}
		c, err := ga4.New(ctx, f.v.GetString("ga4.property_id"), creds)
		if err != nil {
			return err
		}
		c.Raw = f.Raw
		f.GA4 = c
	}

	if sources[SourceVercel] {
		c, err := vercel.New(f.v.GetString("vercel.token"), f.v.GetString("vercel.team_id"))
		if err != nil {
			return fmt.Errorf("failed to create vercel client: %w", err)
		}
		c.Raw = f.Raw
		f.Vercel = c
	}
	return nil
}

// Fetch は req.Fields に必要な Source だけを取得して Dataset を組み立てる。
// addDone はスピナーに完了行を積むコールバック。
func (f *Fetcher) Fetch(ctx context.Context, req Request, addDone func(string)) (*Dataset, error) {
	sources := SourcesOf(req.Fields)
	if err := f.validate(sources); err != nil {
		return nil, err
	}
	if err := f.setup(ctx, sources); err != nil {
		return nil, err
	}

	var (
		pvs           map[string]decimal.Decimal
		dailyTop      map[string][]ga4.PagePathRank
		totalCosts    map[string]decimal.Decimal
		costByService map[string][]vercel.ServiceCost
		rates         map[string]decimal.Decimal

		startStr = req.From.Format("2006-01-02")
		endStr   = req.To.Format("2006-01-02")
	)

	eg, ctx := errgroup.WithContext(ctx)

	if sources[SourceGA4PV] {
		eg.Go(func() error {
			report, err := f.GA4.FetchDailyPageViews(ctx, startStr, endStr)
			if err != nil {
				addDone(ui.Danger("  ✗ ") + "GA4 PV")
				return err
			}
			pvs = report.TotalPageViewByDay()
			addDone(ui.Success("  ✔ ") + "GA4 PV")
			return nil
		})
	}

	if sources[SourceGA4TopPages] {
		eg.Go(func() error {
			var err error
			dailyTop, err = f.GA4.FetchDailyTopPagePaths(ctx, startStr, endStr, req.TopPagesLimit)
			if err != nil {
				addDone(ui.Danger("  ✗ ") + "GA4 Top page path")
				return err
			}
			addDone(ui.Success("  ✔ ") + "GA4 Top page path")
			return nil
		})
	}

	if sources[SourceVercel] {
		eg.Go(func() error {
			cost, err := f.Vercel.FetchBillingCharges(ctx, req.From, req.To)
			if err != nil {
				addDone(ui.Danger("  ✗ ") + "Vercel")
				return fmt.Errorf("failed to fetch Vercel billing: %w", err)
			}
			projectIDs := config.GetProjectIDs(f.v)
			totalCosts = cost.TotalCostByDay(projectIDs)
			costByService = cost.DailyCostByService(projectIDs)
			addDone(ui.Success("  ✔ ") + "Vercel")
			return nil
		})
	}

	if sources[SourceFX] {
		eg.Go(func() error {
			var err error
			rates, err = fx.FetchUSDToJPY(ctx, req.From, req.To)
			if err != nil {
				addDone(ui.Danger("  ✗ ") + "FX")
				return err
			}
			addDone(ui.Success("  ✔ ") + "FX")
			return nil
		})
	}

	if err := eg.Wait(); err != nil {
		return nil, err
	}

	ds := &Dataset{From: req.From, To: req.To, Fields: req.Fields, TopPagesLimit: req.TopPagesLimit}
	for d := req.From; !d.After(req.To); d = d.AddDate(0, 0, 1) {
		key := d.Format("20060102")
		var (
			pv      = pvs[key]
			cost    = totalCosts[key]
			rate    = rates[key]
			costJPY = cost.Mul(rate)
		)

		var costPerPV decimal.Decimal
		if !pv.IsZero() {
			costPerPV = costJPY.Div(pv)
		}

		ds.Days = append(ds.Days, Day{
			Date:          d,
			PV:            pv,
			CostUSD:       cost,
			CostJPY:       costJPY,
			CostPerPVJPY:  costPerPV,
			USDJPY:        rate,
			TopPages:      dailyTop[d.Format("2006-01-02")],
			CostByService: costByService[key],
		})
	}
	return ds, nil
}
