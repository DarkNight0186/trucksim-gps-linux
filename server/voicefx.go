package main

import (
	"errors"
	"fmt"
	"math"
	"slices"
)

// Voice effects: a port of TruckSimGps.VoiceFx (catalog version 1). The app plans a prompt's timing from the same code, so
// lengths and random choices must match exactly; reference vectors from the original check that.

type fxParam struct {
	id       string
	max, def int
	options  []string
}

const radioNone = "none"

var (
	radioIn  = []string{radioNone, "radio_in_walkie", "radio_in_cb", "radio_in_handheld", "radio_in_tones", "radio_in_dispatch", "radio_in_police", "radio_in_repeater", "radio_in_megaphone", "radio_in_apollo", "radio_in_permit"}
	radioOut = []string{radioNone, "radio_out_walkie", "radio_out_cb", "radio_out_handheld", "radio_out_tones", "radio_out_dispatch", "radio_out_police", "radio_out_repeater", "radio_out_megaphone", "radio_out_courtesy", "radio_out_talkabout"}

	// Each radio sound's level against the voice, in dB.
	radioLevels = map[string]float64{
		"radio_in_cb": 9.5, "radio_in_walkie": 15.3, "radio_in_repeater": 11, "radio_in_handheld": -5, "radio_in_tones": 12, "radio_in_dispatch": 10,
		"radio_in_apollo": 10.3, "radio_in_police": 12, "radio_in_megaphone": 0.5, "radio_in_permit": 12.7,
		"radio_out_cb": 5.5, "radio_out_handheld": 11, "radio_out_tones": 7.5, "radio_out_dispatch": 12, "radio_out_walkie": 10.3, "radio_out_police": 10.2,
		"radio_out_repeater": 9.9, "radio_out_courtesy": 12, "radio_out_megaphone": 4.9, "radio_out_talkabout": 12.7,
	}

	effects = map[string][]fxParam{
		"clean":     fxParams(),
		"radio":     fxParams("tone", 50, "grit", 50, "static", 50, "reception", 85),
		"custom":    fxParams("pitch", 20, "size", 80, "tone", 50, "growl", 100, "rasp", 40, "speed", 50),
		"arena":     fxParams("depth", 50, "echo", 50),
		"megaphone": fxParams("distortion", 50, "echo", 50),
		"robot":     fxParams("buzz", 50, "grit", 50),
		"chipmunk":  fxParams("pitch", 50),
	}
)

const soundStatic = "static_bed"

func fxParams(own ...any) (out []fxParam) {
	for i := 0; i < len(own); i += 2 {
		out = append(out, fxParam{own[i].(string), 100, own[i+1].(int), nil})
	}
	return append(out, fxParam{"in", len(radioIn) - 1, 0, radioIn}, fxParam{"out", len(radioOut) - 1, 0, radioOut})
}

type fxSettings struct {
	effect string
	values map[string]int
}

func (s fxSettings) param(id string) (fxParam, int) {
	for _, p := range effects[s.effect] {
		if p.id == id {
			v, ok := s.values[id]
			if !ok {
				v = p.def
			}
			return p, min(max(v, 0), p.max)
		}
	}
	panic("effect " + s.effect + " has no parameter " + id)
}

func (s fxSettings) unit(id string) float64 {
	p, v := s.param(id)
	return float64(v) / float64(p.max)
}

func (s fxSettings) choice(id string) string {
	p, v := s.param(id)
	return p.options[v]
}

type fxPlan struct {
	before, after string // radio sounds, "" for none
	hasStatic     bool
	staticDb      float64
	reception     float64
	lengthQ16     int64
	tail          int
}

func (s fxSettings) plan(rate int) fxPlan {
	p := fxPlan{reception: 1, lengthQ16: 65536}
	switch s.effect {
	case "radio":
		if u := s.unit("static"); u > 0 {
			p.hasStatic, p.staticDb = true, fxLine(u, -48, -27, -12)
		}
		p.reception = s.unit("reception")
	case "custom":
		p.lengthQ16 = int64(math.RoundToEven(65536 / fxLine(s.unit("speed"), 0.7, 1.0, 1.4)))
	case "megaphone":
		if s.unit("echo") > 0 {
			p.tail = msToSamples(25, rate)
		}
	case "robot":
		p.tail = msToSamples(12, rate)
	case "arena":
		if s.unit("echo") > 0 {
			p.tail = msToSamples(240, rate)
		}
	}
	if c := s.choice("in"); c != radioNone {
		p.before = c
	}
	if c := s.choice("out"); c != radioNone {
		p.after = c
	}
	return p
}

