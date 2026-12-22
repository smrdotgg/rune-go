#!/bin/bash
# Installs the smoke app in an Android emulator and works it by touch.
# usage: test.sh app.apk screenshot-dir
set -u
apk=$1 shots=$2 id=com.example.smoke
mkdir -p "$shots"
log=$shots/log.txt
. "$(dirname "$0")/../lib.sh"
sdk=$ANDROID_HOME bin=$ANDROID_HOME/cmdline-tools/latest/bin
image="system-images;android-35;google_apis;x86_64"
export ANDROID_AVD_HOME=$HOME/.android/avd
mkdir -p "$ANDROID_AVD_HOME"
yes 2> /dev/null | "$bin/sdkmanager" --install "$image" emulator platform-tools > /dev/null
echo no | "$bin/avdmanager" create avd -f -n test -k "$image" -d pixel_6 > /dev/null
"$sdk/emulator/emulator" -avd test -no-window -no-audio -no-boot-anim -no-snapshot -gpu swiftshader_indirect > "$shots/emulator.txt" 2>&1 &
emulator=$!
adb=$sdk/platform-tools/adb
for i in $(seq 300); do
  [ "$($adb shell getprop sys.boot_completed 2> /dev/null | tr -d '\r')" = 1 ] && break
  if [ "$i" = 300 ] || ! kill -0 $emulator 2> /dev/null; then echo "FAIL the emulator did not start"; cat "$shots/emulator.txt"; exit 1; fi
  sleep 1
done
echo "booted in $SECONDS s"
$adb shell settings put secure show_ime_with_hard_keyboard 1
$adb shell settings put global hide_error_dialogs 1
$adb install "$apk" || exit 1
$adb logcat -c
$adb logcat -v raw -s Rune > "$log" &
$adb shell am start -W -n $id/app.rune.host.RuneActivity
until_ok "starts" ready
shot() { sleep 1; $adb exec-out screencap -p > "$shots/android-$1.png"; }
scale=$(($($adb shell wm density | grep -oE '[0-9]+' | tail -1))) # 160 is one pixel per point
top() { value insets | cut -d' ' -f2; }
px() { awk "BEGIN { printf \"%d\", ($1) * $scale / 160 }"; }
tap() { $adb shell input tap "$(px "$1")" "$(px "$(top) + $2")"; }
# The button should be drawn from one side to the other.
blue() { # x y, in points
  local at; at=$(($(px "$2") * $(od -An -tu4 -N4 "$shots/raw") + $(px "$1")))
  read -r r _ b _ < <(od -An -tu1 -j $((16 + at * 4)) -N4 "$shots/raw")
  [ "$b" -gt 180 ] && [ "$r" -lt 120 ]
}
drawn() {
  local left top right _; read -r left top right _ <<< "$(value insets)"
  $adb exec-out screencap > "$shots/raw"
  local w; w=$(value size)
  blue "$left + 30" "$top + 18" && blue "${w%x*} - $right - 30" "$top + 18"
}
until_ok "draws" drawn # rather than the splash screen
shot start
tap 200 28
until_ok "tap" is clicks 1
tap 200 72
bottom() { above insets 0; [ "$(value insets | cut -d' ' -f4 | cut -d. -f1)" -gt 100 ]; }
until_ok "keyboard opens" bottom
$adb shell input text "Hello%sYou"
until_ok "typing" is one "Hello You"
$adb shell input keyevent KEYCODE_DEL
until_ok "backspace" is one "Hello Yo"
$adb shell input keycombination KEYCODE_CTRL_LEFT KEYCODE_A
$adb shell input keycombination KEYCODE_CTRL_LEFT KEYCODE_C
tap 200 125
$adb shell input keycombination KEYCODE_CTRL_LEFT KEYCODE_V
until_ok "copy and paste" is many "Hello Yo"
shot typed
$adb shell input keyevent KEYCODE_BACK
closed() { ! bottom; }
until_ok "keyboard closes" closed
for _ in 1 2; do $adb shell input swipe "$(px 200)" "$(px "$(top) + 500")" "$(px 200)" "$(px "$(top) + 250")" 120; done
until_ok "swipe" above top 5
shot swiped
$adb shell cmd uimode night yes
until_ok "turns dark" is dark true
$adb shell settings put system accelerometer_rotation 0
$adb shell settings put system user_rotation 1
wide() { local s; s=$(value size); [ "${s%x*}" != "$s" ] && [ "$(echo "${s%x*}" | cut -d. -f1)" -gt "$(echo "${s#*x}" | cut -d. -f1)" ]; }
until_ok "rotates" wide
until_ok "draws at the new size" drawn
rm -f "$shots/raw"
shot rotated
$adb shell input keyevent KEYCODE_HOME; sleep 1
$adb shell am start -n $id/app.rune.host.RuneActivity; sleep 1
shot returned
$adb logcat -d -s AndroidRuntime libc DEBUG | tail -40 > "$shots/crash.txt"
$adb emu kill > /dev/null
exit $failed
