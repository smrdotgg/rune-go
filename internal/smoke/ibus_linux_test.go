package main

import (
	"os"
	"testing"
	"time"
)

// TestKorean types through a running IBus whose engine is ibus-hangul; see ibus.sh.
func TestKorean(t *testing.T) {
	if os.Getenv("RUNE_IBUS") == "" {
		t.Skip("run ibus.sh")
	}
	w, d, _ := launch(t)
	d.click(200, 72)
	time.Sleep(time.Second) // for IBus to see the field
	d.text("gksrmf ")
	w.until(t, "typing Korean", func() bool { return w.get("one") == "한글 " })
	d.text("dk")
	d.click(200, 125)
	w.until(t, "keeping an unfinished syllable", func() bool { return w.get("one") == "한글 아" && w.get("many") == "" })
}
