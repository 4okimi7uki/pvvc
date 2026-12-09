package extension

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/4okimi7uki/pvvc/pkg/pvvcsdk"
)

func TestValidate(t *testing.T) {
	ok := pvvcsdk.Manifest{Protocol: 1, Name: "mail", Kind: pvvcsdk.KindNotify, RequiredFields: []string{"date", "pv"}}
	if err := Validate(ok); err != nil {
		t.Errorf("正しいマニフェストがエラー: %v", err)
	}

	tests := []struct {
		name string
		edit func(*pvvcsdk.Manifest)
		want string
	}{
		{"protocol", func(m *pvvcsdk.Manifest) { m.Protocol = 2 }, "protocol"},
		{"name", func(m *pvvcsdk.Manifest) { m.Name = "Mail!" }, "invalid name"},
		{"kind", func(m *pvvcsdk.Manifest) { m.Kind = "daemon" }, "invalid kind"},
		{"field", func(m *pvvcsdk.Manifest) { m.RequiredFields = []string{"nope"} }, "unknown required field"},
		{"command に fields", func(m *pvvcsdk.Manifest) { m.Kind = pvvcsdk.KindCommand }, "only for notify"},
		{"secret", func(m *pvvcsdk.Manifest) { m.Secrets = []string{"slack.webhook"} }, "unknown secret"},
		{"secret でない設定", func(m *pvvcsdk.Manifest) { m.Secrets = []string{"service.name"} }, "unknown secret"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := ok
			tt.edit(&m)
			if err := Validate(m); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
		})
	}
}

// newSource はインストール元のディレクトリ（マニフェストと実行ファイル）を作る。
func newSource(t *testing.T, manifest string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("シェルスクリプトの拡張機能は Unix のみ")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, pvvcsdk.ManifestFile), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func writeExe(t *testing.T, path, script string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestInstallListRemove(t *testing.T) {
	t.Setenv(EnvDir, t.TempDir())
	src := newSource(t, `{"protocol":1,"name":"hello","kind":"command","description":"say hello"}`)
	writeExe(t, filepath.Join(src, "pvvc-hello"), "#!/bin/sh\necho hello\n")

	ext, err := InstallLocal(src, nil, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if info, statErr := os.Stat(ext.Executable()); statErr != nil || info.Mode()&0o100 == 0 {
		t.Errorf("実行ファイルが実行可能な状態でコピーされていない: %v", statErr)
	}
	if ext.Source.Repo != SourceLocal || ext.Source.Path != src {
		t.Errorf("インストール元が記録されていない: %+v", ext.Source)
	}

	exts, problems, err := List()
	if err != nil || len(problems) != 0 || len(exts) != 1 || exts[0].Name != "hello" || exts[0].Source.Repo != SourceLocal {
		t.Fatalf("List() = %+v, %v, %v", exts, problems, err)
	}

	// 同名の上書きは --force のときだけ
	if _, err := InstallLocal(src, nil, false, nil); err == nil {
		t.Error("同名のインストールがエラーにならない")
	}
	if _, err := InstallLocal(src, nil, true, nil); err != nil {
		t.Errorf("force での上書きがエラー: %v", err)
	}

	if err := Remove("hello"); err != nil {
		t.Fatal(err)
	}
	if exts, _, _ := List(); len(exts) != 0 {
		t.Errorf("削除後も残っている: %+v", exts)
	}
	if err := Remove("hello"); err == nil {
		t.Error("インストールされていないものの削除がエラーにならない")
	}
}

func TestInstallRejects(t *testing.T) {
	t.Setenv(EnvDir, t.TempDir())

	src := newSource(t, `{"protocol":1,"name":"report","kind":"command"}`)
	writeExe(t, filepath.Join(src, "pvvc-report"), "#!/bin/sh\n")
	if _, err := InstallLocal(src, []string{"report"}, false, nil); err == nil || !strings.Contains(err.Error(), "built-in") {
		t.Errorf("組み込みの名前を使えてしまう: %v", err)
	}

	src = newSource(t, `{"protocol":1,"name":"noexe","kind":"command"}`)
	if _, err := InstallLocal(src, nil, false, nil); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("実行ファイルが無いのにインストールできてしまう: %v", err)
	}
}

// 壊れた拡張機能があっても、ほかは読み込めること。
func TestListReportsProblems(t *testing.T) {
	root := t.TempDir()
	t.Setenv(EnvDir, root)

	good := filepath.Join(root, "good")
	bad := filepath.Join(root, "bad")
	for _, d := range []string{good, bad} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(good, pvvcsdk.ManifestFile), []byte(`{"protocol":1,"name":"good","kind":"command"}`), 0o600)
	_ = os.WriteFile(filepath.Join(bad, pvvcsdk.ManifestFile), []byte(`{"protocol":9,"name":"bad","kind":"command"}`), 0o600)

	exts, problems, err := List()
	if err != nil {
		t.Fatal(err)
	}
	if len(exts) != 1 || exts[0].Name != "good" || len(problems) != 1 {
		t.Errorf("exts = %+v, problems = %+v", exts, problems)
	}
}

