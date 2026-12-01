# Lock directories are root-owned and never unlinked during an instance's life.
cage_desktop_open_lock() {
  local path=$1 fd=$2
  if [[ ! -e $path ]]; then
    /usr/bin/sudo -n /usr/bin/install -d -o root -g "$work_gid" -m 0750 -- "$path" </dev/null || return 1
  fi
  [[ -d $path && ! -L $path ]] || return 1
  case $fd in
    7) exec 7<"$path" ;;
    8) exec 8<"$path" ;;
    6) exec 6<"$path" ;;
    *) return 1 ;;
  esac || return 1
  # stat the actual inherited descriptor before attempting flock.
  [[ -d /proc/self/fd/$fd && $(/usr/bin/stat -Lc '%u:%g:%a' "/proc/self/fd/$fd") == "0:$work_gid:750" && $path -ef /proc/self/fd/$fd ]]
}

cage_lock_desktop() {
  local base=/run/cage-desktop-locks mode=${2:-transition} work work_gid lock
  [[ $1 == cage-claude-desktop || $1 =~ ^desktop-[0-9a-f]{24}$ ]] || return 1
  IFS= read -r work < /usr/local/lib/cage-control/work-user || return 1
  work_gid=$(/usr/bin/id -g "$work") || return 1
  [[ -d $base && ! -L $base && $(/usr/bin/stat -c '%u:%g:%a' "$base") == "0:$work_gid:750" ]] || return 1
  lock="$base/$1"
  if [[ $mode != finish ]]; then
    cage_desktop_open_lock "$base/all" 7 || return 1
    /usr/bin/flock -s -n 7 || return 1
  fi
  cage_desktop_open_lock "$lock" 8 || return 1
  case $mode in
    migrate) /usr/bin/flock -x -n 8 || { echo CAGE_KEYRING_CONFLICT >&2; return 1; } ;;
    service) /usr/bin/flock -s -n 8 && exec 7<&- ;;
    finish) /usr/bin/flock -s -w 10 8 ;;
    transition)
      # systemd starts ExecStart in a different process. Both hold shared
      # lifecycle reservations; a separate lock serializes start versus stop.
      /usr/bin/flock -s -w 55 8 || return 1
      cage_desktop_open_lock "$lock.transition" 6 || return 1
      /usr/bin/flock -x -w 55 6 ;;
    *) return 1 ;;
  esac
}
