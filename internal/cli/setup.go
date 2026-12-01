package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	agentvm "github.com/Lee-xeo/Claude-Cage"
	"github.com/Lee-xeo/Claude-Cage/internal/cage"
	"github.com/Lee-xeo/Claude-Cage/internal/diagnostics"
	"github.com/Lee-xeo/Claude-Cage/internal/env"
	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"github.com/Lee-xeo/Claude-Cage/internal/hostimage"
	"github.com/Lee-xeo/Claude-Cage/internal/state"
	"github.com/Lee-xeo/Claude-Cage/internal/ui"
	"github.com/Lee-xeo/Claude-Cage/internal/version"
	"github.com/Lee-xeo/Claude-Cage/internal/vm"
	"github.com/Lee-xeo/Claude-Cage/internal/vmname"
)

const setupUsage = "Usage: agent-vm setup [--disk GB] [--memory GB] [--cpus N] [--preinstall=LIST]"

const setupHelp = `Usage: agent-vm setup [options]

Create a base VM using reviewed packages.
  --preinstall=LIST   python,node,chromium,gh,claude,code-server
                      default/all selects the approved set; none skips these components.
  --disk GB           VM disk size
  --memory GB         VM memory
  --cpus N            Virtual CPU count
  --help              Show this help
`

var software = agentvm.ApprovedPreinstall()
var defaultSoftware = software

// skipPrereqs is for tests, on hosts without KVM.
var skipPrereqs = false

type install map[string]bool

func (in install) set(names ...string) {
	for _, n := range names {
		in[n] = true
	}
}

// exports are the choices as the setup script reads them.
func (in install) exports() string {
	var b strings.Builder
	for _, n := range software {
		v := 0
		if in[n] {
			v = 1
		}
		fmt.Fprintf(&b, "export AGENT_VM_INSTALL_%s=%d\n", strings.ToUpper(strings.ReplaceAll(n, "-", "_")), v)
	}
	return b.String()
}

// setupCmd: `setup [options]`, the options given before it included. Of the
// VM options, it takes the resources.
func (e *app) setupCmd(ctx context.Context, args []string) int {
	disk, memory, cpus := 10, 3, 1
	memorySeen := false
	in := install{}
	in.set(defaultSoftware...)
	preinstall, preinstallSeen := "", false
	for len(args) > 0 {
		o := newVMOpts()
		n, err := o.take(args)
		if err != nil {
			fmt.Fprintf(e.io.Stderr, "Error: %v\n", err)
			return exitUsage
		}
		if n > 0 {
			switch {
			case o.Disk > 0:
				disk = o.Disk
			case o.Memory > 0:
				memory, memorySeen = o.Memory, true
			case o.CPUs > 0:
				cpus = o.CPUs
			default:
				name, _, _ := strings.Cut(args[0], "=")
				fmt.Fprintf(e.io.Stderr, "Unknown option: %s\n%s\n", name, setupUsage)
				return exitUsage
			}
			args = args[n:]
			continue
		}
		switch a := args[0]; {
		case a == "--help" || a == "-h":
			fmt.Fprint(e.io.Stdout, setupHelp)
			return 0
		case a == "--preinstall":
			// Only a value that is not an option: a bare --preinstall is the
			// default set, without swallowing a following --disk.
			preinstallSeen = true
			if len(args) > 1 && args[1] != "" && !strings.HasPrefix(args[1], "-") {
				preinstall, args = args[1], args[2:]
			} else {
				args = args[1:]
			}
		case strings.HasPrefix(a, "--preinstall="):
			preinstall, preinstallSeen, args = strings.TrimPrefix(a, "--preinstall="), true, args[1:]
		default:
			fmt.Fprintf(e.io.Stderr, "Unknown option: %s\n%s\n", a, setupUsage)
			return exitUsage
		}
	}
	if preinstallSeen {
		in = install{}
		if preinstall == "" {
			preinstall = "default"
		}
		if err := agentvm.ValidatePreinstall(preinstall); err != nil {
			fmt.Fprintln(e.io.Stderr, err)
			return exitUsage
		}
		for _, f := range strings.Split(preinstall, ",") {
			f = strings.TrimSpace(f)
			switch {
			case f == "":
			case f == "all":
				in.set(software...)
			case f == "default":
				in.set(defaultSoftware...)
			case f == "none":
			default:
				in.set(f)
			}
		}
	}

	fmt.Fprintln(e.io.Stdout, "Starting agent-vm setup...")
	if !skipPrereqs && (!host.LinuxPrereqs(e.io.Stderr) || !host.WindowsPrereqs(e.io.Stdout, e.io.Stderr)) {
		return 1
	}
	if !preinstallSeen && e.ui.CanAsk() {
		disk, memory, cpus = e.wizard(in, disk, memory, cpus, memorySeen)
	}
	return e.buildBase(ctx, in, disk, memory, cpus)
}

