#!/bin/bash
# Types Korean into the smoke app through a real IBus. Needs a session bus, a display, ibus and
# ibus-hangul.
set -eu
XDG_CONFIG_HOME=$(mktemp -d)
export XDG_CONFIG_HOME GSETTINGS_BACKEND=keyfile RUNE_IBUS=1
gsettings set org.freedesktop.ibus.engine.hangul initial-input-mode hangul
ibus-daemon --daemonize --panel disable
for _ in $(seq 50); do ibus engine hangul 2> /dev/null && break; sleep 0.2; done
echo "engine: $(ibus engine)"
cd "$(dirname "$0")" && go test -count=1 -v -run TestKorean .
