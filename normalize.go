package heligo

// One accumulator per continuous segment (at most one new segment per
// second). Use all original samples, not just the retained peaks.
type average struct {
	sum   float64
	count int
}

func (a *average) add(v float64) {
	a.sum += v
	a.count++
}

func (a average) value() float64 { return a.sum / float64(a.count) }
