package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/4okimi7uki/pvvc/internal/extension"
	"github.com/4okimi7uki/pvvc/internal/gh"
	"github.com/4okimi7uki/pvvc/internal/output"
	"github.com/4okimi7uki/pvvc/internal/sink"
	"github.com/4okimi7uki/pvvc/internal/ui"
	"github.com/4okimi7uki/pvvc/pkg/pvvcsdk"
)

// 拡張機能（pvvc-<name>）。
//
//   - command: `pvvc <name>` のサブコマンドとして生やす
//   - notify / file: Sink として登録する（--notify=<name> / --<name>）
//   - マニフェストの無い PATH 上の pvvc-<name> も、`pvvc <name>` で実行する（gh extension と同じ）

// extensionExitError は拡張機能が 0 以外で終わったこと。終了コードを引き継ぐ。
type extensionExitError struct{ code int }

func (e extensionExitError) Error() string {
	return fmt.Sprintf("extension exited with status %d", e.code)
}

// loadExtensions はインストール済みの拡張機能を読み込み、コマンドと Sink に登録する。
// 読み込めないものは警告を出して飛ばす（ほかの機能は使えるようにする）。
func loadExtensions() {
	// 組み込みの名前は、拡張機能のコマンドや Sink が混ざる前に確定させる。
	builtins = builtinNames()

	exts, problems, err := extension.List()
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "warning: %v\n", err)
		return
	}
	for _, p := range problems {
		_, _ = fmt.Fprintf(os.Stderr, "warning: %v\n", p)
	}

	version := gh.ResolvedVersion()
	for _, ext := range exts {
		if isBuiltinName(ext.Name) {
			_, _ = fmt.Fprintf(os.Stderr, "warning: extension %q is skipped: the name is built in\n", ext.Name)
			continue
		}
		if ext.Kind == pvvcsdk.KindCommand {
			rootCmd.AddCommand(extensionCommand(ext, version))
			continue
		}
		if err := sink.RegisterExtension(ext, version); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "warning: %v\n", err)
		}
	}
}

// builtinNames は拡張機能に使わせない名前（組み込みのコマンドと Sink）。
// 拡張機能を読み込む前に呼ぶこと（後だと拡張機能自身の名前が混ざる）。
func builtinNames() []string {
	names := []string{"help", "completion"}
	for _, c := range rootCmd.Commands() {
		names = append(names, c.Name())
	}
	return append(names, sink.Names()...)
}

// builtins は loadExtensions で確定した組み込みの名前。
var builtins []string

func isBuiltinName(name string) bool {
	return slices.Contains(builtins, name)
}

func extensionCommand(ext extension.Extension, version string) *cobra.Command {
	return &cobra.Command{
		Use:                ext.Name,
		Short:              ext.Description + " (extension)",
		DisableFlagParsing: true,
		SilenceUsage:       true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runExtension(extension.Command(cmd.Context(), ext, version, args...))
		},
	}
}

func runExtension(c *exec.Cmd) error {
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := c.Run()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return extensionExitError{code: exitErr.ExitCode()}
	}
	return err
}

var errNoPathExtension = errors.New("no PATH extension")

// runPathExtension は `pvvc <name>` が組み込みでもインストール済みでもなく、
// PATH に pvvc-<name> があればそれを実行する。無ければ errNoPathExtension。
func runPathExtension(args []string) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return errNoPathExtension
	}
	if found, _, err := rootCmd.Find(args); err == nil && found != rootCmd {
		return errNoPathExtension
	}
	bin, err := exec.LookPath("pvvc-" + args[0])
	if err != nil {
		return errNoPathExtension
	}
	//nolint:gosec // G204: PATH 上の拡張機能を実行するのが仕様
	c := exec.CommandContext(context.Background(), bin, args[1:]...)
	c.Env = append(os.Environ(), extension.Env(gh.ResolvedVersion(), "")...)
	return runExtension(c)
}

// --- pvvc extension ---

var (
	extensionForce  bool
	extensionFormat string
)

var extensionCmd = &cobra.Command{
	Use:     "extension",
	Aliases: []string{"ext"},
	Short:   "Manage pvvc extensions",
	Long: `Install, list, and remove extensions.

An extension is a "pvvc-<name>" executable with a pvvc-extension.json manifest. Kinds:
  command  runs as "pvvc <name> [args...]"
  notify   becomes a notification target: --notify=<name>
  file     becomes a file output: --<name>[=path]

Extensions are installed under $PVVC_EXTENSIONS_DIR, $XDG_DATA_HOME/pvvc/extensions,
or ~/.local/share/pvvc/extensions (%LOCALAPPDATA%\pvvc\extensions on Windows).
See pkg/pvvcsdk for the manifest format and the protocol.`,
}

var extensionInstallCmd = &cobra.Command{
	Use:          "install <dir>",
	Short:        "Install an extension from a local directory",
	Example:      "  pvvc extension install ./examples/extensions/pvvc-echo",
	Args:         cobra.ExactArgs(1),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		info, err := os.Stat(args[0])
		if err != nil || !info.IsDir() {
			return newUsageError(fmt.Errorf("%s is not a directory (installing from GitHub is not supported yet)", args[0]))
		}
		m, _ := extension.ReadManifest(args[0])
		_, replaced, _ := extension.Find(m.Name)
		ext, err := extension.InstallLocal(args[0], builtins, extensionForce)
		if err != nil {
			return newUsageError(err)
		}
		printInstalled(os.Stderr, ext, replaced)
		return nil
	},
}

