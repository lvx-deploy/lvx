set -eu
umask 077
test "$PROBE_DIR" = "/tmp/lvx-media-probe-$PROBE_TOKEN"
test -d "$PROBE_DIR" && test ! -L "$PROBE_DIR" || exit 1
python3 - "$PROBE_DIR" "$PROBE_TOKEN" <<'PY'
import os, pathlib, select, signal, sys
folder = pathlib.Path(sys.argv[1])
if folder.stat().st_uid != os.geteuid():
    raise SystemExit(1)
marker = folder / "stopped"
log = folder / "access.log"
receipt = folder / "pid"
def finish():
    outcome = marker.read_text()
    if outcome not in ("CLEAN", "HIT"):
        raise SystemExit(1)
    for path in (log, receipt):
        path.unlink(missing_ok=True)
    print(outcome, end="")
if marker.exists():
    finish()
    raise SystemExit(0)
pid = int(receipt.read_text())
if pid <= 1:
    raise SystemExit(1)
expected = [b"-m", b"http.server", b"19387", b"--bind", b"0.0.0.0", b"--directory", os.fsencode(folder)]
def owned():
    return pathlib.Path(f"/proc/{pid}/cmdline").read_bytes().rstrip(b"\0").split(b"\0")[-7:] == expected
# Bind the signal to the exact process even if the PID is recycled.
stopping = folder / "stopping"
try:
    fd = os.pidfd_open(pid)
except ProcessLookupError:
    if not stopping.is_file():
        raise
else:
    if not owned():
        raise SystemExit(1)
    stopping.touch(mode=0o600)
    signal.pidfd_send_signal(fd, signal.SIGTERM)
    if not select.select([fd], [], [], 5)[0]:
        raise SystemExit(1)
    os.close(fd)
data = log.read_bytes()
if b"/ready-" + os.fsencode(sys.argv[2]) not in data:
    raise SystemExit(1)
hit = any(path in data for path in (b"/image", b"/audio", b"/video"))
temporary = folder / "result.tmp"
temporary.write_text("HIT" if hit else "CLEAN")
temporary.replace(marker)
finish()
PY