// sounds lists the sound clips a render needs.
func (s fxSettings) sounds() (out []string) {
	p := s.plan(1)
	if p.before != "" {
		out = append(out, p.before)
	}
	if p.after != "" {
		out = append(out, p.after)
	}
	if p.hasStatic {
		out = append(out, soundStatic)
	}
	return
}

// render returns the prompt and the number of samples before the voice starts.
func (s fxSettings) render(voice []float32, rate int, seed uint32, sounds map[string][]float32) ([]float32, int, error) {
	plan := s.plan(rate)
	for _, id := range s.sounds() {
		if sounds[id] == nil {
			return nil, 0, errors.New("effect sound missing: " + id)
		}
	}
	random := fxRandom(seed)
	if seed == 0 {
		random = 0x9E3779B9
	}
	level := fxLevel(voice)
	x := s.process(slices.Clone(voice), rate, plan)
	if want := int(int64(len(voice))*plan.lengthQ16>>16) + plan.tail; len(x) != want {
		return nil, 0, fmt.Errorf("effect %s made %d samples, planned %d", s.effect, len(x), want)
	}
	if processed := fxLevel(x); processed > 0 && level > 0 {
		fxGain(x, min(max(level/processed, 0.05), 20))
	}
	var fades []float64
	if plan.reception < 1 {
		fades = fxFades(len(x), rate, 2.5*(1-plan.reception), -6-14*(1-plan.reception), &random)
		for i := range x {
			x[i] = float32(float64(x[i]) * fades[i])
		}
	}
	out, start := fxAssemble(x, rate, level, plan, fades, &random, sounds)
	return out, start, nil
}

func (s fxSettings) process(x []float32, rate int, plan fxPlan) []float32 {
	switch s.effect {
	case "radio":
		highPass(fxCurve(s.unit("tone"), 200, 500, 820), rate).process(x)
		lowPass(fxCurve(s.unit("tone"), 4500, 1900, 1190), rate).process(x)
		fxCompress(x, rate, -24, 6, 5, 60)
		fxDrive(x, fxLine(s.unit("grit"), 0, 16, 26), false)
	case "custom":
		return s.custom(x, rate, plan)
	case "megaphone":
		highPass(700, rate).process(x)
		lowPass(3300, rate).process(x)
		fxDrive(x, 6+24*s.unit("distortion"), true)
		fxCrush(x, 10, 0.5)
		return fxEcho(x, rate, []float64{25}, []float64{0.75 * s.unit("echo")})
	case "robot":
		fxRing(x, 25*math.Pow(8, s.unit("buzz")), rate)
		highPass(120, rate).process(x)
		x = fxEcho(x, rate, []float64{8, 12}, []float64{0.625, 0.5})
		fxCompress(x, rate, -22, 6, 20, 250)
		fxDrive(x, 20*s.unit("grit"), false)
	case "arena":
		x = pitchShift(x, rate, -(1.5 + 5.5*s.unit("depth")))
		lowShelf(110, 8, rate).process(x)
		fxCompress(x, rate, -20, 5, 20, 250)
		fxDrive(x, 6, false)
		e := 2 * s.unit("echo")
		return fxEcho(x, rate, []float64{80, 160, 240}, []float64{0.5625 * e, 0.375 * e, 0.25 * e})
	case "chipmunk":
		return pitchShift(x, rate, 3+7*s.unit("pitch"))
	}
	return x
}

