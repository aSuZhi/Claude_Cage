#!/usr/bin/env bash
# Exercises only the verifier from the production install script. All keys are local fixtures.
set -euo pipefail
source_file=$(cd "$(dirname "$0")/.." && pwd)/internal/cage/repository-key.sh
umask 077
temporary=$(mktemp -d)
keyhome="$temporary/keys"
mkdir -p "$keyhome"
trap 'gpgconf --homedir "$keyhome" --kill gpg-agent >/dev/null 2>&1 || true; gpgconf --homedir "$temporary/gnupg" --kill gpg-agent >/dev/null 2>&1 || true; rm -rf -- "$temporary"' EXIT
source "$source_file"
g=(gpg --no-options --batch --homedir "$keyhome" --pinentry-mode loopback --passphrase '')
for who in approved other; do
  "${g[@]}" --quick-generate-key "$who <${who}@test.invalid>" ed25519 cert 1d
done
pin=$("${g[@]}" --with-colons --list-keys approved@test.invalid | awk -F: '$1=="fpr" {print $10; exit}')
"${g[@]}" --quick-add-key "$pin" ed25519 sign 1d
"${g[@]}" --armor --export "$pin" > "$temporary/approved.asc"
"${g[@]}" --armor --export other@test.invalid > "$temporary/other.asc"
"${g[@]}" --armor --export-secret-keys other@test.invalid > "$temporary/secret.asc"
verify_repository_key "$temporary/approved.asc" "$pin" "$temporary/result.asc" asc
test "$(gpg --batch --homedir "$keyhome" --with-colons --show-keys "$temporary/result.asc" | awk -F: '$1=="sub" {n++} END {print n}')" = 1
cp "$temporary/result.asc" "$temporary/previous.asc"
for order in 'approved other' 'other approved' 'other' 'approved secret'; do
  : > "$temporary/input.asc"
  for who in $order; do cat "$temporary/$who.asc" >> "$temporary/input.asc"; done
  if verify_repository_key "$temporary/input.asc" "$pin" "$temporary/result.asc" asc; then exit 1; fi
  cmp "$temporary/result.asc" "$temporary/previous.asc"
done
printf '%s\n' 'PASS: approved primary + signing subkey, wrong key and both mixed-key orders'

for bad in "" "${pin: -8}"; do
  if verify_repository_key "$temporary/approved.asc" "$bad" "$temporary/bad.asc" asc; then exit 1; fi
done
verify_repository_key "$temporary/approved.asc" "$pin" "$temporary/result.gpg" gpg
one_primary "$temporary/result.gpg" "$pin"

# Exercise the production download => verification => atomic replacement boundary.
source <(sed -n '/^install_repository_key() (/,/^)/p' "$(dirname "$source_file")/../../agent-vm.setup.sh")
fixture="$temporary"
cage_curl_download() { printf 'download\n' >>"$fixture/calls"; cp "$fixture/input.asc" "$1"; }
sudo() {
  if [[ $1 == install ]]; then cp -- "${@: -2}"; else command "$@"; fi
}
cp "$fixture/approved.asc" "$fixture/input.asc"
target="$fixture/published.asc"
install_repository_key https://fixture.invalid/key "$target" "$pin" asc
cp "$target" "$fixture/old"
cat "$fixture/other.asc" >>"$fixture/input.asc"
if install_repository_key https://fixture.invalid/key "$target" "$pin" asc; then exit 1; fi
cmp "$target" "$fixture/old"
if install_repository_key https://fixture.invalid/key "$target" "${pin: -8}" asc; then exit 1; fi
test "$(wc -l < "$fixture/calls")" -eq 2
echo 'PASS atomic key installation, mixed key rejection and zero downloads for a short fingerprint'
