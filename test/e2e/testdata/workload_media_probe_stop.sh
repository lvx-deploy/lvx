set -eu
test -f "$PROBE_DIR/pid"
if grep -E -q '/(image|audio|video)' "$PROBE_DIR/access.log"; then printf HIT; else printf CLEAN; fi
kill "$(cat "$PROBE_DIR/pid")"
rm -rf "$PROBE_DIR"
