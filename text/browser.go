//go:build !js

package text

import "github.com/go-text/typesetting/shaping"

// browser draws characters no font here has. Only web pages need it.
type browser struct{}

func (browser) patch(*shaping.Output, []rune, float64)           {}
func (browser) draw(uint32, float64, float64) (m *Mask, ok bool) { return nil, false }
