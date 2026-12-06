#!/usr/bin/env python3
"""M25 raw-byte PTY driver (docs/plan/M25-gke-full-qa.md §5).

Runs a command in a pseudo-terminal of a given size, writes exactly the bytes
a step script says (keys, SGR mouse events, bracketed paste, burst writes,
invalid UTF-8), records every byte the program writes, and times the first
output that holds an expected text. `tmux send-keys` cannot send mouse
events or a burst in one write, which left mouse.go at 0 % in M22.

    m25-pty.py --out DIR [--size 120x30] [--env K=V ...] STEPS.txt -- CMD [ARGS...]

Step script, one step per line (# comments, blank lines ignored):

    wait TEXT [SECONDS]      block until TEXT is in the output since the last send/mark
                             (default 10 s); records the latency of the frame that held it
    absent TEXT [SECONDS]    block SECONDS (default 1) and fail if TEXT shows in the output
    key K [K ...]            one write per key: enter esc tab space up down left right pgup
                             pgdown home end f1 f2 shift+tab ctrl+<letter>, or a literal char
    burst K [K ...]          the same keys in ONE write (keys faster than frames, H-9)
    type TEXT                the text as typed, one write
    paste TEXT               bracketed paste (ESC[200~ ... ESC[201~); \\n \\t \\xNN escapes allowed
    raw HEX                  raw bytes, e.g. "ff fe 41" for invalid UTF-8
    mouse ACTION X Y [X2 Y2] wheel-up | wheel-down | click | shift-click | drag (SGR 1006, 1-based)
    resize COLSxROWS         TIOCSWINSZ and SIGWINCH
    sleep SECONDS
    mark                     reset the "output since" window and the clock
    quit [SECONDS]           wait for the process to exit by itself (default 5 s), else SIGTERM

Files written to --out:
    raw.bin        every byte the program wrote, in order
    timeline.tsv   t_ms, dir (in|out), bytes, note (what was sent / how big a read)
    results.tsv    n, step, ok, latency_ms, detail
    summary.txt    exit status, bytes out, writes out, bytes/s, whether the terminal was
                   restored (alternate screen left, mouse and paste modes off, cursor shown)
Exit status: 0 when every step passed, 1 when a step failed, 2 on a usage error.

Limits: this is not a terminal emulator. "Output since the last send" is the ANSI-stripped
stream, so a wait proves the text was written, not that it is still on screen.
"""
import argparse
import fcntl
import os
import pty
import re
import select
import signal
import struct
import sys
import termios
import time

KEYS = {
    "enter": b"\r", "esc": b"\x1b", "tab": b"\t", "space": b" ", "backspace": b"\x7f",
    "up": b"\x1b[A", "down": b"\x1b[B", "right": b"\x1b[C", "left": b"\x1b[D",
    "home": b"\x1b[H", "end": b"\x1b[F", "pgup": b"\x1b[5~", "pgdown": b"\x1b[6~",
    "f1": b"\x1bOP", "f2": b"\x1bOQ", "shift+tab": b"\x1b[Z",
}
ANSI = re.compile(rb"\x1b\[[0-9;?<>=]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[()][A-Za-z0-9]|\x1b[=>78cDEHMNOPVWXZ\\^_]")


def key_bytes(name):
    if name in KEYS:
        return KEYS[name]
    if name.startswith("ctrl+") and len(name) == 6 and name[5].isalpha():
        return bytes([ord(name[5].lower()) - 96])
    if name.startswith("alt+") and len(name) == 5:
        return b"\x1b" + name[4].encode()
    if len(name) == 1:
        return name.encode()
    raise ValueError(f"unknown key {name!r}")


def unescape(s):
    """The text of a paste step as bytes: \\n \\t \\r and \\xNN are escapes."""
    b = s.encode().replace(b"\\n", b"\n").replace(b"\\t", b"\t").replace(b"\\r", b"\r")
    return re.sub(rb"\\x([0-9a-fA-F]{2})", lambda m: bytes([int(m.group(1), 16)]), b)


def sgr(button, x, y, release=False):
    return f"\x1b[<{button};{x};{y}{'m' if release else 'M'}".encode()


