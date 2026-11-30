// The self-built distribution never contacts a release service or dispatches installers.
package appupdate

import (
	"context"
	"encoding/json"
	"io"

	"github.com/Lee-xeo/Claude-Cage/internal/version"
)

// State is one line of the native launcher's private update process protocol.
// ArchivePath is returned only to the native launcher, never as a download URL.
type State struct {
	Phase          string `json:"phase"`
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion,omitempty"`
	ReceivedBytes  int64  `json:"receivedBytes,omitempty"`
	TotalBytes     int64  `json:"totalBytes,omitempty"`
	Message        string `json:"message,omitempty"`
	Retryable      bool   `json:"retryable,omitempty"`
	RetryAt        string `json:"retryAt"`
	ArchivePath    string `json:"archivePath,omitempty"`
	SHA256         string `json:"sha256,omitempty"`
}

const DisabledMessage = "此构建已关闭宿主应用更新"

func disabledState() State {
	return State{Phase: "disabled", CurrentVersion: version.Version, Message: DisabledMessage}
}

func Check(context.Context, string) (State, error) {
	return disabledState(), nil
}

// CheckItem keeps independent failures visible without discarding other results.
type CheckItem struct {
	Status     string `json:"status"`
	Version    string `json:"version,omitempty"`
	Commit     string `json:"commit,omitempty"`
	Prerelease bool   `json:"prerelease,omitempty"`
	AheadBy    int    `json:"aheadBy,omitempty"`
	BehindBy   int    `json:"behindBy,omitempty"`
	Error      string `json:"error,omitempty"`
	RetryAt    string `json:"retryAt,omitempty"`
}

type AboutCheck struct {
	Build     version.Build `json:"build"`
	Source    CheckItem     `json:"source"`
	Release   CheckItem     `json:"release"`
	CheckedAt string        `json:"checkedAt"`
}

// CheckAbout returns local build metadata without contacting a release source.
func CheckAbout(context.Context, string) AboutCheck {
	item := CheckItem{Status: "disabled"}
	return AboutCheck{Build: version.CurrentBuild(), Source: item, Release: item}
}

func Run(_ string, args []string, output io.Writer) int {
	state := disabledState()
	if len(args) != 1 || (args[0] != "check" && args[0] != "download") {
		state.Phase, state.Message = "failed", "更新操作无效"
	}
	if err := json.NewEncoder(output).Encode(state); err != nil || state.Phase == "failed" || args[0] == "download" {
		return 1
	}
	return 0
}
