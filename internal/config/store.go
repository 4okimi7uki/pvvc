package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Dir は設定ディレクトリ（~/.config/pvvc）。
func Dir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("failed to get user home dir: %w", err)
	}
	return filepath.Join(home, ".config", "pvvc"), nil
}

// FilePath は config.toml のパス。
func FilePath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.toml"), nil
}

// File は config.toml の中身。知らないキーも残したまま読み書きする。
type File struct {
	Path string
	data map[string]any
}

// LoadFile は config.toml を読む。無ければ空の File を返す。
func LoadFile() (*File, error) {
	path, err := FilePath()
	if err != nil {
		return nil, err
	}
	f := &File{Path: path, data: map[string]any{}}

	//nolint:gosec // G304: 自分の設定ファイル
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", path, err)
	}
	if err := toml.Unmarshal(b, &f.data); err != nil {
		return nil, fmt.Errorf("failed to parse %s: %w", path, err)
	}
	return f, nil
}

// Exists は config.toml がディスクにあるか。
func (f *File) Exists() bool {
	_, err := os.Stat(f.Path)
	return err == nil
}

func splitKey(name string) (table, key string) {
	table, key, _ = strings.Cut(name, ".")
	return table, key
}

// Get は "table.key" の値。無ければ ""。
func (f *File) Get(name string) string {
	table, key := splitKey(name)
	t, ok := f.data[table].(map[string]any)
	if !ok {
		return ""
	}
	s, _ := t[key].(string)
	return s
}

// Has は "table.key" が空でない値で書かれているか。
func (f *File) Has(name string) bool { return f.Get(name) != "" }

// Set は "table.key" に値を入れる。
func (f *File) Set(name, value string) {
	table, key := splitKey(name)
	t, ok := f.data[table].(map[string]any)
	if !ok {
		t = map[string]any{}
		f.data[table] = t
	}
	t[key] = value
}

// Delete は "table.key" を消す。テーブルが空になればテーブルも消す。
func (f *File) Delete(name string) {
	table, key := splitKey(name)
	t, ok := f.data[table].(map[string]any)
	if !ok {
		return
	}
	delete(t, key)
	if len(t) == 0 {
		delete(f.data, table)
	}
}

// Save は config.toml を書く。シークレットの残りやパスを含みうるので 0600 にする。
func (f *File) Save() error {
	b, err := toml.Marshal(f.data)
	if err != nil {
		return fmt.Errorf("failed to encode config: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(f.Path), 0o700); err != nil {
		return fmt.Errorf("failed to create dir: %w", err)
	}
	if err := writeFileAtomic(f.Path, b); err != nil {
		return err
	}
	return nil
}

// writeFileAtomic は同じディレクトリの一時ファイルに書いてから置き換える（0600）。
func writeFileAtomic(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return fmt.Errorf("failed to write %s: %w", path, err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()

	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("failed to write %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("failed to write %s: %w", path, err)
	}
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		return fmt.Errorf("failed to write %s: %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("failed to write %s: %w", path, err)
	}
	return nil
}
