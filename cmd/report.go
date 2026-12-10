package cmd

import (
	"context"
	"os"

	"github.com/spf13/cobra"

	"github.com/4okimi7uki/pvvc/v2/internal/app"
	"github.com/4okimi7uki/pvvc/v2/internal/report"
	"github.com/4okimi7uki/pvvc/v2/internal/sink"
)

var reportCmd = &cobra.Command{
	Use:          "report",
	SilenceUsage: true,
	Short:        "Print the full traffic-and-cost report",
	Long: `Fetch GA4 pageviews, Vercel costs, and FX rates, then print the full human-readable report
(summary, daily metrics, cost per PV graph, service costs, and top pages).

For structured data (JSON / CSV) for scripts and AI agents, use "pvvc get".`,
	Example: `  pvvc report
  pvvc report --notify --html
  pvvc report --notify=slack --sink svg=docs/cost.svg
  pvvc report --from 2026-11-01 --to 2026-11-30 --svg=docs/cost.svg`,
	RunE: func(cmd *cobra.Command, args []string) error {
		// 設定不足や標準出力の取り合いは、ロゴを出す前・API を叩く前に止める。
		sinks, err := parseSinks(cmd)
		if err != nil {
			return err
		}

		return runWith(func(ctx context.Context) error {
			// 詳細レポートは全 field を使うので、Sink の分を足す必要はない。
			ds, err := app.RunMain(cfg, ctx, rootOpts.from, rootOpts.to, raw, rootOpts.topPagesLimit, nil)
			if err != nil {
				return err
			}

			if printResult() {
				report.FprintSomeDayReports(os.Stdout, ds, "", "")
			}

			return sink.RunAll(ctx, sinks, sink.Input{Dataset: ds, Stdout: os.Stdout, Status: chromeOut()})
		})
	},
}

func init() {
	rootCmd.AddCommand(reportCmd)
	addCommonFlags(reportCmd)
}
