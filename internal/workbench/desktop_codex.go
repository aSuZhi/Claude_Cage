package workbench

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"al.essio.dev/pkg/shellescape"
	"github.com/Lee-xeo/Claude-Cage/internal/containerenv"
)

//go:embed desktop_codex.py
var desktopCodexHelper string

// The host owns each project's grant. A tool invocation cannot supply a path,
// choose another account, or select a Codex thread. The adapter is installed
// in the root-owned channel directory. Only its sockets and state use HOME.
func (s *Server) desktopCodexRPC(ctx context.Context, mode string, input, output any) error {
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	if mode == "install" {
		return s.installCLIChannel(ctx)
	}
	// The connector registered in the CLI must remain immutable even when
	// the CLI later invokes it independently of this RPC.
	path := terminalChannelDirectory + "/desktop-codex.py"
	bootstrap := `import hashlib,pathlib,stat,sys,runpy
` + cliChannelOwnershipCheck + `
p=pathlib.Path(sys.argv[1])
if not all(protected(d,stat.S_ISDIR) for d in (p.parent.parent.parent,p.parent.parent,p.parent)):sys.exit(1)
if not protected(p,stat.S_ISREG) or hashlib.sha256(p.read_bytes()).hexdigest()!=sys.argv[3]:sys.exit(1)
sys.argv=sys.argv[1:3]
runpy.run_path(str(p),run_name="__main__")`
	script := shellescape.QuoteCommand([]string{"/usr/bin/python3", "-I", "-c", bootstrap, path, mode, fmt.Sprintf("%x", sha256.Sum256([]byte(desktopCodexHelper)))})
	data, err := json.Marshal(input)
	if err != nil {
		return err
	}
	unavailable := errors.New("Desktop Code connector unavailable")
	var buf bytes.Buffer
	// The sync runs every five seconds and each endpoint keeps a request
	// waiting; share the control connection instead of one SSH session each.
	reply, sent, err := s.link().shared(ctx, script, data, 1<<20)
	if sent {
		if err != nil || reply.code != 0 || len(reply.stdout) > 1<<20 {
			return unavailable
		}
		buf.Write(reply.stdout)
	} else {
		cmd := s.link().Command(ctx, script)
		cmd.Stdin = bytes.NewReader(data)
		cmd.Stdout = &boundedStatusWriter{buffer: &buf, remaining: 1 << 20}
		cmd.WaitDelay = 2 * time.Second
		if err := cmd.Run(); err != nil {
			return unavailable
		}
	}
	if output != nil {
		return json.Unmarshal(buf.Bytes(), output)
	}
	return nil
}

type desktopCodexGrant struct {
	Workspace   string `json:"workspace"`
	Account     string `json:"account"`
	ComputerUse bool   `json:"computer_use,omitempty"`
}

type desktopCodexEndpoint struct{ Grant, Session string }

func (s *Server) monitorDesktopCodex(ctx context.Context) {
	// Local Linux guests use the same private SSH transport on supported hosts.
	if containerenv.Configured(s.profile) {
		return
	}
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	type workerKey struct {
		desktopCodexEndpoint
		scope desktopCodexGrant
	}
	workers := map[workerKey]context.CancelFunc{}
	var group sync.WaitGroup
	stop := func() {
		for key, cancel := range workers {
			cancel()
			delete(workers, key)
		}
	}
	defer func() { stop(); group.Wait() }()
	var installed bool
	var lastEpoch context.Context
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		epoch, unlocked := s.account.access()
		if epoch != lastEpoch {
			stop()
			lastEpoch = epoch
		}
		s.mu.Lock()
		ready := s.ready && !s.closing
		s.mu.Unlock()
		bin := s.codexWindow()
		if !ready || !unlocked || bin == "" {
			stop()
			installed = false
			continue
		}
		var grants map[string]desktopCodexGrant
		data, err := os.ReadFile(filepath.Join(s.profile, "codex-desktop-projects.json"))
		if err != nil || len(data) > 64<<10 || json.Unmarshal(data, &grants) != nil {
			stop()
			continue
		}
		bindings := map[string]map[string]string{}
		for grant, scope := range grants {
			path := scope.Workspace
			allowed, err := s.projectWorkspace(path)
			if err != nil || path == "" || allowed != path || isClientMountPath(path) || !validCLIUUID(grant) || !validClaudeGuestID(scope.Account) {
				delete(grants, grant)
				continue
			}
			if bindings[scope.Account] == nil {
				bindings[scope.Account] = map[string]string{}
			}
			bindings[scope.Account][guestPath(path)] = grant
		}
		if len(bindings) == 0 {
			stop()
			continue
		}
		poll, cancel := context.WithCancel(ctx)
		after := context.AfterFunc(epoch, cancel)
		if !installed {
			installed = s.desktopCodexRPC(poll, "install", nil, nil) == nil
		}
		var endpoints []desktopCodexEndpoint
		err = s.desktopCodexRPC(poll, "sync", map[string]any{"bindings": bindings}, &endpoints)
		after()
		cancel()
		if err != nil || len(endpoints) > 128 || epoch.Err() != nil {
			stop()
			installed = false
			continue
		}
		active := map[workerKey]bool{}
		for _, endpoint := range endpoints {
			scope := grants[endpoint.Grant]
			key := workerKey{endpoint, scope}
			project := scope.Workspace
			if project == "" || !validCLIUUID(endpoint.Session) {
				continue
			}
			active[key] = true
			if workers[key] != nil {
				continue
			}
			life, end := context.WithCancel(ctx)
			revoke := context.AfterFunc(epoch, end)
			workers[key] = end
			group.Add(1)
			go func() {
				defer group.Done()
				defer revoke()
				defer end()
				s.runCodexRequests(life, bin, project, scope.ComputerUse && runtime.GOOS == "darwin", func() bool { return life.Err() == nil }, func(ctx context.Context, req map[string]string, out *codexDelivery) error {
					req["session"], req["endpoint"] = endpoint.Session, endpoint.Grant
					return s.desktopCodexRPC(ctx, "rpc", req, out)
				})
			}()
		}
		for key, cancel := range workers {
			if !active[key] {
				cancel()
				delete(workers, key)
			}
		}
	}
}
