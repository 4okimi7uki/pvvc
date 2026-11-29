package config

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/joho/godotenv"
	"github.com/spf13/viper"
)

// Source は設定値をどこから読んだか。
type Source string

const (
	SourceNone           Source = ""
	SourceEnv            Source = "env"
	SourceDotEnv         Source = ".env"
	SourceKeyring        Source = "keychain"
	SourceCredentialFile Source = "credential_file" //nolint:gosec // G101: 出どころの名前で、値ではない
	SourceFile           Source = "config.toml"
)

// Value は解決した設定値。Err はキーチェーンやファイルを読めなかったときのエラー
// （そのときは次の候補にフォールバックした結果が入る）。
type Value struct {
	Key    Key
	Value  string
	Source Source
	Err    error
}

// Resolver は設定値を 環境変数（.env を含む）→ キーチェーン / GA4 の JSON ファイル → config.toml の順で解決する。
type Resolver struct {
	File   *File
	dotenv map[string]string
}

// NewResolver は config.toml と .env を読んで Resolver を作る。
func NewResolver() (*Resolver, error) {
	f, err := LoadFile()
	if err != nil {
		return nil, err
	}
	dotenv, _ := godotenv.Read()
	return &Resolver{File: f, dotenv: dotenv}, nil
}

// Resolve は設定項目の値と、その出どころを返す。
func (r *Resolver) Resolve(k Key) Value {
	if s := os.Getenv(k.Env); s != "" {
		src := SourceEnv
		// godotenv.Load は既にある環境変数を上書きしないので、値が同じなら .env から来たもの。
		if d, ok := r.dotenv[k.Env]; ok && d == s {
			src = SourceDotEnv
		}
		return Value{Key: k, Value: s, Source: src}
	}
	return r.Stored(k)
}

// Stored は環境変数を見ずに、保存されている値（キーチェーン / GA4 の JSON ファイル / config.toml）を返す。
func (r *Resolver) Stored(k Key) Value {
	var stored Value
	switch k.Storage {
	case StorageKeyring:
		s, err := keyringGet(k.Name)
		stored = Value{Key: k, Value: s, Source: SourceKeyring, Err: err}
	case StorageCredentialFile:
		if path := r.Resolve(mustKey(CredentialFileKey)).Value; path != "" {
			s, err := readCredentialFile(expandHome(path))
			stored = Value{Key: k, Value: s, Source: SourceCredentialFile, Err: err}
		}
	}
	if stored.Value != "" {
		return stored
	}

	if s := r.File.Get(k.Name); s != "" {
		return Value{Key: k, Value: s, Source: SourceFile, Err: stored.Err}
	}
	return Value{Key: k, Err: stored.Err}
}

// PlaintextSecrets は config.toml に平文で書かれているシークレットの名前。
func (r *Resolver) PlaintextSecrets() []string {
	var names []string
	for _, k := range Keys {
		if k.Secret() && r.File.Has(k.Name) {
			names = append(names, k.Name)
		}
	}
	return names
}

// LoadSecrets はキーチェーンと GA4 の JSON ファイルにあるシークレットを v に入れる。
// 環境変数が設定されているものはそちらを優先し、キーチェーンを読まない。
// 戻り値は利用者に伝える警告（平文のシークレット、キーチェーンを読めなかったなど）。
func LoadSecrets(v *viper.Viper) []string {
	r, err := NewResolver()
	if err != nil {
		return []string{err.Error()}
	}

	var warns []string
	for _, k := range Keys {
		if !k.Secret() {
			continue
		}
		val := r.Resolve(k)
		switch val.Source {
		case SourceKeyring, SourceCredentialFile:
			v.Set(k.Name, val.Value)
		}
		// キーチェーンが無い環境（CI など）では環境変数で渡すので、使えないこと自体は警告しない。
		if val.Err != nil && !errors.Is(val.Err, ErrKeyringUnavailable) {
			warns = append(warns, fmt.Sprintf("%s: %v", k.Name, val.Err))
		}
	}
	if names := r.PlaintextSecrets(); len(names) > 0 {
		warns = append(warns, fmt.Sprintf(
			"config.toml has secrets in plain text (%s) — run `pvvc config migrate` to move them to the OS keychain",
			strings.Join(names, ", ")))
	}
	return warns
}

func mustKey(name string) Key {
	k, ok := LookupKey(name)
	if !ok {
		panic("config: unknown key " + name)
	}
	return k
}

// expandHome は先頭の "~/" をホームディレクトリにする。
func expandHome(path string) string {
	rest, ok := strings.CutPrefix(path, "~/")
	if !ok {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	return home + string(os.PathSeparator) + rest
}
