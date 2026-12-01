package containerenv

import (
	"bytes"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Lee-xeo/Claude-Cage/internal/cage"
	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"github.com/lima-vm/lima/v2/pkg/guestidentity"
)

func TestBoundContainerStartupAndArchiveCommit(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	const oldID, newID = "original", "created"
	config := fixtureConfig()
	config.Engine, config.Socket, config.Executable = "podman", "", bash
	if _, err := Configure(dir, config); err != nil {
		t.Fatal(err)
	}
	t.Setenv(RebuildTargetEnv, `{"active_id":"created","archive_id":"aabbccdd","old_id":"original"}`)
	r, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	archive := r.Name() + "-archive-aabbccdd"
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("container", "if test \"$1\" = ls; then test ! -f "+r.Name()+" || echo "+r.Name()+"; exit 0; fi\n"+
		"test \"$1\" = inspect || exit 2\nif test -f \"$2\"; then cat \"$2\"; else echo 'no such container' >&2; exit 1; fi\n")
	for _, tc := range []struct {
		name, active, archived string
		running, rebuild, ok   bool
	}{
		{"matched", newID, oldID, false, true, true},
		{"other-active", "other", oldID, false, true, false},
		{"missing-active", "", oldID, false, true, false},
		{"other-archive", newID, "other", false, true, false},
		{"missing-archive", newID, "", false, true, false},
		{"running-archive", newID, oldID, true, true, false},
		{"explicit-other", "", "other", false, false, false},
		{"explicit-missing", "", "", false, false, false},
		{"explicit-matched", "", oldID, false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for name, id := range map[string]string{r.Name(): tc.active, archive: tc.archived} {
				if id == "" {
					if err := os.Remove(name); err != nil && !os.IsNotExist(err) {
						t.Fatal(err)
					}
					continue
				}
				entry := engineContainer{Name: name, ID: id}
				entry.Config.Labels = map[string]string{profileLabel: r.identity}
				entry.State.Running = name == archive && tc.running
				raw, err := json.Marshal([]engineContainer{entry})
				if err != nil {
					t.Fatal(err)
				}
				write(name, string(raw))
			}
			active, err := r.inspectContainer(t.Context())
			if tc.active == newID && (err != nil || active == nil || active.ID != newID) || tc.active != newID && err == nil {
				t.Fatal("startup accepted the wrong active identity", active, err)
			}
			expected := ""
			if tc.rebuild {
				expected = newID
			}
			committed := ""
			err = r.commitCheckedArchive(t.Context(), archive, oldID, expected, func(id string) error { committed = id; return nil })
			if (err == nil) != tc.ok || tc.ok && tc.archived != "" && committed != oldID || (!tc.ok || tc.archived == "") && committed != "" {
				t.Fatal("incorrect engine commit", committed, err)
			}
		})
	}
	if err := host.EnsurePrivateDir(r.InstanceDir()); err != nil {
		t.Fatal(err)
	}
	for _, identity := range []string{"other", newID} {
		raw, _ := json.Marshal(map[string]string{"container_id": identity, "engine": "podman"})
		if err := host.ReplacePrivate(filepath.Join(r.InstanceDir(), "storage.json"), raw, nil); err != nil {
			t.Fatal(err)
		}
		if err := r.checkRebuildStart(t.Context()); (err == nil) != (identity == newID) {
			t.Fatal("wrong storage identity check", identity, err)
		}
	}
	if err := os.Remove(archive); err != nil {
		t.Fatal(err)
	}
	if err := r.checkRebuildStart(t.Context()); err == nil {
		t.Fatal("startup accepted a lost archive")
	}
}

