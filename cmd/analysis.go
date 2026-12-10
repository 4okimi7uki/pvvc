package cmd

import (
	"context"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/4okimi7uki/pvvc/v2/internal/ai"
	"github.com/4okimi7uki/pvvc/v2/internal/ai/claude"
	"github.com/4okimi7uki/pvvc/v2/internal/ai/gemini"
	"github.com/4okimi7uki/pvvc/v2/internal/app"
	"github.com/4okimi7uki/pvvc/v2/internal/metrics"
	"github.com/4okimi7uki/pvvc/v2/internal/output"
	"github.com/4okimi7uki/pvvc/v2/internal/report"
	"github.com/4okimi7uki/pvvc/v2/internal/sink"
	"github.com/4okimi7uki/pvvc/v2/internal/ui"
)

type analyzeFlags struct {
	promptPath string
	llm        string
	format     string
	fields     []string
}

var analyzeOpts analyzeFlags

// analyze の出力形式。人間向けの詳細レポートか、プログラム向けの JSON。
const (
	analyzeFormatReport = "report"
	analyzeFormatJSON   = "json"
)

var analyzeCmd = &cobra.Command{
	Use:          "analyze",
	SilenceUsage: true,
	Short:        "Analyze traffic and cost with AI",
	Long: `Analyze traffic and hosting cost with AI. This command fetches GA4 pageviews, Vercel costs, and FX rates,
prepares the data, and sends it to an AI model for deeper interpretation and summary.

--format report prints the full report with the AI comment (default on a terminal).
--format json prints {"analysis": {llm, model, body}, "data": {...}} (default otherwise);
"data" has the same shape as "pvvc get --format json", and --fields selects its columns.

--prompt takes a local file path or an HTTPS URL of a Go text/template; the default is the built-in template.

With --notify (Slack), the AI comment is posted as Slack mrkdwn in sections of up to 3,000 characters.
A longer comment is split at line breaks into several sections, up to 10 (about 30,000 characters);
the rest is omitted. Keep the comment short enough to read in Slack.`,
	Example: `  pvvc analyze
  pvvc analyze --llm claude --notify
  pvvc analyze --format json --fields date,pv,cost_usd
  pvvc analyze --prompt ./prompts/weekly.tmpl`,
	RunE: func(cmd *cobra.Command, args []string) error {
		// 指定ミスや設定不足は、ロゴを出す前・API を叩く前に止める。
		format, fields, err := analyzeOutput()
		if err != nil {
			return err
		}
		analyzer, err := newAnalyzer(analyzeOpts.llm)
		if err != nil {
			return err
		}
		sinks, err := parseSinks(cmd)
		if err != nil {
			return err
		}
		machineOutput = format == analyzeFormatJSON

		return runWith(func(ctx context.Context) error {
			// AI のプロンプトと詳細レポートは全 field を使うので、Sink の分を足す必要はない。
			ds, err := app.RunMain(cfg, ctx, rootOpts.from, rootOpts.to, raw, rootOpts.topPagesLimit, nil)
			if err != nil {
				return err
			}

			result, err := app.RunAnalysis(analyzer, ctx, ds)
			if err != nil {
				return err
			}

			if printResult() {
				switch format {
				case analyzeFormatJSON:
					view := *ds
					view.Fields = fields
					if err := output.WriteAnalysis(os.Stdout, output.Analysis{
						LLM:   analyzeOpts.llm,
						Model: result.Model,
						Body:  result.Body,
					}, &view); err != nil {
						return err
					}
				default:
					report.FprintSomeDayReports(os.Stdout, ds, result.Body, analyzeOpts.llm)
				}
			}

			return sink.RunAll(ctx, sinks, sink.Input{
				Dataset:  ds,
				Analysis: sink.Analysis{Body: result.Body, LLM: analyzeOpts.llm, Model: result.Model},
				Stdout:   os.Stdout,
				Status:   chromeOut(),
			})
		})
	},
}

// analyzeOutput は --format と、JSON の data に載せる field。
func analyzeOutput() (string, []metrics.Field, error) {
	format := analyzeOpts.format
	if format == "" {
		format = analyzeFormatJSON
		if ui.IsTerminal(os.Stdout) {
			format = analyzeFormatReport
		}
	}
	switch format {
	case analyzeFormatReport:
		if len(analyzeOpts.fields) > 0 {
			return "", nil, newUsageError(fmt.Errorf("--fields can only be used with --format json"))
		}
		return format, nil, nil
	case analyzeFormatJSON:
		if len(analyzeOpts.fields) == 0 {
			return format, metrics.Defaults(), nil
		}
		fields, err := metrics.Resolve(analyzeOpts.fields)
		if err != nil {
			return "", nil, newUsageError(err)
		}
		return format, fields, nil
	}
	return "", nil, newUsageError(fmt.Errorf("unknown format: %s (available: %s, %s)", format, analyzeFormatReport, analyzeFormatJSON))
}

// newAnalyzer は --llm に対応する Analyzer。キーが無ければ設定ミスとして止める。
func newAnalyzer(llm string) (ai.Analyzer, error) {
	serviceName := cfg.GetString("service.name")
	switch llm {
	case "gemini", "":
		key := cfg.GetString("ai.gemini_key")
		if key == "" {
			return nil, newUsageError(fmt.Errorf("GEMINI_API_KEY is not configured"))
		}
		return gemini.New(key, serviceName, analyzeOpts.promptPath), nil
	case "claude":
		key := cfg.GetString("ai.claude_key")
		if key == "" {
			return nil, newUsageError(fmt.Errorf("CLAUDE_API_KEY is not configured"))
		}
		return claude.New(key, serviceName, analyzeOpts.promptPath), nil
	}
	return nil, newUsageError(fmt.Errorf("unknown LLM: %s (available: gemini, claude)", llm))
}

func init() {
	rootCmd.AddCommand(analyzeCmd)
	analyzeCmd.Flags().StringVarP(&analyzeOpts.promptPath, "prompt", "p", "", "path or HTTPS URL of a custom prompt template")
	analyzeCmd.Flags().StringVar(
		&analyzeOpts.llm,
		"llm",
		"gemini",
		"LLM provider/model to use for AI analysis: gemini, claude",
	)
	analyzeCmd.Flags().StringVar(&analyzeOpts.format, "format", "", "output format: report, json (default: report on a terminal, json otherwise)")
	analyzeCmd.Flags().StringSliceVar(&analyzeOpts.fields, "fields", nil, `fields in "data" for --format json (see "pvvc get --schema")`)
	_ = analyzeCmd.RegisterFlagCompletionFunc("llm", cobra.FixedCompletions([]string{"gemini", "claude"}, cobra.ShellCompDirectiveNoFileComp))
	_ = analyzeCmd.RegisterFlagCompletionFunc("format", cobra.FixedCompletions([]string{analyzeFormatReport, analyzeFormatJSON}, cobra.ShellCompDirectiveNoFileComp))
	_ = analyzeCmd.RegisterFlagCompletionFunc("fields", completeFields)
	addCommonFlags(analyzeCmd)
}
