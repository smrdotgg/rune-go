package main

import (
	"testing"

	"golang.org/x/sys/windows"
)

func checkIcon(t *testing.T, exe string) {
	const dataFile, iconImage = 2, 1
	h, err := windows.LoadLibraryEx(exe, 0, dataFile)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.FreeLibrary(h)
	if icon, _, err := windows.NewLazySystemDLL("user32.dll").NewProc("LoadImageW").Call(uintptr(h), 1, iconImage, 48, 48, 0); icon == 0 {
		t.Error("Windows cannot read the icon:", err)
	}
}
