#!/bin/sh
# Cage control SSH
# Run by Lima system provisioning or the container engine as root.
set -eu
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
test "$(id -u)" = 0
# Lima exports its creation-time user even for VMs made on an older host.
# The container engine provisions the image's work account at UID 1000.
work=${LIMA_CIDATA_USER:-$(id -nu 1000)}
case "$work" in ''|-*|*[!a-zA-Z0-9_-]*|cage-control|cage-relay|cage-maint) echo 'Invalid work account' >&2; exit 1;; esac
test "$(id -u "$work")" -gt 0
base=/usr/local/lib/cage-control
home=/var/lib/cage-control
protected_directory() {
  [ "$(find "$1" -maxdepth 0 -type d -uid 0 ! -perm /022 -print)" = "$1" ] || {
    echo "Unsafe control directory: $1" >&2
    exit 1
  }
}
for parent in /usr /usr/local /usr/local/bin /usr/local/lib /var /var/lib /run; do protected_directory "$parent"; done
for dir in "$base" "$home" "$home/.ssh"; do
  if [ ! -e "$dir" ] && [ ! -L "$dir" ]; then install -d -o root -g root -m 0755 "$dir"; fi
  protected_directory "$dir"
done

# Only the work user's primary group may open lifecycle flock descriptors.
lock_group=$(id -g "$work")
group_entry=$(getent group "$lock_group")
[ -n "$group_entry" ] && [ "$lock_group" -ne 0 ] || exit 1
printf '%s\n' "$group_entry" | awk -F: -v w="$work" '{n=split($4,a,","); for(i=1;i<=n;i++) if(a[i]!="" && a[i]!=w && a[i]!="root") exit 1}' || exit 1
accounts=$(getent passwd)
printf '%s\n' "$accounts" | awk -F: -v g="$lock_group" -v w="$work" '$4==g && $3!=0 && $1!=w {exit 1}' || exit 1
printf 'd /run/cage-desktop-locks 0750 root %s -\n' "$lock_group" > /etc/tmpfiles.d/cage-desktop-locks.conf
if [ ! -e /run/cage-desktop-locks ]; then
  install -d -o root -g "$lock_group" -m 0750 /run/cage-desktop-locks
fi
[ ! -L /run/cage-desktop-locks ] && [ "$(stat -c '%u:%g:%a' /run/cage-desktop-locks)" = "0:$lock_group:750" ] || exit 1

# sshd invokes this root-owned login shell directly with -c. It never
# starts the work account's login shell, even for a one-shot command.
stage=$(mktemp -d "$base/.install.XXXXXX")
trap 'rm -rf "$stage"' EXIT
printf '%s\n' "$work" > "$stage/work-user"
chmod 0644 "$stage/work-user"
mv -fT "$stage/work-user" "$base/work-user"
cat > "$stage/login" <<'CAGE_CONTROL_LOGIN'
#!/bin/sh
set -eu
[ "$#" = 2 ] && [ "$1" = -c ] && [ -n "$2" ] || exit 64
IFS= read -r work < /usr/local/lib/cage-control/work-user
exec /usr/bin/sudo -n -H -u "$work" -- /usr/local/lib/cage-control/worker "$2"
CAGE_CONTROL_LOGIN
cat > "$stage/worker" <<'CAGE_CONTROL_WORKER'
#!/bin/sh
set -eu
IFS= read -r work < /usr/local/lib/cage-control/work-user
[ "$#" = 1 ] && [ "$(/usr/bin/id -un)" = "$work" ] || exit 64
cd "$HOME"
exec /usr/bin/env -i HOME="$HOME" USER="$work" LOGNAME="$work" TERM="${TERM:-dumb}" PATH=/usr/local/bin:/usr/bin:/bin /bin/bash --noprofile --norc -p -c "$1"
CAGE_CONTROL_WORKER
chmod 0755 "$stage/login" "$stage/worker"
mv -fT "$stage/worker" "$base/worker"
mv -fT "$stage/login" "$base/login"
if ! getent passwd cage-control >/dev/null; then
  useradd --system --user-group --no-create-home --home-dir "$home" --shell "$base/login" --password '*' cage-control
