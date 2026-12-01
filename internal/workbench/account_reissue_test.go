package workbench

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lee-xeo/Claude-Cage/internal/durable"
)

func TestLegacyAgentUnlockReturnsOnlyDurableReissueReminder(t *testing.T) {
	s := agentTestController(t)
	a, _, oldCode := legacyProfile(t)
	s.account = a
	body, err := AgentCall(t.Context(), s.configPath, "account.unlock", json.RawMessage(`{"password":"old-fixture-password"}`))
	var view accountView
	if err != nil || json.Unmarshal(body, &view) != nil || !view.Unlocked || !view.RecoveryReissueRequired || view.RecoveryReady || a.record.Recovery != nil || bytes.Contains(body, []byte("recovery_key")) || bytes.Contains(body, []byte(oldCode)) {
		t.Fatal("Agent unlock returned an incorrect public state", err)
	}
	for _, action := range []string{"create", "recovery-generate", "recovery-reset"} {
		path := "/api/account/" + action
		for _, op := range AgentOperations() {
			if op.path == path {
				t.Fatal("advertised recovery issuer", action)
			}
		}
		if _, err = AgentCall(t.Context(), s.configPath, "account."+action, nil); err == nil {
			t.Fatal("named issuer allowed", action)
		}
		if _, err = AgentRequest(t.Context(), s.configPath, AgentTarget{}, "POST", path, nil, "application/json", ""); err == nil {
			t.Fatal("raw issuer allowed", action)
		}
		for _, who := range []string{"browser", "agent", "marked-native", "forwarded"} {
			r := httptest.NewRequest("POST", s.origin+path, strings.NewReader("{}"))
			r.Header.Set("Origin", s.origin)
			r.Header.Set("Content-Type", "application/json")
			r.AddCookie(&http.Cookie{Name: s.cookieName(), Value: s.session})
			if who == "agent" {
				r.AddCookie(&http.Cookie{Name: s.cookieName() + "-agent", Value: agentViewProof(s.token)})
			}
			if who == "marked-native" || who == "forwarded" {
				r.AddCookie(&http.Cookie{Name: s.cookieName() + "-desktop", Value: trustedViewProof(s.token)})
				if who == "marked-native" {
					r.Header.Set(jobInitiatorHeader, jobInitiatorAgent)
				} else {
					r.Header.Set("X-Cage-Untrusted-Settings", "1")
				}
			}
			rr := httptest.NewRecorder()
			s.handler().ServeHTTP(rr, r)
			if rr.Code != http.StatusForbidden || strings.Contains(rr.Body.String(), "recovery_key") {
				t.Fatal(who, action, rr.Code)
			}
		}
	}
	denied := nativeAccountPost(s, "/api/account/recovery-generate", `{"password":"wrong"}`)
	if denied.Code == http.StatusOK || !a.view().RecoveryReissueRequired {
		t.Fatal("bad password cleared reminder")
	}
	a.nextAttempt = time.Time{}
	issued := nativeAccountPost(s, "/api/account/recovery-generate", `{"password":"old-fixture-password"}`)
	var reply struct {
		accountView
		Code string `json:"recovery_key"`
	}
	if issued.Code != 200 || json.Unmarshal(issued.Body.Bytes(), &reply) != nil || len(reply.Code) != 71 || reply.RecoveryReissueRequired || !reply.RecoveryReady {
		t.Fatal("native reissue failed", issued.Code)
	}
	a, err = loadLocalAccount(filepath.Dir(a.path))
	if err != nil || a.view().RecoveryReissueRequired || !a.view().RecoveryReady {
		t.Fatal("completed enrollment not durable", err)
	}
}

func TestUnlockTransportProjectsOlderWorkloadResponse(t *testing.T) {
	resp := &http.Response{Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"unlocked":true,"recovery_key":"fixture-must-stay-private"}`))}
	if err := publicUnlockResponse(resp); err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil || !bytes.Contains(body, []byte(`"unlocked":true`)) || bytes.Contains(body, []byte("recovery_key")) || bytes.Contains(body, []byte("fixture-must-stay-private")) || resp.ContentLength != int64(len(body)) {
		t.Fatal("legacy secret crossed transport")
	}
}

func TestInterruptedNativeRecoveryEnrollmentKeepsReminder(t *testing.T) {
	a, _, _ := legacyProfile(t)
	if err := a.unlock(legacyTestPassword); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(a.path)
	flush := durable.SyncDir
	t.Cleanup(func() { durable.SyncDir = flush })
	durable.SyncDir = func(path string) error {
		if path == dir {
			return errors.New("directory sync interrupted")
		}
		return flush(path)
	}
	code, err := a.generateRecovery(legacyTestPassword)
	if err == nil || code != "" {
		t.Fatal("unconfirmed recovery code delivered")
	}
	durable.SyncDir = flush
	b, err := loadLocalAccount(dir)
	if err != nil || !b.view().RecoveryReissueRequired || b.view().RecoveryReady {
		t.Fatal("missing reminder on restart", err)
	}
	if err = b.unlock(legacyTestPassword); err != nil {
		t.Fatal(err)
	}
	if !b.view().RecoveryReissueRequired {
		t.Fatal("ordinary unlock dismissed recovery reminder")
	}
	if code, err = b.generateRecovery(legacyTestPassword); err != nil || len(code) != 71 || b.view().RecoveryReissueRequired {
		t.Fatal("explicit reissue", err)
	}
}