func (s fxSettings) custom(x []float32, rate int, plan fxPlan) []float32 {
	pitch, size := fxLine(s.unit("pitch"), -6, 0, 4), fxLine(s.unit("size"), 4, 0, -4)
	if pitch != 0 || size != 0 {
		x = psolaShift(x, rate, pitch, size)
	}
	if growl := s.unit("growl"); growl > 0 {
		x = psolaGrowl(x, rate, growl)
	}
	if tilt := fxLine(s.unit("tone"), 6, 0, -6); tilt != 0 {
		lowShelf(250, tilt, rate).process(x)
		highShelf(2500, -tilt, rate).process(x)
	}
	if rasp := s.unit("rasp"); rasp > 0 {
		rough := slices.Clone(x)
		highPass(300, rate).process(rough)
		fxDrive(rough, 6+20*rasp, false)
		for i := range x {
			x[i] = float32((1-0.6*rasp)*float64(x[i]) + 0.6*rasp*float64(rough[i]))
		}
	}
	if plan.lengthQ16 == 65536 {
		return x
	}
	return fxStretch(x, rate, plan.lengthQ16)
}

func fxLine(u, low, middle, high float64) float64 {
	if u <= 0.5 {
		return low + (middle-low)*u*2
	}
	return middle + (high-middle)*(u*2-1)
}

func fxCurve(u, low, middle, high float64) float64 {
	if u <= 0.5 {
		return low * math.Pow(middle/low, u*2)
	}
	return middle * math.Pow(high/middle, u*2-1)
}

func fxAssemble(voice []float32, rate int, level float64, plan fxPlan, fades []float64, random *fxRandom, sounds map[string][]float32) ([]float32, int) {
	before, after := sounds[plan.before], sounds[plan.after]
	preGap, postGap := 0, 0
	if plan.before != "" {
		preGap = msToSamples(70, rate)
	}
	if plan.after != "" {
		postGap = msToSamples(220, rate)
	}
	start := len(before) + preGap
	bedEnd := start + len(voice) + postGap
	y := make([]float32, bedEnd+len(after))
	place := func(at int, id string, sound []float32) {
		gain := 0.0
		if rms := fxRms(sound); rms > 0 {
			gain = level * dbToGain(radioLevels[id]) / rms
		}
		for i, v := range sound {
			y[at+i] = float32(float64(v) * gain)
		}
	}
	place(0, plan.before, before)
	copy(y[start:], voice)
	place(bedEnd, plan.after, after)
	if plan.hasStatic && level > 0 {
		fxStatic(y[len(before):bedEnd], preGap, fades, rate, level, plan.staticDb, random, sounds[soundStatic])
	}
	if whole := fxLevel(y[start : start+len(voice)]); whole > level && level > 0 {
		fxGain(y, level/whole)
	}
	fxLimit(y, rate, 0.84)
	return y, start
}

func fxStatic(y []float32, fadesAt int, fades []float64, rate int, level, db float64, random *fxRandom, loop []float32) {
	if len(y) == 0 || len(loop) == 0 {
		return
	}
	bed := make([]float32, len(y))
	offset := random.below(len(loop))
	for i := range bed {
		bed[i] = loop[(offset+i)%len(loop)]
	}
	highPass(500, rate).process(bed)
	lowPass(4000, rate).process(bed)
	rms := fxRms(bed)
	if rms <= 0 {
		return
	}
	fxGain(bed, level*dbToGain(db)/rms)
	for i := 0; i < len(fades) && fadesAt+i < len(bed); i++ {
		bed[fadesAt+i] = float32(float64(bed[fadesAt+i]) * min(1/math.Sqrt(fades[i]), 4))
	}
	fade := min(len(bed)/2, msToSamples(10, rate))
	for i := 0; i < fade; i++ {
		g := float64(i) / float64(fade)
		bed[i] = float32(float64(bed[i]) * g)
		end := len(bed) - fade + i
		bed[end] = float32(float64(bed[end]) * (1 - g))
	}
	for i := range bed {
		y[i] += bed[i]
	}
}

// ---- signal processing ----

type fxRandom uint32

func (r *fxRandom) next() uint32 {
	x := uint32(*r)
	x ^= x << 13
	x ^= x >> 17
	x ^= x << 5
	*r = fxRandom(x)
	return x
}

func (r *fxRandom) below(n int) int { return int(r.next() % uint32(n)) }

type biquad struct{ b0, b1, b2, a1, a2 float64 }

