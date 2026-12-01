package workbench

import (
	"encoding/json"
	"github.com/Lee-xeo/Claude-Cage/internal/loopback"
	"os"
	"path/filepath"
	"testing"
)

func TestRemoteCredentialsRequirePipe(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "capture"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := WriteServerEntry("missing-config", true, f); err == nil || err.Error() != "远程凭据仅可写入专用连接管道" {
		t.Fatal("regular file accepted or contacted controller", err)
	}
	st, err := f.Stat()
	if err != nil || st.Size() != 0 {
		t.Fatal("output before check", err)
	}
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	if err := checkEntryPipe(null); err == nil {
		t.Fatal("device accepted")
	}
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer read.Close()
	defer write.Close()
	if err := checkEntryPipe(write); err != nil {
		t.Fatal(err)
	}
}

func TestRemoteEntryDeliversAudienceProofOnPipe(t *testing.T) {
	s := agentTestController(t)
	s.instanceID = randomToken()
	for _, desktop := range []bool{false, true} {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		err = WriteServerEntry(s.configPath, desktop, w)
		_ = w.Close()
		var result RemoteEntry
		decodeErr := json.NewDecoder(r).Decode(&result)
		_ = r.Close()
		if err != nil || decodeErr != nil || !result.Capabilities["recovery_confirm"] || result.Origin != s.origin || result.ExchangeProof != loopback.Proof(s.token, loopback.Remote, result.Ticket) {
			t.Fatal("private remote entry failed", err, decodeErr)
		}
	}
}
