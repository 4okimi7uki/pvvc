package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/charmbracelet/huh"

	"github.com/4okimi7uki/pvvc/v2/internal/config"
	"github.com/4okimi7uki/pvvc/v2/internal/ui"
)

// setupValues は pvvc init のフォームの入力値。
type setupValues struct {
	vercelToken, teamID, projectIDs, projectURL string
	propertyID, credential                      string
	geminiKey, claudeKey, webhookURL            string
	serviceName, serviceURL                     string
}

// fields は入力値と設定項目の対応。
func (s *setupValues) fields() map[string]*string {
	return map[string]*string{
		"vercel.token":       &s.vercelToken,
		"vercel.team_id":     &s.teamID,
		"vercel.project_ids": &s.projectIDs,
		"vercel.project_url": &s.projectURL,
		"ga4.property_id":    &s.propertyID,
		"ai.gemini_key":      &s.geminiKey,
		"ai.claude_key":      &s.claudeKey,
		"slack.webhook_url":  &s.webhookURL,
		"service.name":       &s.serviceName,
		"service.url":        &s.serviceURL,
	}
}

// RunSetup は対話形式で設定を入力してもらい、シークレットは OS のキーチェーン（GA4 の JSON はファイル）に、
// それ以外は config.toml に保存する。保存済みの値（環境変数は除く）を初期値にする。
func RunSetup() error {
	r, err := config.NewResolver()
	if err != nil {
		return err
	}
	f := r.File

	var vals setupValues
	initial := map[string]string{}
	for name, p := range vals.fields() {
		k, _ := config.LookupKey(name)
		*p = r.Stored(k).Value
		initial[name] = *p
	}
	// v1 の単一の project_id は project_ids として入力してもらう。
	if vals.projectIDs == "" {
		vals.projectIDs = f.Get("vercel.project_id")
	}

	credKey, _ := config.LookupKey(config.GA4CredentialKey)
	hasCredential := r.Stored(credKey).Value != ""
	credentialDesc := "Path to the service account JSON key file (copied to ~/.config/pvvc, 0600)." //nolint:gosec // G101: 説明文
	if hasCredential {
		credentialDesc += "\nAlready saved — leave blank to keep it."
	}

	{
		form := huh.NewForm(
			huh.NewGroup(
				huh.NewNote().
					Title("Vercel").
					Description("Billing API credentials.\nFind your token at: vercel.com/account/tokens"),
				huh.NewInput().
					Title("Token").
					EchoMode(huh.EchoModePassword).
					Value(&vals.vercelToken),
				huh.NewInput().
					Title("Team ID").
					Description("Settings → General → Team ID  (leave blank for personal accounts)").
					EchoMode(huh.EchoModeNormal).
					Value(&vals.teamID),
				huh.NewInput().
					Title("Project IDs").
					Description("Settings → General → Project ID\nComma-separated for multiple projects: prj_aaa,prj_bbb").
					EchoMode(huh.EchoModeNormal).
					Value(&vals.projectIDs),
				huh.NewInput().
					Title("Project URL").
					Description("Optional. Adds Usage & Logs links to Slack notifications.\ne.g. https://vercel.com/your-team/your-project").
					EchoMode(huh.EchoModeNormal).
					Value(&vals.projectURL),
			),
			huh.NewGroup(
				huh.NewNote().
					Title("Google Analytics 4").
					Description("Pageview data source.\nSet up at: console.cloud.google.com"),
				huh.NewInput().
					Title("Property ID").
					Description("Admin → Property Settings → Property ID (numeric)").
					Validate(isInt).
					EchoMode(huh.EchoModeNormal).
					Value(&vals.propertyID),
				huh.NewInput().
					Title("Credential file").
					Description(credentialDesc).
					Validate(func(path string) error {
						if path == "" && hasCredential {
							return nil
						}
						_, err := readCredential(path)
						return err
					}).
					EchoMode(huh.EchoModeNormal).
					Value(&vals.credential),
			),
			huh.NewGroup(
				huh.NewNote().
					Title("Additional Settings").
					Description("All optional — leave blank to skip each feature."),
				huh.NewInput().
					Title("Gemini API Key").
					Description("AI trend analysis (default). Skip to disable.  → aistudio.google.com/app/apikey").
					EchoMode(huh.EchoModePassword).
					Value(&vals.geminiKey),
				huh.NewInput().
					Title("Claude API Key").
					Description("Alternative AI provider (--llm claude). Skip to disable.  → console.anthropic.com").
					EchoMode(huh.EchoModePassword).
					Value(&vals.claudeKey),
				huh.NewInput().
					Title("Slack Webhook URL").
					Description("Required for --notify flag.  → api.slack.com/messaging/webhooks").
					EchoMode(huh.EchoModePassword).
					Value(&vals.webhookURL),
				huh.NewInput().
					Title("Service Name").
					Description("Display name shown in reports and Slack messages.").
					EchoMode(huh.EchoModeNormal).
					Value(&vals.serviceName),
				huh.NewInput().
					Title("Service URL").
					Description("Base URL used to build page links in Slack notifications.\ne.g. https://www.example.com").
					EchoMode(huh.EchoModeNormal).
					Value(&vals.serviceURL),
			),
		).WithTheme(pvvcTheme())
		if err := form.Run(); err != nil {
			return err
		}

		path, err := saveSetup(f, &vals, initial)
		if err != nil {
			return err
		}

		fmt.Println()
		ui.Donef(os.Stdout, "Config saved to %s", ui.Path(path))
		fmt.Printf("  %s%s\n", ui.Muted("Secrets are stored in the OS keychain. Check with "), ui.Command("pvvc config status"))
		fmt.Printf("  %s%s%s\n\n", ui.Muted("Run "), ui.Command("pvvc report"), ui.Muted(" to get started."))
	}
	return nil
}

