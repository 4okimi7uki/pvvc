package cmd

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/4okimi7uki/pvvc/internal/extension"
	"github.com/4okimi7uki/pvvc/internal/sink"
	"github.com/4okimi7uki/pvvc/pkg/pvvcsdk"
)

// PATH 上の pvvc-<name> が `pvvc <name>` で実行され、引数と PVVC_BIN が渡ること。
func TestRunPathExtension(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("シェルスクリプトの拡張機能は Unix のみ")
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "out.txt")
	script := "#!/bin/sh\necho \"$1 $PVVC_PROTOCOL ${PVVC_BIN:+bin}\" > " + out + "\nexit 4\n"
	if err := os.WriteFile(filepath.Join(dir, "pvvc-hello"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	err := runPathExtension([]string{"hello", "world"})
	var extErr extensionExitError
	if !errors.As(err, &extErr) || extErr.code != 4 {
		t.Fatalf("終了コードが引き継がれない: %v", err)
	}
	b, _ := os.ReadFile(out)
	if string(b) != "world 1 bin\n" {
		t.Errorf("拡張機能に渡った内容 = %q", b)
	}
}

// 組み込みのコマンドや未知の名前は PATH を探さないこと。
func TestRunPathExtensionSkips(t *testing.T) {
	for _, args := range [][]string{nil, {"get"}, {"--help"}, {"no-such-extension-xyz"}} {
		if err := runPathExtension(args); !errors.Is(err, errNoPathExtension) {
			t.Errorf("%v: err = %v, want errNoPathExtension", args, err)
		}
	}
}

// インストール済みの拡張機能の名前は、組み込みの名前として扱わないこと（--force で上書きできる）。
func TestBuiltinsExcludeExtensions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("シェルスクリプトの拡張機能は Unix のみ")
	}
	root := t.TempDir()
	t.Setenv("PVVC_EXTENSIONS_DIR", root)
	dir := filepath.Join(root, "zzecho")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "pvvc-extension.json"), []byte(`{"protocol":1,"name":"zzecho","kind":"command"}`), 0o600)

	prev := builtins
	t.Cleanup(func() { builtins = prev })
	loadExtensions()

	if isBuiltinName("zzecho") {
		t.Error("拡張機能の名前が組み込み扱いになっている")
	}
	if !isBuiltinName("get") || !isBuiltinName("slack") {
		t.Error("組み込みのコマンド / Sink が組み込み扱いになっていない")
	}
}

// hidden の command は help / 補完に出ないこと（実行はできる）。
func TestHiddenExtensionCommand(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PVVC_EXTENSIONS_DIR", root)
	dir := filepath.Join(root, "zzsecret")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "pvvc-extension.json"), []byte(`{"protocol":1,"name":"zzsecret","kind":"command","hidden":true}`), 0o600)

	prev := builtins
	t.Cleanup(func() { builtins = prev })
	loadExtensions()

	c, _, err := rootCmd.Find([]string{"zzsecret"})
	if err != nil || c.Name() != "zzsecret" {
		t.Fatalf("隠しコマンドが登録されていない: %v", err)
	}
	if !c.Hidden {
		t.Error("hidden のコマンドが help に出る状態になっている")
	}
}

// ファイル型の拡張機能の名前が、親から継承するフラグ（--from / --quiet など）とぶつからないこと。
func TestFlagTakenSeesPersistentFlags(t *testing.T) {
	for _, name := range []string{"from", "to", "quiet", "raw", "top-pages", "help"} {
		if !flagTaken(reportCmd, name) {
			t.Errorf("report の --%s を空いていると判定した", name)
		}
	}
	if flagTaken(reportCmd, "zzfile") {
		t.Error("無いフラグを使用中と判定した")
	}
}

// help / completion と、コマンドの別名（ext）は PATH の拡張機能に譲らないこと。
func TestRunPathExtensionKeepsBuiltins(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("シェルスクリプトの拡張機能は Unix のみ")
	}
	dir := t.TempDir()
	for _, name := range []string{"completion", "help", "ext"} {
		if err := os.WriteFile(filepath.Join(dir, "pvvc-"+name), []byte("#!/bin/sh\nexit 9\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	for _, name := range []string{"completion", "help", "ext"} {
		if err := runPathExtension([]string{name}); !errors.Is(err, errNoPathExtension) {
			t.Errorf("%s: PATH の pvvc-%s が組み込みを乗っ取った: %v", name, name, err)
		}
	}
	if !slices.Contains(builtinNames(), "ext") {
		t.Error("別名 ext が組み込みの名前に入っていない")
	}
}

// シグナルで止まった拡張機能は 128 + シグナル番号で終わること（Ctrl-C なら 130）。
func TestExitCodeOfSignal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("シグナルは Unix のみ")
	}
	err := exec.CommandContext(t.Context(), "sh", "-c", "kill -INT $$").Run()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("ExitError にならない: %v", err)
	}
	if got := exitCodeOf(exitErr); got != 130 {
		t.Errorf("exitCodeOf = %d, want 130", got)
	}
}

// ホームと前方だけが一致する別のディレクトリを ~ に縮めないこと。
func TestPrintInstalledHomePrefix(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	var buf bytes.Buffer
	printInstalled(&buf, extension.Extension{Manifest: pvvcsdk.Manifest{Name: "x", Kind: "command"}, Path: home + "ice/ext/x"}, false)
	if strings.Contains(buf.String(), "~ice") {
		t.Errorf("別のディレクトリを ~ に縮めた: %q", buf.String())
	}
	buf.Reset()
	printInstalled(&buf, extension.Extension{Manifest: pvvcsdk.Manifest{Name: "x", Kind: "command"}, Path: filepath.Join(home, "ext", "x")}, false)
	if !strings.Contains(buf.String(), "~"+string(filepath.Separator)+"ext") {
		t.Errorf("ホームの中を ~ に縮めていない: %q", buf.String())
	}
}

// 今の pvvc で読み込めない拡張機能も、upgrade の対象に入ること（新しいリリースで直せるように）。
func TestUpgradeTargetsIncludeBroken(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PVVC_EXTENSIONS_DIR", root)
	dir := filepath.Join(root, "old")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "pvvc-extension.json"), []byte(`{"protocol":0,"name":"old","kind":"command"}`), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "install.json"), []byte(`{"repo":"o/pvvc-old","tag":"v1"}`), 0o600)

	targets, err := upgradeTargets()
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 || targets[0].name != "old" || targets[0].source.Repo != "o/pvvc-old" || targets[0].broken == nil {
		t.Errorf("targets = %+v", targets)
	}
}

// 組み込みのフラグと同じ名前のファイル型拡張機能は、そのフラグを指定しても動かないこと。
func TestSinkSpecsIgnoreSameNameBuiltinFlag(t *testing.T) {
	ext := extension.Extension{Manifest: pvvcsdk.Manifest{Protocol: 1, Name: "from", Kind: pvvcsdk.KindFile}}
	if err := sink.RegisterExtension(ext, "test"); err != nil {
		t.Fatal(err)
	}

	withSinks(t) // rootOpts.sinks を元に戻すため
	cmd := &cobra.Command{Use: "test"}
	cmd.PersistentFlags().String("from", "", "built-in --from") // 組み込みの --from と同じく PersistentFlags に置く
	addSinkFlags(cmd)
	if err := cmd.ParseFlags([]string{"--from", "2026-11-27"}); err != nil {
		t.Fatal(err)
	}
	specs, err := sinkSpecs(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if len(specs) != 0 {
		t.Errorf("--from で拡張機能の from が動く: %v", specs)
	}
}