func newBiquad(b0, b1, b2, a0, a1, a2 float64) biquad {
	return biquad{b0 / a0, b1 / a0, b2 / a0, a1 / a0, a2 / a0}
}

func passAngles(hz float64, rate int) (c, alpha float64) {
	w := 2 * math.Pi * hz / float64(rate)
	return math.Cos(w), math.Sin(w) / (2 * 0.7071067811865476)
}

func highPass(hz float64, rate int) biquad {
	c, alpha := passAngles(hz, rate)
	return newBiquad((1+c)/2, -(1 + c), (1+c)/2, 1+alpha, -2*c, 1-alpha)
}

func lowPass(hz float64, rate int) biquad {
	c, alpha := passAngles(hz, rate)
	return newBiquad((1-c)/2, 1-c, (1-c)/2, 1+alpha, -2*c, 1-alpha)
}

func shelfAngles(hz, db float64, rate int) (a, c, sq float64) {
	a = math.Pow(10, db/40)
	w := 2 * math.Pi * hz / float64(rate)
	alpha := math.Sin(w) / 2 * math.Sqrt((a+1/a)*(1/0.5-1)+2)
	return a, math.Cos(w), 2 * math.Sqrt(a) * alpha
}

func lowShelf(hz, db float64, rate int) biquad {
	a, c, sq := shelfAngles(hz, db, rate)
	return newBiquad(a*((a+1)-(a-1)*c+sq), 2*a*((a-1)-(a+1)*c), a*((a+1)-(a-1)*c-sq), (a+1)+(a-1)*c+sq, -2*((a-1)+(a+1)*c), (a+1)+(a-1)*c-sq)
}

func highShelf(hz, db float64, rate int) biquad {
	a, c, sq := shelfAngles(hz, db, rate)
	return newBiquad(a*((a+1)+(a-1)*c+sq), -2*a*((a-1)+(a+1)*c), a*((a+1)+(a-1)*c-sq), (a+1)-(a-1)*c+sq, 2*((a-1)-(a+1)*c), (a+1)-(a-1)*c-sq)
}

func (f biquad) process(x []float32) {
	var x1, x2, y1, y2 float64
	for i, v := range x {
		in := float64(v)
		y := f.b0*in + f.b1*x1 + f.b2*x2 - f.a1*y1 - f.a2*y2
		if y < 1e-20 && y > -1e-20 {
			y = 0
		}
		x2, x1, y2, y1 = x1, in, y1, y
		x[i] = float32(y)
	}
}

func msToSamples(ms float64, rate int) int { return int(math.RoundToEven(ms * float64(rate) / 1000)) }

func dbToGain(db float64) float64 { return math.Pow(10, db/20) }

func fxGain(x []float32, gain float64) {
	for i := range x {
		x[i] = float32(float64(x[i]) * gain)
	}
}

func fxDrive(x []float32, db float64, hard bool) {
	g := dbToGain(db)
	for i := range x {
		v := float64(x[i]) * g
		switch {
		case hard:
			v = min(max(v, -1), 1)
		case v >= 3:
			v = 1
		case v <= -3:
			v = -1
		default:
			v = v * (27 + v*v) / (27 + 9*(v*v))
		}
		x[i] = float32(v)
	}
}

func fxCompress(x []float32, rate int, threshold, ratio, attackMs, releaseMs float64) {
	r := float64(rate)
	coefRms, attack, release := math.Exp(-1/(0.010*r)), math.Exp(-1/(attackMs/1000*r)), math.Exp(-1/(releaseMs/1000*r))
	const knee = 6.0
	var square, gain float64
	for i := range x {
		v := float64(x[i])
		square = coefRms*square + (1-coefRms)*v*v
		over := 10*math.Log10(square+1e-12) - threshold
		target := 0.0
		if over >= knee/2 {
			target = -over * (1 - 1/ratio)
		} else if over > -knee/2 {
			target = -(1 - 1/ratio) * (over + knee/2) * (over + knee/2) / (2 * knee)
		}
		coef := release
		if target < gain {
			coef = attack
		}
		gain = coef*gain + (1-coef)*target
		x[i] = float32(v * math.Pow(10, gain/20))
	}
}

