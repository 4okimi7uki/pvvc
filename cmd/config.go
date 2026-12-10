package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/4okimi7uki/pvvc/v2/internal/config"
	"github.com/4okimi7uki/pvvc/v2/internal/ui"
)

// needsSecretsAnnotation を付けたコマンドは、実行前にキーチェーンからシークレットを読む。
// help・補完・fields などで毎回キーチェーンを叩かないため、必要なコマンドだけに付ける。
const needsSecretsAnnotation = "pvvc_needs_secrets" //nolint:gosec // G101: アノテーションの名前

var loadSecretsOnce sync.Once

func loadSecrets() {
	loadSecretsOnce.Do(func() {
		for _, w := range config.LoadSecrets(cfg) {
			_, _ = fmt.Fprintf(os.Stderr, "warning: %s\n", w)
		}
	})
}

var configCmd = &cobra.Command{
	Use:   "config",
	Short: "Manage pvvc configuration and secrets",
	Long: `Show, set, and migrate pvvc settings.

Settings are read in this order (first one wins):
  1. environment variables (and .env in the current directory)
  2. the OS keychain for secrets; a 0600 JSON file for the GA4 credential
  3. ~/.config/pvvc/config.toml

Secrets (` + strings.Join(secretKeyNames(), ", ") + `) are stored in the OS keychain
(macOS Keychain, Windows Credential Manager, or Secret Service on Linux), not in config.toml.`,
}

var configStatusFormat string

var configStatusCmd = &cobra.Command{
	Use:          "status",
	SilenceUsage: true,
	Short:        "Show where each setting is read from (secret values are hidden)",
	Args:         cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		json, err := jsonFormat(configStatusFormat)
		if err != nil {
			return err
		}
		r, err := config.NewResolver()
		if err != nil {
			return err
		}

		type entry struct {
			Key    string `json:"key"`
			Env    string `json:"env"`
			Secret bool   `json:"secret"`
			Set    bool   `json:"set"`
			Source string `json:"source,omitempty"`
			Value  string `json:"value,omitempty"`
			Error  string `json:"error,omitempty"`
		}
		var entries []entry
		for _, k := range config.Keys {
			v := r.Resolve(k)
			e := entry{Key: k.Name, Env: k.Env, Secret: k.Secret(), Set: v.Value != "", Source: string(v.Source)}
			if !k.Secret() {
				e.Value = v.Value
			}
			if v.Err != nil && !errors.Is(v.Err, config.ErrKeyringUnavailable) {
				e.Error = v.Err.Error()
			}
			entries = append(entries, e)
		}

		if json {
			return writeJSON(os.Stdout, map[string]any{
				"config_file":       r.File.Path,
				"keys":              entries,
				"plaintext_secrets": nonNil(r.PlaintextSecrets()),
			})
		}

		rows := [][]string{{"KEY", "SOURCE", "VALUE"}}
		for _, e := range entries {
			source, value := e.Source, e.Value
			switch {
			case !e.Set:
				source, value = "-", ui.Muted("not set")
			case e.Secret:
				value = ui.Muted("(hidden)")
			}
			if e.Error != "" {
				value += " " + ui.Danger(e.Error)
			}
			rows = append(rows, []string{e.Key, source, value})
		}
		ui.WriteList(os.Stdout, rows)
		if names := r.PlaintextSecrets(); len(names) > 0 {
			_, _ = fmt.Fprintln(os.Stdout)
			ui.Warnf(os.Stdout, "config.toml has secrets in plain text: %s", strings.Join(names, ", "))
			_, _ = fmt.Fprintf(os.Stdout, "  Run %s to move them to the OS keychain.\n", ui.Command("pvvc config migrate"))
		}
		return nil
	},
}

