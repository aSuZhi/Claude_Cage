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

# Only the ordinary caller opens its download. Publish the verified export on the
# keyring's filesystem without ever reopening a guest-owned path as root.
cage_publish_repository_key() {
  sudo /bin/bash -c "$(declare -f one_primary verify_repository_key)"'
    set -euo pipefail
    umask 077
    target=$1; pin=$2; format=$3
    temporary=$(mktemp -d -- "$(dirname -- "$target")/.cage-key.XXXXXXXX")
    trap '\''rm -rf -- "$temporary"'\'' EXIT
    cat >"$temporary/input"
    verify_repository_key "$temporary/input" "$pin" "$temporary/verified" "$format"
    chmod 0644 "$temporary/verified"
    mv -fT -- "$temporary/verified" "$target"
  ' cage-key "$@"
}

cage_cleanup_verified_apt() {
  if [[ ${cage_verified_config:-} =~ ^/run/cage-apt\.[A-Za-z0-9_-]+/apt\.conf$ ]]; then
    sudo rm -rf -- "${cage_verified_config%/*}"
  fi
}

cage_finish_verified_apt() {
  cage_cleanup_verified_apt
  if [[ -n ${_curl_compat_home:-} ]]; then rm -rf -- "$_curl_compat_home"; fi
}

cage_check_apt_sources() {
  local mode=${1:-all} next
  if [[ ! -v cage_apt_input ]]; then cage_apt_input=${CAGE_APT_CONFIG:-${APT_CONFIG:-/dev/null}}; fi
  if declare -F cage_refresh_apt_sources >/dev/null; then
    CAGE_APT_CONFIG="$cage_apt_input" cage_refresh_apt_sources || return 1
  fi
  next=$(cage_apt_snapshot "$cage_apt_input" "$mode" "${app_repository:-}" "${app_fingerprint:-}") || return 1
  cage_cleanup_verified_apt
  cage_verified_config=$next
  export CAGE_APT_CONFIG=$next
}

cage_ensure_gpg() {
  if [[ ! -x /usr/bin/gpg ]]; then
    cage_check_apt_sources debian || return 1
    cage_desktop_apt update || return 1
    cage_desktop_apt install -y --no-install-recommends gnupg || return 1
  fi
}
