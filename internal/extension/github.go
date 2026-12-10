package extension

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/4okimi7uki/pvvc/pkg/pvvcsdk"
	"github.com/4okimi7uki/pvvc/v2/internal/httpclient"
)

// GitHub の Releases からのインストール。
//
// リリースに置くアセット:
//
//	pvvc-extension.json            マニフェスト
//	pvvc-<name>_<GOOS>_<GOARCH>    実行ファイル（Windows は .exe 付き）
//	checksums.txt                  任意。"<sha256>  <ファイル名>" の行。あれば照合する
//
// 置き場所は 2 通り。
//
//	owner/repo         拡張機能ごとのリポジトリ。最新のリリースを使う
//	owner/repo/<name>  拡張機能をまとめたリポジトリ。タグ "<name>/v1.2.3" のうち最新を使う

// apiBase は GitHub API の URL。テストで差し替える。
var apiBase = "https://api.github.com"

// Ref は GitHub 上のインストール元。
type Ref struct {
	Owner string
	Repo  string
	// Name はまとめたリポジトリの中の拡張機能名。拡張機能ごとのリポジトリなら空。
	Name string
}

func (r Ref) String() string {
	s := r.Owner + "/" + r.Repo
	if r.Name != "" {
		s += "/" + r.Name
	}
	return s
}

// ParseRef は "owner/repo" / "owner/repo/<name>" を読む。
func ParseRef(s string) (Ref, error) {
	parts := strings.Split(s, "/")
	if len(parts) < 2 || len(parts) > 3 || slices.Contains(parts, "") {
		return Ref{}, fmt.Errorf("extension: %q is not owner/repo or owner/repo/<name>", s)
	}
	ref := Ref{Owner: parts[0], Repo: parts[1]}
	if len(parts) == 3 {
		ref.Name = parts[2]
	}
	return ref, nil
}

// tagPrefix はまとめたリポジトリでのタグの接頭辞。
func (r Ref) tagPrefix() string {
	if r.Name == "" {
		return ""
	}
	return r.Name + "/"
}

type release struct {
	TagName    string  `json:"tag_name"`
	Draft      bool    `json:"draft"`
	Prerelease bool    `json:"prerelease"`
	Assets     []asset `json:"assets"`
}

type asset struct {
	Name string `json:"name"`
	// URL は API のアセット URL。Accept: application/octet-stream で中身が返る。
	// browser_download_url と違ってトークンが効くので、private リポジトリでも取れる。
	URL string `json:"url"`
}

func (r release) asset(name string) (asset, bool) {
	for _, a := range r.Assets {
		if a.Name == name {
			return a, true
		}
	}
	return asset{}, false
}

// assetName は今の OS / CPU 向けの実行ファイルのアセット名。
func assetName(name string) string {
	s := fmt.Sprintf("pvvc-%s_%s_%s", name, runtime.GOOS, runtime.GOARCH)
	if runtime.GOOS == "windows" {
		s += ".exe"
	}
	return s
}

// ErrUpToDate は InstallOptions.CurrentTag と最新のリリースが同じこと（upgrade 用）。
var ErrUpToDate = errors.New("extension: already up to date")

// InstallOptions は InstallGitHub の指定。
type InstallOptions struct {
	// Pin が空なら最新のリリース、あればそのバージョン（例: v1.2.0）。
	Pin string
	// Reserved は使えない名前（組み込みのコマンドや Sink）。
	Reserved []string
	// Force なら同名を上書きする。
	Force bool
	// ExpectName があれば、マニフェストの名前がこれと違うときに止める（upgrade で別の拡張機能を上書きしないため）。
	ExpectName string
	// CurrentTag と見つかったリリースのタグが同じなら、何もせず ErrUpToDate を返す。
	CurrentTag string
	// Approve はシークレットの許可を確かめる（Approver）。nil なら、新しく求められたシークレットがあると失敗する。
	Approve Approver
}

// findRelease は ref のリリースを探す。pin が空なら最新、あればそのバージョン。
func findRelease(ctx context.Context, ref Ref, pin string) (release, error) {
	repoAPI := fmt.Sprintf("%s/repos/%s/%s", apiBase, ref.Owner, ref.Repo)

	if pin != "" {
		var rel release
		err := getJSON(ctx, repoAPI+"/releases/tags/"+ref.tagPrefix()+pin, &rel)
		return rel, err
	}
	if ref.Name == "" {
		var rel release
		err := getJSON(ctx, repoAPI+"/releases/latest", &rel)
		return rel, err
	}

	// まとめたリポジトリ: 新しい順に並ぶので、接頭辞が合う最初の正式リリースを使う。
	var rels []release
	if err := getJSON(ctx, repoAPI+"/releases?per_page=100", &rels); err != nil {
		return release{}, err
	}
	for _, rel := range rels {
		if !rel.Draft && !rel.Prerelease && strings.HasPrefix(rel.TagName, ref.tagPrefix()) {
			return rel, nil
		}
	}
	return release{}, fmt.Errorf("extension: no release tagged %s* in %s/%s", ref.tagPrefix(), ref.Owner, ref.Repo)
}

