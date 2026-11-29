package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/zalando/go-keyring"
)

// keyringService はキーチェーンの項目のサービス名。アカウント名に設定項目の名前を使う。
const keyringService = "pvvc"

// credentialFileName は GA4 のサービスアカウントの JSON を置くファイル名（設定ディレクトリ内）。
const credentialFileName = "ga4-credential.json" //nolint:gosec // G101: ファイル名

// ErrKeyringUnavailable は OS のキーチェーンが使えないこと（ヘッドレスの Linux など）。
var ErrKeyringUnavailable = errors.New("the OS keychain is not available")

// keyringAvailable は、キーチェーンを呼んでよいか。Linux では D-Bus のセッションが無いと
// Secret Service に届かず、接続のために dbus-launch を起動しようとするので呼ばない。
func keyringAvailable() bool {
	return runtime.GOOS != "linux" || os.Getenv("DBUS_SESSION_BUS_ADDRESS") != ""
}

func keyringGet(name string) (string, error) {
	if !keyringAvailable() {
		return "", ErrKeyringUnavailable
	}
	s, err := keyring.Get(keyringService, name)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrKeyringUnavailable, err)
	}
	return s, nil
}

func keyringSet(name, value string) error {
	if !keyringAvailable() {
		return ErrKeyringUnavailable
	}
	if err := keyring.Set(keyringService, name, value); err != nil {
		return fmt.Errorf("%w: %w", ErrKeyringUnavailable, err)
	}
	return nil
}

func keyringDelete(name string) error {
	if !keyringAvailable() {
		return ErrKeyringUnavailable
	}
	err := keyring.Delete(keyringService, name)
	if err == nil || errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return fmt.Errorf("%w: %w", ErrKeyringUnavailable, err)
}

// DefaultCredentialFile は GA4 のサービスアカウントの JSON を保存するパス。
func DefaultCredentialFile() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, credentialFileName), nil
}

func readCredentialFile(path string) (string, error) {
	//nolint:gosec // G304: 利用者が設定したパス
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("failed to read GA4 credential file: %w", err)
	}
	return string(b), nil
}

func writeCredentialFile(path, value string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("failed to create dir: %w", err)
	}
	return writeFileAtomic(path, []byte(value))
}
