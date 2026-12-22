package motion

// Rune's named springs.
var (
	Instant = Spring{Duration: 0.1}
	Snappy  = Spring{Duration: 0.25}
	Default = Spring{Duration: 0.3}
	Calm    = Spring{Duration: 0.4}
	Smooth  = Spring{Duration: 0.32}
	Morph   = Spring{0.3, 0.16}
	Playful = Spring{0.25, 0.15}
	Slow    = Spring{Duration: 0.85}
	Camera  = Spring{Duration: 1.2}
	// Lead drives the leading edge of something travelling.
	Lead = Spring{Duration: 0.2}
)

// ReducedFade replaces colour and opacity motion under Reduce Motion; travel lands at once.
var ReducedFade = Tween{Duration: 0.18, Easing: EaseInOut}