// InstallGitHub は GitHub の Releases から拡張機能をインストールする。
func InstallGitHub(ctx context.Context, ref Ref, opts InstallOptions) (Extension, error) {
	rel, err := findRelease(ctx, ref, opts.Pin)
	if err != nil {
		return Extension{}, err
	}
	if opts.CurrentTag != "" && rel.TagName == opts.CurrentTag {
		return Extension{}, ErrUpToDate
	}

	manifestAsset, ok := rel.asset(pvvcsdk.ManifestFile)
	if !ok {
		return Extension{}, fmt.Errorf("extension: release %s has no %s", rel.TagName, pvvcsdk.ManifestFile)
	}
	manifestBytes, err := download(ctx, manifestAsset.URL)
	if err != nil {
		return Extension{}, err
	}
	var m pvvcsdk.Manifest
	if err = json.Unmarshal(manifestBytes, &m); err != nil {
		return Extension{}, fmt.Errorf("extension: parse %s: %w", pvvcsdk.ManifestFile, err)
	}
	if ref.Name != "" && m.Name != ref.Name {
		return Extension{}, fmt.Errorf("extension: manifest name %q does not match %q", m.Name, ref.Name)
	}
	if opts.ExpectName != "" && m.Name != opts.ExpectName {
		return Extension{}, fmt.Errorf("extension: release %s is now named %q, not %q (remove and install it again)", rel.TagName, m.Name, opts.ExpectName)
	}
	if err = Validate(m); err != nil {
		return Extension{}, fmt.Errorf("extension: %w", err)
	}
	// 実行ファイルを落とす前に、入れられない場合は止める。
	if slices.Contains(opts.Reserved, m.Name) {
		return Extension{}, fmt.Errorf("extension: %q is a built-in name", m.Name)
	}
	if !opts.Force && Installed(m.Name) {
		return Extension{}, fmt.Errorf("extension: %q is already installed (use --force to overwrite)", m.Name)
	}

	binName := assetName(m.Name)
	binAsset, ok := rel.asset(binName)
	if !ok {
		return Extension{}, fmt.Errorf("extension: release %s has no build for %s/%s (%s)", rel.TagName, runtime.GOOS, runtime.GOARCH, binName)
	}
	bin, err := download(ctx, binAsset.URL)
	if err != nil {
		return Extension{}, err
	}

	if sumsAsset, ok := rel.asset("checksums.txt"); ok {
		sums, sumErr := download(ctx, sumsAsset.URL)
		if sumErr != nil {
			return Extension{}, sumErr
		}
		if err = verifyChecksums(sums, map[string][]byte{pvvcsdk.ManifestFile: manifestBytes, binName: bin}); err != nil {
			return Extension{}, err
		}
	}

	// 一時ディレクトリにローカルと同じ形で並べてから、同じ手順でインストールする。
	tmp, err := os.MkdirTemp("", "pvvc-extension-*")
	if err != nil {
		return Extension{}, fmt.Errorf("extension: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	// 実行ファイル名は executableName に揃える（マニフェストの executable は配布物では使わない）。
	m.Executable = ""
	if manifestBytes, err = json.MarshalIndent(m, "", "  "); err != nil {
		return Extension{}, err
	}
	if err = os.WriteFile(filepath.Join(tmp, pvvcsdk.ManifestFile), manifestBytes, 0o600); err != nil {
		return Extension{}, fmt.Errorf("extension: %w", err)
	}
	//nolint:gosec // G306: 実行ファイルは実行権限が必要
	if err = os.WriteFile(filepath.Join(tmp, executableName(m)), bin, 0o755); err != nil {
		return Extension{}, fmt.Errorf("extension: %w", err)
	}

	return install(tmp, Source{Repo: ref.String(), Tag: rel.TagName}, opts.Reserved, opts.Force, opts.Approve)
}

// verifyChecksums は checksums.txt と files（ファイル名 → 中身）を照合する。
// checksums.txt に載っていないファイルは照合しない。
func verifyChecksums(sums []byte, files map[string][]byte) error {
	want := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 2 {
			want[strings.TrimPrefix(fields[1], "*")] = strings.ToLower(fields[0])
		}
	}
	for name, b := range files {
		w, ok := want[name]
		if !ok {
			continue
		}
		got := sha256.Sum256(b)
		if hex.EncodeToString(got[:]) != w {
			return fmt.Errorf("extension: checksum mismatch for %s", name)
		}
	}
	return nil
}

// authorize は GH_TOKEN / GITHUB_TOKEN があれば付ける（レート制限の緩和と private リポジトリ用）。
// アセットのダウンロードは別ホストへリダイレクトされるが、Go の HTTP クライアントは
// ホストが変わるリダイレクトで Authorization を外すので、トークンが GitHub の外へ出ることはない。
func authorize(req *http.Request) {
	for _, k := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if t := os.Getenv(k); t != "" {
			req.Header.Set("Authorization", "Bearer "+t)
			return
		}
	}
}

func getJSON(ctx context.Context, url string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	authorize(req)

	resp, err := httpclient.New().Do(req)
	if err != nil {
		return fmt.Errorf("extension: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("extension: not found: %s", strings.TrimPrefix(url, apiBase))
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("extension: GitHub API %s: unexpected status %d", strings.TrimPrefix(url, apiBase), resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(v)
}

func download(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/octet-stream")
	authorize(req)

	resp, err := httpclient.New().Do(req)
	if err != nil {
		return nil, fmt.Errorf("extension: download %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("extension: download %s: unexpected status %d", url, resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}