// saveSetup は変わった値だけを保存する。空にした値は消さない（消すのは `pvvc config unset`）。
func saveSetup(f *config.File, vals *setupValues, initial map[string]string) (string, error) {
	for name, p := range vals.fields() {
		v := strings.TrimSpace(*p)
		k, _ := config.LookupKey(name)
		// 変わっていなくても、config.toml に平文で残っているシークレットはキーチェーンに移す。
		plaintext := k.Secret() && f.Has(name)
		if v == "" || (v == initial[name] && !plaintext) {
			continue
		}
		if err := config.Store(f, k, v); err != nil {
			if errors.Is(err, config.ErrKeyringUnavailable) {
				return "", fmt.Errorf("%w\nSet %s as an environment variable (or in .env) instead", err, k.Env)
			}
			return "", err
		}
	}
	if f.Has("vercel.project_ids") {
		f.Delete("vercel.project_id")
	}

	cred := f.Get(config.GA4CredentialKey) // v1 の平文の JSON
	if path := strings.TrimSpace(vals.credential); path != "" {
		c, err := readCredential(path)
		if err != nil {
			return "", err
		}
		cred = c
	}
	if cred != "" {
		k, _ := config.LookupKey(config.GA4CredentialKey)
		if err := config.Store(f, k, cred); err != nil {
			return "", err
		}
	}

	if err := f.Save(); err != nil {
		return "", err
	}
	return f.Path, nil
}

// readCredential は GA4 のサービスアカウントの JSON を読む。v1 のように JSON をそのまま貼っても受け付ける。
func readCredential(input string) (string, error) {
	input = strings.TrimSpace(input)
	if strings.HasPrefix(input, "{") {
		if !json.Valid([]byte(input)) {
			return "", errors.New("not valid JSON")
		}
		return input, nil
	}
	if input == "" {
		return "", errors.New("enter the path to the service account JSON key file")
	}
	if rest, ok := strings.CutPrefix(input, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			input = filepath.Join(home, rest)
		}
	}
	//nolint:gosec // G304: 利用者が入力したパス
	b, err := os.ReadFile(input)
	if err != nil {
		return "", fmt.Errorf("cannot read the file: %w", err)
	}
	if !json.Valid(b) {
		return "", errors.New("the file is not valid JSON")
	}
	return string(b), nil
}

func isInt(s string) error {
	_, err := strconv.ParseInt(s, 10, 32)
	if err != nil {
		return err
	}
	return nil
}
