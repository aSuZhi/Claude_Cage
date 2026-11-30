package managedproxy

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNodeTLSAllImportBoundaries(t *testing.T) {
	secure := `{name: good, type: http, server: good.invalid, port: 443, tls: true, skip-cert-verify: false, headers: {skip-cert-verify: true}}`
	for _, bad := range []string{"skip-cert-verify: true", "skip-cert-verify: true, skip-cert-verify: false", "Skip_Cert_Verify: 1", "skip-cert-verify: 'unknown'", "skip-cert-verify: false, Skip_Cert_Verify: false", "plugin-opts: {skip-cert-verify: true}", "tls-opts: {rejectUnauthorized: false}"} {
		data := "proxies: [" + secure + ", {name: via, type: http, server: via.invalid, port: 443, dialer-proxy: bad}]\nproxy-providers: {p: {type: inline, payload: [{name: bad, type: trojan, server: tls.invalid, port: 443, " + bad + "}]}}"
		nodes, skipped, err := parseNodes([]byte(data), "fixture")
		if err != nil || len(nodes) != 1 || nodes[0].Name != "good" || len(skipped) != 2 || !strings.Contains(skipped[1].Reason, "证书") {
			t.Fatal(bad, nodes, skipped, err)
		}
	}
	links := []string{"trojan://x@proxy.invalid:443?allowInsecure=1", "tuic://u:p@proxy.invalid:443?allow_insecure=true", "hy2://pw@proxy.invalid:443?insecure=0&insecure=1", "ss://YWVzLTI1Ni1nY206cHc@proxy.invalid:443?plugin=obfs-local%3Bobfs%3Dtls%3Bskip-cert-verify%3Dtrue", "vmess://" + base64.StdEncoding.EncodeToString([]byte(`{"add":"node.invalid","id":"u","port":443,"allowInsecure":true}`))}
	for _, link := range links {
		if _, err := parseShareLink(link); !errors.Is(err, ErrNodeTLS) {
			t.Fatal(link, err)
		}
	}
}
func TestPersistedTLSRevokesAllDependentRoutes(t *testing.T) {
	profile := t.TempDir()
	store, err := Load(profile)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Import("src", "", []byte("proxies: [{name: bad, type: http, server: a.invalid, port: 443}, {name: via, type: http, server: b.invalid, port: 443, dialer-proxy: bad}, {name: good, type: http, server: c.invalid, port: 443}]"), "src", 0, ""); err != nil {
		t.Fatal(err)
	}
	nodes := store.Sources[0].Nodes
	nodes[0].Config["plugin-opts"] = map[string]any{"skip-cert-verify": true}
	store.Selected, store.Revision = nodes[1].ID, "previous"
	if err := store.Save(profile); err != nil {
		t.Fatal(err)
	}
	var reader StoreReader
	loaded, err := reader.Load(profile)
	if err != nil || loaded.Revision != "" || len(loaded.BlockedNodes()) != 2 {
		t.Fatal(err, loaded.Revision, loaded.BlockedNodes())
	}
	if err := reader.Applied(profile, store.Endpoint(), "previous"); !errors.Is(err, ErrNodeTLS) {
		t.Fatal(err)
	}
	if _, err := loaded.Runtime(profile); !errors.Is(err, ErrNodeTLS) {
		t.Fatal(err)
	}
	if _, err := loaded.NodeEndpoint(nodes[1].ID); !errors.Is(err, ErrNodeTLS) {
		t.Fatal(err)
	}
	loaded.Selected = nodes[2].ID
	raw, err := loaded.Runtime(profile)
	if err != nil || strings.Contains(string(raw), nodes[0].ID) || strings.Contains(string(raw), nodes[1].ID) {
		t.Fatal(err)
	}
	path := filepath.Join(Dir(profile), "config.yaml")
	if err := os.WriteFile(path, []byte("proxies: [{name: old-account, server: a.invalid, plugin-opts: {skip-cert-verify: true}}]"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := loaded.checkApplied(profile, loaded.Endpoint(), "previous"); !errors.Is(err, ErrNodeTLS) {
		t.Fatalf("stale secondary route was not retired: %v", err)
	}
	if _, err := BoundInterface(path); !errors.Is(err, ErrNodeTLS) {
		t.Fatal(err)
	}
}

func TestSubscriptionRefreshWithdrawsTLSBeforeReapply(t *testing.T) {
	store := Store{}
	good := "proxies: [{name: pinned, type: http, server: node.invalid, port: 443}]"
	if err := store.Import("src", "", []byte(good), "src", 0, ""); err != nil {
		t.Fatal(err)
	}
	id := store.Sources[0].Nodes[0].ID
	store.Selected, store.Revision = id, "active"
	bad := strings.Replace(good, "port: 443", "port: 443, skip-cert-verify: true", 1)
	if err := store.Import("src", "", []byte(bad), "src", 0, ""); err != nil {
		t.Fatal(err)
	}
	if store.Revision != "" || store.BlockedNodes()[id] != ErrNodeTLS.Error() {
		t.Fatal(store.Revision, store.BlockedNodes())
	}
	if _, err := store.Route(); !errors.Is(err, ErrNodeTLS) {
		t.Fatal(err)
	}
	if _, err := store.NodeEndpoint(id); !errors.Is(err, ErrNodeTLS) {
		t.Fatal(err)
	}
}
