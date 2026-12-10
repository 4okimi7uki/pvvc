package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/spf13/viper"

	"github.com/4okimi7uki/pvvc/v2/internal/ai"
	"github.com/4okimi7uki/pvvc/v2/internal/datasource/ga4"
	"github.com/4okimi7uki/pvvc/v2/internal/datasource/vercel"
	"github.com/4okimi7uki/pvvc/v2/internal/metrics"
	"github.com/4okimi7uki/pvvc/v2/internal/ui"
)

// RunMain は期間ぶんの Dataset を取得する。
// fields が空なら全 field を取得する。要求された field に不要な API は叩かない。
func RunMain(v *viper.Viper, ctx context.Context, start, end time.Time, raw bool, topPagesLimit int64, fields []metrics.Field) (*metrics.Dataset, error) {
	if len(fields) == 0 {
		fields = metrics.All()
	}

	fetcher := metrics.NewFetcher(v, raw)
	var ds *metrics.Dataset
	err := ui.WithSpinner("Fetching...", func(update func(string), addDone func(string)) error {
		var err error
		ds, err = fetcher.Fetch(ctx, metrics.Request{
			From:          start,
			To:            end,
			Fields:        fields,
			TopPagesLimit: topPagesLimit,
		}, addDone)
		return err
	})
	if err != nil {
		return nil, err
	}

	if raw {
		printRawResponses(fetcher.GA4, fetcher.Vercel)
	}

	return ds, nil
}

// printRawResponses は --raw のデバッグ用ダンプ。
// 標準出力は --svg=- で SVG 本体が流れる経路なので、こちらは stderr に出す。
func printRawResponses(ga4Client *ga4.Client, vercelClient *vercel.Client) {
	if ga4Client != nil {
		for i, page := range ga4Client.RawPages {
			var buf bytes.Buffer
			if err := json.Indent(&buf, page, "", "  "); err == nil {
				fmt.Fprintf(os.Stderr, "\n=== GA4 Raw Response (page %d) ===\n%s\n", i+1, buf.String())
			}
		}
	}
	if vercelClient != nil && len(vercelClient.RawBody) > 0 {
		// Vercelのレスポンスは複数JSONオブジェクトのストリームのため json.Indent は使えない
		fmt.Fprintf(os.Stderr, "\n=== Vercel Raw Response ===\n%s\n", vercelClient.RawBody)
	}
}

func RunAnalysis(analyzer ai.Analyzer, ctx context.Context, ds *metrics.Dataset) (ai.Result, error) {
	var result ai.Result
	err := ui.WithSpinner("Analyzing...", func(update func(string), addDone func(string)) error {
		var err error
		result, err = analyzer.Analyze(ctx, ds, update)
		return err
	})
	if err != nil {
		return ai.Result{}, fmt.Errorf("ai analysis: %w", err)
	}
	return result, nil
}