func TestArchiveDeleteRequiresIdentityAndProvenAbsence(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	oldID, newID := strings.Repeat("a", 64), strings.Repeat("b", 64)
	for _, mode := range []string{"normal", "legacy", "replaced", "renamed", "absent", "lookup-error", "lost-removal-reply", "false-success", "removal-refused", "wrong-active"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			t.Chdir(dir)
			r := &Runtime{profile: dir, identity: "test", config: Config{Engine: "podman", Executable: bash}}
			target := r.Name() + "-archive-12345678"
			write := func(name, value string) {
				t.Helper()
				if err := os.WriteFile(name, []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
			}
			set := func(name, id string) {
				obj := engineContainer{ID: id, Name: name}
				obj.Config.Labels = map[string]string{profileLabel: r.identity}
				raw, err := json.Marshal([]engineContainer{obj})
				if err != nil {
					t.Fatal(err)
				}
				write(name, string(raw))
			}
			write("container", `case "$1" in
inspect) if test -s "$2"; then cat "$2"; else echo 'no such container' >&2; exit 1; fi;;
ls) test "$2 $3 $4 $5 $6" = "--all --no-trunc --filter id=$OLD --format" || { echo "unexpected inventory arguments: $*" >&2; exit 2; }
    test ! -f offline || exit 1
    test ! -s original || cat original;;
*) exit 2;;
esac`)
			write("rm", `test "$1" = "--" && test "$2" = "$OLD" || exit 2
echo "$2" >> removed
test ! -f refuse || exit 1
test ! -f false-success || exit 0
: > original
: > "$TARGET"
test ! -f lost`)
			t.Setenv("OLD", oldID)
			t.Setenv("TARGET", target)
			expected, active := oldID, ""
			switch mode {
			case "normal", "lost-removal-reply", "removal-refused", "false-success":
				set(target, oldID)
				write("original", oldID)
				active = newID
				set(r.Name(), newID)
				if mode == "lost-removal-reply" {
					write("lost", "1")
				}
				if mode == "removal-refused" {
					write("refuse", "1")
				}
				if mode == "false-success" {
					write("false-success", "1")
				}
			case "legacy":
				expected = ""
				set(target, oldID)
			case "replaced":
				set(target, newID)
			case "renamed":
				write("original", oldID)
			case "lookup-error":
				write("offline", "1")
			case "wrong-active":
				active = newID
				set(r.Name(), oldID)
			}
			err := r.deleteCheckedArchive(t.Context(), target, expected, active)
			wantSuccess := mode == "normal" || mode == "absent" || mode == "lost-removal-reply"
			if (err == nil) != wantSuccess {
				t.Fatalf("unexpected removal result: %v", err)
			}
			removed, _ := os.ReadFile("removed")
			wantRM := mode == "normal" || mode == "removal-refused" || mode == "lost-removal-reply" || mode == "false-success"
			if wantRM && strings.TrimSpace(string(removed)) != oldID || !wantRM && len(removed) != 0 {
				t.Fatalf("unexpected rm arguments: %q", removed)
			}
		})
	}
}

