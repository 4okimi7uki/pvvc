package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
	"github.com/zalando/go-keyring"
)

const credJSON = `{"type":"service_account","project_id":"p"}`

// setup はホームディレクトリを一時ディレクトリにし、キーチェーンをメモリ上のものに差し替える。
// 設定項目の環境変数も空にする。
func setup(t *testing.T) string {
	t.Helper()
	keyring.MockInit()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "mock") // Linux でもモックのキーチェーンを使う
	t.Chdir(t.TempDir())                         // カレントディレクトリの .env を読まない
	for _, k := range Keys {
		t.Setenv(k.Env, "")
	}
	return home
}

func writeConfig(t *testing.T, home, content string, perm os.FileMode) string {
	t.Helper()
	dir := filepath.Join(home, ".config", "pvvc")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatal(err)
	}
	return path
}

const v1Config = `[vercel]
token = "vt"
team_id = "team"
project_id = "prj_1"

[ga4]
property_id = "123"
credential = '` + credJSON + `'

[ai]
gemini_key = "gk"

[slack]
webhook_url = "https://hooks.example/x"

[service]
name = "Site"
`

func TestMigrate(t *testing.T) {
	home := setup(t)
	path := writeConfig(t, home, v1Config, 0o644)

	f, err := LoadFile()
	if err != nil {
		t.Fatal(err)
	}

	// dry run は何も変えない
	res, err := Migrate(f, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Changes) != 6 { // 4 secrets + project_id + chmod
		t.Fatalf("dry run changes = %+v", res.Changes)
	}
	if got, _ := keyring.Get(keyringService, "vercel.token"); got != "" {
		t.Fatal("dry run wrote to the keychain")
	}

	res, err = Migrate(f, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Backup == "" {
		t.Fatal("no backup")
	}
	if b, _ := os.ReadFile(res.Backup); string(b) != v1Config {
		t.Error("backup differs from the original")
	}
	for _, p := range []string{path, res.Backup} {
		if info, _ := os.Stat(p); info.Mode().Perm() != 0o600 {
			t.Errorf("%s perm = %o", p, info.Mode().Perm())
		}
	}

	b, _ := os.ReadFile(path)
	for _, secret := range []string{"vt", "gk", "hooks.example", "service_account"} {
		if strings.Contains(string(b), secret) {
			t.Errorf("config.toml still has %q:\n%s", secret, b)
		}
	}

	r, err := NewResolver()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]struct {
		value  string
		source Source
	}{
		"vercel.token":       {"vt", SourceKeyring},
		"ai.gemini_key":      {"gk", SourceKeyring},
		"slack.webhook_url":  {"https://hooks.example/x", SourceKeyring},
		GA4CredentialKey:     {credJSON, SourceCredentialFile},
		"vercel.project_ids": {"prj_1", SourceFile},
		"vercel.project_id":  {"", SourceNone},
		"service.name":       {"Site", SourceFile},
	}
	for name, w := range want {
		v := r.Resolve(mustKey(name))
		if v.Value != w.value || v.Source != w.source || v.Err != nil {
			t.Errorf("%s = %q from %q (err %v), want %q from %q", name, v.Value, v.Source, v.Err, w.value, w.source)
		}
	}
	if names := r.PlaintextSecrets(); len(names) != 0 {
		t.Errorf("plaintext secrets left: %v", names)
	}

	// 2 回目は何もしない
	f, _ = LoadFile()
	res, err = Migrate(f, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Changes) != 0 || res.Backup != "" {
		t.Errorf("second run = %+v", res)
	}
}

func TestMigrateKeyringFailureKeepsConfig(t *testing.T) {
	home := setup(t)
	path := writeConfig(t, home, v1Config, 0o600)
	keyring.MockInitWithError(os.ErrPermission)

	f, _ := LoadFile()
	if _, err := Migrate(f, false); err == nil {
		t.Fatal("expected an error")
	}
	if b, _ := os.ReadFile(path); string(b) != v1Config {
		t.Error("config.toml was changed after a failure")
	}
	if backups, _ := filepath.Glob(path + ".v1-*.bak"); len(backups) != 0 {
		t.Errorf("backup left after a failure: %v", backups)
	}
}

