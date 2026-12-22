package main

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"html"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"golang.org/x/image/draw"
)

// bundle is what to package and how to label it.
type bundle struct {
	pkg, name, id, version, icon string
	arch                         string // as Go spells it, or "" for the target's usual ones
	out                          string
	simulator                    bool   // iOS
	sign, profile                string // iOS
	keystore, keyAlias           string // Android
}

func build(args []string) error {
	fl := flag.NewFlagSet("build", flag.ExitOnError)
	var b bundle
	target := fl.String("target", hostTarget(), "`platform` to build for: linux, windows, macos, web, android or ios")
	fl.StringVar(&b.arch, "arch", "", "processor, as Go names it: amd64 or arm64")
	fl.StringVar(&b.out, "o", "", "output `directory` (default build/<target>)")
	fl.StringVar(&b.name, "name", "", "the app's name (default: the package's directory)")
	fl.StringVar(&b.id, "id", "", "bundle identifier, such as com.example.app")
	fl.StringVar(&b.version, "version", "1.0", "version number")
	fl.StringVar(&b.icon, "icon", "", "square PNG `file`, ideally 1024 pixels wide")
	fl.BoolVar(&b.simulator, "simulator", false, "ios: build for the simulator")
	fl.StringVar(&b.sign, "sign", "", "ios: code signing `identity`")
	fl.StringVar(&b.profile, "profile", "", "ios: provisioning profile `file`")
	fl.StringVar(&b.keystore, "keystore", "", "android: signing keystore `file`, whose password is in $RUNE_KEYSTORE_PASSWORD (default: a debug key)")
	fl.StringVar(&b.keyAlias, "key", "", "android: `alias` of the signing key")
	_ = fl.Parse(args)
	b.pkg = "."
	if fl.NArg() > 0 {
		b.pkg = fl.Arg(0)
	}
	if b.name == "" {
		b.name = appName(b.pkg)
	}
	if strings.ContainsAny(b.name, `/\:*?"<>|`) {
		return fmt.Errorf("%q cannot be a file name", b.name)
	}
	if b.id == "" {
		b.id = "com.example." + regexp.MustCompile(`[^a-z0-9]`).ReplaceAllString(strings.ToLower(b.name), "")
	}
	if !regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`).MatchString(b.id) {
		return fmt.Errorf("-id wants a dotted name such as com.example.app, not %q", b.id)
	}
	if !regexp.MustCompile(`^\d+(\.\d+){0,2}$`).MatchString(b.version) {
		return fmt.Errorf("-version wants a number such as 1.2.0, not %q", b.version)
	}
	if b.out == "" {
		b.out = filepath.Join("build", *target)
	}
	if err := os.MkdirAll(b.out, 0o755); err != nil {
		return err
	}
	var made string
	var err error
	switch *target {
	case "linux":
		made, err = b.linux()
	case "windows":
		made, err = b.windows()
	case "macos":
		made, err = b.macos()
	case "web":
		made, err = b.web()
	case "android":
		made, err = b.android()
	case "ios":
		made, err = b.ios()
	default:
		return fmt.Errorf("unknown target %q", *target)
	}
	if err == nil {
		fmt.Println(made)
	}
	return err
}

func hostTarget() string {
	if runtime.GOOS == "darwin" {
		return "macos"
	}
	return runtime.GOOS
}

func exeSuffix(goos string) string {
	if goos == "windows" {
		return ".exe"
	}
	return ""
}

func appName(pkg string) string {
	abs, err := filepath.Abs(pkg)
	if err != nil {
		return "app"
	}
	return filepath.Base(abs)
}

// goBuild compiles pkg. Its error carries the compiler's output.
func goBuild(pkg, out, ldflags string, env ...string) error {
	abs, err := filepath.Abs(out)
	if err != nil {
		return err
	}
	return command("", env, "go", "build", "-trimpath", "-ldflags="+ldflags, "-o", abs, pkg)
}

func command(dir string, env []string, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w\n%s", filepath.Base(name), err, bytes.TrimSpace(out))
	}
	return nil
}

func (b *bundle) archOr(def string) string {
	if b.arch != "" {
		return b.arch
	}
	return def
}

func (b *bundle) linux() (string, error) {
	def := "amd64"
	if runtime.GOOS == "linux" {
		def = runtime.GOARCH
	}
	out := filepath.Join(b.out, b.name)
	return out, goBuild(b.pkg, out, "-s -w", "GOOS=linux", "GOARCH="+b.archOr(def), "CGO_ENABLED=0")
}

func (b *bundle) windows() (string, error) {
	out, arch := filepath.Join(b.out, b.name+".exe"), b.archOr("amd64")
	if err := goBuild(b.pkg, out, "-s -w -H=windowsgui", "GOOS=windows", "GOARCH="+arch, "CGO_ENABLED=0"); err != nil || b.icon == "" {
		return out, err
	}
	img, err := b.iconImage()
	if err != nil {
		return "", err
	}
	return out, addIcon(out, img)
}

// macos makes an app that runs on both kinds of Mac unless told otherwise.
func (b *bundle) macos() (string, error) {
	app := filepath.Join(b.out, b.name+".app")
	if err := os.RemoveAll(app); err != nil {
		return "", err
	}
	bin := filepath.Join(app, "Contents", "MacOS", b.name)
	res := filepath.Join(app, "Contents", "Resources")
	for _, d := range []string{filepath.Dir(bin), res} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return "", err
		}
	}
	arches := []string{"arm64", "amd64"}
	if b.arch != "" {
		arches = []string{b.arch}
	}
	var parts [][]byte
	for _, a := range arches {
		if err := goBuild(b.pkg, bin, "-s -w", "GOOS=darwin", "GOARCH="+a, "CGO_ENABLED=0"); err != nil {
			return "", err
		}
		data, err := os.ReadFile(bin)
		if err != nil {
			return "", err
		}
		parts = append(parts, data)
	}
	if len(parts) > 1 {
		if err := os.WriteFile(bin, universal(parts), 0o755); err != nil {
			return "", err
		}
	}
	icon := ""
	if b.icon != "" {
		img, err := b.iconImage()
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(res, "icon.icns"), icns(img), 0o644); err != nil {
			return "", err
		}
		icon = "<key>CFBundleIconFile</key><string>icon</string>\n"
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
<key>LSMinimumSystemVersion</key><string>13.0</string>
<key>NSHighResolutionCapable</key><true/>
%[4]s</dict></plist>
`, html.EscapeString(b.name), b.id, b.version, icon)
	return app, os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(plist), 0o644)
}

