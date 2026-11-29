package cmd

import (
	"context"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/4okimi7uki/pvvc/internal/ai"
	"github.com/4okimi7uki/pvvc/internal/ai/claude"
	"github.com/4okimi7uki/pvvc/internal/ai/gemini"
	"github.com/4okimi7uki/pvvc/internal/app"
	"github.com/4okimi7uki/pvvc/internal/report"
	"github.com/4okimi7uki/pvvc/internal/sink"
)

type analyzeFlags struct {
	promptPath string
	llm        string
}

var analyzeOpts analyzeFlags

var analyzeCmd = &cobra.Command{
	Use:          "analyze",
	SilenceUsage: true,
	Short:        "Analyze traffic and cost with AI",
	Long:         "Analyze traffic and hosting cost with AI. This command fetches GA4 pageviews, Vercel costs, and FX rates, prepares the data, and sends it to an AI model for deeper interpretation and summary.",
	RunE: func(cmd *cobra.Command, args []string) error {
		// 設定不足や標準出力の取り合いは、ロゴを出す前・API を叩く前に止める。
		sinks, err := parseSinks(cmd)
		if err != nil {
			return err
		}

		return runWith(func(ctx context.Context) error {
			serviceName := cfg.GetString("service.name")

			// AI のプロンプトと詳細レポートは全 field を使うので、Sink の分を足す必要はない。
			ds, err := app.RunMain(cfg, ctx, rootOpts.from, rootOpts.to, raw, rootOpts.topPagesLimit, nil)
			if err != nil {
				return err
			}

			// ai analyze
			var analyzer ai.Analyzer
			switch analyzeOpts.llm {
			case "gemini", "":
				if key := cfg.GetString("ai.gemini_key"); key != "" {
					analyzer = gemini.New(key, serviceName, analyzeOpts.promptPath)
				} else {
					return fmt.Errorf("no AI key configured")
				}
			case "claude":
				if key := cfg.GetString("ai.claude_key"); key != "" {
					analyzer = claude.New(key, serviceName, analyzeOpts.promptPath)
				} else {
					return fmt.Errorf("no AI key configured")
				}
			default:
				return newUsageError(fmt.Errorf("unknown LLM: %s", analyzeOpts.llm))
			}

			analysisResult, err := app.RunAnalysis(analyzer, ctx, ds.Days)
			if err != nil {
				return err
			}

			if printResult() {
				report.FprintSomeDayReports(os.Stdout, ds, analysisResult, analyzeOpts.llm)
			}

			return sink.RunAll(ctx, sinks, sink.Input{
				Dataset:  ds,
				Analysis: sink.Analysis{Body: analysisResult, LLM: analyzeOpts.llm},
				Stdout:   os.Stdout,
				Status:   chromeOut(),
			})
		})
	},
}

func init() {
	rootCmd.AddCommand(analyzeCmd)
	analyzeCmd.Flags().StringVarP(&analyzeOpts.promptPath, "prompt", "p", "", "path to a custom prompt template file")
	analyzeCmd.Flags().StringVar(
		&analyzeOpts.llm,
		"llm",
		"gemini",
		"LLM provider/model to use for AI analysis: gemini, claude",
	)
	addCommonFlags(analyzeCmd)
}
