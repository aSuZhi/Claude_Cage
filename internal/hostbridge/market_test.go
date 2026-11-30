package hostbridge

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

type tarFile struct {
	name string
	body string
	kind byte
}

func packTar(t *testing.T, files ...tarFile) []byte {
	t.Helper()
	var packed bytes.Buffer
	compressed := gzip.NewWriter(&packed)
	archive := tar.NewWriter(compressed)
	for _, file := range files {
		kind := file.kind
		if kind == 0 {
			kind = tar.TypeReg
		}
		header := &tar.Header{Name: file.name, Typeflag: kind, Mode: 0o755, Size: int64(len(file.body))}
		if kind == tar.TypeSymlink {
			header.Linkname, header.Size = file.body, 0
		}
		if err := archive.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if kind == tar.TypeReg {
			if _, err := archive.Write([]byte(file.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := compressed.Close(); err != nil {
		t.Fatal(err)
	}
	return packed.Bytes()
}

const marketManifest = `{"name":"notes","version":"1.2.0","description":"Keeps notes","permissions":["files"],"command":["python3","server.py"]}`

type marketTripCounter int

func (c *marketTripCounter) RoundTrip(*http.Request) (*http.Response, error) {
	*c++
	return nil, errors.New("unexpected market request")
}
func TestMarketDisabledBeforeNetworkOrDisk(t *testing.T) {
	var calls marketTripCounter
	client := &http.Client{Transport: &calls}
	market := Market{IndexURL: "https://unused.invalid/index.json"}
	dest := filepath.Join(t.TempDir(), "uncreated")
	e := MarketEntry{Name: "notes", Icon: "https://unused.invalid/icon"}
	if _, err := market.Fetch(t.Context(), client); !errors.Is(err, ErrMarketDisabled) {
		t.Fatal(err)
	}
	if _, _, err := market.FetchIcon(t.Context(), client, e); !errors.Is(err, ErrMarketDisabled) {
		t.Fatal(err)
	}
	if err := market.Install(t.Context(), client, e, dest); !errors.Is(err, ErrMarketDisabled) {
		t.Fatal(err)
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) || calls != 0 {
		t.Fatalf("destination or network touched: %v %d", err, calls)
	}
}

func TestOfflinePluginArchiveRejectsUnexpectedMembers(t *testing.T) {
	for _, entry := range []tarFile{{name: "other/data", body: "fixture"}, {name: "notes/link", kind: tar.TypeSymlink}} {
		if err := unpackPlugin(packTar(t, entry), "notes", t.TempDir()); err == nil {
			t.Fatalf("accepted %s", entry.name)
		}
	}
}

func TestPluginIcons(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "icon-fixture")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(icon string) {
		manifest := `{"name":"icon-fixture","version":"1","description":"Guest fixture","kind":"guest","icon":"` + icon + `","engines":{"cage":">=0.1.0"},"permissions":[],"contributes":{"mcpServers":[{"id":"main","command":["test"]}]}}`
		if err := os.WriteFile(filepath.Join(dir, ManifestFile), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{"../icon.png", "/etc/icon.png", "icon.gif", "a/../icon.svg", "icon.html"} {
		write(bad)
		if _, err := LoadManifest(dir); err == nil {
			t.Errorf("accepted icon %q", bad)
		}
	}
	write("art/icon.svg")
	if _, _, err := ReadIcon(dir); err == nil {
		t.Fatal("read an icon that is not there")
	}
	if err := os.MkdirAll(filepath.Join(dir, "art"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "art", "icon.svg"), []byte("<svg/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if data, kind, err := ReadIcon(dir); err != nil || kind != "image/svg+xml" || string(data) != "<svg/>" {
		t.Fatalf("icon %q %q: %v", data, kind, err)
	}

}

func TestLoadI18nReadsPlainFileOnly(t *testing.T) {
	dir := t.TempDir()
	if got := LoadI18n(dir); got != nil {
		t.Fatalf("missing i18n.json should return nil, got %+v", got)
	}
	if err := os.WriteFile(filepath.Join(dir, I18nFile), []byte(`{"zh-CN":{"displayName":"时钟","description":"显示当前时间。"},"bad!":{"description":"skip"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got := LoadI18n(dir)
	if len(got) != 1 || got["zh-CN"].DisplayName != "时钟" || got["zh-CN"].Description != "显示当前时间。" {
		t.Fatalf("unexpected LoadI18n result: %+v", got)
	}
	linkDir := t.TempDir()
	if err := os.Symlink(filepath.Join(dir, I18nFile), filepath.Join(linkDir, I18nFile)); err == nil {
		if linked := LoadI18n(linkDir); linked != nil {
			t.Fatalf("symlinked i18n.json must be ignored, got %+v", linked)
		}
	}
}

func TestPluginAssetHandleRejectsLargeAndLinkedFiles(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "asset")
	if err := os.WriteFile(file, []byte("contents"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readRootFile(dir, "asset", 1); err == nil {
		t.Fatal("oversize asset")
	}
	got, err := readRootFile(dir, "asset", 8)
	if err != nil || string(got) != "contents" {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, filepath.Join(dir, "sub")); err == nil {
		if _, err := readRootFile(dir, "sub/asset", 8); err == nil {
			t.Fatal("linked component")
		}
	}
}

func TestHostMetadataAndIconRequireEmbeddedPlugin(t *testing.T) {
	root:=t.TempDir()
	if _,err:=InstallDefaultPlugin("use-cage",root);err!=nil{t.Fatal(err)}
	dir:=filepath.Join(root,"use-cage")
	if icon,_,err:=ReadIcon(dir);err!=nil||len(icon)==0{t.Fatal("embedded icon unavailable",err)}
	if err:=os.WriteFile(filepath.Join(dir,"icon.svg"),[]byte("different installed bytes"),0600);err!=nil{t.Fatal(err)}
	if _,err:=LoadInstalledManifest(dir); !errors.Is(err,ErrHostPluginDisabled){t.Fatal("altered host metadata accepted",err)}
	if _,_,err:=ReadIcon(dir);!errors.Is(err,ErrHostPluginDisabled){t.Fatal("altered host icon accepted",err)}
}