func fxCrush(x []float32, bits int, mix float64) {
	levels := 1<<(bits-1) - 1
	const mu = 255.0
	logMu := math.Log(1 + mu)
	steps, edges := make([]float64, levels+1), make([]float64, levels)
	for k := range steps {
		steps[k] = (math.Exp(float64(k)/float64(levels)*logMu) - 1) / mu
	}
	for k := range edges {
		edges[k] = (math.Exp((float64(k)+0.5)/float64(levels)*logMu) - 1) / mu
	}
	for i := range x {
		v := float64(x[i])
		a := math.Abs(v)
		low, high := 0, levels
		for low < high {
			if middle := (low + high) / 2; edges[middle] <= a {
				low = middle + 1
			} else {
				high = middle
			}
		}
		q := steps[low]
		if v < 0 {
			q = -q
		}
		x[i] = float32(mix*q + (1-mix)*v)
	}
}

const sineBits = 12

var fxSine = func() (table [1<<sineBits + 1]float32) {
	for i := range table {
		table[i] = float32(math.Sin(2 * math.Pi * float64(i) / (1 << sineBits)))
	}
	return
}()

func fxRing(x []float32, hz float64, rate int) {
	const shift = 32 - sineBits
	step, phase := uint32(math.RoundToEven(hz/float64(rate)*4294967296)), uint32(0)
	for i := range x {
		n := phase >> shift
		frac := float64(phase&(1<<shift-1)) / (1 << shift)
		x[i] = float32(float64(x[i]) * (float64(fxSine[n]) + float64(fxSine[n+1]-fxSine[n])*frac))
		phase += step
	}
}

func fxEcho(x []float32, rate int, delaysMs, decays []float64) []float32 {
	delays, longest := make([]int, len(delaysMs)), 0
	for t, ms := range delaysMs {
		if delays[t] = msToSamples(ms, rate); decays[t] != 0 {
			longest = max(longest, delays[t])
		}
	}
	y := make([]float32, len(x)+longest)
	for i := range y {
		v := 0.0
		if i < len(x) {
			v = float64(x[i])
		}
		for t, d := range delays {
			if j := i - d; j >= 0 && j < len(x) {
				v += decays[t] * float64(x[j])
			}
		}
		y[i] = float32(v)
	}
	return y
}

// fxFades is the envelope of a radio with poor reception: random short dips.
func fxFades(length, rate int, perSecond, depthDb float64, random *fxRandom) []float64 {
	e := make([]float64, length)
	for i := range e {
		e[i] = 1
	}
	if perSecond <= 0 {
		return e
	}
	ramp := func(start, n int, floor float64, falling bool) {
		for k := 0; k < n && start+k < length; k++ {
			shape := 0.5 * (1 + math.Cos(math.Pi*float64(k)/float64(n)))
			if !falling {
				shape = 1 - shape
			}
			e[start+k] = floor + (1-floor)*shape
		}
	}
	step, down, up := msToSamples(50, rate), msToSamples(25, rate), msToSamples(35, rate)
	threshold := uint32(min(1, perSecond*0.05) * 4294967295)
	for at := 0; at < length; {
		if random.next() >= threshold {
			at += step
			continue
		}
		hold := msToSamples(float64(40+random.below(150)), rate)
		floor := dbToGain(depthDb * (0.6 + 0.4*float64(random.below(1001))/1000))
		ramp(at, down, floor, true)
		for i := at + down; i < at+down+hold && i < length; i++ {
			e[i] = floor
		}
		ramp(at+down+hold, up, floor, false)
		at += down + hold + up + step
	}
	return e
}

// fxLevel is the RMS weighted towards the loud parts.
func fxLevel(x []float32) float64 {
	const gate, block = 1e-4, 882
	var sum, weights float64
	for start := 0; start < len(x); start += block {
		part := x[start:min(len(x), start+block)]
		ms := 0.0
		for _, v := range part {
			ms += float64(v) * float64(v)
		}
		ms /= float64(len(part))
		w := ms / (ms + gate)
		sum += w * ms
		weights += w
	}
	if weights <= 0 {
		return 0
	}
	return math.Sqrt(sum / weights)
}

