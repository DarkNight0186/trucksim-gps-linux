package main

import (
	"math"
	"strconv"
	"strings"
	"time"
)

// F and D always carry a decimal point, as the original server writes them: a client in a typed
// language may read 0 and 0.0 as different types.
type F float32
type D float64

func formatFloat(v float64, bits int) []byte {
	switch {
	case math.IsNaN(v):
		return []byte(`"NaN"`)
	case math.IsInf(v, 1):
		return []byte(`"Infinity"`)
	case math.IsInf(v, -1):
		return []byte(`"-Infinity"`)
	}
	format := byte('f')
	if a := math.Abs(v); a != 0 && (a < 1e-5 || a >= 1e15) {
		format = 'E'
	}
	s := strconv.FormatFloat(v, format, -1, bits)
	if !strings.ContainsAny(s, ".E") {
		s += ".0"
	}
	return []byte(s)
}

func (f F) MarshalJSON() ([]byte, error) { return formatFloat(float64(f), 32), nil }
func (d D) MarshalJSON() ([]byte, error) { return formatFloat(float64(d), 64), nil }

// gameDate is a date counted from 0001-01-01. Dates from game minutes are UTC ("Z"); durations and defaults are not.
type gameDate struct {
	t   time.Time
	utc bool
}

var yearOne = time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC).Unix()

func (d gameDate) MarshalJSON() ([]byte, error) {
	s := d.t.UTC().Format("2006-01-02T15:04:05.999")
	if d.utc {
		s += "Z"
	}
	return []byte(`"` + s + `"`), nil
}

func minutesDate(minutes uint32) gameDate {
	return gameDate{time.Unix(yearOne+int64(minutes)*60, 0), true}
}

func signedMinutesDate(minutes int32) gameDate {
	m := int64(minutes)
	if m < 0 {
		m = -m
	}
	return gameDate{time.Unix(yearOne+m*60, 0), true}
}

func secondsDate(seconds float32) gameDate {
	if !(seconds >= 0 && seconds < 3e11) {
		seconds = 0
	}
	ms := int64(math.Round(float64(seconds) * 1000))
	return gameDate{time.Unix(yearOne+ms/1000, ms%1000*1e6), false}
}

func noDate() gameDate { return gameDate{time.Unix(yearOne, 0), false} }

// optionalDate is null for zero minutes.
func optionalDate(minutes uint32) *gameDate {
	if minutes == 0 {
		return nil
	}
	d := minutesDate(minutes)
	return &d
}

func addMinutes(t uint32, minutes int32) uint32 {
	return uint32(min(int64(math.MaxUint32), max(0, int64(t)+int64(minutes))))
}
