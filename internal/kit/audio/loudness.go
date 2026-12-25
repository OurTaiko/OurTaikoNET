package audio

import "math"

// MeterVersion is the version of the loudness measurement, the game's AudioLevel.MeterVersion:
// the two measure alike (loudnessMeter is a port of the game's LoudnessMeter), and a game takes
// a level only of its own version. Raise both together; levels of older versions are then
// measured again (songs' RunMeasurementBackfill).
const MeterVersion = 1

// Level is how loud a track is, which the game sets the music's gain by.
type Level struct {
	// Peak is the sample peak, 0 to 1 (louder samples are clipped as the game's playback is).
	Peak float64
	// Loudness is the integrated loudness in LUFS (ITU-R BS.1770-4); NaN for a track that is
	// silent or under 400 ms.
	Loudness float64
}

type biquad struct{ b0, b1, b2, a1, a2 float64 }

// loudnessMeter measures interleaved samples given in order: K-weighting, 400 ms blocks
// overlapping by 75 %, an absolute gate at -70 LUFS and a relative one 10 LU below what that
// leaves.
type loudnessMeter struct {
	shelf, pass    biquad
	state          [][4]float64 // per channel: the shelf's two, the pass's two
	weights        []float64
	subBlockFrames int
	subBlocks      []float64 // weighted sum of squares of each finished 100 ms
	current        float64
	currentFrames  int
	peak           float64
}

func newLoudnessMeter(sampleRate, channels int) *loudnessMeter {
	m := &loudnessMeter{state: make([][4]float64, channels), weights: make([]float64, channels), subBlockFrames: max(1, sampleRate/10)}
	// A mono file plays on both speakers, so it counts as two channels; 5.1 goes by BS.1770 (no
	// LFE, surrounds +1.5 dB); other layouts count every channel alike.
	for c := range m.weights {
		m.weights[c] = 1
	}
	switch channels {
	case 1:
		m.weights[0] = 2
	case 6:
		m.weights[3], m.weights[4], m.weights[5] = 0, 1.41, 1.41
	}
	// The filters behind BS.1770's 48 kHz coefficients, so that any rate measures the same.
	k, q := math.Tan(math.Pi*1681.974450955533/float64(sampleRate)), 0.7071752369554196
	vh := math.Pow(10, 3.999843853973347/20)
	vb := math.Pow(vh, 0.4996667741545416)
	a0 := 1 + k/q + k*k
	m.shelf = biquad{(vh + vb*k/q + k*k) / a0, 2 * (k*k - vh) / a0, (vh - vb*k/q + k*k) / a0, 2 * (k*k - 1) / a0, (1 - k/q + k*k) / a0}
	k, q = math.Tan(math.Pi*38.13547087602444/float64(sampleRate)), 0.5003270373238773
	a0 = 1 + k/q + k*k
	m.pass = biquad{1, -2, 1, 2 * (k*k - 1) / a0, (1 - k/q + k*k) / a0}
	return m
}

// frame measures one sample of every channel.
func (m *loudnessMeter) frame(samples []float32) {
	for c, sample := range samples {
		x := math.Max(-1, math.Min(1, float64(sample)))
		m.peak = math.Max(m.peak, math.Abs(x))
		// Direct form II transposed, the shelf then the pass.
		s := &m.state[c]
		y := m.shelf.b0*x + s[0]
		s[0] = m.shelf.b1*x - m.shelf.a1*y + s[1]
		s[1] = m.shelf.b2*x - m.shelf.a2*y
		z := m.pass.b0*y + s[2]
		s[2] = m.pass.b1*y - m.pass.a1*z + s[3]
		s[3] = m.pass.b2*y - m.pass.a2*z
		m.current += m.weights[c] * z * z
	}
	if m.currentFrames++; m.currentFrames == m.subBlockFrames {
		m.subBlocks = append(m.subBlocks, m.current)
		m.current, m.currentFrames = 0, 0
	}
}

func (m *loudnessMeter) level() Level {
	level := Level{Peak: m.peak, Loudness: math.NaN()}
	blocks := len(m.subBlocks) - 3
	if blocks <= 0 {
		return level
	}
	powers := make([]float64, blocks)
	for i := range powers {
		powers[i] = (m.subBlocks[i] + m.subBlocks[i+1] + m.subBlocks[i+2] + m.subBlocks[i+3]) / (4 * float64(m.subBlockFrames))
	}
	loudness := func(power float64) float64 { return -0.691 + 10*math.Log10(power) }
	power := func(loudness float64) float64 { return math.Pow(10, (loudness+0.691)/10) }
	absolute := power(-70)
	gated := meanAbove(powers, absolute)
	if gated > 0 {
		gated = meanAbove(powers, math.Max(absolute, power(loudness(gated)-10)))
	}
	if gated > 0 {
		level.Loudness = loudness(gated)
	}
	return level
}

// meanAbove is the mean of the powers over the threshold; 0 when none is.
func meanAbove(powers []float64, threshold float64) float64 {
	sum, n := 0.0, 0
	for _, p := range powers {
		if p > threshold {
			sum += p
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return sum / float64(n)
}
