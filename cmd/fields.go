package cmd

import (
	"os"

	"github.com/spf13/cobra"

	"github.com/4okimi7uki/pvvc/internal/metrics"
	"github.com/4okimi7uki/pvvc/internal/output"
)

var fieldsFormat string

var fieldsCmd = &cobra.Command{
	Use:          "fields",
	SilenceUsage: true,
	Short:        "List the fields available to \"pvvc get --fields\"",
	Long:         "List every field with its type, unit, the APIs it needs, and whether it is printed by default.",
	Args:         cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		format, err := output.ParseFormat(fieldsFormat, defaultFormat())
		if err != nil {
			return newUsageError(err)
		}
		return output.WriteFields(os.Stdout, format, metrics.All())
	},
}

func init() {
	rootCmd.AddCommand(fieldsCmd)
	fieldsCmd.Flags().StringVar(&fieldsFormat, "format", "", formatUsage())
}
