"""Read-only procfs inspection under sudo. Only the exit status leaves this process."""
import os
import pwd
import sys


def in_collection(name, directory):
    name = name.removesuffix(" (deleted)")
    roots = (directory,) if isinstance(directory, str) else directory
    return any(name == path or name.startswith(path + "/") for path in roots)


def inspect_process(base, directory, identities):
    with open(base + "/comm", encoding="utf-8", errors="replace") as f:
        daemon = f.read().strip().startswith("gnome-keyring")
    if daemon:
        with open(base + "/status", encoding="ascii", errors="replace") as status:
            uids = next((line.split()[1:] for line in status if line.startswith("Uid:")), [])
        if len(uids) != 4:
            raise RuntimeError("cannot identify keyring daemon")
        daemon_uid = int(uids[-1])
        with open(base + "/environ", "rb") as f:
            env = dict(x.split(b"=", 1) for x in f.read().split(b"\0") if x.startswith((b"HOME=", b"XDG_DATA_HOME=")))
        home = os.fsdecode(env.get(b"HOME") or os.fsencode(pwd.getpwuid(daemon_uid).pw_dir))
        data = os.fsdecode(env.get(b"XDG_DATA_HOME") or os.fsencode(home + "/.local/share"))
        if not os.path.isabs(data) or in_collection(os.path.normpath(data + "/keyrings"), directory):
            raise RuntimeError("GNOME keyring daemon owns this collection")
        try:
            ring = os.stat(os.path.join(base, "root", data.lstrip("/"), "keyrings"))
            if (ring.st_dev, ring.st_ino) in identities:
                raise RuntimeError("GNOME keyring daemon owns this collection")
        except FileNotFoundError:
            pass
    paths = [base + "/cwd"] + [base + "/fd/" + n for n in os.listdir(base + "/fd")]
    for path in paths:
        try:
            name = os.readlink(path)
            if name.startswith("/"):
                st = os.stat(path)
                if in_collection(name, directory) or (st.st_dev, st.st_ino) in identities:
                    raise RuntimeError("collection is in use")
        except FileNotFoundError:
            continue  # an fd closed during enumeration
    with open(base + "/maps", encoding="utf-8", errors="replace") as maps:
        for line in maps:
            fields = line.split(maxsplit=5)
            if len(fields) == 6:
                dev = os.makedev(*(int(n, 16) for n in fields[3].split(":")))
                if (dev, int(fields[4])) in identities or in_collection(fields[5].rstrip("\n"), directory):
                    raise RuntimeError("collection is mapped")


def inspect_as_owner(base, directory, identities):
    # A root container may lack CAP_SYS_PTRACE. Retry as the process owner,
    # with no supplementary groups or saved privilege. If procfs still denies
    # inspection, abort rather than interpreting denial as an idle collection.
    identity = os.stat(base)
    if os.geteuid() != 0 or identity.st_uid == 0:
        raise PermissionError("cannot verify collection users")
    child = os.fork()
    if child == 0:
        try:
            os.setgroups([])
            os.setgid(identity.st_gid)
            os.setuid(identity.st_uid)
            inspect_process(base, directory, identities)
        except (FileNotFoundError, ProcessLookupError):
            pass
        except BaseException:
            os._exit(1)
        os._exit(0)
    if os.waitpid(child, 0)[1] != 0:
        raise RuntimeError("collection user could not be excluded")


def check_users(proc, directory, caller, identities):
    for pid in os.listdir(proc):
        if not pid.isdecimal() or int(pid) in (caller, os.getpid()):
            continue
        base = f"{proc}/{pid}"
        try:
            try:
                inspect_process(base, directory, identities)
            except PermissionError:
                inspect_as_owner(base, directory, identities)
        except (FileNotFoundError, ProcessLookupError):
            continue


def verify_procfs():
    # A filtered procfs can silently omit processes instead of returning EACCES.
    with open("/proc/self/mountinfo", encoding="ascii", errors="replace") as mounts:
        proc = [line.partition(" - ")[2].split() for line in mounts if line.split()[4] == "/proc"]
    if (len(proc) != 1 or proc[0][0] != "proc" or
            any(opt.startswith("hidepid=") and opt not in ("hidepid=0", "hidepid=off")
                for opt in proc[0][2].split(","))):
        raise RuntimeError("cannot verify users on a filtered procfs")
if __name__ == "__main__":
    verify_procfs()
    directory, caller, *ids = sys.argv[1:]
    identities = {tuple(map(int, pair.split(":"))) for pair in ids}
    check_users("/proc", directory, int(caller), identities)