def mouse_bytes(action, args):
    xy = [int(a) for a in args]
    if action in ("wheel-up", "wheel-down"):
        return sgr(64 if action == "wheel-up" else 65, xy[0], xy[1])
    if action == "click":
        return sgr(0, xy[0], xy[1]) + sgr(0, xy[0], xy[1], True)
    if action == "shift-click":
        return sgr(4, xy[0], xy[1]) + sgr(4, xy[0], xy[1], True)
    if action == "drag":
        x1, y1, x2, y2 = xy
        out = sgr(0, x1, y1)
        steps = max(abs(x2 - x1), abs(y2 - y1), 1)
        for i in range(1, steps + 1):  # motion with the button held: 32 + 0
            out += sgr(32, x1 + (x2 - x1) * i // steps, y1 + (y2 - y1) * i // steps)
        return out + sgr(0, x2, y2, True)
    raise ValueError(f"unknown mouse action {action!r}")


class Session:
    def __init__(self, out, cols, rows, cmd, env):
        os.makedirs(out, exist_ok=True)
        self.t0 = time.monotonic()
        self.raw = open(os.path.join(out, "raw.bin"), "wb")
        self.tl = open(os.path.join(out, "timeline.tsv"), "w")
        self.tl.write("t_ms\tdir\tbytes\tnote\n")
        self.res = open(os.path.join(out, "results.tsv"), "w")
        self.res.write("n\tstep\tok\tlatency_ms\tdetail\n")
        self.out_dir = out
        self.buf = bytearray()      # raw bytes since the mark
        self.since = time.monotonic()
        self.total = bytearray()
        self.writes = 0
        self.failed = 0
        pid, fd = pty.fork()
        if pid == 0:
            os.environ.update(env)
            os.environ.setdefault("TERM", "xterm-256color")
            os.environ["COLUMNS"], os.environ["LINES"] = str(cols), str(rows)
            os.execvp(cmd[0], cmd)
        self.pid, self.fd = pid, fd
        self.size(cols, rows)
        self.status = None

    def ms(self):
        return int((time.monotonic() - self.t0) * 1000)

    def size(self, cols, rows):
        fcntl.ioctl(self.fd, termios.TIOCSWINSZ, struct.pack("HHHH", rows, cols, 0, 0))
        try:
            os.kill(self.pid, signal.SIGWINCH)
        except ProcessLookupError:
            pass

    def pump(self, timeout):
        """Read what is available within timeout; return the bytes read."""
        try:
            r, _, _ = select.select([self.fd], [], [], timeout)
            if not r:
                return b""
            data = os.read(self.fd, 65536)
        except OSError:
            return b""
        if data:
            self.raw.write(data)
            self.tl.write(f"{self.ms()}\tout\t{len(data)}\t\n")
            self.buf += data
            self.total += data
            self.writes += 1
        return data

    def pause(self, seconds):
        """Read for the whole duration (pump returns at the first bytes)."""
        end = time.monotonic() + seconds
        while time.monotonic() < end:
            self.pump(max(0.0, min(0.05, end - time.monotonic())))

    def send(self, data, note):
        self.pump(0)
        self.tl.write(f"{self.ms()}\tin\t{len(data)}\t{note}\n")
        os.write(self.fd, data)
        self.buf.clear()
        self.since = time.monotonic()

    def text(self):
        return ANSI.sub(b"", bytes(self.buf)).decode("utf-8", "replace")

    def wait_text(self, want, timeout):
        while True:
            if want in self.text():
                return int((time.monotonic() - self.since) * 1000)
            if time.monotonic() - self.since > timeout:
                return None
            if not self.pump(0.02) and self.alive() is False:
                return int((time.monotonic() - self.since) * 1000) if want in self.text() else None

    def alive(self):
        if self.status is not None:
            return False
        pid, st = os.waitpid(self.pid, os.WNOHANG)
        if pid:
            self.status = st
            return False
        return True

    def record(self, n, step, ok, latency, detail=""):
        self.res.write(f"{n}\t{step}\t{'ok' if ok else 'FAIL'}\t{'' if latency is None else latency}\t{detail}\n")
        self.res.flush()
        if not ok:
            self.failed += 1

    def close(self):
        for _ in range(50):  # drain what the program still writes
            if not self.pump(0.05) and not self.alive():
                break
        if self.status is None and self.alive():
            os.kill(self.pid, signal.SIGTERM)
            for _ in range(40):
                self.pump(0.05)
                if not self.alive():
                    break
            if self.status is None:
                os.kill(self.pid, signal.SIGKILL)
                _, self.status = os.waitpid(self.pid, 0)
        elapsed = max(time.monotonic() - self.t0, 0.001)
        t = bytes(self.total)
        restored = {
            "alt_screen_left": t.rfind(b"\x1b[?1049l") > t.rfind(b"\x1b[?1049h") or b"\x1b[?1049h" not in t,
            "mouse_off": all(t.rfind(b"\x1b[?%sl" % m) > t.rfind(b"\x1b[?%sh" % m) for m in (b"1000", b"1002", b"1003", b"1006") if (b"\x1b[?%sh" % m) in t),
            "paste_off": t.rfind(b"\x1b[?2004l") > t.rfind(b"\x1b[?2004h") or b"\x1b[?2004h" not in t,
            "cursor_shown": t.rfind(b"\x1b[?25h") > t.rfind(b"\x1b[?25l") or b"\x1b[?25l" not in t,
        }
        code = "signal %d" % os.WTERMSIG(self.status) if os.WIFSIGNALED(self.status) else "exit %d" % os.WEXITSTATUS(self.status)
        with open(os.path.join(self.out_dir, "summary.txt"), "w") as f:
            f.write(f"status\t{code}\nbytes_out\t{len(t)}\nwrites_out\t{self.writes}\nbytes_per_s\t{len(t) / elapsed:.0f}\n")
            for k, v in restored.items():
                f.write(f"{k}\t{'yes' if v else 'NO'}\n")
        self.raw.close(); self.tl.close(); self.res.close()
        return code, restored


def run(session, steps):
    for n, line in enumerate(steps, 1):
        line = line.rstrip("\n")
        if not line.strip() or line.lstrip().startswith("#"):
            continue
        verb, _, rest = line.strip().partition(" ")
        try:
            if verb == "wait":
                m = re.match(r"(.*?)(?:\s+(\d+(?:\.\d+)?))?$", rest)
                want, tmo = m.group(1), float(m.group(2) or 10)
                lat = session.wait_text(want, tmo)
                session.record(n, line, lat is not None, lat, "" if lat is not None else "text not seen in %.0f s" % tmo)
            elif verb == "absent":
                tmo = float(rest.rsplit(" ", 1)[1]) if re.search(r" \d+(\.\d+)?$", rest) else 1.0
                want = re.sub(r" \d+(\.\d+)?$", "", rest)
                session.pause(tmo)
                seen = want in session.text()
                session.record(n, line, not seen, None, "text present" if seen else "")
            elif verb in ("key", "burst"):
                keys = [key_bytes(k) for k in rest.split()]
                if verb == "key":
                    for k in keys:
                        session.send(k, "key " + repr(k))
                        # A lone ESC followed at once by another byte reads as Alt+key.
                        # A person cannot type that fast: leave the escape timeout to pass.
                        session.pause(0.2 if k == b"\x1b" else 0.03)
                else:
                    session.send(b"".join(keys), "burst " + rest)
                session.record(n, line, True, None)
            elif verb == "type":
                session.send(rest.encode(), "type"); session.record(n, line, True, None)
            elif verb == "paste":
                session.send(b"\x1b[200~" + unescape(rest) + b"\x1b[201~", "paste %d bytes" % len(unescape(rest)))
                session.record(n, line, True, None)
            elif verb == "raw":
                session.send(bytes.fromhex(rest.replace(" ", "")), "raw"); session.record(n, line, True, None)
            elif verb == "mouse":
                p = rest.split()
                session.send(mouse_bytes(p[0], p[1:]), "mouse " + rest); session.record(n, line, True, None)
            elif verb == "resize":
                c, r = rest.lower().split("x")
                session.size(int(c), int(r)); session.record(n, line, True, None)
            elif verb == "sleep":
                session.pause(float(rest))
                session.record(n, line, True, None)
            elif verb == "mark":
                session.buf.clear(); session.since = time.monotonic(); session.record(n, line, True, None)
            elif verb == "quit":
                tmo = float(rest or 5)
                end = time.monotonic() + tmo
                while time.monotonic() < end and session.alive():
                    session.pump(0.05)
                gone = not session.alive()
                session.record(n, line, gone, None, "" if gone else "still running after %.0f s" % tmo)
            else:
                session.record(n, line, False, None, "unknown step")
        except (ValueError, IndexError) as e:
            session.record(n, line, False, None, "bad step: %s" % e)


def main():
    argv = sys.argv[1:]
    if "--" not in argv:
        print(__doc__, file=sys.stderr); return 2
    i = argv.index("--")
    ap = argparse.ArgumentParser(add_help=False)
    ap.add_argument("--out", required=True)
    ap.add_argument("--size", default="120x30")
    ap.add_argument("--env", action="append", default=[])
    ap.add_argument("steps")
    try:
        a = ap.parse_args(argv[:i])
        cols, rows = (int(v) for v in a.size.lower().split("x"))
    except (SystemExit, ValueError):
        print(__doc__, file=sys.stderr); return 2
    cmd = argv[i + 1:]
    if not cmd:
        print("no command after --", file=sys.stderr); return 2
    env = dict(e.split("=", 1) for e in a.env)
    with open(a.steps) as f:
        steps = f.readlines()
    s = Session(a.out, cols, rows, cmd, env)
    try:
        run(s, steps)
    finally:
        code, restored = s.close()
    print(f"{code}; {s.failed} failed step(s); terminal restored: {all(restored.values())}", file=sys.stderr)
    return 1 if s.failed else 0


if __name__ == "__main__":
    sys.exit(main())