// swapBase puts the finished build in the base's place: the old base and its
// markers go, the build is cloned to the base's name and marked ready, last
// the build goes. Under the base's lock, so that no start clones the base
// meanwhile. Lima has no rename, so the disk is copied once more; the build
// is kept if the copy cannot be made, and said.
func (e *app) swapBase(ctx context.Context, b vm.Backend) bool {
	w := e.io.Stderr
	unlock, err := e.lockVM(ctx, vmname.Template)
	if err != nil {
		fmt.Fprintf(w, "Error: could not lock the base template: %v. The new base is VM '%s'; 'agent-vm setup' again builds another.\n", err, building)
		return false
	}
	defer unlock()
	if d := filepath.Join(LimaHome(e.state), vmname.Template); isDirNoYAML(d) {
		fmt.Fprintf(w, "Detected partial VM state at %s (no lima.yaml): cleaning up.\n", d)
		if err := host.RemoveAllWritable(d); err != nil {
			fmt.Fprintf(w, "Error: could not remove %s: %v\n", d, err)
			return false
		}
	}
	// Forgets the old base's markers with it: from here on, nothing says a
	// base is ready.
	if !e.deleteVM(ctx, vmname.Template) {
		fmt.Fprintf(w, "Error: could not replace the base VM. The new one is VM '%s'; 'agent-vm setup' again builds another.\n", building)
		return false
	}
	if err := b.Clone(ctx, building, vmname.Template); err != nil {
		fmt.Fprintf(w, "Error: could not copy the new base VM to '%s': %v\nThere is no base now. The new one is VM '%s'; 'agent-vm setup' again builds another.\n", vmname.Template, err, building)
		return false
	}
	// The clone copies the build's running record. The base never runs, and a
	// record whose PID is later reused would hold every configuration change.
	if err := os.Remove(filepath.Join(LimaHome(e.state), vmname.Template, "cage-running.json")); err != nil && !os.IsNotExist(err) {
		fmt.Fprintf(w, "Warning: could not remove the copied running record from the base VM: %v\n", err)
	}
	// The version last: it says the base can be cloned.
	if err := e.state.Write(state.BaseBuiltBy, []byte(version.Version+"\n")); err != nil {
		fmt.Fprintf(w, "Error: could not record the version that built the base: %v\nThe base VM is not marked ready: 'agent-vm setup' again.\n", err)
		return false
	}
	if err := e.state.Write(state.BaseVersion, []byte(strconv.FormatInt(time.Now().Unix(), 10)+"\n")); err != nil {
		fmt.Fprintf(w, "Error: could not record when the base was built: %v\nThe base VM is not marked ready: 'agent-vm setup' again.\n", err)
		return false
	}
	if !e.deleteVM(ctx, building) {
		fmt.Fprintf(w, "Warning: the base is ready, but VM '%s' stays: 'agent-vm rm %s' frees its disk.\n", building, building)
	}
	return true
}

// wizard asks for the software and the resources, on the terminal.
func (e *app) wizard(in install, disk, memory, cpus int, memorySeen bool) (int, int, int) {
	w := e.io.Stderr
	u := e.ui
	yn := func(q string, def bool) bool { return u.AskYN(q, def) }
	fmt.Fprint(w, "\nagent-vm setup wizard\n─────────────────────\n\n"+
		"These settings apply to the base VM image. Every per-project VM is\n"+
		"cloned from it, so anything preinstalled here is available in all\n"+
		"future agent VMs. You can still install extra tools inside any\n"+
		"individual VM later (e.g. via `agent-vm shell`).\n\n"+
		"For more: https://www.agent-vm.org/\n\n"+
		"Software\n────────\n"+
		"  Python, Node.js, Chromium, gh, Claude Code, code-server\n")
	if !yn("Use this default", true) {
		for _, name := range software {
			in[name] = yn(name, true)
		}
	}
	// The editor needs more memory than the agents alone. --memory wins.
	if in["code-server"] && !memorySeen {
		memory = 4
	}
	fmt.Fprint(w, "\nDefault resources\n─────────────────\n(per-VM override with --disk / --memory / --cpus on any agent-vm command)\n\n")
	fmt.Fprintf(w, "  Disk     %d GB\n  Memory   %d GB\n  CPUs     %d\n\n", disk, memory, cpus)
	if !yn("Use these defaults", true) {
		disk = u.AskInt("Disk size in GB", disk, 0)
		memory = u.AskInt("Memory in GB", memory, 0)
		cpus = u.AskInt("Number of CPUs", cpus, 0)
	}
	fmt.Fprintln(w)
	return disk, memory, cpus
}

