# Lock directories are root-owned and never unlinked during an instance's life.
cage_desktop_lock_dir() {
  if [[ ! -d $1 ]]; then
    /usr/bin/sudo -n /bin/mkdir -m 0755 -- "$1" </dev/null || [[ -d $1 ]] || return 1
  fi
  [[ ! -L $1 && $(/usr/bin/stat -c '%u:%a' -- "$1") == 0:755 ]]
}

cage_lock_desktop() {
  local lock="/run/cage-desktop-lock.$1" mode=${2:-transition}
  [[ $1 == cage-claude-desktop || $1 =~ ^desktop-[0-9a-f]{24}$ ]] || return 1
  # A bulk reset owns .all exclusively while stopping services and moving
  # their data. ExecStop must remain available during that reset.
  if [[ $mode != finish ]]; then
    cage_desktop_lock_dir /run/cage-desktop-lock.all || return 1
    exec 7</run/cage-desktop-lock.all || return 1
    /usr/bin/flock -s -n 7 || return 1
  fi
  cage_desktop_lock_dir "$lock" || return 1
  exec 8<"$lock" || return 1
  case $mode in
    migrate) /usr/bin/flock -x -n 8 || { echo CAGE_KEYRING_CONFLICT >&2; return 1; } ;;
    service) /usr/bin/flock -s -n 8 && exec 7<&- ;;
    finish) /usr/bin/flock -s -w 10 8 ;;
    transition)
      # systemd starts ExecStart in a different process. Both hold shared
      # lifecycle reservations; a separate lock serializes start versus stop.
      /usr/bin/flock -s -w 55 8 || return 1
      cage_desktop_lock_dir "$lock.transition" || return 1
      exec 6<"$lock.transition" || return 1
      /usr/bin/flock -x -w 55 6 ;;
    *) return 1 ;;
  esac
}
