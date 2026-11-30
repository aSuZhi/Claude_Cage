package workbench

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
)

// Only these settings are writable by the built-in model-facing control bridge.
type workspacePreferencePatch struct {
	BalancedDisplay  *bool   `json:"balanced_display"`
	Clock12Hour      *bool   `json:"clock_12_hour"`
	AutoTimezone     *bool   `json:"auto_timezone"`
	AutoLanguage     *bool   `json:"auto_language"`
	ProjectFileCache *bool   `json:"project_file_cache"`
	BrowserHomeURL   *string `json:"browser_home_url"`
}

func readWorkspacePreferencePatch(r *http.Request) (workspacePreferencePatch, error) {
	var patch workspacePreferencePatch
	if err := decodeStrictJSON(r, &patch, 64<<10); err != nil {
		return patch, err
	}
	if patch.BrowserHomeURL != nil {
		raw := strings.TrimSpace(*patch.BrowserHomeURL)
		parsed, err := url.Parse(raw)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || len(raw) > 2048 {
			return patch, errors.New("browser_home_url must be a valid http or https URL")
		}
		*patch.BrowserHomeURL = raw
	}
	return patch, nil
}
