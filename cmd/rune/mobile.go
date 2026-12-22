package main

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

func output(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			err = fmt.Errorf("%w\n%s", err, bytes.TrimSpace(exit.Stderr))
		}
		return "", fmt.Errorf("%s: %w", filepath.Base(name), err)
	}
	return strings.TrimSpace(string(out)), nil
}

const iosVersion = "15.0"

func (b *bundle) ios() (string, error) {
	if runtime.GOOS != "darwin" {
		return "", errors.New("iOS apps can only be built on a Mac with Xcode")
	}
	if !b.simulator && (b.sign == "" || b.profile == "") {
		return "", errors.New("a device needs -sign and -profile; for the simulator use -simulator")
	}
	sdk, platform, triple := "iphoneos", "iPhoneOS", "arm64-apple-ios"+iosVersion
	arch := b.archOr("arm64")
	if b.simulator {
		sdk, platform = "iphonesimulator", "iPhoneSimulator"
		triple = map[string]string{"arm64": "arm64", "amd64": "x86_64"}[arch] + "-apple-ios" + iosVersion + "-simulator"
	}
	root, err := output("xcrun", "--sdk", sdk, "--show-sdk-path")
	if err != nil {
		return "", err
	}
	cc, err := output("xcrun", "--sdk", sdk, "--find", "clang")
	if err != nil {
		return "", err
	}
	app := filepath.Join(b.out, b.name+".app")
	if err := os.RemoveAll(app); err != nil {
		return "", err
	}
	if err := os.MkdirAll(app, 0o755); err != nil {
		return "", err
	}
	flags := "-target " + triple + " -isysroot " + root
	if err := goBuild(b.pkg, filepath.Join(app, b.name), "-s -w", "GOOS=ios", "GOARCH="+arch, "CGO_ENABLED=1",
		"CC="+cc, "CGO_CFLAGS="+flags, "CGO_LDFLAGS="+flags); err != nil {
		return "", err
	}
	icons := ""
	if b.icon != "" {
		img, err := b.iconImage()
		if err != nil {
			return "", err
		}
		for name, size := range map[string]int{"AppIcon60x60@2x": 120, "AppIcon60x60@3x": 180, "AppIcon76x76@2x~ipad": 152, "AppIcon83.5x83.5@2x~ipad": 167} {
			if err := os.WriteFile(filepath.Join(app, name+".png"), iconPNG(img, size), 0o644); err != nil {
				return "", err
			}
		}
		files := "<dict><key>CFBundlePrimaryIcon</key><dict><key>CFBundleIconFiles</key><array><string>AppIcon60x60</string><string>AppIcon76x76</string><string>AppIcon83.5x83.5</string></array></dict></dict>"
		icons = "<key>CFBundleIcons</key>" + files + "\n<key>CFBundleIcons~ipad</key>" + files + "\n"
	}
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleName</key><string>%[1]s</string>
<key>CFBundleDisplayName</key><string>%[1]s</string>
<key>CFBundleExecutable</key><string>%[1]s</string>
<key>CFBundleIdentifier</key><string>%[2]s</string>
<key>CFBundleVersion</key><string>%[3]s</string>
<key>CFBundleShortVersionString</key><string>%[3]s</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleInfoDictionaryVersion</key><string>6.0</string>
<key>CFBundleSupportedPlatforms</key><array><string>%[4]s</string></array>
<key>MinimumOSVersion</key><string>%[5]s</string>
<key>LSRequiresIPhoneOS</key><true/>
<key>UIDeviceFamily</key><array><integer>1</integer><integer>2</integer></array>
<key>UILaunchScreen</key><dict/>
<key>UIApplicationSceneManifest</key><dict><key>UIApplicationSupportsMultipleScenes</key><false/></dict>
<key>UISupportedInterfaceOrientations</key><array><string>UIInterfaceOrientationPortrait</string><string>UIInterfaceOrientationLandscapeLeft</string><string>UIInterfaceOrientationLandscapeRight</string></array>
<key>UISupportedInterfaceOrientations~ipad</key><array><string>UIInterfaceOrientationPortrait</string><string>UIInterfaceOrientationPortraitUpsideDown</string><string>UIInterfaceOrientationLandscapeLeft</string><string>UIInterfaceOrientationLandscapeRight</string></array>
<key>CADisableMinimumFrameDurationOnPhone</key><true/>
%[6]s</dict></plist>
`, html.EscapeString(b.name), b.id, b.version, platform, iosVersion, icons)
	if err := os.WriteFile(filepath.Join(app, "Info.plist"), []byte(plist), 0o644); err != nil {
		return "", err
	}
	if b.simulator {
		return app, command("", nil, "codesign", "--force", "--sign", "-", app)
	}
	profile, err := os.ReadFile(b.profile)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(app, "embedded.mobileprovision"), profile, 0o644); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp("", "rune-ios-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	// What the app may do is written in the profile.
	decoded, err := output("security", "cms", "-D", "-i", b.profile)
	if err != nil {
		return "", err
	}
	full, rights := filepath.Join(tmp, "profile.plist"), filepath.Join(tmp, "entitlements.plist")
	if err := os.WriteFile(full, []byte(decoded), 0o600); err != nil {
		return "", err
	}
	if err := command("", nil, "plutil", "-extract", "Entitlements", "xml1", "-o", rights, full); err != nil {
		return "", err
	}
	return app, command("", nil, "codesign", "--force", "--sign", b.sign, "--entitlements", rights, app)
}

//go:embed android/RuneActivity.java
var activityJava []byte

const (
	androidMin    = 26
	androidTarget = 35
)

// newest is the match of pattern with the highest version number in it.
func newest(pattern string) string {
	found, _ := filepath.Glob(pattern)
	digits := regexp.MustCompile(`\d+`)
	best, bestV := "", []int(nil)
	for _, f := range found {
		var v []int
		for _, d := range digits.FindAllString(strings.TrimPrefix(f, strings.SplitN(pattern, "*", 2)[0]), -1) {
			n, _ := strconv.Atoi(d)
			v = append(v, n)
		}
		for i := 0; ; i++ {
			if i >= len(v) {
				break
			}
			if i >= len(bestV) || v[i] > bestV[i] {
				best, bestV = f, v
				break
			}
			if v[i] < bestV[i] {
				break
			}
		}
	}
	return best
}

// android makes a signed APK with the SDK's own tools.
func (b *bundle) android() (string, error) {
	sdk := os.Getenv("ANDROID_HOME")
	if sdk == "" {
		sdk = os.Getenv("ANDROID_SDK_ROOT")
	}
	if sdk == "" {
		return "", errors.New("set ANDROID_HOME to an Android SDK with platforms, build-tools and an ndk")
	}
	tools := newest(filepath.Join(sdk, "build-tools", "*"))
	jar := newest(filepath.Join(sdk, "platforms", "android-*", "android.jar"))
	ndk := os.Getenv("ANDROID_NDK_HOME")
	if ndk == "" {
		ndk = newest(filepath.Join(sdk, "ndk", "*"))
	}
	clang := newest(filepath.Join(ndk, "toolchains", "llvm", "prebuilt", "*", "bin"))
	if clang == "" {
		found, _ := filepath.Glob(filepath.Join(ndk, "toolchains", "llvm", "prebuilt", "*", "bin"))
		if len(found) > 0 {
			clang = found[0]
		}
	}
	if tools == "" || jar == "" || ndk == "" || clang == "" {
		return "", fmt.Errorf("%s lacks platforms, build-tools or an ndk; add them with sdkmanager", sdk)
	}
	script := func(name string) string {
		if runtime.GOOS == "windows" {
			return filepath.Join(tools, name+".bat")
		}
		return filepath.Join(tools, name)
	}
	tool := func(name string) string { return filepath.Join(tools, name+exeSuffix(runtime.GOOS)) }
	tmp, err := os.MkdirTemp("", "rune-android-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)

	// The app.
	arches := []string{"arm64", "amd64"}
	if b.arch != "" {
		arches = strings.Split(b.arch, ",")
	}
	type entry struct{ name, file string }
	var entries []entry
	for _, a := range arches {
		abi, cc := "", ""
		switch a {
		case "arm64":
			abi, cc = "arm64-v8a", "aarch64-linux-android"
		case "amd64":
			abi, cc = "x86_64", "x86_64-linux-android"
		case "arm":
			abi, cc = "armeabi-v7a", "armv7a-linux-androideabi"
		default:
			return "", fmt.Errorf("Android does not run on %q", a)
		}
		cc = filepath.Join(clang, cc+strconv.Itoa(androidMin)+"-clang")
		if runtime.GOOS == "windows" {
			cc += ".cmd"
		}
		lib := filepath.Join(tmp, abi, "libapp.so")
		if err := os.MkdirAll(filepath.Dir(lib), 0o755); err != nil {
			return "", err
		}
		if err := command("", []string{"GOOS=android", "GOARCH=" + a, "GOARM=7", "CGO_ENABLED=1", "CC=" + cc},
			"go", "build", "-trimpath", "-buildmode=c-shared", "-ldflags=-s -w -extldflags=-Wl,-soname,libapp.so,-z,max-page-size=16384", "-o", lib, b.pkg); err != nil {
			return "", err
		}
		entries = append(entries, entry{"lib/" + abi + "/libapp.so", lib})
	}

	// The activity that hosts it.
	src := filepath.Join(tmp, "RuneActivity.java")
	if err := os.WriteFile(src, activityJava, 0o644); err != nil {
		return "", err
	}
	classes := filepath.Join(tmp, "classes")
	if err := command("", nil, "javac", "-nowarn", "-source", "8", "-target", "8", "-Xlint:-options", "-encoding", "UTF-8", "-classpath", jar, "-d", classes, src); err != nil {
		return "", err
	}
	compiled, _ := filepath.Glob(filepath.Join(classes, "app", "rune", "host", "*.class"))
	if err := command("", nil, script("d8"), append([]string{"--release", "--lib", jar, "--min-api", strconv.Itoa(androidMin), "--output", tmp}, compiled...)...); err != nil {
		return "", err
	}
	entries = append(entries, entry{"classes.dex", filepath.Join(tmp, "classes.dex")})

	icon, resources := "", []string(nil)
	if b.icon != "" {
		img, err := b.iconImage()
		if err != nil {
			return "", err
		}
		dir := filepath.Join(tmp, "res", "mipmap-xxxhdpi")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, "icon.png"), iconPNG(img, 192), 0o644); err != nil {
			return "", err
		}
		res := filepath.Join(tmp, "res.zip")
		if err := command("", nil, tool("aapt2"), "compile", "--dir", filepath.Join(tmp, "res"), "-o", res); err != nil {
			return "", err
		}
		icon, resources = ` android:icon="@mipmap/icon"`, []string{res}
	}
	manifest := fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<manifest xmlns:android="http://schemas.android.com/apk/res/android" package="%s" android:versionCode="%d" android:versionName="%s">
<uses-sdk android:minSdkVersion="%d" android:targetSdkVersion="%d"/>
<uses-permission android:name="android.permission.INTERNET"/>
<application android:label="%s"%s android:extractNativeLibs="false" android:theme="@android:style/Theme.DeviceDefault.DayNight">
<activity android:name="app.rune.host.RuneActivity" android:exported="true" android:launchMode="singleTask"
 android:configChanges="orientation|screenSize|smallestScreenSize|screenLayout|density|uiMode|keyboard|keyboardHidden|navigation|fontScale|layoutDirection|locale">
<intent-filter><action android:name="android.intent.action.MAIN"/><category android:name="android.intent.category.LAUNCHER"/></intent-filter>
</activity>
</application>
</manifest>
`, b.id, versionCode(b.version), b.version, androidMin, androidTarget, html.EscapeString(b.name), icon)
	manifestFile, base := filepath.Join(tmp, "AndroidManifest.xml"), filepath.Join(tmp, "base.apk")
	if err := os.WriteFile(manifestFile, []byte(manifest), 0o644); err != nil {
		return "", err
	}
	if err := command("", nil, tool("aapt2"), append([]string{"link", "-I", jar, "--manifest", manifestFile, "-o", base}, resources...)...); err != nil {
		return "", err
	}

	full, aligned := filepath.Join(tmp, "full.apk"), filepath.Join(b.out, b.name+".apk")
	err = func() error {
		in, err := zip.OpenReader(base)
		if err != nil {
			return err
		}
		defer in.Close()
		f, err := os.Create(full)
		if err != nil {
			return err
		}
		defer f.Close()
		out := zip.NewWriter(f)
		for _, e := range in.File {
			if err := out.Copy(e); err != nil {
				return err
			}
		}
		for _, e := range entries {
			// Uncompressed, so Android can run libraries straight from the file.
			w, err := out.CreateHeader(&zip.FileHeader{Name: e.name, Method: zip.Store})
			if err != nil {
				return err
			}
			r, err := os.Open(e.file)
			if err != nil {
				return err
			}
			_, err = io.Copy(w, r)
			r.Close()
			if err != nil {
				return err
			}
		}
		return out.Close()
	}()
	if err != nil {
		return "", err
	}
	if err := command("", nil, tool("zipalign"), "-f", "-P", "16", "4", full, aligned); err != nil {
		return "", err
	}

	key, alias, env := b.keystore, b.keyAlias, []string(nil)
	if key == "" {
		if key, err = debugKey(); err != nil {
			return "", err
		}
		alias, env = "androiddebugkey", []string{"RUNE_KEYSTORE_PASSWORD=android"}
	}
	args := []string{"sign", "--ks", key, "--ks-pass", "env:RUNE_KEYSTORE_PASSWORD"}
	if alias != "" {
		args = append(args, "--ks-key-alias", alias)
	}
	return aligned, command("", env, script("apksigner"), append(args, aligned)...)
}

// versionCode orders versions: 1.2.3 becomes 1002003.
func versionCode(v string) int {
	n := 0
	parts := strings.Split(v, ".")
	for i := range 3 {
		p := 0
		if i < len(parts) {
			p, _ = strconv.Atoi(parts[i])
		}
		n = n*1000 + p
	}
	return n
}

// debugKey finds or makes the key Android's own tools use for development.
func debugKey() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	file := filepath.Join(home, ".android", "debug.keystore")
	if _, err := os.Stat(file); err == nil {
		return file, nil
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return "", err
	}
	return file, command("", nil, "keytool", "-genkeypair", "-keystore", file, "-storepass", "android", "-keypass", "android",
		"-alias", "androiddebugkey", "-keyalg", "RSA", "-keysize", "2048", "-validity", "10000", "-dname", "CN=Android Debug,O=Android,C=US")
}
