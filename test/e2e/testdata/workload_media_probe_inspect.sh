set -eu
umask 077
test "$PROBE_DIR" = "/tmp/lvx-media-probe-$PROBE_TOKEN"
test -d "$PROBE_DIR" && test ! -L "$PROBE_DIR" || exit 1
python3 - "$PROBE_DIR" <<'PY'
import os, pathlib, sys
folder = pathlib.Path(sys.argv[1])
if folder.stat().st_uid != os.geteuid():
    raise SystemExit(1)
pid = int((folder / "pid").read_text())
if pid <= 1:
    raise SystemExit(1)
expected = [b"-m", b"http.server", b"19387", b"--bind", b"0.0.0.0", b"--directory", os.fsencode(folder)]
def owned():
    return pathlib.Path(f"/proc/{pid}/cmdline").read_bytes().rstrip(b"\0").split(b"\0")[-7:] == expected
if not owned():
    raise SystemExit(1)
PY
gateway=$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.Gateway}}{{end}}' lvx-srv)
test -n "$gateway"
test -f "$PROBE_DIR/access.log"
grep -q "/ready-$PROBE_TOKEN" "$PROBE_DIR/access.log"
if grep -Eq '/(image|audio|video)' "$PROBE_DIR/access.log"; then printf HIT; exit 0; fi
docker exec lvx-srv python3 -c 'import sys,urllib.request; urllib.request.build_opener(urllib.request.ProxyHandler({})).open("http://"+sys.argv[1]+":19387/verify-"+sys.argv[2],timeout=5)' "$gateway" "$PROBE_TOKEN" >/dev/null 2>&1 || true
grep -q "/verify-$PROBE_TOKEN" "$PROBE_DIR/access.log"
printf 'READY %s' "$gateway"
