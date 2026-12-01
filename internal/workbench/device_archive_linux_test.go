package workbench

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lee-xeo/Claude-Cage/internal/containerenv"
	"github.com/Lee-xeo/Claude-Cage/internal/guestprofile"
	"github.com/Lee-xeo/Claude-Cage/internal/testutil"
)

// Exercise the real container rename/restore transaction and Linux runtime
// lock. The disposable engine only supports inspection, rename and deletion.
func TestContainerArchiveCertifiesSwapEvenWithoutOldIdentityLabel(t *testing.T) {
	s := testServer(t)
	a, _, _ := legacyProfileAt(t, s.profile)
	s.account = a
	fixture := t.TempDir()
	program := filepath.Join(fixture, "podman")
	const engine = `
import json, sys
from pathlib import Path
here = Path(__file__).parent
names = here / "names.json"
state = json.loads(names.read_text())
args = sys.argv[1:]
if args[:2] == ["container","ls"]:
    wanted = next((a[3:] for a in args if a.startswith("id=")), None)
    print(" ".join(v for v in state.values() if wanted is None or v == wanted))
elif args[:2] == ["container","inspect"]:
    entries = []
    for target in args[2:]:
        selected = next(((k,v) for k,v in state.items() if target in (k,v)), None)
        if not selected:
            sys.exit("no such container")
        name, identity = selected
        label = name.split("-archive-")[0].removeprefix("cage-")
        entries.append({"Id":identity, "Name":name,"Config":{"Labels":{"cn.cage.profile":label}}})
    print(json.dumps(entries))
elif args[:1] == ["rename"]:
    assert args[2] not in state
    origin = next(k for k,v in state.items() if args[1] in (k,v))
    state[args[2]] = state.pop(origin)
    names.write_text(json.dumps(state))
elif args[:2] == ["rm","--"]:
    origin = next(k for k,v in state.items() if args[2] in (k,v))
    state.pop(origin)
    names.write_text(json.dumps(state))
elif args[:1] == ["info"] and "Rootless" in args[-1]:
    profile = Path((here/"profile").read_text())
    catalog = profile/"state/device-reset-archives"
    staging = [json.loads(p.read_text()) for p in catalog.glob("*/manifest.json") if json.loads(p.read_text())["state"]=="staging"]
    (here/"staging.json").write_text(json.dumps(staging))
    sys.exit("stop fixture before creating any guest")
elif args[:1] == ["info"]:
    print(here)
else:
    sys.exit("unexpected fixture operation")
`
	if err := os.WriteFile(program, []byte("#!"+testutil.Python3(t)+" -I\n"+engine), 0700); err != nil {
		t.Fatal(err)
	}
	r, err := containerenv.Configure(s.profile, containerenv.Config{Engine: "podman", Executable: program, Image: "sha256:" + strings.Repeat("e", 64), CPUs: 2, MemoryBytes: 1 << 30})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(r.InstanceDir(), 0700); err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("d", 16)
	activeEngineID, retiredEngineID := strings.Repeat("a", 64), strings.Repeat("b", 64)
	dir := filepath.Join(s.deviceResetArchivesRoot(), id)
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err = saveArchiveManifest(dir, deviceResetArchive{ID: id, State: "ready", RuntimeKind: "container", ContainerArchiveID: id}); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]string{r.Name(): activeEngineID, r.Name() + "-archive-" + id: retiredEngineID})
	if err = os.WriteFile(filepath.Join(fixture, "names.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(fixture, "profile"), []byte(s.profile), 0600); err != nil {
		t.Fatal(err)
	}
	s.deviceReset.stopEnv = func() error { return nil }
	s.deviceReset.startEnv = func(bool) error { return nil }
	if err = a.unlock(legacyTestPassword); err != nil {
		t.Fatal(err)
	}
	const bindingEndpoint = "/api/environment/device-reset/bind-archive"
	binding := func(engineID string) []byte {
		b, err := json.Marshal(map[string]string{"id": id, "engine_id": engineID})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if w := request(s, "POST", bindingEndpoint, s.origin, string(binding(retiredEngineID)), true); w.Code != 403 {
		t.Fatal("ordinary session could attest a legacy identity", w.Code)
	}
	if w := desktopRequestForTest(s, "POST", bindingEndpoint, binding(strings.Repeat("c", 64))); w.Code == 200 {
		t.Fatal("a different full ID was accepted")
	}
	legacy, err := s.hostArchive(id)
	if err != nil || legacy.ContainerEngineID != "" {
		t.Fatal("rejected binding changed archive", err, legacy)
	}
	for i := 0; i < 2; i++ {
		if w := desktopRequestForTest(s, "POST", bindingEndpoint, binding(retiredEngineID)); w.Code != 200 {
			t.Fatalf("binding failed: %d %s", w.Code, w.Body.String())
		}
	}
	var writes int
	if _, err = a.desktopKey(t.Context(), "default", fixtureCollection(filepath.Join(fixture, "absent"), &writes), emptyKeyringHistory); err != nil {
		t.Fatal(err)
	}
	gen := a.batchGenerationLocked()
	if err = s.executeRebuildDeviceReset(guestprofile.Options{}, false); err == nil {
		t.Fatal("fixture should stop before guest creation")
	}
	var staged []deviceResetArchive
	b, err := os.ReadFile(filepath.Join(fixture, "staging.json"))
	if err != nil || json.Unmarshal(b, &staged) != nil || len(staged) != 1 || !staged[0].CleanKeyrings || staged[0].KeyGeneration != gen {
		t.Fatal("container rebuild lost generation", err, staged)
	}
	if err = s.restoreDeviceArchive(id); err != nil {
		t.Fatal(err)
	}
	left := s.listDeviceResetArchives()
	if len(left) != 1 || !left[0].cleanFor(gen) || left[0].ContainerEngineID != activeEngineID {
		t.Fatal("container swap lost its proof", left)
	}
	b, err = os.ReadFile(filepath.Join(fixture, "names.json"))
	var names map[string]string
	if err != nil || json.Unmarshal(b, &names) != nil || names[r.Name()] != retiredEngineID || names[r.Name()+"-archive-"+left[0].ID] != activeEngineID {
		t.Fatal("identity-less active container was discarded")
	}
	archiveName := r.Name() + "-archive-" + left[0].ID
	saveNames := func() {
		t.Helper()
		raw, err := json.Marshal(names)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fixture, "names.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	names[archiveName] = "unrelated-fixture"
	saveNames()
	if err = s.deleteDeviceArchive(t.Context(), left[0].ID); err == nil {
		t.Fatal("explicit delete accepted replacement at archive name")
	}
	if engineID, err := r.ArchiveContainerID(t.Context(), left[0].ID); err != nil || engineID != "unrelated-fixture" {
		t.Fatal("deleted replacement container", engineID, err)
	}
	if m, err := s.hostArchive(left[0].ID); err != nil || m.ContainerEngineID != activeEngineID {
		t.Fatal("deleted host evidence after engine conflict", m, err)
	}
	delete(names, archiveName)
	saveNames()
	// A prior successful engine deletion with a lost host receipt can finish.
	if err = s.deleteDeviceArchive(context.Background(), left[0].ID); err != nil {
		t.Fatal(err)
	}

	// Detach the active container while leaving a real profile. Going to a
	// container and back must return to that empty slot without starting it.
	if _, err = r.ArchiveCurrentIf(t.Context(), id, retiredEngineID); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err = saveArchiveManifest(dir, deviceResetArchive{ID: id, State: "ready", RuntimeKind: "container", ContainerArchiveID: id, ContainerEngineID: retiredEngineID}); err != nil {
		t.Fatal(err)
	}
	profile, err := guestprofile.New(guestprofile.Options{Hostname: "PROFILE-ONLY"})
	if err != nil {
		t.Fatal(err)
	}
	if err = guestprofile.Replace(s.profile, profile); err != nil {
		t.Fatal(err)
	}
	starts := 0
	s.deviceReset.startEnv = func(bool) error { starts++; return nil }
	if err = s.restoreDeviceArchive(id); err != nil {
		t.Fatal(err)
	}
	only := s.listDeviceResetArchives()
	if len(only) != 1 || only[0].ContainerArchiveID != "" || !only[0].HasGuestProfile || !only[0].cleanFor(gen) || starts != 1 {
		t.Fatal(only, starts)
	}
	if err = s.restoreDeviceArchive(only[0].ID); err != nil {
		t.Fatal(err)
	}
	active, err := r.State(t.Context())
	if err != nil || active.Exists || starts != 1 {
		t.Fatal("restoring an empty slot must not start it", active, starts, err)
	}
	back, err := guestprofile.Load(s.profile)
	if err != nil || back == nil || back.Hostname != profile.Hostname {
		t.Fatal(back, err)
	}
}