func fxRms(x []float32) float64 {
	if len(x) == 0 {
		return 0
	}
	sum := 0.0
	for _, v := range x {
		sum += float64(v) * float64(v)
	}
	return math.Sqrt(sum / float64(len(x)))
}

func fxLimit(x []float32, rate int, ceiling float64) {
	look, release := msToSamples(2, rate), math.Exp(-1/(0.050*float64(rate)))
	need := make([]float64, len(x))
	for i, v := range x {
		need[i] = 1
		if a := math.Abs(float64(v)); a > ceiling {
			need[i] = ceiling / a
		}
	}
	gain := 1.0
	for i := range x {
		window := 1.0
		for _, n := range need[i:min(len(x), i+look+1)] {
			window = min(window, n)
		}
		if window < gain {
			gain = window
		} else {
			gain = release*gain + (1-release)*window
		}
		gain = min(gain, window)
		x[i] = float32(float64(x[i]) * gain)
	}
}

// ---- pitch and length ----

func toInt16(v float32) int { return int(min(max(math.RoundToEven(float64(v)*32767), -32767), 32767)) }

func at32(x []float32, i int) float64 {
	if i < 0 || i >= len(x) {
		return 0
	}
	return float64(x[i])
}

func pitchShift(x []float32, rate int, semitones float64) []float32 {
	if semitones == 0 || len(x) == 0 {
		return x
	}
	ratio := int64(math.RoundToEven(math.Pow(2, semitones/12) * 65536))
	s := fxStretch(x, rate, ratio)
	if ratio > 65536 {
		cutoff := 0.45 * float64(rate) * 65536 / float64(ratio)
		lowPass(cutoff, rate).process(s)
		lowPass(cutoff, rate).process(s)
	}
	y := make([]float32, len(x))
	for n := range y {
		pos := int64(n) * ratio
		i, t := int(pos>>16), float64(pos&0xFFFF)/65536
		y0, y1, y2, y3 := at32(s, i-1), at32(s, i), at32(s, i+1), at32(s, i+2)
		c1 := 0.5 * (y2 - y0)
		c2 := y0 - 2.5*y1 + 2*y2 - 0.5*y3
		c3 := 0.5*(y3-y0) + 1.5*(y1-y2)
		y[n] = float32(((c3*t+c2)*t+c1)*t + y1)
	}
	return y
}

// fxStretch changes the length without the pitch (WSOLA).
func fxStretch(x []float32, rate int, ratio int64) []float32 {
	frame := msToSamples(40, rate) &^ 1
	hop, tolerance := frame/2, msToSamples(12, rate)
	window := make([]float64, frame)
	for n := range window {
		window[n] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(n)/float64(frame))
	}
	q := make([]int, len(x)+frame+hop)
	for i, v := range x {
		q[i] = toInt16(v)
	}
	last := len(x) + hop
	outLength := int(int64(len(x)) * ratio >> 16)
	hopIn := int64(hop) * 65536 * 65536 / ratio
	acc, weight := make([]float64, outLength+frame), make([]float64, outLength+frame)
	previous := 0
	for k := 0; k*hop < outLength; k++ {
		start := 0
		if k > 0 {
			start = bestStart(q, previous+hop, min(int(int64(k)*hopIn>>16), last), tolerance, hop, last)
		}
		for n, w := range window {
			acc[k*hop+n] += at32(x, start+n) * w
			weight[k*hop+n] += w
		}
		previous = start
	}
	y := make([]float32, outLength)
	for i := range y {
		if weight[i] > 1e-3 {
			y[i] = float32(acc[i] / weight[i])
		}
	}
	return y
}

func bestStart(q []int, natural, nominal, tolerance, compare, last int) int {
	if natural+compare > last {
		return nominal
	}
	low, high := max(0, nominal-tolerance), min(last, nominal+tolerance)
	best, bestScore := nominal, int64(math.MaxInt64)
	search := func(from, to, stride, step int) {
		bestScore = math.MaxInt64
		for c := from; c <= to; c += stride {
			var sum int64
			for n := 0; n < compare && sum < bestScore; n += step {
				d := q[natural+n] - q[c+n]
				sum += int64(max(d, -d))
			}
			if sum < bestScore {
				bestScore, best = sum, c
			}
		}
	}
	search(low, high, 4, 4)
	search(max(low, best-4), min(high, best+4), 1, 1)
	return best
}

