package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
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

// builtinNames は拡張機能に使わせない名前（組み込みのコマンドとその別名、Sink）。
// help / completion は cobra が実行の直前に足すので、ここで明示しておく。
// 拡張機能を読み込む前に呼ぶこと（後だと拡張機能自身の名前が混ざる）。
func builtinNames() []string {
	names := []string{"help", "completion"}
	for _, c := range rootCmd.Commands() {
		names = append(names, c.Name())
		names = append(names, c.Aliases...)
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
		Hidden:             ext.Hidden,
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
		return extensionExitError{code: exitCodeOf(exitErr)}
	}
	return err
}

// exitCodeOf は拡張機能の終了コード。シグナルで止まったとき ExitCode() は -1 なので、
// シェルと同じ 128 + シグナル番号（Ctrl-C なら 130）にする。
func exitCodeOf(err *exec.ExitError) int {
	if code := err.ExitCode(); code >= 0 {
		return code
	}
	if ws, ok := err.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal())
	}
	return exitRuntime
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
	// help / completion は rootCmd.Find では見つからないが、組み込みなので PATH には譲らない。
	if slices.Contains(builtinNames(), args[0]) {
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
	extensionPin    string
	extensionFormat string
	extensionAll    bool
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

Install from a GitHub repository's releases:
  owner/repo         a repository per extension (latest release)
  owner/repo/<name>  a repository with several extensions (latest release tagged <name>/v*)

Extensions are installed under $PVVC_EXTENSIONS_DIR, $XDG_DATA_HOME/pvvc/extensions,
or ~/.local/share/pvvc/extensions (%LOCALAPPDATA%\pvvc\extensions on Windows).
See pkg/pvvcsdk for the manifest format and the protocol.`,
}

var extensionInstallCmd = &cobra.Command{
	Use:   "install <owner/repo[/name] | dir>",
	Short: "Install an extension from GitHub releases or a local directory",
	Example: `  pvvc extension install 4okimi7uki/pvvc-extensions/echo
  pvvc extension install owner/pvvc-mail --pin v1.2.0
  pvvc extension install ./examples/extensions/pvvc-echo`,
	Args:         cobra.ExactArgs(1),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		target := args[0]
		// 上書き（Updated）かどうかは、入れたあとの名前がもともとあったかで決める。
		before := installedNames()

		// ローカルのディレクトリがあればそちらを優先する（./ や / で始まらない相対パスもあるため）。
		if info, err := os.Stat(target); err == nil && info.IsDir() {
			if extensionPin != "" {
				return newUsageError(fmt.Errorf("--pin cannot be used with a local directory"))
			}
			ext, err := extension.InstallLocal(target, builtins, extensionForce)
			if err != nil {
				return newUsageError(err)
			}
			printInstalled(os.Stderr, ext, slices.Contains(before, ext.Name))
			return nil
		}

		ref, err := extension.ParseRef(target)
		if err != nil {
			return newUsageError(fmt.Errorf("%s is neither a directory nor owner/repo[/name]", target))
		}
		ext, err := extension.InstallGitHub(cmd.Context(), ref, extension.InstallOptions{
			Pin:      extensionPin,
			Reserved: builtins,
			Force:    extensionForce,
		})
		if err != nil {
			return err
		}
		printInstalled(os.Stderr, ext, slices.Contains(before, ext.Name))
		return nil
	},
}

var extensionUpgradeCmd = &cobra.Command{
	Use:          "upgrade [<name>... | --all]",
	Short:        "Upgrade extensions installed from GitHub to their latest release",
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if extensionAll == (len(args) > 0) {
			return newUsageError(fmt.Errorf("pass extension names or --all"))
		}

		targets, err := upgradeTargets()
		if err != nil {
			return err
		}
		if !extensionAll {
			var picked []upgradeTarget
			for _, name := range args {
				i := slices.IndexFunc(targets, func(t upgradeTarget) bool { return t.name == name })
				if i < 0 {
					return newUsageError(fmt.Errorf("%q is not installed", name))
				}
				picked = append(picked, targets[i])
			}
			targets = picked
		}

		var failed int
		for _, t := range targets {
			if err := upgradeExtension(cmd, t, !extensionAll); err != nil {
				_, _ = fmt.Fprintf(os.Stderr, " %s %s: %v\n", ui.Red("failed"), ui.Bold(t.name), err)
				failed++
			}
		}
		if failed > 0 {
			return fmt.Errorf("%d extension(s) failed to upgrade", failed)
		}
		return nil
	},
}

// upgradeTarget は upgrade の対象。今の pvvc で読み込めない拡張機能（broken）も含める。
// プロトコルの版が上がったときに、新しいリリースへ上げて直せるようにするため。
type upgradeTarget struct {
	name    string
	version string
	source  extension.Source
	// broken は読み込めない理由。読み込めるなら nil。
	broken error
}

func upgradeTargets() ([]upgradeTarget, error) {
	exts, problems, err := extension.List()
	if err != nil {
		return nil, err
	}
	var out []upgradeTarget
	for _, e := range exts {
		out = append(out, upgradeTarget{name: e.Name, version: displayVersion(e), source: e.Source})
	}
	for _, p := range problems {
		out = append(out, upgradeTarget{name: p.Name, source: p.Source, broken: p.Err})
	}
	return out, nil
}

// installedNames はインストール済みの拡張機能の名前。
func installedNames() []string {
	exts, _, _ := extension.List()
	names := make([]string, len(exts))
	for i, e := range exts {
		names[i] = e.Name
	}
	return names
}

// upgradeExtension は t を最新のリリースに上げる。explicit なら、GitHub 以外から入れたものはエラーにする。
func upgradeExtension(cmd *cobra.Command, t upgradeTarget, explicit bool) error {
	if t.source.Repo == "" || t.source.Repo == extension.SourceLocal {
		if explicit {
			return fmt.Errorf("installed from a local directory; reinstall it with --force")
		}
		_, _ = fmt.Fprintf(os.Stderr, " %s %s (local)\n", ui.MossGray("skipped"), t.name)
		return nil
	}
	ref, err := extension.ParseRef(t.source.Repo)
	if err != nil {
		return err
	}
	upgraded, err := extension.InstallGitHub(cmd.Context(), ref, extension.InstallOptions{
		Reserved:   builtins,
		Force:      true,
		ExpectName: t.name,
		CurrentTag: t.source.Tag,
	})
	if errors.Is(err, extension.ErrUpToDate) {
		if t.broken != nil {
			return fmt.Errorf("no newer release to fix it: %w", t.broken)
		}
		_, _ = fmt.Fprintf(os.Stderr, " %s %s %s\n", ui.MossGray("up to date"), ui.Bold(t.name), t.version)
		return nil
	}
	if err != nil {
		return err
	}
	printInstalled(os.Stderr, upgraded, true)
	return nil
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
				rows = append(rows, []string{e.Name, dash(e.Source.Repo), dash(displayVersion(e)), e.Kind})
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

// displayVersion はマニフェストの version。無ければリリースのタグ（"<name>/" は外す）。
func displayVersion(ext extension.Extension) string {
	if ext.Version != "" {
		return ext.Version
	}
	return strings.TrimPrefix(ext.Source.Tag, ext.Name+"/")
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
	if home, err := os.UserHomeDir(); err == nil && (path == home || strings.HasPrefix(path, home+string(filepath.Separator))) {
		path = "~" + strings.TrimPrefix(path, home)
	}

	_, _ = fmt.Fprintln(w)
	name := ext.Name
	if v := displayVersion(ext); v != "" {
		name += " " + v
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
	extensionCmd.AddCommand(extensionInstallCmd, extensionListCmd, extensionUpgradeCmd, extensionRemoveCmd)
	extensionInstallCmd.Flags().BoolVar(&extensionForce, "force", false, "overwrite an installed extension with the same name")
	extensionInstallCmd.Flags().StringVar(&extensionPin, "pin", "", "install this release version (e.g. v1.2.0) instead of the latest")
	extensionUpgradeCmd.Flags().BoolVar(&extensionAll, "all", false, "upgrade every extension installed from GitHub")
	extensionListCmd.Flags().StringVar(&extensionFormat, "format", "", "output format: table, json (default: table on a terminal, json otherwise)")
}
