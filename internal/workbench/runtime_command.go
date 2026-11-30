package workbench

import (
	"context"
	"io"
	"path/filepath"

	"al.essio.dev/pkg/shellescape"
)

// RunEnvironmentCommand shares the real SSH transport used by the workbench.
// Arguments are explicitly supplied by a local CLI user, never by a web page.
func RunEnvironmentCommand(ctx context.Context, configPath string, args []string, stdin io.Reader, stdout, stderr io.Writer, interactive bool) error {
	s := &Server{profile: filepath.Dir(configPath), configPath: configPath}
	return RunEnvironmentCommandIn(ctx, configPath, guestPath(s.environmentDir()), args, stdin, stdout, stderr, interactive)
}

// RunEnvironmentCommandIn runs args from workdir, a directory in the
// environment. The command does not run when it cannot cd there.
func RunEnvironmentCommandIn(ctx context.Context, configPath, workdir string, args []string, stdin io.Reader, stdout, stderr io.Writer, interactive bool) error {
	s := &Server{profile: filepath.Dir(configPath), configPath: configPath}
	terminal := "-T"
	if interactive {
		terminal = "-tt"
	}
	if len(args) > 0 {
		switch args[0] {
		case "claude", "/usr/local/bin/claude":
			args = append([]string{"/usr/bin/python3", "-I", "/usr/local/bin/client_runtime.py", "--official-cli"}, args[1:]...)
		case "cage-claude-account", "/usr/local/bin/cage-claude-account":
			args = append([]string{"/usr/bin/python3", "-I", "/usr/local/bin/cage-claude-account", "--controlled-v2"}, args[1:]...)
		}
	}
	command := "cd -- " + shellescape.Quote(workdir) + " && exec " + shellescape.QuoteCommand(args)
	cmd := s.link().controlCommand(ctx, terminal, command)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	return cmd.Run()
}

// RunEnvironmentShell is the interactive work-user login, with its own startup files.
func RunEnvironmentShell(ctx context.Context, configPath string, stdin io.Reader, stdout, stderr io.Writer) error {
	s := &Server{profile: filepath.Dir(configPath), configPath: configPath}
	cmd := s.link().terminalCommand(ctx, false, shellTerminalScript(guestPath(s.environmentDir())))
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	return cmd.Run()
}