// executable にディレクトリを含めて、インストール先の外に出られないこと。
func TestValidateExecutable(t *testing.T) {
	for _, exe := range []string{"../../bin/x", "a/b", `a\b`, "..", "."} {
		m := pvvcsdk.Manifest{Protocol: 1, Name: "x", Kind: pvvcsdk.KindCommand, Executable: exe}
		if err := Validate(m); err == nil || !strings.Contains(err.Error(), "invalid executable") {
			t.Errorf("executable %q がエラーにならない: %v", exe, err)
		}
	}
	if err := Validate(pvvcsdk.Manifest{Protocol: 1, Name: "x", Kind: pvvcsdk.KindCommand, Executable: "run-x"}); err != nil {
		t.Errorf("ファイル名だけの executable がエラー: %v", err)
	}
}

// 読み込めなくなった拡張機能も remove で消せること。
func TestRemoveBroken(t *testing.T) {
	root := t.TempDir()
	t.Setenv(EnvDir, root)
	dir := filepath.Join(root, "old")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, pvvcsdk.ManifestFile), []byte(`{"protocol":0}`), 0o600)

	if err := Remove("old"); err != nil {
		t.Fatalf("壊れた拡張機能を消せない: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Error("ディレクトリが残っている")
	}
	if err := Remove("../etc"); err == nil {
		t.Error("名前として不正な値で消そうとしてエラーにならない")
	}
}

// --force での入れ直しに失敗しても、元の拡張機能が残ること。自分自身からの入れ直しもできること。
func TestForceReinstallKeepsOldOnFailure(t *testing.T) {
	t.Setenv(EnvDir, t.TempDir())
	src := newSource(t, `{"protocol":1,"name":"keep","kind":"command"}`)
	writeExe(t, filepath.Join(src, "pvvc-keep"), "#!/bin/sh\necho v1\n")
	ext, err := InstallLocal(src, nil, false, nil)
	if err != nil {
		t.Fatal(err)
	}

	// インストール済みのディレクトリ自身から --force で入れ直せること
	if _, err := InstallLocal(ext.Path, nil, true, nil); err != nil {
		t.Fatalf("自分自身からの入れ直しに失敗: %v", err)
	}

	// 実行ファイルが無い入れ直しは失敗し、元の拡張機能は残る
	if err := os.Remove(filepath.Join(src, "pvvc-keep")); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallLocal(src, nil, true, nil); err == nil {
		t.Fatal("実行ファイルが無いのに入れ直せてしまう")
	}
	if b, err := os.ReadFile(ext.Executable()); err != nil || !strings.Contains(string(b), "v1") {
		t.Errorf("失敗した入れ直しで元の拡張機能が消えた: %v", err)
	}
	// 作業用のディレクトリが一覧に出ないこと
	if exts, problems, _ := List(); len(exts) != 1 || len(problems) != 0 {
		t.Errorf("List() = %+v, problems = %+v", exts, problems)
	}
}
