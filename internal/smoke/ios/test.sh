#!/bin/bash
# Installs the smoke app in an iPhone simulator and works it by touch, through XCUITest.
# usage: test.sh smoke.app screenshot-dir
set -u
app=$1 id=com.example.smoke here=$(cd "$(dirname "$0")" && pwd)
mkdir -p "$2"; shots=$(cd "$2" && pwd)
log=$shots/log.txt
. "$here/../lib.sh"
device=$(xcrun simctl list devices available | grep -E '^ +iPhone' | head -1 | grep -oE '[0-9A-F-]{36}')
xcrun simctl boot "$device"; xcrun simctl bootstatus "$device" -b > /dev/null
xcrun simctl ui "$device" appearance light
xcrun simctl install "$device" "$app" || exit 1
(cd "$here" && xcodegen generate --quiet) || exit 1
xcodebuild build-for-testing -quiet -project "$here/Smoke.xcodeproj" -scheme SmokeUITests -destination "id=$device" -derivedDataPath "$shots/../derived" 2>&1 | tail -20
xcrun simctl launch --console-pty "$device" $id > "$log" 2>&1 &
until_ok "starts" ready
sleep 1; xcrun simctl io "$device" screenshot "$shots/ios-start.png"
TEST_RUNNER_TOP=$(value insets | cut -d' ' -f2) TEST_RUNNER_SHOTS=$shots xcodebuild test-without-building -project "$here/Smoke.xcodeproj" \
  -scheme SmokeUITests -destination "id=$device" -derivedDataPath "$shots/../derived" > "$shots/xcodebuild.txt" 2>&1 || { failed=1; grep -E 'error|failed' "$shots/xcodebuild.txt" | head -20; }
until_ok "tap" is clicks 1
until_ok "typing" is one "Hello Yo"
until_ok "swipe" above top 5
turned() { grep -a 'smoke size=' "$log" | tr -d '"' | cut -d= -f2 | awk -Fx '$1 > $2 { wide = 1 } wide && $1 < $2 { back = 1 } END { exit !back }'; }
until_ok "rotates and back" turned
xcrun simctl io "$device" screenshot "$shots/ios-end.png"
xcrun simctl ui "$device" appearance dark
until_ok "turns dark" is dark true
sleep 1; xcrun simctl io "$device" screenshot "$shots/ios-dark.png"
exit $failed