var configSetCmd = &cobra.Command{
	Use:          "set <key> [<value>]",
	SilenceUsage: true,
	Short:        "Save a setting (secrets go to the OS keychain)",
	Long: `Save a setting. Secrets are saved to the OS keychain (the GA4 credential to a 0600 file)
and removed from config.toml; other settings are saved to config.toml.

Secrets cannot be passed as an argument (they would stay in your shell history).
Pipe them on stdin, or omit the value on a terminal to be prompted.`,
	Example: `  pvvc config set service.name "My Site"
  pvvc config set vercel.token            # prompts without echo
  printf %s "$VERCEL_TOKEN" | pvvc config set vercel.token
  pvvc config set ga4.credential < service-account.json`,
	Args:              configKeyArgs(2),
	ValidArgsFunction: completeConfigKeys,
	RunE: func(cmd *cobra.Command, args []string) error {
		k, ok := config.LookupKey(args[0])
		if !ok {
			return newUsageError(fmt.Errorf("unknown config key: %s (available: %s)", args[0], strings.Join(config.KeyNames(), ", ")))
		}

		var value string
		switch {
		case len(args) == 2 && k.Secret():
			return newUsageError(fmt.Errorf("%s is a secret: pipe it on stdin instead of passing it as an argument", k.Name))
		case len(args) == 2:
			value = args[1]
		default:
			v, err := readValue(k)
			if err != nil {
				return err
			}
			value = v
		}
		if value == "" {
			return newUsageError(fmt.Errorf("empty value for %s (use \"pvvc config unset %s\" to remove it)", k.Name, k.Name))
		}

		f, err := config.LoadFile()
		if err != nil {
			return err
		}
		if err := config.Set(f, k.Name, value); err != nil {
			return withKeyringHint(err, k)
		}
		ui.Donef(os.Stderr, "Saved %s to %s", ui.Bold(k.Name), ui.Path(storageName(k, f)))
		return nil
	},
}

var configUnsetCmd = &cobra.Command{
	Use:               "unset <key>",
	SilenceUsage:      true,
	Short:             "Remove a setting from the OS keychain and config.toml",
	Args:              configKeyArgs(1),
	ValidArgsFunction: completeConfigKeys,
	RunE: func(cmd *cobra.Command, args []string) error {
		k, ok := config.LookupKey(args[0])
		if !ok {
			return newUsageError(fmt.Errorf("unknown config key: %s (available: %s)", args[0], strings.Join(config.KeyNames(), ", ")))
		}
		f, err := config.LoadFile()
		if err != nil {
			return err
		}
		if err := config.Unset(f, k.Name); err != nil {
			return withKeyringHint(err, k)
		}
		ui.Donef(os.Stderr, "Removed %s", ui.Bold(k.Name))
		if os.Getenv(k.Env) != "" {
			_, _ = fmt.Fprintf(os.Stderr, "  %s is still set in the environment (or .env) and takes precedence.\n", k.Env)
		}
		return nil
	},
}

var configMigrateOpts struct {
	dryRun bool
	format string
}

var configMigrateCmd = &cobra.Command{
	Use:          "migrate",
	SilenceUsage: true,
	Short:        "Migrate a v1 config.toml: move plain-text secrets to the OS keychain",
	Long: `Migrate a v1 config.toml to v2:
  - move plain-text secrets to the OS keychain (the GA4 credential to a 0600 file)
  - rename the deprecated vercel.project_id to vercel.project_ids
  - restrict config.toml to 0600

config.toml is backed up (0600) before it is changed. Running it again does nothing.
Environment variables and .env are not changed.`,
	Example: `  pvvc config migrate --dry-run
  pvvc config migrate`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		json, err := jsonFormat(configMigrateOpts.format)
		if err != nil {
			return err
		}
		f, err := config.LoadFile()
		if err != nil {
			return err
		}
		res, err := config.Migrate(f, configMigrateOpts.dryRun)
		if err != nil {
			if errors.Is(err, config.ErrKeyringUnavailable) {
				return fmt.Errorf("%w\nconfig.toml was not changed. Use environment variables for secrets on this machine instead", err)
			}
			return err
		}
		if json {
			return writeJSON(os.Stdout, res)
		}

		w := os.Stdout
		if len(res.Changes) == 0 {
			ui.Donef(w, "Nothing to migrate: %s is up to date", ui.Path(f.Path))
			return nil
		}
		if res.DryRun {
			_, _ = fmt.Fprintf(w, "%s Would migrate %s %s\n", ui.Muted("-"), ui.Path(f.Path), ui.Muted("(dry run)"))
		} else {
			ui.Donef(w, "Migrated %s", ui.Path(f.Path))
		}
		for _, c := range res.Changes {
			if c.Key != "" {
				_, _ = fmt.Fprintf(w, "  %s  %s\n", c.Key, ui.Muted(c.Description))
			} else {
				_, _ = fmt.Fprintf(w, "  %s\n", ui.Muted(c.Description))
			}
		}
		if res.Backup != "" {
			_, _ = fmt.Fprintf(w, "\n  Backup: %s\n  %s%s%s\n", ui.Path(res.Backup),
				ui.Muted("It still has the secrets in plain text. Delete it once "), ui.Command("pvvc config status"), ui.Muted(" looks right."))
		}
		return nil
	},
}

