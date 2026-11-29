package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// URL のテンプレートがエラーページを返したら、その HTML をプロンプトにせず止めること。
func TestBuildPromptRejectsNonOKStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "<html>404: Not Found</html>", http.StatusNotFound)
	}))
	defer srv.Close()

	_, err := BuildPrompt(context.Background(), srv.URL+"/analyze.tmpl", PromptData{})
	if err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("404 がエラーにならない: %v", err)
	}
}

func TestBuildPromptFromURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("site={{ .ServiceName }}"))
	}))
	defer srv.Close()

	got, err := BuildPrompt(context.Background(), srv.URL, PromptData{ServiceName: "ALBA"})
	if err != nil || got != "site=ALBA" {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestBuildPromptFromFileAndDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.tmpl")
	if err := os.WriteFile(path, []byte("{{ .Today }}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := BuildPrompt(context.Background(), path, PromptData{Today: "x"}); err != nil || got != "x" {
		t.Errorf("ファイル: got %q, %v", got, err)
	}
	if got, err := BuildPrompt(context.Background(), "", PromptData{ServiceName: "ALBA"}); err != nil || !strings.Contains(got, "ALBA") {
		t.Errorf("既定のテンプレートが使われない: %v", err)
	}
}
