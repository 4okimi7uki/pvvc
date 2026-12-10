// Package extension は拡張機能（pvvc-<name>）の読み込み・インストール・実行を担う。
//
// インストール先は <Dir>/<name>/ で、マニフェスト（pvvc-extension.json）と実行ファイルを置く。
// マニフェストの形式とやり取りの仕様は pkg/pvvcsdk にある。
package extension

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/4okimi7uki/pvvc/pkg/pvvcsdk"
	"github.com/4okimi7uki/pvvc/v2/internal/config"
	"github.com/4okimi7uki/pvvc/v2/internal/metrics"
)

// EnvDir はインストール先を差し替える環境変数（テストや複数環境の切り替え用）。
const EnvDir = "PVVC_EXTENSIONS_DIR"

// Extension はインストール済みの拡張機能。
type Extension struct {
	pvvcsdk.Manifest
	// Path はインストール先のディレクトリ。
	Path string `json:"path"`
	// Source はインストール元。インストール時に installFile へ記録する。
	Source Source `json:"source"`
	// GrantedSecrets は利用者が渡すのを許可したシークレット。インストール時に installFile へ記録する。
	GrantedSecrets []string `json:"granted_secrets,omitempty"`
}

// installFile はインストール元などを記録するファイル（拡張機能のディレクトリに置く）。
const installFile = "install.json"

// record は installFile の中身。Source を埋め込んで、以前の形式（Source だけ）とも読み書きをそろえる。
type record struct {
	Source
	GrantedSecrets []string `json:"granted_secrets,omitempty"`
}

// Source はインストール元。
type Source struct {
	// Repo は GitHub の owner/repo[/path]。ローカルから入れたときは "local"。
	Repo string `json:"repo"`
	// Path はローカルから入れたときの元のディレクトリ。
	Path string `json:"path,omitempty"`
	// Tag は GitHub から入れたときのリリースのタグ。
	Tag string `json:"tag,omitempty"`
}

// SourceLocal はローカルのディレクトリから入れたことを表す Repo。
const SourceLocal = "local"

func readRecord(dir string) record {
	var rec record
	//nolint:gosec // G304: 拡張機能のディレクトリにある記録を読むのが仕様
	if b, err := os.ReadFile(filepath.Join(dir, installFile)); err == nil {
		_ = json.Unmarshal(b, &rec)
	}
	return rec
}

func writeRecord(dir string, rec record) error {
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, installFile), append(b, '\n'), 0o600)
}

// Executable は実行ファイルのフルパス。
func (e Extension) Executable() string {
	return filepath.Join(e.Path, executableName(e.Manifest))
}

// Dir は拡張機能のインストール先。
// PVVC_EXTENSIONS_DIR → XDG_DATA_HOME/pvvc/extensions →（Windows）%LOCALAPPDATA%\pvvc\extensions
// →（それ以外）~/.local/share/pvvc/extensions の順に決める。
func Dir() (string, error) {
	if d := os.Getenv(EnvDir); d != "" {
		return d, nil
	}
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return filepath.Join(d, "pvvc", "extensions"), nil
	}
	if runtime.GOOS == "windows" {
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, "pvvc", "extensions"), nil
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("extension: resolve install dir: %w", err)
	}
	return filepath.Join(home, ".local", "share", "pvvc", "extensions"), nil
}

var namePattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// Validate はマニフェストが今の pvvc で使えるかを確かめる。
func Validate(m pvvcsdk.Manifest) error {
	if m.Protocol != pvvcsdk.Protocol {
		return fmt.Errorf("protocol %d is not supported (want %d)", m.Protocol, pvvcsdk.Protocol)
	}
	if !namePattern.MatchString(m.Name) {
		return fmt.Errorf("invalid name %q (use lowercase letters, digits, and -)", m.Name)
	}
	// executable はインストール先のディレクトリの中のファイル名だけを許す（../ で外に出させない）。
	if e := m.Executable; e != "" && (strings.ContainsAny(e, `/\`) || e == "." || e == "..") {
		return fmt.Errorf("invalid executable %q (use a file name without directories)", e)
	}
	for _, name := range m.Secrets {
		if k, ok := config.LookupKey(name); !ok || !k.Secret() {
			return fmt.Errorf("unknown secret %q (use one of %s)", name, strings.Join(secretNames(), ", "))
		}
	}
	switch m.Kind {
	case pvvcsdk.KindCommand:
		if len(m.RequiredFields) > 0 {
			return fmt.Errorf("required_fields is only for notify / file extensions")
		}
	case pvvcsdk.KindNotify, pvvcsdk.KindFile:
		for _, f := range m.RequiredFields {
			if _, ok := metrics.Lookup(f); !ok {
				return fmt.Errorf("unknown required field %q", f)
			}
		}
	default:
		return fmt.Errorf("invalid kind %q (use %s, %s, or %s)", m.Kind, pvvcsdk.KindCommand, pvvcsdk.KindNotify, pvvcsdk.KindFile)
	}
	return nil
}

func executableName(m pvvcsdk.Manifest) string {
	name := m.Executable
	if name == "" {
		name = "pvvc-" + m.Name
	}
	if runtime.GOOS == "windows" && filepath.Ext(name) == "" {
		name += ".exe"
	}
	return name
}

// ReadManifest は dir の pvvc-extension.json を読む（検証はしない）。
func ReadManifest(dir string) (pvvcsdk.Manifest, error) {
	var m pvvcsdk.Manifest
	//nolint:gosec // G304: 拡張機能のディレクトリにあるマニフェストを読むのが仕様
	b, err := os.ReadFile(filepath.Join(dir, pvvcsdk.ManifestFile))
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, fmt.Errorf("parse %s: %w", pvvcsdk.ManifestFile, err)
	}
	return m, nil
}

// Problem は読み込めなかった拡張機能と理由。呼び出し側が警告として出す。
type Problem struct {
	// Name はディレクトリ名（マニフェストが読めなくても分かる名前）。
	Name   string
	Path   string
	Source Source
	Err    error
}

func (p Problem) Error() string { return fmt.Sprintf("extension %s: %v", p.Path, p.Err) }

// List はインストール済みの拡張機能を名前順に返す。
// 壊れている・今の pvvc に合わないものは Problem として別に返し、残りは使えるようにする。
func List() ([]Extension, []Problem, error) {
	root, err := Dir()
	if err != nil {
		return nil, nil, err
	}
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("extension: read %s: %w", root, err)
	}

	var (
		out      []Extension
		problems []Problem
	)
	for _, e := range entries {
		// "." で始まるのはインストール途中の作業用ディレクトリ。
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		dir := filepath.Join(root, e.Name())
		m, err := ReadManifest(dir)
		if err == nil {
			err = Validate(m)
		}
		if err == nil && m.Name != e.Name() {
			err = fmt.Errorf("manifest name %q does not match directory %q", m.Name, e.Name())
		}
		if err != nil {
			problems = append(problems, Problem{Name: e.Name(), Path: dir, Source: readRecord(dir).Source, Err: err})
			continue
		}
		rec := readRecord(dir)
		out = append(out, Extension{Manifest: m, Path: dir, Source: rec.Source, GrantedSecrets: rec.GrantedSecrets})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, problems, nil
}

// Find は名前でインストール済みの拡張機能を引く。
func Find(name string) (Extension, bool, error) {
	exts, _, err := List()
	if err != nil {
		return Extension{}, false, err
	}
	i := slices.IndexFunc(exts, func(e Extension) bool { return e.Name == name })
	if i < 0 {
		return Extension{}, false, nil
	}
	return exts[i], true, nil
}

// Approver は、拡張機能が求めるシークレットのうちまだ許可していないもの（pending）を利用者に確かめる。
// 許可すれば nil、断ればエラーを返す（インストールは中止され、元の拡張機能はそのまま残る）。
type Approver func(m pvvcsdk.Manifest, pending []string) error

// InstallLocal は src ディレクトリ（マニフェストと実行ファイルを含む）からインストールする。
// reserved は使えない名前（組み込みのコマンドや Sink）。force なら同名を上書きする。
func InstallLocal(src string, reserved []string, force bool, approve Approver) (Extension, error) {
	abs, err := filepath.Abs(src)
	if err != nil {
		abs = src
	}
	return install(src, Source{Repo: SourceLocal, Path: abs}, reserved, force, approve)
}

// install は src（マニフェストと実行ファイルを並べたディレクトリ）からインストールし、source を記録する。
// マニフェストが求めるシークレットに前回までの許可で足りないものがあれば、approve で確かめる。
func install(src string, source Source, reserved []string, force bool, approve Approver) (Extension, error) {
	m, err := ReadManifest(src)
	if err != nil {
		return Extension{}, fmt.Errorf("extension: %w", err)
	}
	if err = Validate(m); err != nil {
		return Extension{}, fmt.Errorf("extension: %w", err)
	}
	if slices.Contains(reserved, m.Name) {
		return Extension{}, fmt.Errorf("extension: %q is a built-in name", m.Name)
	}
	exe := filepath.Join(src, executableName(m))
	if info, statErr := os.Stat(exe); statErr != nil || info.IsDir() {
		return Extension{}, fmt.Errorf("extension: executable %s not found", exe)
	}

	root, err := Dir()
	if err != nil {
		return Extension{}, err
	}
	dst := filepath.Join(root, m.Name)
	if !force && Installed(m.Name) {
		return Extension{}, fmt.Errorf("extension: %q is already installed (use --force to overwrite)", m.Name)
	}
	if err = approveSecrets(m, source, dst, approve); err != nil {
		return Extension{}, err
	}
	if err = os.MkdirAll(root, 0o750); err != nil {
		return Extension{}, fmt.Errorf("extension: %w", err)
	}

	// 作業用ディレクトリにそろえてから入れ替える。途中で失敗しても、元の拡張機能は残る。
	// src がインストール済みのディレクトリ自身（--force での入れ直し）でも、先にコピーするので壊れない。
	stage, err := os.MkdirTemp(root, "."+m.Name+"-")
	if err != nil {
		return Extension{}, fmt.Errorf("extension: %w", err)
	}
	defer func() { _ = os.RemoveAll(stage) }()

	if err = copyFile(filepath.Join(src, pvvcsdk.ManifestFile), filepath.Join(stage, pvvcsdk.ManifestFile), 0o644); err != nil {
		return Extension{}, err
	}
	if err = copyFile(exe, filepath.Join(stage, executableName(m)), 0o755); err != nil {
		return Extension{}, err
	}
	// 許可が済んだので、求めているシークレットがそのまま許可済みになる（求めなくなったものは外れる）。
	granted := slices.Clone(m.Secrets)
	if err = writeRecord(stage, record{Source: source, GrantedSecrets: granted}); err != nil {
		return Extension{}, fmt.Errorf("extension: %w", err)
	}
	if err = replaceDir(stage, dst); err != nil {
		return Extension{}, err
	}
	return Extension{Manifest: m, Path: dst, Source: source, GrantedSecrets: granted}, nil
}

// replaceDir は dst を stage で置き換える。dst があれば退避してから入れ替え、失敗したら戻す。
func replaceDir(stage, dst string) error {
	old := ""
	if _, err := os.Stat(dst); err == nil {
		old = stage + ".old"
		if err := os.Rename(dst, old); err != nil {
			return fmt.Errorf("extension: move old %s: %w", dst, err)
		}
	}
	if err := os.Rename(stage, dst); err != nil {
		if old != "" {
			_ = os.Rename(old, dst)
		}
		return fmt.Errorf("extension: %w", err)
	}
	if old != "" {
		_ = os.RemoveAll(old)
	}
	return nil
}

// Installed は name のディレクトリがあるか（マニフェストが壊れていても true）。
func Installed(name string) bool {
	if !namePattern.MatchString(name) {
		return false
	}
	root, err := Dir()
	if err != nil {
		return false
	}
	info, err := os.Stat(filepath.Join(root, name))
	return err == nil && info.IsDir()
}

// Remove はインストール済みの拡張機能を消す。
// マニフェストが壊れていても（今の pvvc に合わなくなっても）消せるよう、ディレクトリ名で引く。
func Remove(name string) error {
	if !Installed(name) {
		return fmt.Errorf("extension: %q is not installed", name)
	}
	root, err := Dir()
	if err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(root, name))
}

func copyFile(src, dst string, perm os.FileMode) error {
	//nolint:gosec // G304: インストール元として指定されたファイル
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("extension: %w", err)
	}
	defer func() { _ = in.Close() }()

	//nolint:gosec // G302/G304: 実行ファイルは実行権限が必要
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return fmt.Errorf("extension: %w", err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return fmt.Errorf("extension: copy %s: %w", src, err)
	}
	return out.Close()
}

// Command は拡張機能を実行する exec.Cmd。標準入出力は呼び出し側でつなぐ。
// ctx が切れたらプロセスを止める。環境変数に PVVC_BIN などを足す（pkg/pvvcsdk の Env* を参照）。
// secrets は許可済みのシークレットの環境変数（SecretEnv）。それ以外のシークレットの環境変数は外す。
func Command(ctx context.Context, ext Extension, version string, secrets []string, args ...string) *exec.Cmd {
	//nolint:gosec // G204: インストール済みの拡張機能を実行するのが仕様
	cmd := exec.CommandContext(ctx, ext.Executable(), args...)
	cmd.Env = append(append(BaseEnv(), Env(version, ext.Path)...), secrets...)
	return cmd
}

// Env は拡張機能に渡す環境変数。extDir は PATH 上の拡張機能のように無い場合は空でよい。
func Env(version, extDir string) []string {
	self, _ := os.Executable()
	env := []string{
		pvvcsdk.EnvBin + "=" + self,
		pvvcsdk.EnvVersion + "=" + version,
		fmt.Sprintf("%s=%d", pvvcsdk.EnvProtocol, pvvcsdk.Protocol),
	}
	if extDir != "" {
		env = append(env, pvvcsdk.EnvExtensionDir+"="+extDir)
	}
	return env
}