func TestResolveOrder(t *testing.T) {
	home := setup(t)
	writeConfig(t, home, "[vercel]\ntoken = \"from-toml\"\n", 0o600)

	r, _ := NewResolver()
	k := mustKey("vercel.token")
	if v := r.Resolve(k); v.Value != "from-toml" || v.Source != SourceFile {
		t.Errorf("toml: %+v", v)
	}

	_ = keyring.Set(keyringService, k.Name, "from-keychain")
	if v := r.Resolve(k); v.Value != "from-keychain" || v.Source != SourceKeyring {
		t.Errorf("keychain: %+v", v)
	}

	t.Setenv("VERCEL_TOKEN", "from-env")
	if v := r.Resolve(k); v.Value != "from-env" || v.Source != SourceEnv {
		t.Errorf("env: %+v", v)
	}
	if v := r.Stored(k); v.Value != "from-keychain" {
		t.Errorf("stored: %+v", v)
	}
}

func TestLoadSecrets(t *testing.T) {
	home := setup(t)
	writeConfig(t, home, "[ai]\nclaude_key = \"plain\"\n", 0o600)
	_ = keyring.Set(keyringService, "vercel.token", "kc")
	t.Setenv("GEMINI_API_KEY", "env-gk")
	_ = keyring.Set(keyringService, "ai.gemini_key", "kc-gk")

	v := New()
	warns := LoadSecrets(v)

	if got := v.GetString("vercel.token"); got != "kc" {
		t.Errorf("vercel.token = %q", got)
	}
	if got := v.GetString("ai.gemini_key"); got != "env-gk" {
		t.Errorf("env must win over the keychain: ai.gemini_key = %q", got)
	}
	if got := v.GetString("ai.claude_key"); got != "plain" {
		t.Errorf("toml fallback: ai.claude_key = %q", got)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "ai.claude_key") {
		t.Errorf("warnings = %v", warns)
	}
}

func TestLoadSecretsWithoutKeyring(t *testing.T) {
	setup(t)
	keyring.MockInitWithError(os.ErrPermission)
	t.Setenv("VERCEL_TOKEN", "env")

	v := viper.New()
	if warns := LoadSecrets(v); len(warns) != 0 {
		t.Errorf("an unavailable keychain must not warn (CI uses env vars): %v", warns)
	}
}

func TestSetAndUnset(t *testing.T) {
	setup(t)
	f, _ := LoadFile()

	if err := Set(f, "vercel.token", "tok"); err != nil {
		t.Fatal(err)
	}
	if err := Set(f, "service.name", "My Site"); err != nil {
		t.Fatal(err)
	}
	if err := Set(f, GA4CredentialKey, "not json"); err == nil {
		t.Error("invalid JSON must be rejected")
	}
	if err := Set(f, GA4CredentialKey, credJSON); err != nil {
		t.Fatal(err)
	}

	r, _ := NewResolver()
	if v := r.Resolve(mustKey("vercel.token")); v.Value != "tok" || v.Source != SourceKeyring {
		t.Errorf("token: %+v", v)
	}
	if v := r.Resolve(mustKey(GA4CredentialKey)); v.Value != credJSON || v.Source != SourceCredentialFile {
		t.Errorf("credential: %+v", v)
	}
	if r.File.Has("vercel.token") {
		t.Error("secret written to config.toml")
	}
	def, _ := DefaultCredentialFile()
	if info, err := os.Stat(def); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("credential file: %v %v", info, err)
	}

	f, _ = LoadFile()
	if err := Unset(f, "vercel.token"); err != nil {
		t.Fatal(err)
	}
	if err := Unset(f, GA4CredentialKey); err != nil {
		t.Fatal(err)
	}
	r, _ = NewResolver()
	if v := r.Resolve(mustKey("vercel.token")); v.Value != "" {
		t.Errorf("token after unset: %+v", v)
	}
	if v := r.Resolve(mustKey(GA4CredentialKey)); v.Value != "" {
		t.Errorf("credential after unset: %+v", v)
	}
	if _, err := os.Stat(def); !os.IsNotExist(err) {
		t.Error("credential file not removed")
	}
	if r.File.Get("service.name") != "My Site" {
		t.Error("unrelated key lost")
	}
}

func TestUnsetKeepsUserCredentialFile(t *testing.T) {
	home := setup(t)
	own := filepath.Join(home, "key.json")
	if err := os.WriteFile(own, []byte(credJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, home, "[ga4]\ncredential_file = \""+own+"\"\n", 0o600)

	r, _ := NewResolver()
	if v := r.Resolve(mustKey(GA4CredentialKey)); v.Value != credJSON {
		t.Fatalf("credential via credential_file: %+v", v)
	}

	f, _ := LoadFile()
	if err := Unset(f, GA4CredentialKey); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(own); err != nil {
		t.Error("a credential file the user pointed to must not be deleted")
	}
}