// ---- TD-PSOLA: pitch without moving the formants, and formants without moving the pitch ----

type pitchMark struct {
	position, period int
	voiced           bool
}

func psolaShift(x []float32, rate int, pitchSemitones, formantSemitones float64) []float32 {
	q16 := func(semitones float64) int64 { return int64(math.RoundToEven(math.Pow(2, semitones/12) * 65536)) }
	pitch, formant := q16(pitchSemitones), q16(formantSemitones)
	if pitch == 65536 && formant == 65536 || len(x) == 0 {
		return x
	}
	marks := pitchMarks(x, rate)
	if len(marks) == 0 {
		return x
	}
	n := len(x)
	y, weight, windows := make([]float64, n), make([]float64, n), map[int][]float64{}
	abs := func(v int) int { return max(v, -v) }
	for k, t := 0, marks[0].position; t < n; {
		for k+1 < len(marks) && abs(marks[k+1].position-t) <= abs(marks[k].position-t) {
			k++
		}
		m := marks[k]
		half := m.period
		window := windows[half]
		if window == nil {
			window = make([]float64, 2*half+2)
			for j := 0; j <= 2*half; j++ {
				window[j] = 0.5 - 0.5*math.Cos(math.Pi*float64(j)/float64(half))
			}
			windows[half] = window
		}
		length := int((2*int64(half)*65536 + formant/2) / formant)
		start := t - length/2
		for i := max(0, -start); i < length && start+i < n; i++ {
			pos := int64(i) * formant
			j, frac := int(pos>>16), float64(pos&0xFFFF)/65536
			w := window[j] + (window[j+1]-window[j])*frac
			p := m.position - half + j
			a, b, c, d := at32(x, p-1), at32(x, p), at32(x, p+1), at32(x, p+2)
			y[start+i] += (b + 0.5*frac*(c-a+frac*(2*a-5*b+4*c-d+frac*(3*(b-c)+d-a)))) * w
			weight[start+i] += w
		}
		step := half
		if m.voiced {
			step = int(int64(half) * 65536 / pitch)
		}
		t += max(step, 1)
	}
	// Normalised by the weight averaged over 15 ms: dividing sample by sample would boost the window tails.
	span := msToSamples(15, rate)
	prefix := make([]float64, n+1)
	for i, w := range weight {
		prefix[i+1] = prefix[i] + w
	}
	out := make([]float32, n)
	for i := range out {
		from, to := max(0, i-span/2), min(n, i+span/2+1)
		if mean := (prefix[to] - prefix[from]) / float64(to-from); mean > 0.05 {
			out[i] = float32(y[i] / mean)
		}
	}
	return out
}

// psolaGrowl turns every other pitch period down.
func psolaGrowl(x []float32, rate int, depth float64) []float32 {
	marks := pitchMarks(x, rate)
	difference := make([]float32, len(x))
	ramp, odd := msToSamples(1.5, rate), false
	for k := 0; k+1 < len(marks); k++ {
		if !marks[k].voiced || !marks[k+1].voiced {
			odd = false
			continue
		}
		if odd = !odd; !odd {
			continue
		}
		from, to := marks[k].position, marks[k+1].position
		for i := from; i < to; i++ {
			shape := 1.0
			if edge := min(i-from, to-1-i); edge < ramp {
				shape = 0.5 - 0.5*math.Cos(math.Pi*float64(edge)/float64(ramp))
			}
			difference[i] = float32(float64(x[i]) * (-depth * shape))
		}
	}
	lowPass(1500, rate).process(difference)
	for i := range difference {
		difference[i] += x[i]
	}
	return difference
}