func TestArchiveSwapChecksBothSlotsAndConsumedName(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	c := fixtureConfig()
	c.Engine, c.Socket, c.Executable = "podman", "", bash
	r, err := Configure(dir, c)
	if err != nil {
		t.Fatal(err)
	}
	const src, swap = "12345678", "87654321"
	sourceName, err := r.archiveContainerName(src)
	if err != nil {
		t.Fatal(err)
	}
	swapName, err := r.archiveContainerName(swap)
	if err != nil {
		t.Fatal(err)
	}
	script := "test \"$1\" = inspect || exit 2\nif test -f \"$2\"; then cat \"$2\"; else echo 'no such container' >&2; exit 1; fi\n"
	if err = os.WriteFile("container", []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	set := func(name, id string) {
		t.Helper()
		if id == "" {
			if err := os.Remove(name); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			return
		}
		cell := engineContainer{Name: name, ID: id}
		cell.Config.Labels = map[string]string{profileLabel: r.identity}
		raw, err := json.Marshal(cell)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(name, append(append([]byte("["), raw...), ']'), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		title, active, source, outgoing, wantActive, wantOutgoing string
		ok                                                        bool
	}{
		{"matched", "B", "", "A", "B", "A", true}, {"active-mismatch", "C", "", "A", "B", "A", false},
		{"outgoing-mismatch", "B", "", "C", "B", "A", false}, {"source-reused", "B", "C", "A", "B", "A", false},
		{"no-original", "B", "", "", "B", "", true}, {"target-profile-only", "", "", "A", "", "A", true},
		{"profile-only-occupied", "C", "", "A", "", "A", false},
	} {
		t.Run(tc.title, func(t *testing.T) {
			set(r.Name(), tc.active)
			set(sourceName, tc.source)
			set(swapName, tc.outgoing)
			if err := r.checkArchiveSwap(t.Context(), src, swap, tc.wantActive, tc.wantOutgoing); (err == nil) != tc.ok {
				t.Fatal(err)
			}
		})
	}
	set(sourceName, "")
	set(swapName, "")
	t.Setenv(RebuildTargetEnv, `{"active_id":"B","archive_id":"87654321","old_id":"","swap_source":"12345678"}`)
	bound, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := host.EnsurePrivateDir(r.InstanceDir()); err != nil {
		t.Fatal(err)
	}
	if err := host.ReplacePrivate(filepath.Join(r.InstanceDir(), "storage.json"), []byte(`{"container_id":"B","engine":"podman"}`), nil); err != nil {
		t.Fatal(err)
	}
	if err := bound.checkRebuildStart(t.Context()); err != nil {
		t.Fatal(err)
	}
	set(sourceName, "C")
	if err := bound.checkRebuildStart(t.Context()); err == nil {
		t.Fatal("started after source name was reused")
	}
}

func TestCreateReceiptSurvivesLaterFailure(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Chdir(dir)
	files := map[string]string{
		"create":    "cat receipt\n",
		"container": "if [ \"$1\" = ls ]; then cat receipt; else cat inspected; fi\n",
		"info":      "touch storage-attempted; exit 1\n",
	}
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for name, script := range files {
		write(name, script)
	}
	r := newRuntime(dir, Config{Engine: "podman", Executable: bash})
	identity, err := guestidentity.New()
	if err != nil {
		t.Fatal(err)
	}
	label, err := json.Marshal(identity)
	if err != nil {
		t.Fatal(err)
	}
	n, c := strings.Repeat("a", 64), strings.Repeat("c", 64)
	for _, tc := range []struct{ name, receipt, inspected, wantID string }{
		{"failed-storage", n, n, n}, {"name-taken", n, c, n}, {"missing-receipt", "", c, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			write("receipt", tc.receipt+"\n")
			created := engineContainer{ID: tc.inspected, Name: r.Name()}
			created.Config.Hostname = identity.Hostname
			created.Config.Labels = map[string]string{profileLabel: r.identity, guestIdentityLabel: string(label)}
			created.HostConfig.NetworkMode, created.HostConfig.IpcMode, created.HostConfig.CgroupnsMode = "none", "private", "private"
			data, err := json.Marshal([]engineContainer{created})
			if err != nil {
				t.Fatal(err)
			}
			write("inspected", string(data))
			id, err := r.createStopped(t.Context(), identity)
			if id != tc.wantID || err == nil {
				t.Fatal("wrong failed-creation receipt", id, err)
			}
			_, err = os.Stat("storage-attempted")
			if tc.name == "failed-storage" {
				if err != nil {
					t.Fatal("did not reach storage publication", err)
				}
				if err = os.Remove("storage-attempted"); err != nil {
					t.Fatal(err)
				}
			} else if !os.IsNotExist(err) {
				t.Fatal("unexpected storage publication", err)
			}
		})
	}
}

func TestGuestIdentityCreationAndLoopbackValidation(t *testing.T) {
	identity, err := guestidentity.New()
	if err != nil {
		t.Fatal(err)
	}
	for _, engine := range []string{"docker", "podman"} {
		config := fixtureConfig()
		config.Engine = engine
		runtime := newRuntime(t.TempDir(), config)
		args := runtime.createArguments(identity)
		flags := map[string]string{}
		var label string
		for index, value := range args[:len(args)-1] {
			if value == "--hostname" || value == "--env" || value == "--add-host" {
				flags[value] = args[index+1]
			}
			if value == "--label" && strings.HasPrefix(args[index+1], guestIdentityLabel+"=") {
				label = strings.TrimPrefix(args[index+1], guestIdentityLabel+"=")
			}
		}
		if flags["--hostname"] != identity.Hostname || flags["--add-host"] != identity.Hostname+":127.0.1.1" || flags["--env"] != "container_uuid="+identity.UUID {
			t.Fatalf("%s did not use creation identity", engine)
		}
		container := &engineContainer{}
		container.Config.Hostname = identity.Hostname
		container.Config.Labels = map[string]string{guestIdentityLabel: label}
		container.HostConfig.NetworkMode, container.HostConfig.IpcMode, container.HostConfig.CgroupnsMode = "none", "private", "private"
		container.HostConfig.ExtraHosts = []string{flags["--add-host"]}
		if err := checkCreatedContainer(container, identity); err != nil {
			t.Fatal(err)
		}
		restored, err := containerIdentity(container)
		if err != nil || !reflect.DeepEqual(restored, identity) {
			t.Fatal("saved identity changed on reconnect")
		}
		container.HostConfig.ExtraHosts = []string{"cage:127.0.1.1"}
		if checkContainerConfiguration(container) == nil {
			t.Fatal("accepted a hostname alias outside the saved identity")
		}
		container.Config.Hostname = "other"
		if _, err := containerIdentity(container); err == nil {
			t.Fatal("accepted mismatched hostname")
		}
	}
}

func TestLegacyAndCreatedContainerHostnameValidation(t *testing.T) {
	// Legacy container without an identity label and with hostname "cage" stays valid.
	legacy := &engineContainer{}
	legacy.Config.Hostname = legacyContainerHostname
	legacy.HostConfig.NetworkMode, legacy.HostConfig.IpcMode, legacy.HostConfig.CgroupnsMode = "none", "private", "private"
	legacy.HostConfig.ExtraHosts = []string{legacyContainerHostname + ":127.0.1.1"}
	if err := checkContainerConfiguration(legacy); err != nil {
		t.Fatalf("legacy container rejected: %v", err)
	}

	// An unlabelled container with an explicit non-empty hostname must match its
	// own hostname rather than falling back to "cage".
	custom := &engineContainer{}
	custom.Config.Hostname = "DESKTOP-7K2M9Q"
	custom.HostConfig.NetworkMode, custom.HostConfig.IpcMode, custom.HostConfig.CgroupnsMode = "none", "private", "private"
	custom.HostConfig.ExtraHosts = []string{"DESKTOP-7K2M9Q:127.0.1.1"}
	if err := checkContainerConfiguration(custom); err != nil {
		t.Fatalf("custom hostname container rejected: %v", err)
	}
	custom.HostConfig.ExtraHosts = []string{legacyContainerHostname + ":127.0.1.1"}
	if checkContainerConfiguration(custom) == nil {
		t.Fatal("unlabelled container with custom hostname accepted cage loopback alias")
	}

	// Newly created containers must always persist their randomized guest identity.
	identity, err := guestidentity.New()
	if err != nil {
		t.Fatal(err)
	}
	if checkCreatedContainer(legacy, identity) == nil {
		t.Fatal("newly created container without guestidentity label was accepted")
	}
	if checkCreatedContainer(nil, identity) == nil {
		t.Fatal("nil created container was accepted")
	}
}

func TestGuestIdentityCannotFallBackWhenInvalid(t *testing.T) {
	container := &engineContainer{}
	if identity, err := containerIdentity(container); err != nil || identity != nil {
		t.Fatal("legacy container no longer supported")
	}
	valid, err := guestidentity.New()
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(valid)
	for _, text := range []string{"", "null", "{}", string(data) + " {}", strings.TrimSuffix(string(data), "}") + `,"unknown":true}`, strings.Repeat("x", 1025)} {
		container.Config.Labels = map[string]string{guestIdentityLabel: text}
		if _, err := containerIdentity(container); err == nil {
			t.Fatal("invalid identity silently fell back to the legacy identity")
		}
	}
}

func TestGuestIdentityNetworkUsesSavedMACs(t *testing.T) {
	identity, err := guestidentity.New()
	if err != nil {
		t.Fatal(err)
	}
	gate, err := cage.NewEgressGate(cage.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Close("test finished")
	configuration := networkConfiguration(gate, identity)
	if configuration.GatewayMacAddress != identity.GatewayMACAddress || configuration.DHCPStaticLeases[GuestIP] != identity.MACAddress {
		t.Fatal("network and TAP identities differ")
	}
	if len(configuration.NAT) != 0 || len(configuration.Forwards) != 0 || configuration.Ec2MetadataAccess {
		t.Fatal("network isolation changed")
	}
	first, err := newNetwork(cage.DefaultConfig(), identity)
	if err != nil {
		t.Fatal(err)
	}
	first.Gate.Close("test finished")
	legacy := networkConfiguration(gate, nil)
	if legacy.GatewayMacAddress != GatewayMAC || legacy.DHCPStaticLeases[GuestIP] != GuestMAC {
		t.Fatal("legacy network identity changed")
	}
}

func TestRandomizedMACIsStillEnforcedAtFrameBoundary(t *testing.T) {
	identity, err := guestidentity.New()
	if err != nil {
		t.Fatal(err)
	}
	expected, _ := net.ParseMAC(identity.MACAddress)
	for _, allowed := range []bool{true, false} {
		host, guest := net.Pipe()
		_ = host.SetDeadline(time.Now().Add(time.Second))
		_ = guest.SetDeadline(time.Now().Add(time.Second))
		frame := make([]byte, 64)
		source := expected
		if !allowed {
			source, _ = net.ParseMAC(GuestMAC)
		}
		copy(frame[6:12], source)
		done := make(chan error, 1)
		go func() { done <- writeFrame(guest, frame) }()
		bounded := &boundedFrameConnection{Conn: host, sourceMAC: expected}
		data := make([]byte, 128)
		count, err := bounded.Read(data)
		if allowed && (err != nil || count != len(frame)+4 || !bytes.Equal(data[4:count], frame)) {
			t.Errorf("valid randomized source rejected: %v", err)
		}
		if !allowed && err == nil {
			t.Error("old shared MAC bypassed the randomized source boundary")
		}
		host.Close()
		guest.Close()
		<-done
	}
}
