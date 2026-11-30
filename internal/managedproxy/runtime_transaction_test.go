package managedproxy

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Lee-xeo/Claude-Cage/internal/host"
)

func TestActivationSerializesOtherProcesses(t *testing.T) {
	const childProfile = "CAGE_TEST_ACTIVATION_PROFILE"
	if profile := os.Getenv(childProfile); profile != "" {
		candidate, err := Load(profile)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Println("loaded")
		// Wait until the parent has persisted a new generation.
		if _, err := bufio.NewReader(os.Stdin).ReadByte(); err != nil {
			t.Fatal(err)
		}
		fmt.Println("contending")
		err = WithRuntimeTransaction(profile, func(tx RuntimeTransaction) error {
			if err := tx.Save(&candidate); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(profile, "switched"), []byte("stale"), 0600)
		})
		if !errors.Is(err, host.ErrStoreChanged) {
			t.Fatalf("stale activation: %v", err)
		}
		return
	}
	profile := t.TempDir()
	winner, err := Load(profile)
	if err != nil {
		t.Fatal(err)
	}
	if err = winner.Save(profile); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestActivationSerializesOtherProcesses$")
	child.Env = append(os.Environ(), childProfile+"="+profile)
	child.Stderr = os.Stderr
	output, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	input, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewReader(output)
	expect := func(want string) error {
		got, err := lines.ReadString('\n')
		if err != nil || got != want+"\n" {
			return fmt.Errorf("child reported %q: %v", got, err)
		}
		return nil
	}
	if err := expect("loaded"); err != nil {
		t.Fatal(err)
	}
	finished := make(chan error, 1)
	err = WithRuntimeTransaction(profile, func(tx RuntimeTransaction) error {
		winner.Revision = NewRuntimeRevision()
		if err := tx.Save(&winner); err != nil {
			return err
		}
		if _, err := input.Write([]byte{1}); err != nil {
			return err
		}
		if err := expect("contending"); err != nil {
			return err
		}
		go func() { finished <- child.Wait() }()
		select {
		case err := <-finished:
			return fmt.Errorf("child finished inside the activation transaction: %v", err)
		case <-time.After(100 * time.Millisecond):
		}
		return os.WriteFile(filepath.Join(profile, "switched"), []byte("winner"), 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	current, err := Load(profile)
	if err != nil || current.Revision != winner.Revision {
		t.Fatalf("winner was replaced: %v", err)
	}
	marker, err := os.ReadFile(filepath.Join(profile, "switched"))
	if err != nil || string(marker) != "winner" {
		t.Fatal("loser changed the active generation", err)
	}
}