fi
test "$(getent passwd cage-control | cut -d: -f6-7)" = "$home:$base/login"
test "$(id -u cage-control)" != 0
test "$(id -u cage-control)" -lt 1000
# Only one executable as the work user. No login shell or root sudo rule.
printf 'cage-control ALL=(%s) NOPASSWD: %s/worker\n' "$work" "$base" > "$stage/sudoers"
chmod 0440 "$stage/sudoers"
visudo -cf "$stage/sudoers" >/dev/null
install -o root -g root -m 0440 "$stage/sudoers" /etc/sudoers.d/cage-control

# The server enforces forwarding policy independently of the host command line.
# Remote streamlocal sockets run with the relay UID; the namespace launcher
# accepts only a socket under its private forward directory.
cat > "$stage/cage-relay" <<'CAGE_RELAY_LOGIN'
#!/bin/sh
set -efu
[ "$#" = 2 ] && [ "$1" = -c ] && [ "$2" = account-relay ] || exit 64
# Only data from the original SSH request is split. Never evaluate it.
IFS=' '
set -- ${SSH_ORIGINAL_COMMAND:-}
[ "$#" = 4 ] && [ "$1" = account-relay ] || exit 64
exec /usr/bin/sudo -n -- /usr/local/lib/cage-control/start-relay "$2" "$3" "$4"
CAGE_RELAY_LOGIN
cat > "$stage/start-relay" <<'CAGE_RELAY_START'
#!/bin/bash -p
set -euf
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
[[ $# == 3 && $1 =~ ^[0-9a-f]{24}$ && $2 =~ ^[0-9a-f]{24}$ ]] || exit 64
case "$3" in plain) auth=();; bearer) auth=(--stdin-auth);; *) exit 64;; esac
socket=/run/cage-relay-forward/$2
[[ ! -L $socket && -S $socket && $(stat -c %u "$socket") == "$(id -u cage-relay)" ]] || exit 65
/bin/bash --noprofile --norc -p /usr/local/lib/cage-control/account-network.sh "$1" </dev/null
exec /usr/sbin/ip netns exec "net-$1" /usr/bin/setpriv --reuid=cage-relay --regid=cage-relay --init-groups --no-new-privs \
  /usr/bin/env -i PATH=/usr/bin:/bin /usr/bin/python3 -I /usr/local/lib/cage-control/account-relay.py \
  "$socket" "/run/account-routes/$1/browser.sock" /run/host-tools/mcp.sock 18962 "${auth[@]}"
CAGE_RELAY_START
cat > "$stage/cage-maint" <<'CAGE_MAINT_LOGIN'
#!/bin/sh
set -eu
[ "$#" = 2 ] && [ "$1" = -c ] && [ "$2" = maintenance ] && [ "${SSH_ORIGINAL_COMMAND:-}" = maintenance ] || exit 64
exec /usr/bin/sudo -n -- /usr/local/lib/cage-control/start-maintenance
CAGE_MAINT_LOGIN
cat > "$stage/start-maintenance" <<'CAGE_MAINT_START'
#!/bin/sh
set -eu
[ "$#" = 0 ] || exit 64
IFS= read -r work < /usr/local/lib/cage-control/work-user
home=$(/usr/bin/getent passwd "$work" | /usr/bin/cut -d: -f6)
exec /usr/bin/systemd-run --quiet --pipe --wait --collect --unit=cage-maintenance-operation --property="User=$work" --property=RuntimeMaxSec=infinity --property=KillMode=control-group --setenv="HOME=$home" --working-directory="$home" /bin/bash --noprofile --norc -p -se
CAGE_MAINT_START
for name in cage-relay start-relay cage-maint start-maintenance; do
  chmod 0555 "$stage/$name"; mv -fT "$stage/$name" "$base/$name"
