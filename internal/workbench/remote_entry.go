package workbench

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"

	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"github.com/Lee-xeo/Claude-Cage/internal/loopback"
	"github.com/Lee-xeo/Claude-Cage/internal/remotehost"
	"github.com/Lee-xeo/Claude-Cage/internal/version"
)

const remoteAPIProtocol = 1

var remoteInstanceID = regexp.MustCompile(`^[a-f0-9]{64}$`)

type remoteInstance struct {
	ID string `json:"id"`
}

// The instance identity belongs to persistent server data, not its address,
// filesystem spelling, current process or the client's operating system.
func ensureRemoteInstance(profile string) (string, error) {
	path := filepath.Join(profile, "remote-instance.json")
	if err := host.CheckPrivateFile(path); err == nil {
		data, err := os.ReadFile(path)
		var instance remoteInstance
		if err != nil || json.Unmarshal(data, &instance) != nil || !remoteInstanceID.MatchString(instance.ID) {
			return "", errors.New("远程实例身份记录无效，请保留数据并检查配置")
		}
		return instance.ID, nil
	} else if !os.IsNotExist(err) {
		return "", err
	}
	instance := remoteInstance{ID: randomToken()}
	if err := writePrivate(path, instance); err != nil {
		return "", err
	}
	return instance.ID, nil
}

type RemoteEntry struct {
	APIProtocol   int             `json:"api_protocol"`
	InstanceID    string          `json:"instance_id"`
	Version       string          `json:"version"`
	Platform      string          `json:"platform"`
	Runtime       string          `json:"runtime"`
	Origin        string          `json:"origin"`
	Ticket        string          `json:"ticket,omitempty"`
	ExchangeProof string          `json:"exchange_proof,omitempty"`
	RemoteView    string          `json:"remote_view,omitempty"`
	Capabilities  map[string]bool `json:"capabilities"`
}

func (s *Server) remoteManifest(w http.ResponseWriter, r *http.Request) {
	kind := "lima"
	if _, err := os.Stat(filepath.Join(s.profile, "container.json")); err == nil {
		kind = "container"
	}
	jsonReply(w, RemoteEntry{APIProtocol: remoteAPIProtocol, InstanceID: s.instanceID,
		Version: version.Version, Platform: runtime.GOOS, Runtime: kind, Origin: s.origin,
		Capabilities: map[string]bool{
			remotehost.RecoveryConfirmCapability: true,
			"projects_browse":                    true,
			"client_project_share":               runtime.GOOS == "linux" && kind == "container",
			"remote_plugins":                     true,
			"remote_approvals":                   true,
			"client_plugin_bridge":               true,
			"terminal":                           true,
			"browser":                            true,
			"desktop":                            true,
			"audio":                              true,
			"audio_input":                        true,
		}})
}

// WriteServerEntry checks and writes the same OS handle. SSH without a PTY and
// the mobile helper supply a pipe; no ticket is issued before this check.
func WriteServerEntry(configPath string, remoteDesktop bool, output *os.File) error {
	if err := checkEntryPipe(output); err != nil {
		return err
	}
	result, err := serverEntry(configPath, remoteDesktop)
	if err != nil {
		return err
	}
	return json.NewEncoder(output).Encode(result)
}

func serverEntry(configPath string, remoteDesktop bool) (RemoteEntry, error) {
	var result RemoteEntry
	c, err := connectController(filepath.Dir(configPath))
	if err != nil {
		return result, errors.New("云端 Cage 服务尚未运行或无法认证，请检查服务状态")
	}
	defer c.close()
	entry, err := url.Parse(c.launch.URL)
	if err != nil {
		return result, err
	}
	status, err := c.call("POST", "/api/session", map[string]string{"token": entry.Fragment}, nil)
	if err != nil || status != http.StatusOK {
		return result, errors.New("无法建立云端入口会话")
	}
	status, err = c.call("GET", "/api/remote/manifest", nil, &result)
	if err != nil || status != http.StatusOK || !remoteInstanceID.MatchString(result.InstanceID) {
		return RemoteEntry{}, errors.New("云端服务不支持当前远程连接协议")
	}
	// The manifest lookup consumed the first ticket; issue another for the
	// connecting client's private transport with remote-desktop scope.
	var launch launchResponse
	status, err = c.call("POST", "/api/launch", map[string]any{"token": c.record.Token, "remote_desktop": remoteDesktop, "audience": loopback.Remote}, &launch)
	if err != nil || status != http.StatusOK {
		return RemoteEntry{}, errors.New("无法取得云端一次性入口")
	}
	u, err := url.Parse(launch.URL)
	if err != nil || u.Scheme+"://"+u.Host != c.origin || u.Fragment == "" {
		return RemoteEntry{}, errors.New("云端入口无效")
	}
	result.Ticket = u.Fragment
	result.ExchangeProof = loopback.Proof(c.record.Token, loopback.Remote, u.Fragment)
	return result, nil
}

func checkEntryPipe(output *os.File) error {
	if output == nil {
		return errors.New("远程凭据需要专用管道")
	}
	st, err := output.Stat()
	if err != nil || st.Mode()&os.ModeNamedPipe == 0 {
		return errors.New("远程凭据仅可写入专用连接管道")
	}
	return nil
}
