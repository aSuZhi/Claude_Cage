package diagnostics

import (
	"archive/zip"
	"bytes"
	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportExcludesAllPrivateRecordsAndRuntimeFiles(t *testing.T) {
	profile := t.TempDir()
	const secret = "STAGE3-PRIVATE-CANARY-5981"
	for _, path := range []string{"config.json", "previous-profile.json", "phones.json", "mobile-paired-device.json", "proxy/sources.json", "proxy/config.yaml", "proxy/validate-123.yaml", "proxy/preflight-123/config.yaml", "logs/sources.json", "logs/phones.json"} {
		if err := host.ReplacePrivate(filepath.Join(profile, path), []byte(secret), nil); err != nil {
			t.Fatal(err)
		}
	}
	s := New(profile)
	if err := s.Record("warn", "proxy", `{"Seed":"`+secret+`","Lookup":"`+secret+`","Admin":"`+secret+`"}`); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := s.Export(&out, "offline", nil, "unavailable"); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range z.File {
		if f.Name != "README.txt" && f.Name != "manifest.json" && !strings.HasPrefix(f.Name, "logs/events") {
			t.Fatal("unexpected archive member", f.Name)
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil || bytes.Contains(data, []byte(secret)) {
			t.Fatal("secret in export", f.Name)
		}
	}
	if _, err := os.Stat(filepath.Join(profile, "proxy/config.yaml")); err != nil {
		t.Fatal("export mutated proxy storage")
	}
}
