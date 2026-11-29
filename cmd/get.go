package cmd

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/4okimi7uki/pvvc/internal/app"
	"github.com/4okimi7uki/pvvc/internal/config"
	"github.com/4okimi7uki/pvvc/internal/metrics"
	"github.com/4okimi7uki/pvvc/internal/output"
	"github.com/4okimi7uki/pvvc/internal/sink"
	"github.com/4okimi7uki/pvvc/internal/ui"
)

type getFlags struct {
	fields []string
	format string
}

var getOpts getFlags

var getCmd = &cobra.Command{
	Use:          "get",
	SilenceUsage: true,
	Short:        "Print daily metrics as structured data",
	// Long は init で field 定義から組み立てる（一覧を手書きすると定義とずれるため）。
	Example: `  pvvc get --fields date,pv,cost_per_pv_jpy
  pvvc get --fields date,top_pages --top-pages 5 --format ndjson
  pvvc get --from 2026-11-28 --to 2026-11-28 --fields date,cost_by_service
  pvvc get --from 2026-11-01 --to 2026-11-30 --format csv > november.csv
  pvvc get --format report --sink slack --sink html`,
	RunE: func(cmd *cobra.Command, args []string) error {
		format, err := output.ParseFormat(getOpts.format, defaultFormat())
		if err != nil {
			return newUsageError(err)
		}

		// 表示する field。report は全 field を使う固定の画面なので --fields とは併用できない。
		fields := metrics.Defaults()
		switch {
		case format == output.FormatReport && len(getOpts.fields) > 0:
			return newUsageError(fmt.Errorf("--fields cannot be used with --format report"))
		case format == output.FormatReport:
			fields = metrics.All()
		case len(getOpts.fields) > 0:
			if fields, err = metrics.Resolve(getOpts.fields); err != nil {
				return newUsageError(err)
			}
		}

		sinks, err := parseSinks()
		if err != nil {
			return err
		}
		if stdoutTaken && getOpts.format != "" && !quiet {
			return newUsageError(fmt.Errorf("--format cannot be used while a sink writes to stdout"))
		}

		// 取得するのは表示する field と Sink が必要とする field の和集合。
		fetchFields, err := withSinkFields(fields, sinks)
		if err != nil {
			return err
		}

		// Vercel を使わないなら PROJECT_IDS 等の警告は関係ないので出さない。
		if metrics.SourcesOf(fetchFields)[metrics.SourceVercel] {
			for _, w := range config.Warnings(cfg) {
				_, _ = fmt.Fprintf(os.Stderr, "warning: %s\n", w)
			}
		}

		ctx := context.Background()
		ds, err := app.RunMain(cfg, ctx, rootOpts.from, rootOpts.to, raw, rootOpts.topPagesLimit, fetchFields)
		if err != nil {
			return err
		}

		if printResult() {
			view := *ds
			view.Fields = fields
			if err := output.WriteDataset(os.Stdout, format, &view); err != nil {
				return err
			}
		}

		// get の完了表示は stdout のデータを汚さないよう stderr に出す。
		return sink.RunAll(ctx, sinks, sink.Input{Dataset: ds, Stdout: os.Stdout, Status: os.Stderr})
	},
}

// defaultFormat は --format 省略時の形式。
// 人が端末で見ているならテーブル、パイプやエージェントなら JSON。
func defaultFormat() output.Format {
	if ui.IsTerminal(os.Stdout) {
		return output.FormatTable
	}
	return output.FormatJSON
}

// getLong は get --help の本文。field の一覧を定義から生成する。
func getLong() string {
	var b strings.Builder
	b.WriteString("Fetch only the APIs needed for the requested fields and print one record per day.\n\n")
	b.WriteString("Fields (* = printed when --fields is omitted):\n")
	for _, f := range metrics.All() {
		mark := " "
		if f.Default {
			mark = "*"
		}
		fmt.Fprintf(&b, "  %s %-16s %s\n", mark, f.Name, f.Description)
	}
	b.WriteString("\nRun \"pvvc fields --format json\" for types, units, and the APIs each field needs.\n\n")
	b.WriteString("The default --format is \"table\" when stdout is a terminal and \"json\" otherwise.\n")
	b.WriteString("\"--format report\" prints the full human-readable report (summary, service costs, top pages).\n\n")
	b.WriteString("Sinks (--sink) send the result elsewhere; the fields they need are fetched automatically:\n")
	b.WriteString("  slack           post the report to SLACK_WEBHOOK_URL\n")
	b.WriteString("  svg[=path|-]    write the cost x PV chart as SVG (default: pvvc_svg/pvvc-<from>_<to>.svg)\n")
	b.WriteString("  html[=path|-]   write the chart as a standalone HTML page (default: web/index.html)")
	return b.String()
}

// completeFields は --fields の補完候補。カンマ区切りの途中でも残りの field を出す。
func completeFields(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	var (
		prefix = ""
		used   = map[string]bool{}
	)
	if i := strings.LastIndex(toComplete, ","); i >= 0 {
		prefix = toComplete[:i+1]
		for _, n := range strings.Split(toComplete[:i], ",") {
			used[n] = true
		}
	}
	var out []string
	for _, f := range metrics.All() {
		if !used[f.Name] {
			out = append(out, prefix+f.Name+"\t"+f.Description)
		}
	}
	return out, cobra.ShellCompDirectiveNoSpace
}

func formatNames() []string {
	var out []string
	for _, f := range output.Formats() {
		out = append(out, string(f))
	}
	return out
}

func formatUsage() string {
	return "output format: " + strings.Join(formatNames(), ", ") + " (default: table on a terminal, json otherwise)"
}

func init() {
	getCmd.Long = getLong()
	rootCmd.AddCommand(getCmd)
	getCmd.Flags().StringSliceVar(&getOpts.fields, "fields", nil, `comma-separated fields to print (see "pvvc fields")`)
	getCmd.Flags().StringVar(&getOpts.format, "format", "", formatUsage())
	_ = getCmd.RegisterFlagCompletionFunc("fields", completeFields)
	_ = getCmd.RegisterFlagCompletionFunc("format", cobra.FixedCompletions(formatNames(), cobra.ShellCompDirectiveNoFileComp))
	getCmd.Flags().Int64Var(&rootOpts.topPagesLimit, "top-pages", 20, "number of pages in top_pages")
	getCmd.Flags().BoolVar(&raw, "raw", false, "print raw API responses from GA4 and Vercel to stderr")
	_ = getCmd.Flags().MarkHidden("raw")
	getCmd.Flags().BoolVarP(&quiet, "quiet", "q", false, "do not print the data to stdout (sinks still run)")
	addSinkFlag(getCmd)
	addPeriodFlags(getCmd)
}