var extensionListCmd = &cobra.Command{
	Use:          "list",
	Short:        "List installed extensions",
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		format, err := output.ParseFormat(extensionFormat, defaultFormat())
		if err != nil {
			return newUsageError(err)
		}
		exts, _, err := extension.List()
		if err != nil {
			return err
		}
		switch format {
		case output.FormatTable:
			// 見出しだけが出ると壊れているように見えるので、0 件なら案内を出す。
			if len(exts) == 0 {
				dir, _ := extension.Dir()
				_, _ = fmt.Fprintln(os.Stdout, " No extensions installed.")
				_, _ = fmt.Fprintln(os.Stdout, " Install one with: "+ui.Lime("pvvc extension install <dir>"))
				_, _ = fmt.Fprintln(os.Stdout, ui.MossGray(" (looked in "+dir+")"))
				return nil
			}
			rows := [][]string{{"NAME", "REPO", "VERSION", "KIND"}}
			for _, e := range exts {
				rows = append(rows, []string{e.Name, dash(e.Source.Repo), dash(e.Version), e.Kind})
			}
			writeList(os.Stdout, rows)
			return nil
		case output.FormatJSON:
			if exts == nil {
				exts = []extension.Extension{}
			}
			return writeJSON(os.Stdout, exts)
		}
		return newUsageError(fmt.Errorf("--format %s is not supported here (use table or json)", format))
	},
}

var extensionRemoveCmd = &cobra.Command{
	Use:          "remove <name>",
	Aliases:      []string{"rm"},
	Short:        "Remove an installed extension",
	Args:         cobra.ExactArgs(1),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := extension.Remove(args[0]); err != nil {
			return newUsageError(err)
		}
		_, _ = fmt.Fprintf(os.Stderr, "\n %s %s\n\n", ui.Green("Removed"), ui.Bold(args[0]))
		return nil
	},
}

// writeList は gh の一覧と同じ見た目の表を書く。
// 1 行目は見出しで、グレーの下線を列幅いっぱいに引く。
// 色の制御文字で幅がずれないよう、幅は色を付ける前の文字列で測る。
func writeList(w io.Writer, rows [][]string) {
	const gap = 2
	widths := make([]int, len(rows[0]))
	for _, row := range rows {
		for i, cell := range row {
			widths[i] = max(widths[i], utf8.RuneCountInString(cell))
		}
	}

	for r, row := range rows {
		var b strings.Builder
		for i, cell := range row {
			pad := widths[i] - utf8.RuneCountInString(cell)
			last := i == len(row)-1
			switch {
			case r == 0:
				b.WriteString(ui.Header(cell + strings.Repeat(" ", pad)))
			case last:
				b.WriteString(cell)
			default:
				b.WriteString(cell + strings.Repeat(" ", pad))
			}
			if !last {
				b.WriteString(strings.Repeat(" ", gap))
			}
		}
		_, _ = fmt.Fprintln(w, b.String())
	}
}

// dash は空欄を "-" にする（列がずれて見えないように）。
func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// tryIt はインストール直後に試すコマンドの例。
func tryIt(ext extension.Extension) string {
	switch ext.Kind {
	case pvvcsdk.KindNotify:
		return "pvvc report --notify=" + ext.Name
	case pvvcsdk.KindFile:
		return "pvvc report --" + ext.Name + "=out"
	}
	return "pvvc " + ext.Name
}

// printInstalled はインストール完了の表示。replaced なら上書き（--force）。
func printInstalled(w io.Writer, ext extension.Extension, replaced bool) {
	verb := "Installed"
	if replaced {
		verb = "Updated"
	}
	path := ext.Path
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(path, home) {
		path = "~" + strings.TrimPrefix(path, home)
	}

	_, _ = fmt.Fprintln(w)
	name := ext.Name
	if ext.Version != "" {
		name += " " + ext.Version
	}
	_, _ = fmt.Fprintf(w, " %s %s  %s\n", ui.Green(verb), ui.Bold(name), ui.Mastered(ext.Kind))
	if ext.Description != "" {
		_, _ = fmt.Fprintf(w, "    %s\n", ext.Description)
	}
	_, _ = fmt.Fprintf(w, "    %s\n", ui.MossGray(path))
	_, _ = fmt.Fprintln(w)
	_, _ = fmt.Fprintf(w, " Try it: %s\n\n", ui.Lime(tryIt(ext)))
}

func init() {
	rootCmd.AddCommand(extensionCmd)
	extensionCmd.AddCommand(extensionInstallCmd, extensionListCmd, extensionRemoveCmd)
	extensionInstallCmd.Flags().BoolVar(&extensionForce, "force", false, "overwrite an installed extension with the same name")
	extensionListCmd.Flags().StringVar(&extensionFormat, "format", "", "output format: table, json (default: table on a terminal, json otherwise)")
}
