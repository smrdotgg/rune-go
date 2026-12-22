# Shared by the phone tests. $log is where the app's output goes.
failed=0
value() { grep -aoE "smoke $1=\"[^\"]*\"" "$log" | tail -1 | sed 's/^[^"]*"//; s/"$//'; }
# until WHAT COMMAND... waits for a command to succeed.
until_ok() {
  local what=$1; shift
  for _ in $(seq 60); do
    if "$@"; then echo "ok   $what"; return; fi
    sleep 0.25
  done
  failed=1
  echo "FAIL $what: clicks=$(value clicks) one=$(value one) many=$(value many) top=$(value top) insets=$(value insets)"
}
is() { [ "$(value "$1")" = "$2" ]; }
above() { [ "$(value "$1" | cut -d. -f1)" -gt "$2" ] 2>/dev/null; }
ready() { grep -aq "smoke ready" "$log"; }
