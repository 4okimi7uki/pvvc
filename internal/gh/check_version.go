package gh

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/4okimi7uki/pvvc/v2/internal/ui"
)

var BuildVersion = "v0.0.0-dev"

type githubRelease struct {
	TagName string `json:"tag_name"`
}

func getVCSBuildVersion(info *debug.BuildInfo) (string, bool) {
	var revision string

	for _, v := range info.Settings {
		if v.Key == "vcs.revision" {
			revision = v.Value
		}
	}
	if revision == "" {
		return "", false
	}
	return revision, true
}

func ResolvedVersion() string {
	if BuildVersion != "" && BuildVersion != "v0.0.0-dev" && BuildVersion != "dev" {
		return BuildVersion
	}

	if info, ok := debug.ReadBuildInfo(); ok {
		mainVersion := info.Main.Version
		if mainVersion != "" && mainVersion != "(devel)" {
			return mainVersion
		}
		if v, ok := getVCSBuildVersion(info); ok {
			return v
		}
	}

	return "v0.0.0-dev"
}

func fetchLatestVersion(ctx context.Context, owner, repo string) (string, error) {
	url := fmt.Sprintf("https://api.github.com/repos/%s/%s/releases/latest", owner, repo)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}

	req.Header.Set("User-Agent", "pvvc")
	client := &http.Client{
		Timeout: 3 * time.Second,
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}

	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unexpected status: %s", resp.Status)
	}

	var release githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return "", err
	}
	return release.TagName, nil
}

func CheckLatestVersion(ctx context.Context, owner, repo, version string) (string, error) {
	latest, err := fetchLatestVersion(ctx, owner, repo)
	if err == nil && latest != "" {
		latestTrimmed := strings.TrimPrefix(latest, "v")
		currentTrimmed := strings.TrimPrefix(version, "v")

		if latestTrimmed != currentTrimmed {
			return fmt.Sprintf("* A new version is available: %s → %s", ui.Muted(version), ui.Accent(latest)), nil
		}
	}
	return "", nil
}
