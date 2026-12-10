package cmd

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/4okimi7uki/pvvc/v2/internal/app"
	"github.com/4okimi7uki/pvvc/v2/internal/config"
	"github.com/4okimi7uki/pvvc/v2/internal/metrics"
	"github.com/4okimi7uki/pvvc/v2/internal/output"
	"github.com/4okimi7uki/pvvc/v2/internal/sink"
	"github.com/4okimi7uki/pvvc/v2/internal/ui"
)

type getFlags struct {
	fields []string
	format string
	schema bool
}

var getOpts getFlags

var getCmd = &cobra.Command{
	Use:          "get",
	SilenceUsage: true,
	Short:        "Print daily metrics as structured data",
	// Long は Execute で field / Sink の定義から組み立てる（一覧を手書きすると定義とずれるため）。
	Example: `  pvvc get --fields date,pv,cost_per_pv_jpy
  pvvc get --fields date,top_pages --top-pages 5 --format ndjson
  pvvc get --from 2026-11-28 --to 2026-11-28 --fields date,cost_by_service
  pvvc get --from 2026-11-01 --to 2026-11-30 --format csv > november.csv
  pvvc get --fields date,pv --html=web/index.html`,
	RunE: func(cmd *cobra.Command, args []string) error {
		format, err := output.ParseFormat(getOpts.format, defaultFormat())
		if err != nil {
			return newUsageError(err)
		}

		// --schema はデータを取らず、使える field の定義（型・単位・使う API）だけを返す。
		if getOpts.schema {
			return output.WriteFields(os.Stdout, format, metrics.All())
		}

		fields := metrics.Defaults()
		if len(getOpts.fields) > 0 {
			if fields, err = metrics.Resolve(getOpts.fields); err != nil {
				return newUsageError(err)
			}
		}

		sinks, err := parseSinks(cmd)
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
	b.WriteString("\nRun \"pvvc get --schema --format json\" for types, units, and the APIs each field needs.\n\n")
	b.WriteString("The default --format is \"table\" when stdout is a terminal and \"json\" otherwise.\n")
	b.WriteString("For the full human-readable report, use \"pvvc report\".\n\n")
	b.WriteString("Outputs (--notify, --svg, --html, or --sink <name>[=arg]); the fields they need are fetched automatically:\n")
	for _, spec := range sink.Specs() {
		flag := "--notify=" + spec.Name
		if spec.Kind == sink.KindFile {
			flag = "--" + spec.Name + "[=path]"
		}
		fmt.Fprintf(&b, "  %-16s %s\n", flag, spec.Usage)
	}
	return strings.TrimRight(b.String(), "\n")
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
	rootCmd.AddCommand(getCmd)
	getCmd.Flags().StringSliceVar(&getOpts.fields, "fields", nil, `comma-separated fields to print (see --schema)`)
	getCmd.Flags().BoolVar(&getOpts.schema, "schema", false, "print the available fields (type, unit, APIs it calls, default) instead of data")
	getCmd.Flags().StringVar(&getOpts.format, "format", "", formatUsage())
	_ = getCmd.RegisterFlagCompletionFunc("fields", completeFields)
	_ = getCmd.RegisterFlagCompletionFunc("format", cobra.FixedCompletions(formatNames(), cobra.ShellCompDirectiveNoFileComp))
	getCmd.Flags().Int64Var(&rootOpts.topPagesLimit, "top-pages", 20, "number of pages in top_pages")
	getCmd.Flags().BoolVar(&raw, "raw", false, "print raw API responses from GA4 and Vercel to stderr")
	_ = getCmd.Flags().MarkHidden("raw")
	getCmd.Flags().BoolVarP(&quiet, "quiet", "q", false, "do not print the data to stdout (sinks still run)")
	sinkCommands = append(sinkCommands, getCmd)
	addPeriodFlags(getCmd)
}
