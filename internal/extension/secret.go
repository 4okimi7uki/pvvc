package extension

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/4okimi7uki/pvvc/pkg/pvvcsdk"
	"github.com/4okimi7uki/pvvc/v2/internal/config"
)

// シークレットを拡張機能に渡す仕組み。
//
//   - マニフェストの secrets で、受け取りたいシークレットを宣言する
//   - インストール（と、求めるものが増えたアップグレード）のときに利用者が許可する。許可は installFile に残す
//   - 実行時は、許可済みのシークレットだけを pvvc の環境変数名（例: SLACK_WEBHOOK_URL）で渡す。
//     pvvc を呼んだ環境にあるシークレットの環境変数も、許可していなければ外す
//
// 拡張機能は利用者の権限で動くので、悪意のある拡張機能を止める仕組みではない。
// 「どの拡張機能にどのシークレットを渡すか」を利用者が見て決められるようにするためのもの。

// ErrSecretsNotApproved は、求められたシークレットを許可しなかった（できなかった）こと。
var ErrSecretsNotApproved = fmt.Errorf("extension: secrets were not approved")

// secretNames はマニフェストの secrets に書けるキー。
func secretNames() []string {
	var out []string
	for _, k := range config.Keys {
		if k.Secret() {
			out = append(out, k.Name)
		}
	}
	return out
}

// approveSecrets は m が求めるシークレットのうち、前回までに許可していないものを approve で確かめる。
// 前回の許可は、同じインストール元から入れたときだけ引き継ぐ（同じ名前の別物に渡さないため）。
func approveSecrets(m pvvcsdk.Manifest, source Source, dst string, approve Approver) error {
	var prev []string
	if old := readRecord(dst); sameSource(old.Source, source) {
		prev = old.GrantedSecrets
	}
	var pending []string
	for _, name := range m.Secrets {
		if !slices.Contains(prev, name) && !slices.Contains(pending, name) {
			pending = append(pending, name)
		}
	}
	if len(pending) == 0 {
		return nil
	}
	if approve == nil {
		return fmt.Errorf("%w: %s", ErrSecretsNotApproved, strings.Join(pending, ", "))
	}
	return approve(m, pending)
}

func sameSource(a, b Source) bool {
	if a.Repo == "" || a.Repo != b.Repo {
		return false
	}
	return a.Repo != SourceLocal || a.Path == b.Path
}

// AllowedSecrets はマニフェストが求めていて、利用者が許可したシークレット。
func (e Extension) AllowedSecrets() []string {
	var out []string
	for _, name := range e.Secrets {
		if slices.Contains(e.GrantedSecrets, name) {
			out = append(out, name)
		}
	}
	return out
}

// SecretEnv は許可済みのシークレットを "ENV=value" にする。get は設定の値を引く（cfg.GetString など）。
// 値が空のものは渡さない。
func SecretEnv(e Extension, get func(name string) string) []string {
	var env []string
	for _, name := range e.AllowedSecrets() {
		k, ok := config.LookupKey(name)
		if !ok {
			continue
		}
		if v := get(name); v != "" {
			env = append(env, k.Env+"="+v)
		}
	}
	return env
}

// BaseEnv は拡張機能に渡す環境変数のもと。pvvc の環境変数のうち、シークレット（と GA4 の認証情報ファイルのパス）を外す。
// 許可済みのシークレットは SecretEnv で足し直す。
func BaseEnv() []string {
	var secretEnv []string
	for _, k := range config.Keys {
		if k.Secret() || k.Name == config.CredentialFileKey {
			secretEnv = append(secretEnv, k.Env)
		}
	}
	var out []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if !slices.Contains(secretEnv, name) {
			out = append(out, kv)
		}
	}
	return out
}
