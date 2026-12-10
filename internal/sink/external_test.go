package sink

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/4okimi7uki/pvvc/pkg/pvvcsdk"
	"github.com/4okimi7uki/pvvc/v2/internal/extension"
)

// scriptExtension はシェルスクリプトを中身にした拡張機能を作る。
func scriptExtension(t *testing.T, name, kind, script string) extension.Extension {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("シェルスクリプトの拡張機能は Unix のみ")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "pvvc-"+name), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	return extension.Extension{
		Manifest: pvvcsdk.Manifest{Protocol: 1, Name: name, Kind: kind, RequiredFields: []string{"date", "pv"}},
		Path:     dir,
	}
}

// 通知型: 標準入力の JSON を受け取り、標準出力は完了表示（Status）に流れること。
func TestExternalNotifySink(t *testing.T) {
	s := &externalSink{ext: scriptExtension(t, "cat", pvvcsdk.KindNotify, "cat\n"), kind: KindNotify, arg: "x"}

	var status, stdout bytes.Buffer
	in := Input{Dataset: sampleDataset(2), Stdout: &stdout, Status: &status, Analysis: Analysis{Body: "b", LLM: "gemini"}}
	if err := s.Run(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if stdout.Len() != 0 {
		t.Errorf("通知型が stdout に書いている: %q", stdout.String())
	}

	got, err := pvvcsdk.ReadSinkInput(&status)
	if err != nil {
		t.Fatalf("拡張機能に渡した JSON が SDK で読めない: %v", err)
	}
	if got.Sink.Arg != "x" || got.Analysis == nil || len(got.Data.Days) != 2 {
		t.Errorf("渡した内容が違う: %+v", got)
	}
	// required_fields の列だけが渡ること
	if strings.Join(got.Data.Fields, ",") != "date,pv" {
		t.Errorf("fields = %v, want [date pv]", got.Data.Fields)
	}
}

// ファイル型で "-" のときは、拡張機能の標準出力が成果物として stdout に流れること。
func TestExternalFileSinkToStdout(t *testing.T) {
	s := &externalSink{ext: scriptExtension(t, "csvish", pvvcsdk.KindFile, "echo artifact\n"), kind: KindFile, arg: "-"}
	if !s.WritesStdout() {
		t.Fatal("file で - なのに WritesStdout() = false")
	}
	var status, stdout bytes.Buffer
	if err := s.Run(context.Background(), Input{Dataset: sampleDataset(1), Stdout: &stdout, Status: &status}); err != nil {
		t.Fatal(err)
	}
	if stdout.String() != "artifact\n" || status.Len() != 0 {
		t.Errorf("stdout = %q, status = %q", stdout.String(), status.String())
	}
}

func TestExternalSinkExitStatus(t *testing.T) {
	s := &externalSink{ext: scriptExtension(t, "fail", pvvcsdk.KindNotify, "exit 3\n"), kind: KindNotify}
	err := s.Run(context.Background(), Input{Dataset: sampleDataset(1), Stdout: &bytes.Buffer{}, Status: &bytes.Buffer{}})
	if err == nil || !strings.Contains(err.Error(), "status 3") {
		t.Errorf("終了コードがエラーに出ない: %v", err)
	}
}

// 組み込みと同じ名前の拡張機能は登録できないこと。
func TestRegisterExtensionRejectsBuiltin(t *testing.T) {
	ext := extension.Extension{Manifest: pvvcsdk.Manifest{Protocol: 1, Name: "slack", Kind: pvvcsdk.KindNotify}}
	if err := RegisterExtension(ext, "test"); err == nil {
		t.Error("組み込みの slack を上書きできてしまう")
	}
}
