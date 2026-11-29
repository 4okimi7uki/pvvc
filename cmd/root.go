package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/4okimi7uki/pvvc/internal/config"
	"github.com/4okimi7uki/pvvc/internal/gh"
	"github.com/4okimi7uki/pvvc/internal/ui"
)

var cfg = config.New()
var (
	showVersion bool
	quiet       bool
	raw         bool
)

type rootFlags struct {
	from          time.Time
	to            time.Time
	topPagesLimit int64
	sinks         []string
}

var rootOpts rootFlags

var rootCmd = &cobra.Command{
	Use:          "pvvc",
	SilenceUsage: true,
	Short:        "Analyze Vercel cost against GA4 pageviews",
	Long:         "pvvc fetches GA4 pageviews, Vercel costs, and FX rates to help you report on and analyze the relationship between traffic and hosting cost.",
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		// 同じ日は 1 日だけの期間として受け付ける。
		if rootOpts.from.After(rootOpts.to) {
			return newUsageError(fmt.Errorf("--from must not be after --to"))
		}
		// get --schema はデータを取らないのでシークレットは要らない。
		if cmd.Annotations[needsSecretsAnnotation] != "" && !getOpts.schema {
			loadSecrets()
		}

		return nil
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		if showVersion {
			resolvedVersion := gh.ResolvedVersion()
			fmt.Printf("%s %s\n", resolvedVersion, ui.Accent("(PVVC)"))

			// check latest version
			PrintCheckLatestVersion()
			return nil
		}
		return cmd.Help()
	},
}

func Execute() {
	// 拡張機能を読み込んでから、出力先のフラグや help を組み立てる。
	// 拡張機能の Sink にもフラグ（--notify の候補 / --<name>）を生やすため、この順番は崩せない。
	loadExtensions()
	setupSinkFlags()
	getCmd.Long = getLong()

	err := runPathExtension(os.Args[1:])
	if errors.Is(err, errNoPathExtension) {
		err = rootCmd.Execute()
	}
	if err == nil {
		return
	}

	// 拡張機能が自分で失敗を表示しているので、終了コードだけ引き継ぐ。
	var extErr extensionExitError
	if errors.As(err, &extErr) {
		os.Exit(extErr.code)
	}
	// stderr が端末でなければ呼び出し元はプログラムとみなし、JSON で返す。
	printError(os.Stderr, err, !ui.IsTerminal(os.Stderr))
	os.Exit(exitCode(err))
}

func init() {
	for _, c := range []*cobra.Command{getCmd, reportCmd, analyzeCmd} {
		if c.Annotations == nil {
			c.Annotations = map[string]string{}
		}
		c.Annotations[needsSecretsAnnotation] = "true"
	}

	rootCmd.Flags().BoolVarP(&showVersion, "version", "v", false, "print version information")
	// エラー表示は Execute で一括して行う（JSON 化のため）。
	rootCmd.SilenceErrors = true
	rootCmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return newUsageError(err)
	})
}

func runWith(fn func(ctx context.Context) error) error {
	executeTime := time.Now()

	resolvedVersion := gh.ResolvedVersion()
	ctx := context.Background()
	if !machineOutput {
		ui.FprintLogo(chromeOut(), resolvedVersion, loadedExtensions)
	}

	configWarnings := config.Warnings(cfg)
	if len(configWarnings) > 0 {
		for _, w := range configWarnings {
			ui.Warnf(os.Stderr, "%s", w)
		}
		fmt.Fprintln(os.Stderr)
	}

	err := fn(ctx)
	if err != nil {
		return err
	}

	if !machineOutput {
		elapsed := time.Since(executeTime)
		_, _ = fmt.Fprintf(chromeOut(), "\n%s\n%s %s\n\n", ui.Rule("───"), ui.Muted("Done in"), fmt.Sprintf("%.1fs", elapsed.Seconds()))
	}

	return nil
}

func addCommonFlags(cmd *cobra.Command) {
	cmd.PersistentFlags().BoolVarP(&quiet, "quiet", "q", false, "no print result")
	cmd.PersistentFlags().BoolVar(&raw, "raw", false, "print raw API responses from GA4 and Vercel")
	_ = cmd.PersistentFlags().MarkHidden("raw")
	cmd.PersistentFlags().Int64Var(&rootOpts.topPagesLimit, "top-pages", 20, "access top pages limit")
	sinkCommands = append(sinkCommands, cmd)
	addPeriodFlags(cmd)
}

// addPeriodFlags は対象期間の --from / --to。
func addPeriodFlags(cmd *cobra.Command) {
	// Default: 1 week. Use local calendar date stored as UTC midnight to match
	// bare-date parsing (time.Parse("2006-01-02", ...) always returns UTC midnight).
	now := time.Now()
	yesterday := time.Date(now.Year(), now.Month(), now.Day()-1, 0, 0, 0, 0, time.UTC)
	cmd.PersistentFlags().TimeVar(&rootOpts.from, "from", yesterday.AddDate(0, 0, -6), []string{
		"2006-01-02",
		time.RFC3339,
	}, "start date of the report period (e.g. 2006-01-02)")
	cmd.PersistentFlags().TimeVar(&rootOpts.to, "to", yesterday, []string{
		"2006-01-02",
		time.RFC3339,
	}, "end date of the report period (e.g. 2006-01-03)")
}

func PrintCheckLatestVersion() {
	ctx := context.Background()
	resolvedVersion := gh.ResolvedVersion()
	if msg, err := gh.CheckLatestVersion(ctx, "4okimi7uki", "pvvc", resolvedVersion); err == nil && msg != "" {
		_, _ = fmt.Fprintf(os.Stdout, "%s\n", msg)
		_, _ = fmt.Fprintf(os.Stdout, "%s\n\n", ui.Path("https://github.com/4okimi7uki/pvvc/releases"))
	}
}
