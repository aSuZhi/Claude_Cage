#!/usr/bin/env bash
# Offline fixture. sudo runs in this process's account. dpkg and apt only
# inspect the staged bytes; neither invokes a package manager or installs files.
set -euo pipefail
cd "$(dirname "$0")/.."
source internal/cage/repository-key.sh
source internal/cage/guest-tools.sh
umask 077
fixture=$(mktemp -d)
trap 'gpgconf --homedir "$fixture/gpg" --kill all >/dev/null 2>&1 || :; rm -rf -- "$fixture"' EXIT
export fixture
mkdir -p "$fixture/gpg" "$fixture/tools"
for identity in first second; do
  gpg --homedir "$fixture/gpg" --batch --pinentry-mode loopback --passphrase '' \
    --quick-gen-key "$identity <$identity@example.invalid>" ed25519 sign 1d >/dev/null
  gpg --homedir "$fixture/gpg" --armor --export "$identity" > "$fixture/$identity.asc"
done
pin=$(gpg --homedir "$fixture/gpg" --with-colons --fingerprint first | awk -F: '$1=="fpr"{print $10;exit}')
# stdin has already been opened when sudo starts. Replace its original pathname.
sudo() {
  if [[ -e $fixture/swap ]]; then mv -f -- "$fixture/swap" "$fixture/input"; fi
  "$@"
}
cp "$fixture/first.asc" "$fixture/input"
cp "$fixture/second.asc" "$fixture/swap"
cage_publish_repository_key "$fixture/published.asc" "$pin" asc <"$fixture/input"
temporary=$fixture
mkdir -p "$fixture/gnupg"
one_primary "$fixture/published.asc" "$pin"
cat "$fixture/first.asc" "$fixture/second.asc" >"$fixture/multiple"
cp "$fixture/published.asc" "$fixture/original"
if cage_publish_repository_key "$fixture/published.asc" "$pin" asc <"$fixture/multiple"; then exit 1; fi
cmp "$fixture/published.asc" "$fixture/original"

cat >"$fixture/tools/mktemp" <<'MOCK'
#!/bin/bash
if [[ $2 != /var/cache/apt/.cage-deb.XXXXXXXX ]]; then exec /usr/bin/mktemp "$@"; fi
exec /usr/bin/mktemp -d "$fixture/.cage-deb.XXXXXXXX"
MOCK
cat >"$fixture/tools/dpkg-deb" <<'MOCK'
#!/bin/bash
[[ $1 == -f && $3 == Package ]] || exit 2
echo fixture-package
MOCK
cat >"$fixture/tools/apt-get" <<'MOCK'
#!/bin/bash
[[ $APT_CONFIG == "$fixture/config" ]] || exit 2
cp -- "${!#}" "$fixture/installed"
MOCK
chmod 0755 "$fixture/tools/"*
export PATH="$fixture/tools:$PATH" CAGE_APT_CONFIG="$fixture/config"
printf 'approved deb bytes' >"$fixture/input"
digest=$(sha256sum "$fixture/input" | cut -d' ' -f1)
printf 'different bytes' >"$fixture/swap"
cage_install_local_deb gh.deb "$digest" <"$fixture/input"
[[ $(cat "$fixture/installed") == 'approved deb bytes' ]]
rm "$fixture/installed"
if cage_install_local_deb gh.deb "$digest" <"$fixture/input"; then exit 1; fi
[[ ! -e $fixture/installed ]]
echo "Verified key and deb stdin handoff, multiple-key refusal and digest refusal."

# Exercise the exact sudoers transaction in a temporary destination. A failed
# visudo check must leave the old file intact.
mkdir "$fixture/sudoers.d"
sed -n '/^sudo \/bin\/bash -c /,/^'\''$/p' agent-vm.setup.sh |
  sed "s,/etc/sudoers.d,$fixture/sudoers.d,g" > "$fixture/sudoers-transaction"
grep -q 'visudo -cf' "$fixture/sudoers-transaction"
cat > "$fixture/tools/visudo" <<'MOCK'
#!/bin/bash
[[ $1 == -cf && $2 == "$fixture/sudoers.d/.cage-proxy."* && -f $2 && ! -e "$fixture/reject" ]]
MOCK
chmod 0755 "$fixture/tools/visudo"
printf previous > "$fixture/sudoers.d/10-agent-vm-proxy"
touch "$fixture/reject"
if source "$fixture/sudoers-transaction"; then exit 1; fi
[[ $(cat "$fixture/sudoers.d/10-agent-vm-proxy") == previous ]]
rm "$fixture/reject"
source "$fixture/sudoers-transaction"
grep -q '^Defaults env_keep' "$fixture/sudoers.d/10-agent-vm-proxy"
echo "Verified same-directory sudoers validation, failure preservation and publication."
