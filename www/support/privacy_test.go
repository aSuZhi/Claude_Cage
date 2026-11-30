package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"

	"encoding/json"
	"strings"
	"testing"
)

func TestLegacyAskPayloadCannotSupplyLearningOrContext(t *testing.T) {
	var in request
	err := json.Unmarshal([]byte(`{"proof":"token","question":"this turn","collect":true,"history":[{"content":"private-history"}],"photo":"private-photo","logExcerpt":"private-log"}`), &in)
	if err != nil || in.Question != "this turn" {
		t.Fatal(in, err)
	}
	out, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"collect", "history", "photo", "logExcerpt", "private-"} {
		if strings.Contains(string(out), field) {
			t.Fatal(field)
		}
	}
}

func TestAskDoesNotForwardLegacyPayloadOrCollectKnowledgeGap(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("rules.md", []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	learned, err := openLessons("knowledge")
	if err != nil {
		t.Fatal(err)
	}
	respondJSON := func(body string) *http.Response {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
	}
	var proofs, models int
	oldModel, oldProof := http.DefaultClient, proofClient
	t.Cleanup(func() { http.DefaultClient, proofClient = oldModel, oldProof })
	proofClient = &http.Client{Transport: fakeGitHub(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != verifier+"/local/cage-proof" {
			t.Fatal(r.URL)
		}
		proofs++
		return respondJSON(`{"ok":true}`), nil
	})}
	http.DefaultClient = &http.Client{Transport: fakeGitHub(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://api.token-link.shop/v1/chat/completions" {
			t.Fatal(r.URL)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(body), "PRIVATE-FIXTURE") || !strings.Contains(string(body), "current question") {
			t.Fatal("unexpected data in model request")
		}
		models++
		result := `{"status":"knowledge_gap","policy":"roadmap","question":"new private lesson","answer":"fixture answer"}`
		if models == 1 {
			result = `{"topic":"roadmap"}`
		}
		data, err := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": message{"assistant", result}}}})
		if err != nil {
			t.Fatal(err)
		}
		return respondJSON(string(data)), nil
	})}
	req := httptest.NewRequest("POST", "/ask", strings.NewReader(`{"question":"current question","proof":"fixture","collect":true,"photo":"PRIVATE-FIXTURE-photo","logExcerpt":"PRIVATE-FIXTURE-log","history":[{"role":"user","content":"PRIVATE-FIXTURE-history"}]}`))
	req.Header.Set("Origin", origin)
	w := httptest.NewRecorder()
	askMux("fixture", &index{}, learned, nil).ServeHTTP(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "fixture answer") || proofs != 1 || models != 3 {
		t.Fatal(w.Code, w.Body, proofs, models)
	}
	files, err := os.ReadDir("knowledge")
	if err != nil || len(files) != 0 || len(learned.items) != 0 {
		t.Fatal("visitor input reached learning storage", err)
	}
}