done
for role in cage-relay cage-maint; do
  role_home="/var/lib/$role"
  for dir in "$role_home" "$role_home/.ssh"; do
    if [ ! -e "$dir" ] && [ ! -L "$dir" ]; then install -d -o root -g root -m 0755 "$dir"; fi
    protected_directory "$dir"
  done
  if ! getent passwd "$role" >/dev/null; then
    useradd --system --user-group --no-create-home --home-dir "$role_home" --shell "$base/$role" --password '*' "$role"
  fi
  test "$(getent passwd "$role" | cut -d: -f6-7)" = "$role_home:$base/$role"
  test "$(id -u "$role")" -gt 0 && test "$(id -u "$role")" -lt 1000
done
install -d -o cage-relay -g cage-relay -m 0700 /run/cage-relay-forward
printf '%s\n' 'cage-relay ALL=(root) NOPASSWD: /usr/local/lib/cage-control/start-relay' \
  'cage-maint ALL=(root) NOPASSWD: /usr/local/lib/cage-control/start-maintenance ""' > "$stage/forwarders"
chmod 0440 "$stage/forwarders"
visudo -cf "$stage/forwarders" >/dev/null
install -m 0440 "$stage/forwarders" /etc/sudoers.d/cage-forwarders
cat > "$stage/ssh-policy" <<'CAGE_SSH_POLICY'
Match User cage-control,cage-relay,cage-maint
    AuthorizedKeysFile %h/.ssh/authorized_keys
    AuthenticationMethods publickey
    PubkeyAuthentication yes
    AuthorizedKeysCommand none
    PubkeyAcceptedAlgorithms -*-cert-v01@openssh.com
    PasswordAuthentication no
    KbdInteractiveAuthentication no
    PermitUserRC no
    PermitOpen none
    AllowAgentForwarding no
    X11Forwarding no
    PermitTunnel no
    GatewayPorts no
Match User cage-control
    DisableForwarding yes
Match User cage-relay
    ForceCommand account-relay
    PermitTTY no
    AllowTcpForwarding no
    AllowStreamLocalForwarding remote
    DisableForwarding no
    PermitListen none
Match User cage-maint
    ForceCommand maintenance
    PermitTTY no
    AllowTcpForwarding remote
    AllowStreamLocalForwarding no
    DisableForwarding no
    PermitListen 127.0.0.1:18961
CAGE_SSH_POLICY
install -m 0644 "$stage/ssh-policy" /etc/ssh/cage-forwarders.conf
if ! grep -Fxq 'Include /etc/ssh/cage-forwarders.conf' /etc/ssh/sshd_config; then
  printf '\nMatch all\nInclude /etc/ssh/cage-forwarders.conf\n' >> /etc/ssh/sshd_config
fi

cage_publish_control_keys() {
  key=$1
  for role in cage-control cage-relay cage-maint; do
    case "$role" in
      cage-control) options=restrict,pty;;
      cage-relay) options=restrict,port-forwarding;;
      cage-maint) options='restrict,port-forwarding,permitlisten="127.0.0.1:18961"';;
    esac
    dest="/var/lib/$role/.ssh"
    tmp=$(mktemp "$dest/.authorized.XXXXXX")
    printf '%s %s\n' "$options" "$key" > "$tmp"
    chmod 0644 "$tmp"
    mv -fT "$tmp" "$dest/authorized_keys"
  done
}