// universal joins Mach-O files for different processors into one.
func universal(parts [][]byte) []byte {
	const align = 14 // as a power of two
	var head, body bytes.Buffer
	put := func(v uint32) { _ = binary.Write(&head, binary.BigEndian, v) }
	put(0xcafebabe)
	put(uint32(len(parts)))
	for _, p := range parts {
		at := (body.Len()+1<<align-1)>>align<<align + 1<<align
		body.Write(make([]byte, at-1<<align-body.Len()))
		put(binary.LittleEndian.Uint32(p[4:])) // processor
		put(binary.LittleEndian.Uint32(p[8:])) // and its subtype
		put(uint32(at))
		put(uint32(len(p)))
		put(align)
		body.Write(p)
	}
	head.Write(make([]byte, 1<<align-head.Len()))
	return append(head.Bytes(), body.Bytes()...)
}

func (b *bundle) iconImage() (image.Image, error) {
	f, err := os.Open(b.icon)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", b.icon, err)
	}
	if r := img.Bounds(); r.Dx() != r.Dy() {
		return nil, errors.New("the icon must be square")
	}
	return img, nil
}

func iconPNG(img image.Image, size int) []byte {
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	draw.CatmullRom.Scale(dst, dst.Rect, img, img.Bounds(), draw.Src, nil)
	var buf bytes.Buffer
	_ = png.Encode(&buf, dst)
	return buf.Bytes()
}

func icns(img image.Image) []byte {
	var body bytes.Buffer
	for _, e := range []struct {
		kind string
		size int
	}{{"ic07", 128}, {"ic08", 256}, {"ic09", 512}, {"ic10", 1024}, {"ic11", 32}, {"ic12", 64}} {
		data := iconPNG(img, e.size)
		body.WriteString(e.kind)
		_ = binary.Write(&body, binary.BigEndian, uint32(len(data)+8))
		body.Write(data)
	}
	out := binary.BigEndian.AppendUint32([]byte("icns"), uint32(body.Len()+8))
	return append(out, body.Bytes()...)
}

//go:embed index.html
var indexHTML string

func (b *bundle) web() (string, error) {
	head := ""
	if b.icon != "" {
		img, err := b.iconImage()
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(b.out, "icon.png"), iconPNG(img, 192), 0o644); err != nil {
			return "", err
		}
		head = `<link rel="icon" href="icon.png">`
	}
	if err := webFiles(b.out, b.name, head); err != nil {
		return "", err
	}
	return b.out, goBuild(b.pkg, filepath.Join(b.out, "app.wasm"), "-s -w", "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
}

// webFiles writes what a page needs besides the app.
func webFiles(dir, title, head string) error {
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		return err
	}
	js, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(root)), "lib", "wasm", "wasm_exec.js"))
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "wasm_exec.js"), js, 0o644); err != nil {
		return err
	}
	page := strings.NewReplacer("{{title}}", html.EscapeString(title), "{{head}}", head).Replace(indexHTML)
	return os.WriteFile(filepath.Join(dir, "index.html"), []byte(page), 0o644)
}
