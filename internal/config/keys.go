package config

import "slices"

// Storage は設定値をどこに保存するか。
type Storage int

const (
	// StorageFile は config.toml に平文で保存する（シークレットでない値）。
	StorageFile Storage = iota
	// StorageKeyring は OS のキーチェーンに保存する。
	StorageKeyring
	// StorageCredentialFile は設定ディレクトリの JSON ファイル（0600）に保存し、
	// config.toml にはそのパスを書く。キーチェーンには大きすぎる GA4 のサービスアカウント用
	// （Windows の資格情報マネージャーは 2560 バイトまで）。
	StorageCredentialFile
)

// Key は設定項目。Name は config.toml のキー（"vercel.token" など）、Env は対応する環境変数。
type Key struct {
	Name        string
	Env         string
	Storage     Storage
	Description string
}

// Secret ならシークレット（値を表示しない・config.toml に平文で置かない）。
func (k Key) Secret() bool { return k.Storage != StorageFile }

// GA4 のサービスアカウントの JSON。保存先は CredentialFileKey のパスのファイル。
//
//nolint:gosec // G101: 設定項目の名前で、値ではない
const (
	GA4CredentialKey  = "ga4.credential"
	CredentialFileKey = "ga4.credential_file"
)

// Keys はすべての設定項目。表示順でもある。
var Keys = []Key{
	{Name: "vercel.token", Env: "VERCEL_TOKEN", Storage: StorageKeyring, Description: "Vercel access token"},
	{Name: "vercel.team_id", Env: "TEAM_ID", Description: "Vercel team ID"},
	{Name: "vercel.project_ids", Env: "PROJECT_IDS", Description: "Vercel project IDs (comma-separated)"},
	{Name: "vercel.project_id", Env: "PROJECT_ID", Description: "Vercel project ID (deprecated: use vercel.project_ids)"},
	{Name: "vercel.project_url", Env: "VERCEL_PROJECT_URL", Description: "Vercel project URL for Slack links"},
	{Name: "ga4.property_id", Env: "PROPERTY_ID", Description: "GA4 property ID"},
	{Name: GA4CredentialKey, Env: "GOOGLE_ANALYTICS_CREDENTIAL", Storage: StorageCredentialFile, Description: "GA4 service account JSON"},
	{Name: CredentialFileKey, Env: "GOOGLE_ANALYTICS_CREDENTIAL_FILE", Description: "path to the GA4 service account JSON file"},
	{Name: "ai.gemini_key", Env: "GEMINI_API_KEY", Storage: StorageKeyring, Description: "Gemini API key"},
	{Name: "ai.claude_key", Env: "CLAUDE_API_KEY", Storage: StorageKeyring, Description: "Claude API key"},
	{Name: "slack.webhook_url", Env: "SLACK_WEBHOOK_URL", Storage: StorageKeyring, Description: "Slack Incoming Webhook URL"},
	{Name: "service.name", Env: "TARGET_WEBSITE_NAME", Description: "site name shown in reports"},
	{Name: "service.url", Env: "BASE_URL", Description: "site base URL for page links"},
	{Name: "service.chart_url", Env: "CHART_URL", Description: "chart page URL for Slack links"},
}

// LookupKey は名前から設定項目を引く。
func LookupKey(name string) (Key, bool) {
	i := slices.IndexFunc(Keys, func(k Key) bool { return k.Name == name })
	if i < 0 {
		return Key{}, false
	}
	return Keys[i], true
}

// KeyNames はすべての設定項目の名前。
func KeyNames() []string {
	names := make([]string, len(Keys))
	for i, k := range Keys {
		names[i] = k.Name
	}
	return names
}
