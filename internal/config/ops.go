package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"
)

// Set は設定項目を保存する。シークレットはキーチェーン（GA4 の JSON はファイル）に、
// それ以外は config.toml に書く。config.toml に平文で残っていたシークレットは消す。
func Set(f *File, name, value string) error {
	k, ok := LookupKey(name)
	if !ok {
		return fmt.Errorf("unknown config key: %s", name)
	}
	if err := Store(f, k, value); err != nil {
		return err
	}
	return f.Save()
}

// Store は値を保存先に書き、f（config.toml）を更新する。f の保存（Save）は呼び出し元が行う。
// GA4 の JSON は常に DefaultCredentialFile に書く（利用者が指定した別のファイルは書き換えない）。
func Store(f *File, k Key, value string) error {
	switch k.Storage {
	case StorageKeyring:
		if err := keyringSet(k.Name, value); err != nil {
			return err
		}
		// 読み戻して確かめてから平文を消す。
		got, err := keyringGet(k.Name)
		if err != nil {
			return err
		}
		if got != value {
			return fmt.Errorf("%s: the value read back from the OS keychain does not match", k.Name)
		}
		f.Delete(k.Name)

	case StorageCredentialFile:
		if !json.Valid([]byte(value)) {
			return fmt.Errorf("%s: not valid JSON (pass the service account key file's content)", k.Name)
		}
		path, err := DefaultCredentialFile()
		if err != nil {
			return err
		}
		if err := writeCredentialFile(path, value); err != nil {
			return err
		}
		f.Set(CredentialFileKey, path)
		f.Delete(k.Name)

	default:
		f.Set(k.Name, value)
	}
	return nil
}

// Unset は設定項目を消す。GA4 の JSON は pvvc が作ったファイル（DefaultCredentialFile）だけを消し、
// 利用者が指定したファイルはそのまま残して参照だけを外す。
func Unset(f *File, name string) error {
	k, ok := LookupKey(name)
	if !ok {
		return fmt.Errorf("unknown config key: %s", name)
	}
	switch k.Storage {
	case StorageKeyring:
		if err := keyringDelete(k.Name); err != nil {
			return err
		}
	case StorageCredentialFile:
		if path := f.Get(CredentialFileKey); path != "" {
			if def, err := DefaultCredentialFile(); err == nil && expandHome(path) == def {
				if err := os.Remove(def); err != nil && !errors.Is(err, fs.ErrNotExist) {
					return fmt.Errorf("failed to remove %s: %w", def, err)
				}
			}
			f.Delete(CredentialFileKey)
		}
	}
	f.Delete(k.Name)
	return f.Save()
}

// Change は migrate が行う（行った）変更の 1 つ。
type Change struct {
	Key         string `json:"key,omitempty"`
	Description string `json:"description"`
}

// MigrateResult は migrate の結果。
type MigrateResult struct {
	Changes []Change `json:"changes"`
	// Backup は変更前の config.toml のコピー。変更が無ければ空。
	Backup string `json:"backup,omitempty"`
	DryRun bool   `json:"dry_run"`
}

// Migrate は v1 の config.toml を v2 の形にする。
//   - 平文のシークレットをキーチェーン（GA4 の JSON はファイル）に移して config.toml から消す
//   - 非推奨の vercel.project_id を vercel.project_ids に移す
//   - config.toml の権限を 0600 にする
//
// 変更する前に config.toml を 0600 のバックアップに写す。何度実行しても同じ結果になり、
// 移すものが無ければ何もしない。dryRun なら変更の一覧だけを返す。
func Migrate(f *File, dryRun bool) (*MigrateResult, error) {
	res := &MigrateResult{DryRun: dryRun, Changes: []Change{}}
	if !f.Exists() {
		return res, nil
	}

	var moves []Key
	for _, k := range Keys {
		if !k.Secret() || !f.Has(k.Name) {
			continue
		}
		moves = append(moves, k)
		to := "the OS keychain"
		if k.Storage == StorageCredentialFile {
			to = "a credential file (0600)"
		}
		res.Changes = append(res.Changes, Change{Key: k.Name, Description: "move from config.toml to " + to})
	}

	moveProjectID := f.Has("vercel.project_id") && !f.Has("vercel.project_ids")
	if moveProjectID {
		res.Changes = append(res.Changes, Change{Key: "vercel.project_id", Description: "rename to vercel.project_ids"})
	}

	info, err := os.Stat(f.Path)
	if err != nil {
		return nil, fmt.Errorf("failed to stat %s: %w", f.Path, err)
	}
	if info.Mode().Perm() != 0o600 {
		res.Changes = append(res.Changes, Change{Description: fmt.Sprintf("restrict config.toml permissions to 0600 (now %04o)", info.Mode().Perm())})
	}

	if dryRun || len(res.Changes) == 0 {
		return res, nil
	}

	if len(moves) == 0 && !moveProjectID {
		// 権限だけなら書き直さない（書式やコメントを崩さない）。
		if err = os.Chmod(f.Path, 0o600); err != nil {
			return nil, fmt.Errorf("failed to chmod %s: %w", f.Path, err)
		}
		return res, nil
	}

	backup, err := backupFile(f.Path)
	if err != nil {
		return nil, err
	}
	res.Backup = backup

	// 1 つでも保存に失敗したら config.toml は書き換えない（平文のまま残す）。
	// 何も変えていないので、平文を含むバックアップも消す。
	for _, k := range moves {
		if err := Store(f, k, f.Get(k.Name)); err != nil {
			_ = os.Remove(backup)
			return nil, fmt.Errorf("%s: %w", k.Name, err)
		}
	}
	if moveProjectID {
		f.Set("vercel.project_ids", f.Get("vercel.project_id"))
		f.Delete("vercel.project_id")
	}
	if err := f.Save(); err != nil {
		return nil, err
	}
	return res, nil
}

// backupFile は path を path.v1-<日時>.bak に 0600 で写す。
func backupFile(path string) (string, error) {
	//nolint:gosec // G304: 自分の設定ファイル
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("failed to read %s: %w", path, err)
	}
	backup := fmt.Sprintf("%s.v1-%s.bak", path, time.Now().Format("20060102-150405"))
	if err := writeFileAtomic(backup, b); err != nil {
		return "", err
	}
	return backup, nil
}
