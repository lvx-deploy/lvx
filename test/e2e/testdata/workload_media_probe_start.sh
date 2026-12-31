set -eu
umask 077
mkdir "$PROBE_DIR"
gateway=$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.Gateway}}{{end}}' lvx-srv)
test -n "$gateway"
python3 -u -m http.server 19387 --bind 0.0.0.0 --directory "$PROBE_DIR" >"$PROBE_DIR/access.log" 2>&1 < /dev/null &
echo $! > "$PROBE_DIR/pid"
for n in 1 2 3 4 5; do if curl --noproxy '*' -s -o /dev/null http://127.0.0.1:19387/host-ready; then break; fi; sleep 1; done
docker exec lvx-srv python3 -c 'import sys,urllib.request; urllib.request.build_opener(urllib.request.ProxyHandler({})).open("http://"+sys.argv[1]+":19387/ready-"+sys.argv[2], timeout=5)' "$gateway" "$PROBE_TOKEN" >/dev/null 2>&1 || true
grep -q "/ready-$PROBE_TOKEN" "$PROBE_DIR/access.log"
pid=$(cat "$PROBE_DIR/pid")
kill -0 "$pid"
grep -Fq -- "$PROBE_DIR" "/proc/$pid/cmdline"
printf 'READY %s' "$gateway"
