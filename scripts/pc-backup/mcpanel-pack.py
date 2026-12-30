#!/usr/bin/env python3
"""Make a consistent backup set for the PC to download. Run as root. Never touches Crafty."""
import glob, hashlib, os, pwd, shutil, socket, struct, sys, tarfile, time, fcntl

ROOTS = os.environ.get("MC_ROOTS", "/srv/minecraft/main:/srv/minecraft-servers/*")
OUT = os.environ.get("MC_OUT", "/home/ubuntu/mc-backups")
OWNER = os.environ.get("MC_OWNER", "ubuntu")
REGION = {"region", "entities", "poi"}


def props(d):
    out = {}
    with open(os.path.join(d, "server.properties"), errors="replace") as f:
        for line in f:
            k, sep, v = line.strip().partition("=")
            if sep:
                out[k] = v
    return out


def running(server):
    """True if a Java process is working in this server's folder."""
    want = os.path.realpath(server)
    for proc in glob.glob("/proc/[0-9]*"):
        try:
            with open(proc + "/comm") as f:
                if f.read().strip() == "java" and os.readlink(proc + "/cwd") == want:
                    return True
        except OSError:
            pass
    return False


class Rcon:
    def __init__(self, port, password):
        self.s = socket.create_connection(("127.0.0.1", port), 10)
        self.s.settimeout(120)
        if self.send(3, password) == -1:
            raise RuntimeError("RCON password refused")

    def read(self, n):
        data = b""
        while len(data) < n:
            part = self.s.recv(n - len(data))
            if not part:
                raise RuntimeError("RCON closed")
            data += part
        return data

    def send(self, kind, text):
        body = struct.pack("<ii", 1, kind) + text.encode() + b"\0\0"
        self.s.sendall(struct.pack("<i", len(body)) + body)
        reply = self.read(struct.unpack("<i", self.read(4))[0])
        return struct.unpack("<i", reply[:4])[0]


def files(top):
    for base, dirs, names in os.walk(top):
        dirs.sort()
        for n in sorted(names):
            p = os.path.join(base, n)
            if os.path.isfile(p) and not os.path.islink(p) and n != "session.lock":
                yield p


def collect(server):
    """Return (core, regions, extras) as lists of (path, name in archive)."""
    name = os.path.basename(server)
    level = props(server).get("level-name") or "world"
    core, regions, extras = [], [], []
    add = lambda bucket, p: bucket.append((p, name + "/" + os.path.relpath(p, server)))
    for world in (level, level + "_nether", level + "_the_end"):
        top = os.path.join(server, world)
        for p in files(top):
            parts = os.path.relpath(p, top).split(os.sep)
            if parts[0] == "datapacks":
                add(extras, p)
            elif REGION & set(parts[:-1]):
                add(regions, p)
            else:
                add(core, p)
    for sub in ("mods", "config", "plugins"):
        for p in files(os.path.join(server, sub)):
            add(extras, p)
    for p in glob.glob(os.path.join(server, "*.jar")) + glob.glob(os.path.join(server, "*.json")) \
            + [os.path.join(server, "server.properties")]:
        if os.path.isfile(p) and not os.path.islink(p):
            add(extras if p.endswith((".jar", ".properties")) else core, p)
    return core, regions, extras


def pack(path, items):
    with tarfile.open(path, "w:gz", compresslevel=3) as t:
        for p, arc in items:
            t.add(p, arcname=arc, recursive=False)


def sha(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for block in iter(lambda: f.read(1 << 20), b""):
            h.update(block)
    return h.hexdigest()


def main():
    os.umask(0o077)
    os.makedirs(OUT + "/sets", exist_ok=True)
    os.makedirs(OUT + "/extras", exist_ok=True)
    lock = open(OUT + "/.lock", "w")
    fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
    servers = [d for pat in ROOTS.split(":") for d in sorted(glob.glob(pat))
               if os.path.isfile(os.path.join(d, "server.properties"))]
    if not servers:
        sys.exit("no servers found")
    stamp = time.strftime("%Y%m%d-%H%M%S")
    tmp = OUT + "/.tmp"
    shutil.rmtree(tmp, ignore_errors=True)
    shutil.rmtree(tmp + "-s", ignore_errors=True)
    os.makedirs(tmp)
    paused = []
    try:
        for d in servers:
            p = props(d)
            if not running(d):
                continue  # stopped: files are not changing
            if p.get("enable-rcon") != "true":
                sys.exit(d + " is running without RCON; no backup made")
            try:
                r = Rcon(int(p.get("rcon.port") or 25575), p.get("rcon.password", ""))
            except (OSError, RuntimeError) as e:
                sys.exit("%s is running but RCON failed (%s). Restart that server. No backup made" % (d, e))
            paused.append(r)
            r.send(2, "save-off")
            r.send(2, "save-all flush")
        core, regions, extras = [], [], []
        for d in servers:
            for total, new in zip((core, regions, extras), collect(d)):
                total.extend(new)
        pack(tmp + "/core.tar.gz", core)
        pack(tmp + "/regions.tar.gz", regions)
        key = hashlib.sha256("".join(a + sha(p) for p, a in extras).encode()).hexdigest()[:16]
        extra = "extras/extras-%s.tar.gz" % key
        if not os.path.exists(OUT + "/" + extra):
            pack(tmp + "/extras.tar.gz", extras)
            os.replace(tmp + "/extras.tar.gz", OUT + "/" + extra)
    finally:
        for r in paused:
            try:
                r.send(2, "save-on")
            except Exception as e:
                print("WARNING: could not turn saving back on:", e, file=sys.stderr)
    with open(tmp + "/manifest.txt", "w") as f:
        for rel, real in (("sets/%s/core.tar.gz" % stamp, tmp + "/core.tar.gz"),
                          ("sets/%s/regions.tar.gz" % stamp, tmp + "/regions.tar.gz"),
                          (extra, OUT + "/" + extra)):
            f.write("%s %s\n" % (sha(real), rel))
    os.rename(tmp, OUT + "/sets/" + stamp)
    with open(OUT + "/latest.new", "w") as f:
        f.write(stamp + "\n")
    os.replace(OUT + "/latest.new", OUT + "/latest.txt")
    sets = sorted(os.listdir(OUT + "/sets"))
    for old in sets[:-2]:
        shutil.rmtree(OUT + "/sets/" + old)
    used = set()
    for s in sets[-2:]:
        with open(OUT + "/sets/%s/manifest.txt" % s) as f:
            used.update(line.split()[1] for line in f)
    for n in os.listdir(OUT + "/extras"):
        if "extras/" + n not in used:
            os.remove(OUT + "/extras/" + n)
    u = pwd.getpwnam(OWNER)
    for base, dirs, names in os.walk(OUT):
        for n in [""] + names:
            os.chown(os.path.join(base, n) if n else base, u.pw_uid, u.pw_gid)
    print("backup", stamp, "ready")


main()
