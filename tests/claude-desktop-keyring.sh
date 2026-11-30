#!/usr/bin/env bash
# Exercises only the verifier from the production install script. All keys are local fixtures.
set -euo pipefail
source_file=$(cd "$(dirname "$0")/.." && pwd)/internal/cage/claude-desktop-install.sh
umask 077
temporary=$(mktemp -d)
keyhome="$temporary/keys"
mkdir -p "$keyhome"
trap 'gpgconf --homedir "$keyhome" --kill gpg-agent >/dev/null 2>&1 || true; gpgconf --homedir "$temporary/gnupg" --kill gpg-agent >/dev/null 2>&1 || true; rm -rf -- "$temporary"' EXIT
source <(sed -n '/^one_primary() {/,/^}/p; /^verify_desktop_key() {/,/^}/p' "$source_file")
g=(gpg --no-options --batch --homedir "$keyhome" --pinentry-mode loopback --passphrase '')
for who in approved other; do
  "${g[@]}" --quick-generate-key "$who <${who}@test.invalid>" ed25519 cert 1d
done
pin=$("${g[@]}" --with-colons --list-keys approved@test.invalid | awk -F: '$1=="fpr" {print $10; exit}')
"${g[@]}" --quick-add-key "$pin" ed25519 sign 1d
"${g[@]}" --armor --export "$pin" > "$temporary/approved.asc"
"${g[@]}" --armor --export other@test.invalid > "$temporary/other.asc"
verify_desktop_key "$temporary/approved.asc" "$pin" "$temporary/result.asc"
test "$(gpg --batch --homedir "$keyhome" --with-colons --show-keys "$temporary/result.asc" | awk -F: '$1=="sub" {n++} END {print n}')" = 1
cp "$temporary/result.asc" "$temporary/previous.asc"
for order in 'approved other' 'other approved' 'other'; do
  : > "$temporary/input.asc"
  for who in $order; do cat "$temporary/$who.asc" >> "$temporary/input.asc"; done
  if verify_desktop_key "$temporary/input.asc" "$pin" "$temporary/result.asc"; then exit 1; fi
  cmp "$temporary/result.asc" "$temporary/previous.asc"
done
printf '%s\n' 'PASS: approved primary + signing subkey, wrong key and both mixed-key orders'
