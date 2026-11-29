package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

// v1 で削除したコマンド。実行されたら代わりのコマンドを案内して exit 2 で止める。
// 古いスクリプトやエージェントが「unknown command」だけを見て迷わないようにするため。
var removedCommands = map[string]string{
	"report": "pvvc get --format report",
}

func init() {
	for name, instead := range removedCommands {
		rootCmd.AddCommand(&cobra.Command{
			Use:                name,
			Hidden:             true,
			DisableFlagParsing: true,
			RunE: func(cmd *cobra.Command, args []string) error {
				return newUsageError(fmt.Errorf("%q was removed in v2; use %q instead (see docs/migration-v2.md)", name, instead))
			},
		})
	}
}