func pitchMarks(x []float32, rate int) (marks []pitchMark) {
	n := len(x)
	q := make([]int, n)
	for i, v := range x {
		q[i] = toInt16(v)
	}
	decimation := max(1, rate/11025)
	d := make([]int, n/decimation)
	for i := range d {
		sum := 0
		for _, v := range q[i*decimation : (i+1)*decimation] {
			sum += v
		}
		d[i] = sum / decimation
	}
	hop := msToSamples(10, rate)
	periods := make([]int, (n+hop-1)/hop)
	for f := range periods {
		periods[f] = pitchPeriod(d, (f*hop+hop/2)/decimation, rate, decimation)
	}
	fixOctaves(periods)
	sign := polarity(q, periods, hop)
	for position, last := 0, -1; position < n; {
		period := periods[min(len(periods)-1, position/hop)]
		if period == 0 {
			marks = append(marks, pitchMark{position, hop, false})
			position += hop
			last = -1
			continue
		}
		best := position
		if last < 0 {
			for i := position + 1; i <= min(n-1, position+period-1); i++ {
				if sign*q[i] > sign*q[best] {
					best = i
				}
			}
		} else {
			// The next mark is where the waveform best matches the one around the last mark.
			expected, reach := last+period, period/2
			from, to := max(last+1, expected-period/4), min(n-1, expected+period/4)
			if from > to {
				break
			}
			best = from
			bestCorrelation := int64(math.MinInt64)
			for c := from; c <= to; c++ {
				var correlation int64
				for j := -reach; j <= reach; j++ {
					if a, b := last+j, c+j; a >= 0 && b < n {
						correlation += int64(q[a]>>4) * int64(q[b]>>4)
					}
				}
				if correlation > bestCorrelation {
					bestCorrelation, best = correlation, c
				}
			}
		}
		marks = append(marks, pitchMark{best, period, true})
		last = best
		position = best + period
	}
	return marks
}

func polarity(q, periods []int, hop int) int {
	up, down := 0, 0
	for f, p := range periods {
		if p != 0 {
			part := q[f*hop : min(len(q), (f+1)*hop)]
			up += slices.Max(part)
			down -= slices.Min(part)
		}
	}
	if up >= down {
		return 1
	}
	return -1
}

// fixOctaves replaces a period far from its neighbours' median by the multiple closest to it.
func fixOctaves(periods []int) {
	raw := slices.Clone(periods)
	for f, p := range raw {
		if p == 0 {
			continue
		}
		var near []int
		for _, v := range raw[max(0, f-7):min(len(raw), f+8)] {
			if v != 0 {
				near = append(near, v)
			}
		}
		if len(near) < 5 {
			continue
		}
		slices.Sort(near)
		m := near[len(near)/2]
		if 10*p <= 13*m && 10*p >= 7*m {
			continue
		}
		best := p
		for _, c := range []int{p * 2, p / 2, p * 3, p / 3} {
			if c > 0 && max(best, m)*min(c, m) > max(c, m)*min(best, m) {
				best = c
			}
		}
		periods[f] = best
	}
}

func pitchPeriod(d []int, center, rate, decimation int) int {
	minLag, maxLag := max(2, rate/(decimation*400)), rate/(decimation*60)
	window := msToSamples(30, rate) / decimation
	start := center - window/2
	if start < 0 || start+window+maxLag >= len(d) {
		return 0
	}
	energy, e0, e1 := 0, 0, 0
	for i := start; i < start+window; i++ {
		energy += max(d[i], -d[i])
		v, w := d[i]>>5, d[i+minLag]>>5
		e0 += v * v
		e1 += w * w
	}
	if energy < 300*window {
		return 0
	}
	amdf := make([]int, maxLag+1)
	lowest, periodic := math.MaxInt64, false
	for lag := minLag; lag <= maxLag; lag++ {
		sum, correlation := 0, 0
		for i := start; i < start+window; i++ {
			v := d[i] - d[i+lag]
			sum += max(v, -v)
			correlation += (d[i] >> 5) * (d[i+lag] >> 5)
		}
		amdf[lag] = sum
		lowest = min(lowest, sum)
		periodic = periodic || correlation > 0 && 4*correlation*correlation >= e0*e1
		drop, add := d[start+lag]>>5, d[start+lag+window]>>5
		e1 += add*add - drop*drop
	}
	if !periodic {
		return 0
	}
	for lag := minLag + 1; lag < maxLag; lag++ {
		if amdf[lag] <= amdf[lag-1] && amdf[lag] <= amdf[lag+1] && 10*amdf[lag] <= 11*lowest {
			return lag * decimation
		}
	}
	return 0
}
