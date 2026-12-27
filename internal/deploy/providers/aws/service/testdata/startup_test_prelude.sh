set -euo pipefail
advance() { printf '%s' "$(($(<"$TEST_DIR/clock") + $1))" >"$TEST_DIR/clock"; }
sleep() { advance "$1"; }
nvidia-smi() { return 0; }
timeout() {
  local budget=$2
  (( budget > 0 )) || exit 90
  shift 2
  if [[ "$1" == docker ]]; then
    (( budget <= 900 )) || exit 91
    if [[ "$TEST_CASE" == preflight_timeout ]]; then advance "$budget"; return 124; fi
  fi
  if [[ "$1" == python3 ]]; then
    if [[ "$TEST_CASE" == storage_timeout ]]; then advance "$budget"; return 124; fi
    if [[ "$TEST_CASE" == storage_failure ]]; then return 1; fi
    touch "$TEST_DIR/storage-prepared"
  elif [[ "$1" == *controlled ]]; then
    [[ -f "$TEST_DIR/storage-prepared" ]] || exit 92
  fi
  "$@"
}

docker() {
  case "$1" in
    inspect)
      if [[ "${3:-}" == *Config.Image* ]]; then echo baked-image
      elif [[ "${3:-}" == *State.Status* ]]; then
        local launches=$(<"$TEST_DIR/launches")
        if [[ "$TEST_CASE" == always_crashes || ( "$TEST_CASE" == crash_then_healthy && "$launches" == 1 ) ]]; then echo exited
        else echo running; fi
      fi ;;
    logs) echo 'startup exited' ;;
    update) if [[ "$2" == --restart=always ]]; then touch "$TEST_DIR/promoted"; fi ;;
  esac
  return 0
}
curl() {
  if [[ "$TEST_CASE" == slow && $(<"$TEST_DIR/clock") -ge 1200 ]]; then return 0; fi
  if [[ "$TEST_CASE" == slow_cold_restore && $(<"$TEST_DIR/clock") -ge 3000 ]]; then return 0; fi
  if [[ "$TEST_CASE" == crash_then_healthy && $(<"$TEST_DIR/launches") == 2 ]]; then return 0; fi
  return 1
}
