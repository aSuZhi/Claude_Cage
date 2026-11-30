package cliconversation

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestProviderRefusesBeforeStartingProcess(t *testing.T) {
	for _, env := range []string{"ANTHROPIC_BASE_URL=http://provider.invalid", "ANTHROPIC_BASE_URL=http://127.0.0.1", "ANTHROPIC_BASE_URL=https://user@example.invalid", "ANTHROPIC_BASE_URL=https://example.invalid:65536", "ANTHROPIC_BASE_URL=https://example.invalid/#f", "NODE_TLS_REJECT_UNAUTHORIZED=0"} {
		var prepared *exec.Cmd
		r := Runner{Command: func(ctx context.Context, _ string, _ []string) (*exec.Cmd, error) {
			prepared = exec.CommandContext(ctx, os.Args[0], "-test.run=^$")
			prepared.Env = []string{env, "ANTHROPIC_API_KEY=fixture-secret"}
			return prepared, nil
		}}
		result, err := r.Run(t.Context(), Turn{Workspace: "project", SessionID: "12345678-1234-1234-1234-123456789abc", Prompt: "test"}, nil)
		if !errors.Is(err, ErrTransportDenied) || result.Started || prepared.Process != nil {
			t.Fatal(env, result, err)
		}
	}
	if err := validateProviderTransport([]string{"ANTHROPIC_BASE_URL=https://localhost:444/edge"}); err != nil {
		t.Fatal(err)
	}
	_, err := readResult(strings.NewReader(`{"type":"system","subtype":"cage_transport_denied"}`), "sid", nil, nil, nil)
	if !errors.Is(err, ErrTransportDenied) {
		t.Fatal(err)
	}
}
