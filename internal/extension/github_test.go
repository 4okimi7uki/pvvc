package extension

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// fakeGitHub は GitHub API とリリースのアセットを返すテスト用サーバー。
type fakeGitHub struct {
	srv *httptest.Server
	// releases は owner/repo ごとのリリース（新しい順）。
	releases map[string][]release
	// files はアセットの中身（URL のパス → 中身）。
	files map[string][]byte
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	t.Helper()
	f := &fakeGitHub{releases: map[string][]release{}, files: map[string][]byte{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)

	prev := apiBase
	apiBase = f.srv.URL
	t.Cleanup(func() { apiBase = prev })
	t.Setenv(EnvDir, t.TempDir())
	return f
}

func (f *fakeGitHub) serve(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	if b, ok := f.files[p]; ok {
		_, _ = w.Write(b)
		return
	}
	// /repos/<owner>/<repo>/releases[/latest | /tags/<tag>]
	parts := strings.SplitN(strings.TrimPrefix(p, "/repos/"), "/", 4)
	if len(parts) < 3 || parts[2] != "releases" {
		http.NotFound(w, r)
		return
	}
	rels := f.releases[parts[0]+"/"+parts[1]]
	switch {
	case len(parts) == 3:
		_ = json.NewEncoder(w).Encode(rels)
	case parts[3] == "latest" && len(rels) > 0:
		_ = json.NewEncoder(w).Encode(rels[0])
	case strings.HasPrefix(parts[3], "tags/"):
		tag := strings.TrimPrefix(parts[3], "tags/")
		for _, rel := range rels {
			if rel.TagName == tag {
				_ = json.NewEncoder(w).Encode(rel)
				return
			}
		}
		http.NotFound(w, r)
	default:
		http.NotFound(w, r)
	}
}

// addRelease は name の拡張機能のリリースを repo に足す（後から足したものほど古い扱い）。
// files はアセット名 → 中身。nil なら標準のマニフェストと今の OS 向けの実行ファイル。
func (f *fakeGitHub) addRelease(repo, tag string, files map[string][]byte, draft bool) {
	rel := release{TagName: tag, Draft: draft}
	for name, b := range files {
		path := fmt.Sprintf("/dl/%s/%s/%s", repo, tag, name)
		f.files[path] = b
		rel.Assets = append(rel.Assets, asset{Name: name, URL: f.srv.URL + path})
	}
	f.releases[repo] = append(f.releases[repo], rel)
}

func extFiles(name, version string) map[string][]byte {
	return map[string][]byte{
		"pvvc-extension.json": []byte(fmt.Sprintf(`{"protocol":1,"name":%q,"kind":"notify","version":%q}`, name, version)),
		assetName(name):       []byte("#!/bin/sh\necho " + name + " " + version + "\n"),
	}
}

func withChecksums(files map[string][]byte, corrupt string) map[string][]byte {
	var b strings.Builder
	for name, content := range files {
		sum := sha256.Sum256(content)
		h := hex.EncodeToString(sum[:])
		if name == corrupt {
			h = strings.Repeat("0", 64)
		}
		fmt.Fprintf(&b, "%s  %s\n", h, name)
	}
	files["checksums.txt"] = []byte(b.String())
	return files
}

func TestParseRef(t *testing.T) {
	if r, err := ParseRef("o/r"); err != nil || r.String() != "o/r" || r.Name != "" {
		t.Errorf("o/r: %+v, %v", r, err)
	}
	if r, err := ParseRef("o/r/mail"); err != nil || r.Name != "mail" {
		t.Errorf("o/r/mail: %+v, %v", r, err)
	}
	for _, bad := range []string{"o", "o/", "/r", "o/r/a/b"} {
		if _, err := ParseRef(bad); err == nil {
			t.Errorf("%q がエラーにならない", bad)
		}
	}
}

// A: 拡張機能ごとのリポジトリは最新のリリースを入れ、元のリポジトリとタグを記録すること。
func TestInstallGitHubPerRepo(t *testing.T) {
	f := newFakeGitHub(t)
	f.addRelease("o/pvvc-mail", "v1.1.0", withChecksums(extFiles("mail", "1.1.0"), ""), false)
	f.addRelease("o/pvvc-mail", "v1.0.0", extFiles("mail", "1.0.0"), false)

	ext, err := InstallGitHub(context.Background(), Ref{Owner: "o", Repo: "pvvc-mail"}, "", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if ext.Name != "mail" || ext.Version != "1.1.0" || ext.Source.Repo != "o/pvvc-mail" || ext.Source.Tag != "v1.1.0" {
		t.Errorf("ext = %+v", ext)
	}
	b, _ := os.ReadFile(ext.Executable())
	if !strings.Contains(string(b), "mail 1.1.0") {
		t.Errorf("最新の実行ファイルが入っていない: %q", b)
	}
	// List からもインストール元が読めること
	if exts, _, _ := List(); len(exts) != 1 || exts[0].Source.Tag != "v1.1.0" {
		t.Errorf("List() = %+v", exts)
	}
}

// B: まとめたリポジトリは、名前の接頭辞が合う最新の正式リリースを入れること。
func TestInstallGitHubCollection(t *testing.T) {
	f := newFakeGitHub(t)
	f.addRelease("o/pvvc-extensions", "echo/v0.3.0", extFiles("echo", "0.3.0"), true) // draft は使わない
	f.addRelease("o/pvvc-extensions", "mail/v2.0.0", extFiles("mail", "2.0.0"), false)
	f.addRelease("o/pvvc-extensions", "echo/v0.2.0", extFiles("echo", "0.2.0"), false)
	f.addRelease("o/pvvc-extensions", "echo/v0.1.0", extFiles("echo", "0.1.0"), false)

	ref := Ref{Owner: "o", Repo: "pvvc-extensions", Name: "echo"}
	ext, err := InstallGitHub(context.Background(), ref, "", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if ext.Version != "0.2.0" || ext.Source.Tag != "echo/v0.2.0" || ext.Source.Repo != "o/pvvc-extensions/echo" {
		t.Errorf("ext = %+v", ext)
	}

	// --pin は "<name>/" を付けたタグを引く
	ext, err = InstallGitHub(context.Background(), ref, "v0.1.0", nil, true)
	if err != nil || ext.Version != "0.1.0" {
		t.Errorf("pin: %+v, %v", ext, err)
	}
}

func TestInstallGitHubRejects(t *testing.T) {
	f := newFakeGitHub(t)

	f.addRelease("o/bad-sum", "v1", withChecksums(extFiles("badsum", "1"), assetName("badsum")), false)
	_, err := InstallGitHub(context.Background(), Ref{Owner: "o", Repo: "bad-sum"}, "", nil, false)
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Errorf("チェックサムの不一致がエラーにならない: %v", err)
	}

	noBin := extFiles("nobin", "1")
	delete(noBin, assetName("nobin"))
	f.addRelease("o/no-bin", "v1", noBin, false)
	_, err = InstallGitHub(context.Background(), Ref{Owner: "o", Repo: "no-bin"}, "", nil, false)
	if err == nil || !strings.Contains(err.Error(), "no build for") {
		t.Errorf("今の OS 向けのビルドが無いのにエラーにならない: %v", err)
	}

	f.addRelease("o/coll", "echo/v1", extFiles("other", "1"), false)
	_, err = InstallGitHub(context.Background(), Ref{Owner: "o", Repo: "coll", Name: "echo"}, "", nil, false)
	if err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Errorf("マニフェストの名前と指定が違うのにエラーにならない: %v", err)
	}

	_, err = InstallGitHub(context.Background(), Ref{Owner: "o", Repo: "missing"}, "", nil, false)
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("存在しないリポジトリがエラーにならない: %v", err)
	}
}
