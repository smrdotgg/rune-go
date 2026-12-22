#!/bin/bash
# Types Korean into the smoke app through a real IBus. Needs Xvfb, dbus, ibus and ibus-hangul.
set -eu
if [ "${1-}" != inside ]; then
  # The bus passes this environment on to the services it starts.
  XDG_CONFIG_HOME=$(mktemp -d)
  export XDG_CONFIG_HOME GSETTINGS_BACKEND=keyfile RUNE_IBUS=1
  exec xvfb-run -a dbus-run-session -- "$0" inside
fi
gsettings set org.freedesktop.ibus.engine.hangul initial-input-mode hangul
ibus-daemon --daemonize --panel disable
for _ in $(seq 50); do ibus engine hangul 2> /dev/null && break; sleep 0.2; done
echo "engine: $(ibus engine)"
cd "$(dirname "$0")" && go test -count=1 -v -run TestKorean .
