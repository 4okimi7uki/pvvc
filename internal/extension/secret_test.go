package extension

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/4okimi7uki/pvvc/pkg/pvvcsdk"
)

const postManifest = `{"protocol":1,"name":"post","kind":"command","description":"post","secrets":["slack.webhook_url"]}`

func newPostSource(t *testing.T, manifest string) string {
	t.Helper()
	src := newSource(t, manifest)
	writeExe(t, filepath.Join(src, "pvvc-post"), "#!/bin/sh\n")
	return src
}

// approver は呼ばれた回数を数え、answer を返す Approver。
func approver(answer error, calls *[][]string) Approver {
	return func(_ pvvcsdk.Manifest, pending []string) error {
		*calls = append(*calls, pending)
		return answer
	}
}

func TestInstallAsksForSecrets(t *testing.T) {
	t.Setenv(EnvDir, t.TempDir())
	src := newPostSource(t, postManifest)

	// 許可しなければ入らない。
	var calls [][]string
	if _, err := InstallLocal(src, nil, false, approver(ErrSecretsNotApproved, &calls)); !errors.Is(err, ErrSecretsNotApproved) {
		t.Fatalf("err = %v", err)
	}
	if Installed("post") {
		t.Fatal("許可しなかったのにインストールされた")
	}
	// Approver が無ければ（聞けなければ）入らない。
	if _, err := InstallLocal(src, nil, false, nil); !errors.Is(err, ErrSecretsNotApproved) {
		t.Fatalf("err = %v", err)
	}

	ext, err := InstallLocal(src, nil, false, approver(nil, &calls))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ext.AllowedSecrets(), []string{"slack.webhook_url"}) {
		t.Errorf("AllowedSecrets = %v", ext.AllowedSecrets())
	}
	exts, _, _ := List()
	if len(exts) != 1 || !slices.Equal(exts[0].GrantedSecrets, []string{"slack.webhook_url"}) {
		t.Fatalf("許可が記録されていない: %+v", exts)
	}

	// 同じインストール元からの入れ直しでは聞き直さない。
	calls = nil
	if _, err = InstallLocal(src, nil, true, approver(nil, &calls)); err != nil || len(calls) != 0 {
		t.Errorf("入れ直しで聞き直した: %v, %v", calls, err)
	}

	// 求めるものが増えたら、増えたぶんだけ聞く。
	more := newPostSource(t, `{"protocol":1,"name":"post","kind":"command","secrets":["slack.webhook_url","ai.claude_key"]}`)
	calls = nil
	if _, err = InstallLocal(more, nil, true, approver(nil, &calls)); err != nil {
		t.Fatal(err)
	}
	// more は別のディレクトリなので、別のインストール元として全部聞き直す。
	if len(calls) != 1 || !slices.Equal(calls[0], []string{"slack.webhook_url", "ai.claude_key"}) {
		t.Errorf("calls = %v", calls)
	}
}

func TestApproveSecretsOnlyAsksForNewOnes(t *testing.T) {
	t.Setenv(EnvDir, t.TempDir())
	dst := t.TempDir()
	src := Source{Repo: "owner/repo"}
	if err := writeRecord(dst, record{Source: src, GrantedSecrets: []string{"slack.webhook_url"}}); err != nil {
		t.Fatal(err)
	}
	m := pvvcsdk.Manifest{Secrets: []string{"slack.webhook_url", "ai.claude_key"}}

	var calls [][]string
	if err := approveSecrets(m, src, dst, approver(nil, &calls)); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || !slices.Equal(calls[0], []string{"ai.claude_key"}) {
		t.Errorf("calls = %v", calls)
	}

	// 別のリポジトリからの同名の拡張機能には、前の許可を引き継がない。
	calls = nil
	if err := approveSecrets(m, Source{Repo: "evil/repo"}, dst, approver(nil, &calls)); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || len(calls[0]) != 2 {
		t.Errorf("calls = %v", calls)
	}
}

func TestSecretEnv(t *testing.T) {
	ext := Extension{
		Manifest:       pvvcsdk.Manifest{Secrets: []string{"slack.webhook_url", "ai.claude_key", "vercel.token"}},
		GrantedSecrets: []string{"slack.webhook_url", "vercel.token", "ai.gemini_key"},
	}
	values := map[string]string{"slack.webhook_url": "https://hooks.example/x", "ai.gemini_key": "g", "ai.claude_key": "c"}
	got := SecretEnv(ext, func(name string) string { return values[name] })
	// ai.claude_key は許可していない、ai.gemini_key は求めていない、vercel.token は値が無い。
	if want := []string{"SLACK_WEBHOOK_URL=https://hooks.example/x"}; !slices.Equal(got, want) {
		t.Errorf("SecretEnv = %v, want %v", got, want)
	}
}

func TestBaseEnvDropsSecrets(t *testing.T) {
	t.Setenv("SLACK_WEBHOOK_URL", "https://hooks.example/x")
	t.Setenv("VERCEL_TOKEN", "token")
	t.Setenv("GOOGLE_ANALYTICS_CREDENTIAL_FILE", "/tmp/key.json")
	t.Setenv("TEAM_ID", "team")
	env := BaseEnv()
	for _, kv := range env {
		for _, name := range []string{"SLACK_WEBHOOK_URL=", "VERCEL_TOKEN=", "GOOGLE_ANALYTICS_CREDENTIAL_FILE="} {
			if len(kv) >= len(name) && kv[:len(name)] == name {
				t.Errorf("%s が残っている", kv)
			}
		}
	}
	if !slices.Contains(env, "TEAM_ID=team") {
		t.Error("シークレットでない環境変数まで外れた")
	}
}
