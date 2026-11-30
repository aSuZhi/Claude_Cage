package workbench

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

// Exercise the real Windows parent-image, file-identity and named-pipe checks
// using two fixture executables with the shipped directory layout.
func TestWindowsNativeOwnerPipe(t *testing.T) {
	const role = "CAGE_TEST_PRIVATE_OWNER_ROLE"
	const childVar = "CAGE_TEST_PRIVATE_OWNER_CHILD"
	switch os.Getenv(role) {
	case "backend":
		owner, err := nativeOwner()
		if err != nil || owner != os.Getppid() {
			t.Fatal("private owner check", err)
		}
		return
	case "shell":
		cmd := exec.Command(os.Getenv(childVar), "-test.run=^TestWindowsNativeOwnerPipe$")
		cmd.Env = append(os.Environ(), role+"=backend", "CAGE_DESKTOP_OWNER_PID="+strconv.Itoa(os.Getpid()))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("private backend: %v %s", err, out)
		}
		return
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "resources"), 0700); err != nil {
		t.Fatal(err)
	}
	shell := filepath.Join(dir, "Cage.exe")
	backend := filepath.Join(dir, "resources", "cage.exe")
	for _, path := range []string{shell, backend} {
		in, err := os.Open(os.Args[0])
		if err != nil {
			t.Fatal(err)
		}
		out, err := os.Create(path)
		if err != nil {
			in.Close()
			t.Fatal(err)
		}
		_, err = io.Copy(out, in)
		in.Close()
		closeErr := out.Close()
		if err != nil || closeErr != nil {
			t.Fatal("fixture copy", err, closeErr)
		}
	}
	cmd := exec.Command(shell, "-test.run=^TestWindowsNativeOwnerPipe$")
	cmd.Env = append(os.Environ(), role+"=shell", childVar+"="+backend)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("native fixture: %v %s", err, out)
	}
}
