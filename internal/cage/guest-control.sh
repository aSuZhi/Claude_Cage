#!/bin/sh
# Cage control SSH
# Run by Lima system provisioning or the container engine as root.
set -eu
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
test "$(id -u)" = 0
# Lima exports its creation-time user even for VMs made on an older host.
# The container engine provisions the image's work account at UID 1000.
work=${LIMA_CIDATA_USER:-$(id -nu 1000)}
case "$work" in ''|-*|*[!a-zA-Z0-9_-]*|cage-control) echo 'Invalid work account' >&2; exit 1;; esac
test "$(id -u "$work")" -gt 0
base=/usr/local/lib/cage-control
home=/var/lib/cage-control
protected_directory() {
  [ "$(find "$1" -maxdepth 0 -type d -uid 0 ! -perm /022 -print)" = "$1" ] || {
    echo "Unsafe control directory: $1" >&2
    exit 1
  }
}
for parent in /usr /usr/local /usr/local/lib /var /var/lib; do protected_directory "$parent"; done
for dir in "$base" "$home" "$home/.ssh"; do
  if [ ! -e "$dir" ] && [ ! -L "$dir" ]; then install -d -o root -g root -m 0755 "$dir"; fi
  protected_directory "$dir"
done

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