// building is the VM the new base is built as. The base that is there keeps
// serving the starts, with its markers, until the new one is complete.
const building = vmname.Building

// buildBase makes the base template: built as `building` (created, booted,
// provisioned by the setup script and the user's, stopped), then swapped in
// for the base and marked as ready. A setup that fails before the swap
// leaves the base it found.
func (e *app) buildBase(ctx context.Context, in install, disk, memory, cpus int) int {
	b, err := e.backend()
	if err != nil {
		fmt.Fprintf(e.io.Stderr, "Error: %v\n", err)
		return 1
	}
	if lima, ok := b.(*vm.Lima); ok {
		names := []string{building, vmname.Template}
		if e.cageProfile != "" {
			names = append(names, cage.InstanceName(e.cageProfile, cage.EnvironmentDir(e.cageProfile)))
		}
		for _, name := range names {
			if err := lima.ValidateName(name); err != nil {
				fmt.Fprintf(e.io.Stderr, "Error: %s\n", diagnostics.Redact(err.Error()))
				return 1
			}
		}
	}
	// One setup at a time: two would build in the same VM.
	unlockSetup, err := e.lockVM(ctx, vmname.Template+"-setup")
	if err != nil {
		fmt.Fprintf(e.io.Stderr, "Error: could not lock the base template's setup: %v\n", err)
		return 1
	}
	defer unlockSetup()
	if !(&start{app: e, ctx: ctx}).limaOverridesOK() {
		return 1
	}
	if err := policiesErr(e.state); err != nil {
		fmt.Fprintf(e.io.Stderr, "Error: %v\n", err)
		return 1
	}
	warnDomains(e.state, e.io.Stderr)
	// A build an earlier setup left, finished or not, is not this one's.
	if d := filepath.Join(LimaHome(e.state), building); isDirNoYAML(d) {
		fmt.Fprintf(e.io.Stderr, "Detected partial VM state at %s (no lima.yaml): cleaning up.\n", d)
		if err := host.RemoveAllWritable(d); err != nil {
			fmt.Fprintf(e.io.Stderr, "Error: could not remove %s: %v\n", d, err)
			return 1
		}
	}
	resume := false
	if os.Getenv("CLAUDE_CAGE_CONFIG") != "" {
		previous, err := b.Get(ctx, building)
		resume = err == nil && previous != nil
	}
	if !resume && !e.deleteVM(ctx, building) {
		return 1
	}

	cpus = host.Cap("cpus", cpus, e.io.Stderr)
	memory = host.Cap("memory", memory, e.io.Stderr)
	host.WarnDiskSpace(LimaHome(e.state), disk, e.io.Stderr)

	if err := os.MkdirAll(string(e.state), 0o755); err != nil {
		fmt.Fprintf(e.io.Stderr, "Error: %v\n", err)
		return 1
	}
	logPath := e.state.Path("setup.log")
	var log io.WriteCloser
	if configPath := os.Getenv(cage.ConfigEnv); configPath != "" {
		logPath = filepath.Join(filepath.Dir(configPath), "logs")
		log = diagnostics.New(filepath.Dir(configPath)).Stream("setup", "info")
	} else {
		log, err = os.Create(logPath)
	}
	if err != nil {
		fmt.Fprintf(e.io.Stderr, "Error: %v\n", err)
		return 1
	}
	defer log.Close()
	// Every step from here shows its output in a 10-line window, all of it
	// kept in one log for when something fails.
	windowed := func(fn func(w io.Writer) error) bool {
		win := e.ui.NewWindow(e.io.Stdout, log)
		err := fn(win)
		win.Close()
		if err != nil {
			fmt.Fprintf(log, "%v\n", err)
			fmt.Fprintf(e.io.Stderr, "Error: %s\n", diagnostics.Redact(err.Error()))
			// Redaction hides each image location; name them by fixed codes.
			if summary := vm.ImageDownloadSummary(err); summary != "" {
				fmt.Fprintln(log, summary)
				fmt.Fprintln(e.io.Stderr, summary)
			}
			if f, ok := e.io.Stdout.(*os.File); ok && ui.IsTerminal(f) && os.Getenv(cage.ConfigEnv) == "" {
				fmt.Fprint(e.io.Stderr, ui.Tail(logPath, 20))
			}
			return false
		}
		return true
	}
	stopBase := func() { _ = b.Stop(ctx, building) }

	fmt.Fprintln(e.io.Stdout, "Creating base VM...")
	none := []vm.Mount{}
	if !resume && !windowed(func(w io.Writer) error {
		template, err := hostimage.LinuxTemplate(string(e.state))
		if err != nil {
			return err
		}
		return b.Create(ctx, building, template, vm.Settings{CPUs: cpus, MemoryGiB: memory, DiskGiB: disk, Mounts: &none, NoContainerd: true}, w)
	}) {
		fmt.Fprintf(e.io.Stderr, "Error: Failed to create base VM. Full log: %s\n", logPath)
		return 1
	}
	(&start{app: e, ctx: ctx, name: building}).printResources(e.io.Stdout)

	fmt.Fprintln(e.io.Stdout, "Starting the selected base system...")
	if !windowed(func(w io.Writer) error { return e.startVM(vm.WithFirstBoot(ctx), b, building, w) }) {
		ha := filepath.Join(LimaHome(e.state), building, "ha.stderr.log")
		fmt.Fprintf(e.io.Stderr, "Error: Failed to start base VM. Full log: %s\nLima's own log: %s\n", logPath, ha)
		host.WindowsStartHint(e.io.Stderr, logPath, ha)
		return 1
	}

	// The choices as export lines, then the script, on stdin. Without them it
	// installs the default set.
	fmt.Fprintln(e.io.Stdout, "Installing packages inside VM...")
	if !windowed(func(w io.Writer) error {
		code, err := b.Shell(ctx, building, vm.ShellOpts{Control: true, Args: []string{"bash", "-s"},
			Stdin: strings.NewReader(cageInstallEnv() + in.exports() + agentvm.SetupScript), Stdout: w, Stderr: w})
		if err == nil && code != 0 {
			err = fmt.Errorf("exit status %d", code)
		}
		return err
	}) {
		fmt.Fprintf(e.io.Stderr, "Error: Setup script failed. Full log: %s\n", logPath)
		stopBase()
		return 1
	}

	if user, ok := readRegular(e.state.Path("setup.sh")); ok {
		fmt.Fprintf(e.io.Stdout, "Running custom setup from %s...\n", e.state.Path("setup.sh"))
		args := []string{"zsh", "-f", "-s"}
		if os.Getenv(cage.ConfigEnv) != "" {
			// Cage owns this script and its Bash functions. A guest's default
			// login shell must not change their syntax or reserved variables.
			args = []string{"bash", "-s"}
		}
		code, err := b.Shell(ctx, building, vm.ShellOpts{Control: true, Args: args,
			Stdin: strings.NewReader(env.StripCR(user)), Stdout: e.io.Stdout, Stderr: e.io.Stderr})
		if err != nil || code != 0 {
			fmt.Fprintln(e.io.Stderr, "Error: Custom setup script failed.")
			stopBase()
			return 1
		}
	}

	// Ready only once stopped: Lima clones only a stopped instance.
	if !e.stopVM(ctx, building) {
		fmt.Fprintf(e.io.Stderr, "Error: the new base VM is set up but did not stop: 'agent-vm stop %s', then 'agent-vm setup' again. The base from before is untouched.\n", building)
		return 1
	}
	if !e.swapBase(ctx, b) {
		return 1
	}

	fmt.Fprint(e.io.Stdout, "\nBase VM ready. Try one of these in any project directory:\n  agent-vm shell\n")
	for _, a := range []string{"claude", "opencode", "codex", "vibe", "pi"} {
		if in[a] {
			fmt.Fprintf(e.io.Stdout, "  agent-vm %s\n", a)
		}
	}
	if in["code-server"] {
		fmt.Fprintln(e.io.Stdout, "  agent-vm code")
	}
	// Only worth saying to someone with a VM to re-clone.
	if vms, err := e.agentVMs(ctx); err == nil && len(vms) > 1 {
		fmt.Fprint(e.io.Stdout, "\n"+staleBaseHint(true)+"\n")
	}
	return 0
}

func cageInstallEnv() string {
	if os.Getenv("CLAUDE_CAGE_CONFIG") != "" {
		progress := ""
		if os.Getenv("CAGE_SETUP_PROGRESS") == "1" {
			progress = "export CAGE_SETUP_PROGRESS=1\n"
		}
		return "set -e\nexport CLAUDE_CAGE=1\n" + progress + cage.InstallTLS12Prelude(os.Getenv(cage.InstallTLS12Env) == "1") + cage.ToolInstallPrelude() + "\ncage_prepare_base() {\n" + cage.DebianPrepareScriptFor(os.Getenv(cage.DebianMirrorEnv)) + "\n}\n"
	}
	return "set -e\n" + cage.ToolInstallPrelude()
}