# Verify sshd's effective Match rules before enabling this profile's keys.
# An earlier vendor rule must not silently grant broader forwarding.
cat > "$stage/check-ssh-policy" <<'CAGE_CHECK_SSH'
#!/bin/sh
set -eu
[ "$#" -le 1 ] || exit 64
stage=$(mktemp -d /run/cage-ssh-check.XXXXXX)
trap 'rm -rf "$stage"' EXIT
/usr/sbin/sshd -t
for role in cage-control cage-relay cage-maint; do
  # Provisioning verifies the key it is about to publish. A later independent
  # check reads each installed key; only a clean image uses the first-boot default.
  keyfile="/var/lib/$role/.ssh/authorized_keys"
  if [ "$#" = 1 ]; then
    key_type=$1
  elif [ -e "$keyfile" ] || [ -L "$keyfile" ]; then
    key_type=$(awk 'NR==1 && NF>=3 {type=$2;next} {bad=1} END {if (!type || bad) exit 1; print type}' "$keyfile")
  else
    key_type=ssh-ed25519
  fi
  case "$key_type" in
    ssh-ed25519|ssh-rsa|ecdsa-sha2-nistp256|ecdsa-sha2-nistp384|ecdsa-sha2-nistp521|sk-ssh-ed25519@openssh.com|sk-ecdsa-sha2-nistp256@openssh.com) ;;
    *) echo "Unsupported control public key type" >&2; exit 1;;
  esac
  for addr in 127.0.0.1 10.0.2.2 192.168.5.2 172.17.0.1; do
    peer=$addr
    [ "$addr" != 127.0.0.1 ] || peer=localhost
    /usr/sbin/sshd -T -C "user=$role,host=$peer,addr=$addr" > "$stage/effective"
    awk -v role="$role" -v addr="$addr" -v key_type="$key_type" '
      BEGIN {
        want["authenticationmethods"]="publickey"; want["pubkeyauthentication"]="yes"
        want["authorizedkeyscommand"]="none"; want["authorizedkeysfile"]="%h/.ssh/authorized_keys"
        want["passwordauthentication"]=want["kbdinteractiveauthentication"]=want["permituserrc"]="no"
        want["allowagentforwarding"]=want["x11forwarding"]=want["permittunnel"]=want["gatewayports"]="no"
        want["permitopen"]="none"
        control=(role=="cage-control"); relay=(role=="cage-relay")
        want["disableforwarding"]=(control ? "yes" : "no")
        want["permittty"]=(control ? "yes" : "no")
        want["forcecommand"]=(control ? "none" : (relay ? "account-relay" : "maintenance"))
        if (!control) {
          want["allowtcpforwarding"]=(relay ? "no" : "remote")
          want["allowstreamlocalforwarding"]=(relay ? "remote" : "no")
          want["permitlisten"]=(relay ? "none" : "127.0.0.1:18961")
        }
      }
      $1=="pubkeyacceptedalgorithms" {
        ++lists
        n=split($2, algs, ",")
        for (i=1;i<=n;i++) {
          if (algs[i] !~ /^[a-zA-Z0-9][a-zA-Z0-9_.@+-]*$/) malformed=1
          if (algs[i] ~ /-cert-v01@openssh\.com$/) cert=1
          if (key_type=="ssh-rsa" ? algs[i] ~ /^rsa-sha2-(256|512)$/ : algs[i]==key_type) supported=1
        }
        if (NF!=2) malformed=1
      }
      $1 in want {
        key=$1; sub(/^[^ ]+ /, "")
        if (key=="authorizedkeysfile" && $0=="/var/lib/" role "/.ssh/authorized_keys") $0=want[key]
        if ($0==want[key]) ++matches[key]
        ++seen[key]
      }
      END {
        if (lists!=1 || !supported || cert || malformed) {
          print "Unsafe sshd policy for " role " from " addr ": pubkeyacceptedalgorithms" > "/dev/stderr"
          exit 1
        }
        for (key in want) if (seen[key]!=1 || matches[key]!=1) {
          print "Unsafe sshd policy for " role " from " addr ": expected " key " " want[key] > "/dev/stderr"
          exit 1
        }
      }
    ' "$stage/effective"
  done
done
CAGE_CHECK_SSH
chmod 0555 "$stage/check-ssh-policy"
mv -fT "$stage/check-ssh-policy" "$base/check-ssh-policy"

cage_reload_control_ssh() {
  /usr/local/lib/cage-control/check-ssh-policy "$1"
  systemctl reload ssh
}
