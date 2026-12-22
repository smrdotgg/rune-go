//go:build !darwin

package text

import "github.com/go-text/typesetting/font"

// systemGlyph is for fonts only the system can draw, which are Apple's.
func (*fonts) systemGlyph(*font.Face, font.GID, float64) *Mask { return nil }
