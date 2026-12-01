package cage

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lee-xeo/Claude-Cage/internal/testutil"
)

func TestRelayStaysUpUntilControllerEOF(t *testing.T) {
	cmd := exec.Command(testutil.Python3(t), "-I", "-B", "account-relay-lease.test.py")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("relay lease: %s %v", out, err)
	}
}

func TestEffectiveSSHPolicyRejectsUpstreamOverrides(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	_, tail, ok := strings.Cut(GuestControlSetup, "<<'CAGE_CHECK_SSH'\n")
	check, _, end := strings.Cut(tail, "\nCAGE_CHECK_SSH\n")
	if !ok || !end {
		t.Fatal("missing production check")
	}
	_, tail, ok = strings.Cut(GuestControlSetup, "<<'CAGE_SSH_POLICY'\n")
	policy, _, end := strings.Cut(tail, "\nCAGE_SSH_POLICY\n")
	if !ok || !end {
		t.Fatal("missing production policy")
	}
	dir := t.TempDir()
	if err = os.WriteFile(filepath.Join(dir, "policy"), []byte(policy+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	// Model sshd's first matching setting. Its input is the actual Match
	// config. A conflicting vendor rule applies only to the requested peer.
	stub := `fake_sshd() {
   [ "$1" != -t ] || return 0
   ctx=$3
   printf '%s\n' "$ctx" >> calls
   role=${ctx%%,*}; role=${role#user=}
   awk -v role="$role" -v ctx="$ctx" -v bad="$OVERRIDE" '
     BEGIN {
       if (ctx=="user=cage-relay,host=172.17.0.1,addr=172.17.0.1" && bad!="") {
         split(bad,p," "); setting[p[1]]=p[2]
       }
     }
     $1=="Match" { use=index("," $3 ",", "," role ",")>0; next }
     use && NF>=2 { k=tolower($1); if (!(k in setting)) setting[k]=$2 }
     END {
       if (setting["pubkeyacceptedalgorithms"]=="-*-cert-v01@openssh.com") setting["pubkeyacceptedalgorithms"]="ssh-ed25519,rsa-sha2-512"
       if (!("forcecommand" in setting)) setting["forcecommand"]="none"
       if (!("permittty" in setting)) setting["permittty"]="yes"
       for (k in setting) print k,setting[k]
     }' policy
}
`
	check = strings.Replace(check, "keyfile=\"/var/lib/$role/.ssh/authorized_keys\"", "keyfile=\"./$role.key\"", 1)
	check = strings.ReplaceAll(check, "/usr/sbin/sshd", "fake_sshd")
	check = strings.Replace(check, "/run/cage-ssh-check.XXXXXX", "./stage.XXXXXX", 1)
	for _, bad := range []string{"", "disableforwarding yes", "gatewayports yes", "authorizedkeyscommand /vendor", "permitlisten any", "authenticationmethods any", "permituserrc yes", "pubkeyacceptedalgorithms rsa-sha2-512", "pubkeyacceptedalgorithms ssh-ed25519,ssh-rsa-cert-v01@openssh.com"} {
		cmd := exec.Command(bash, "--noprofile", "--norc", "-c", stub+check)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "OVERRIDE="+bad)
		out, err := cmd.CombinedOutput()
		if bad == "" {
			if err != nil {
				t.Fatalf("safe policy: %s %v", out, err)
			}
			calls, _ := os.ReadFile(filepath.Join(dir, "calls"))
			if len(strings.Fields(string(calls))) != 12 {
				t.Fatalf("missing sshd contexts: %s", calls)
			}
			for _, role := range []string{"cage-control", "cage-relay", "cage-maint"} {
				for _, addr := range []string{"127.0.0.1", "10.0.2.2", "192.168.5.2", "172.17.0.1"} {
					peer := addr
					if addr == "127.0.0.1" {
						peer = "localhost"
					}
					if !strings.Contains(string(calls), "user="+role+",host="+peer+",addr="+addr+"\n") {
						t.Fatal("missing", role, addr)
					}
				}
			}
		} else if err == nil || !strings.Contains(string(out), "cage-relay from 172.17.0.1") {
			t.Fatalf("override %q: %v %s", bad, err, out)
		}
	}
	// A pre-existing RSA identity requires a raw SHA-2 RSA signature. The
	// standalone self-check reads the actual role key when no arg is supplied.
	if err = os.WriteFile(filepath.Join(dir, "cage-relay.key"), []byte("restrict,port-forwarding ssh-rsa fixture\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, allowed := range []bool{true, false} {
		alg := "rsa-sha2-512"
		if !allowed {
			alg = "ssh-ed25519"
		}
		cmd := exec.Command(bash, "--noprofile", "--norc", "-c", stub+check)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "OVERRIDE=pubkeyacceptedalgorithms "+alg)
		out, err := cmd.CombinedOutput()
		if (err == nil) != allowed {
			t.Fatalf("deployed RSA key, %s: %v %s", alg, err, out)
		}
	}

}
