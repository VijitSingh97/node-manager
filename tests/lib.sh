# shellcheck shell=bash
fail() { echo "FAIL: $1"; exit 1; }
assert_no_secrets() {
  local value checked=0
  [ -s "$1" ] && [ -s "$2" ] || fail "$4 left no output or config to check"
  while IFS= read -r value; do
    [ -n "$value" ] || continue
    checked=$((checked + 1))
    ! grep -Fq -- "$value" "$1" || fail "$4 printed a secret value"
  done < <(
    sed -nE 's/^[A-Z0-9_]*(PASSWORD|TOKEN|HEALTHCHECKS_URL)=//p' "$3" 2>/dev/null || true
    jq -r '.. | objects | to_entries[] | select(.key | test("password|token|healthchecks_url")) | .value | strings' "$2"
  )
  [ "$checked" -gt 0 ] || fail "$4 had no secret values to check"
}