// configKeyArgs は set / unset の引数を確かめる。キーが無ければ、指定できるキーの一覧を出す。
func configKeyArgs(maxArgs int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			var b strings.Builder
			b.WriteString("missing <key>. Available keys:\n")
			for _, k := range config.Keys {
				mark := ""
				if k.Secret() {
					mark = " (secret)"
				}
				fmt.Fprintf(&b, "  %-20s %s%s\n", k.Name, k.Description, mark)
			}
			fmt.Fprintf(&b, "\nUsage: %s", cmd.UseLine())
			return newUsageError(errors.New(b.String()))
		}
		if len(args) > maxArgs {
			return newUsageError(fmt.Errorf("too many arguments\nUsage: %s", cmd.UseLine()))
		}
		return nil
	}
}

// readValue は値を標準入力から読む。端末ならエコーせずに入力してもらう。
func readValue(k config.Key) (string, error) {
	if term.IsTerminal(int(os.Stdin.Fd())) {
		if k.Storage == config.StorageCredentialFile {
			return "", newUsageError(fmt.Errorf("pipe the service account JSON on stdin: pvvc config set %s < key.json", k.Name))
		}
		_, _ = fmt.Fprintf(os.Stderr, "%s: ", k.Name)
		var (
			b   []byte
			err error
		)
		if k.Secret() {
			b, err = term.ReadPassword(int(os.Stdin.Fd()))
			_, _ = fmt.Fprintln(os.Stderr)
		} else {
			var s string
			_, err = fmt.Scanln(&s)
			b = []byte(s)
		}
		if err != nil {
			return "", fmt.Errorf("failed to read %s: %w", k.Name, err)
		}
		return strings.TrimSpace(string(b)), nil
	}

	b, err := io.ReadAll(os.Stdin)
	if err != nil {
		return "", fmt.Errorf("failed to read %s from stdin: %w", k.Name, err)
	}
	return strings.TrimSpace(string(b)), nil
}

func withKeyringHint(err error, k config.Key) error {
	if errors.Is(err, config.ErrKeyringUnavailable) {
		return fmt.Errorf("%w\nSet %s as an environment variable (or in .env) instead", err, k.Env)
	}
	return err
}

func storageName(k config.Key, f *config.File) string {
	switch k.Storage {
	case config.StorageKeyring:
		return "the OS keychain"
	case config.StorageCredentialFile:
		return f.Get(config.CredentialFileKey)
	default:
		return f.Path
	}
}

// jsonFormat は --format（table / json、既定は端末なら table）を解釈する。
func jsonFormat(format string) (bool, error) {
	switch format {
	case "":
		return !ui.IsTerminal(os.Stdout), nil
	case "table":
		return false, nil
	case "json":
		return true, nil
	}
	return false, newUsageError(fmt.Errorf("unknown format: %s (available: table, json)", format))
}

func secretKeyNames() []string {
	var names []string
	for _, k := range config.Keys {
		if k.Secret() {
			names = append(names, k.Name)
		}
	}
	return names
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func completeConfigKeys(cmd *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var out []string
	for _, k := range config.Keys {
		out = append(out, k.Name+"\t"+k.Description)
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

func init() {
	rootCmd.AddCommand(configCmd)
	configCmd.AddCommand(configStatusCmd, configSetCmd, configUnsetCmd, configMigrateCmd)

	configStatusCmd.Flags().StringVar(&configStatusFormat, "format", "", "output format: table, json (default: table on a terminal, json otherwise)")
	configMigrateCmd.Flags().BoolVar(&configMigrateOpts.dryRun, "dry-run", false, "show what would change without changing anything")
	configMigrateCmd.Flags().StringVar(&configMigrateOpts.format, "format", "", "output format: table, json (default: table on a terminal, json otherwise)")
}
