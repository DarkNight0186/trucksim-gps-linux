package main

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"testing"
)

func unpackPCM(t *testing.T, text string) []int16 {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(text)
	if err == nil {
		b, err = io.ReadAll(flate.NewReader(bytes.NewReader(b)))
	}
	if err != nil {
		t.Fatal(err)
	}
	pcm := make([]int16, len(b)/2)
	binary.Read(bytes.NewReader(b), binary.LittleEndian, pcm)
	return pcm
}

func pcmFloats(pcm []int16) []float32 {
	out := make([]float32, len(pcm))
	for i, v := range pcm {
		out[i] = max(-1, float32(v)/32767)
	}
	return out
}

func maxError(want, got []int16) int {
	if len(want) != len(got) {
		return 1 << 30
	}
	worst := 0
	for i := range want {
		d := int(want[i]) - int(got[i])
		worst = max(worst, d, -d)
	}
	return worst
}

// The recordings come from the original project: every effect at its default, lowest and highest settings.
func TestVoiceAgainstOriginal(t *testing.T) {
	var v struct {
		SampleRate int
		Voice      string
		Sounds     map[string]string
		Rates      map[string]struct {
			Voice  string
			Sounds map[string]string
		}
		Jobs []struct {
			Name, Effect, Pcm16    string
			Values                 map[string]int
			Seed                   uint32
			PreRollSamples, Length int
			SampleRate             int
		}
		Mp3 struct {
			Pcm16                                 string
			SampleRate, SkipSamples, ValidSamples int
		}
	}
	b, err := os.ReadFile("testdata/voice_fx_vectors.json")
	if err == nil {
		err = json.Unmarshal(b, &v)
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range v.Jobs {
		rate, voice, sounds := v.SampleRate, v.Voice, v.Sounds
		if j.SampleRate != 0 && j.SampleRate != rate {
			rate = j.SampleRate
			voice, sounds = v.Rates[itoa(rate)].Voice, v.Rates[itoa(rate)].Sounds
		}
		decoded := map[string][]float32{}
		for id, s := range sounds {
			decoded[id] = pcmFloats(unpackPCM(t, s))
		}
		out, start, err := fxSettings{j.Effect, j.Values}.render(pcmFloats(unpackPCM(t, voice)), rate, j.Seed, decoded)
		if err != nil {
			t.Errorf("%s: %v", j.Name, err)
			continue
		}
		worst := maxError(unpackPCM(t, j.Pcm16), toPCM(out, 0, rate, 1))
		if len(out) != j.Length || start != j.PreRollSamples || worst > 1 {
			t.Errorf("%s: %d samples (want %d), starts at %d (want %d), error %d", j.Name, len(out), j.Length, start, j.PreRollSamples, worst)
		}
	}
	file, _ := os.ReadFile("testdata/voice_tone.mp3")
	tone := &voiceClip{codec: codecMP3, rate: v.Mp3.SampleRate, skip: v.Mp3.SkipSamples, valid: v.Mp3.ValidSamples, payload: file}
	samples, err := tone.decode()
	if err != nil {
		t.Fatal(err)
	}
	worst := maxError(unpackPCM(t, v.Mp3.Pcm16), toPCM(samples, 0, tone.rate, 1))
	t.Logf("%d effect jobs, MP3 error %d", len(v.Jobs), worst)
	if worst > 1 {
		t.Errorf("MP3 decoding differs by %d", worst)
	}
}
