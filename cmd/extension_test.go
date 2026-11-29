package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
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
