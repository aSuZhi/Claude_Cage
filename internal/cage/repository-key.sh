# shellcheck shell=bash
one_primary() {
  local input=$1 pin=$2
  gpg --no-options --no-autostart --batch --homedir "$temporary/gnupg" --with-colons --fingerprint --show-keys "$input" |
    awk -F: -v pin="$pin" '
      $1 == "sec" { invalid=1; next }
      $1 == "pub" { count++; primary=1; next }
      $1 == "sub" { primary=0; next }
      primary && $1 == "fpr" { fingerprint=$10; primary=0 }
      END { exit !(!invalid && count == 1 && fingerprint == pin) }'
}

verify_repository_key() {
  local raw=$1 pin=$2 output=$3 format=$4 armor=()
  [[ $pin =~ ^[0-9A-F]{40}$ ]] || return 1
  case "$format" in asc) armor=(--armor);; gpg) ;; *) return 1;; esac
  (umask 077; mkdir -p "$temporary/gnupg") || return 1
  one_primary "$raw" "$pin" || return 1
  gpg --no-options --no-autostart --batch --homedir "$temporary/gnupg" --import "$raw" || return 1
  gpg --no-options --no-autostart --batch --homedir "$temporary/gnupg" "${armor[@]}" --export "$pin" >"$output" || return 1
  test -s "$output" && one_primary "$output" "$pin"
}

# Validate current sources before the first package action, including on a resumed setup.
cage_check_apt_sources() (
  set -euo pipefail
  local temporary ring pin
  temporary=$(mktemp -d)
  trap 'rm -rf -- "$temporary"' EXIT
  cage_apt_keyrings >"$temporary/rings" || return 1
  mkdir -m 0700 "$temporary/gnupg"
  while read -r ring pin; do
    one_primary "$ring" "$pin" || { echo "Unapproved existing APT keyring: $ring" >&2; return 1; }
  done <"$temporary/rings"
)
