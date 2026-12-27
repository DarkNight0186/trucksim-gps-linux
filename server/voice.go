package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hajimehoshi/go-mp3"
)

// Voice prompts on this PC. The app uploads its clips, encrypted with a key only it stores, and then asks for them by id.

const (
	voiceInfo     = "tsgps-voice-v1"
	maxVoiceCache = 64 << 20 // per device
	codecMP3      = 1
	codecPCM      = 2
)

type voiceClip struct {
	id          string
	codec       byte
	rate        int
	skip, valid int
	payload     []byte
}

// openClip decrypts nonce(12) || AES-256-GCM("TSGC", version, codec, rate, skip, valid, id length, id, payload).
func openClip(key, blob []byte) (*voiceClip, error) {
	a, err := gcm(key)
	if err != nil {
		return nil, err
	}
	if len(blob) < a.NonceSize()+a.Overhead() {
		return nil, errors.New("clip blob too short")
	}
	p, err := a.Open(nil, blob[:a.NonceSize()], blob[a.NonceSize():], nil)
	if err != nil {
		return nil, err
	}
	if len(p) < 19 || string(p[:4]) != "TSGC" || p[4] != 1 || len(p) < 19+int(p[18]) {
		return nil, errors.New("not a voice clip")
	}
	u := func(at int) int { return int(binary.LittleEndian.Uint32(p[at:])) }
	end := 19 + int(p[18])
	c := &voiceClip{id: string(p[19:end]), codec: p[5], rate: u(6), skip: u(10), valid: u(14), payload: p[end:]}
	const tenMinutes = 192000 * 600
	switch {
	case c.codec != codecMP3 && c.codec != codecPCM:
		return nil, fmt.Errorf("unknown voice codec %d", c.codec)
	case c.rate <= 0 || c.rate > 192000 || c.valid <= 0 || c.valid > tenMinutes || c.skip > tenMinutes:
		return nil, errors.New("voice clip has no usable audio")
	case c.codec == codecPCM && len(c.payload) < 2*c.valid:
		return nil, errors.New("voice clip is shorter than its sample count")
	}
	return c, nil
}

func (c *voiceClip) decode() (samples []float32, err error) {
	defer func() {
		if e := recover(); e != nil { // the MP3 library does not check everything
			samples, err = nil, fmt.Errorf("damaged MP3: %v", e)
		}
	}()
	out := make([]float32, c.valid)
	pcm, stride := c.payload, 2
	if c.codec == codecMP3 {
		d, err := mp3.NewDecoder(bytes.NewReader(c.payload))
		if err != nil {
			return nil, err
		}
		// The decoder always gives 16-bit stereo; a mono clip has the same value on both sides.
		pcm, stride = make([]byte, 4*(c.skip+c.valid)), 4
		if n, err := io.ReadFull(d, pcm); err != nil {
			return nil, fmt.Errorf("MP3 frames ended %d samples short", c.skip+c.valid-n/4)
		}
		pcm = pcm[4*c.skip:]
	}
	for i := range out {
		out[i] = max(-1, float32(int16(binary.LittleEndian.Uint16(pcm[i*stride:])))/32767)
	}
	return out, nil
}

func pauseSamples(ms, rate int) int { return min(max(ms, 0), 60000) * rate / 1000 }

func joinClips(clips []*voiceClip, then *voiceClip, pauseMs int) ([]float32, int, error) {
	rate := clips[0].rate
	var out []float32
	add := func(c *voiceClip) error {
		if c.rate != rate {
			return errors.New("clips of one prompt differ in sample rate")
		}
		s, err := c.decode()
		out = append(out, s...)
		return err
	}
	for _, c := range clips {
		if err := add(c); err != nil {
			return nil, 0, err
		}
	}
	if then != nil {
		out = append(out, make([]float32, pauseSamples(pauseMs, rate))...)
		if err := add(then); err != nil {
			return nil, 0, err
		}
	}
	return out, rate, nil
}

func toPCM(samples []float32, leadInMs, rate int, gain float32) []int16 {
	lead := pauseSamples(leadInMs, rate)
	pcm := make([]int16, lead+len(samples))
	gain = min(max(gain, 0), 2)
	for i, s := range samples {
		pcm[lead+i] = int16(math.RoundToEven(float64(min(max(s*gain, -1), 1) * math.MaxInt16)))
	}
	return pcm
}

// ---- clip cache ----

type voiceCache struct {
	mu    sync.Mutex
	root  string
	limit int64
	keys  map[string][]byte // never written to disk
}

func (c *voiceCache) key(device string) []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.keys[device]
}

func (c *voiceCache) dir(device string) string { return filepath.Join(c.root, device) }

func (c *voiceCache) path(device, id string) string { return filepath.Join(c.dir(device), id+".clip") }

// hello starts a session and lists the clips that are here already. A new key makes the old clips useless.
func (c *voiceCache) hello(device string, key []byte) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	dir := c.dir(device)
	keyID := fmt.Sprintf("%x", hmacSHA256(key, []byte("tsgps-voice-cache-id"))[:16])
	if old, err := os.ReadFile(filepath.Join(dir, "key.id")); err != nil || string(old) != keyID {
		os.RemoveAll(dir)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "key.id"), []byte(keyID), 0600); err != nil {
		return nil, err
	}
	c.keys[device] = key
	ids := []string{}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if id, ok := strings.CutSuffix(e.Name(), ".clip"); ok && isHexID(id, 32) {
			ids = append(ids, id)
		} else if strings.HasSuffix(e.Name(), ".tmp") { // from an upload that was cut off
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	return ids, nil
}

func (c *voiceCache) store(device, id string, blob []byte) error {
	clip, err := openClip(c.key(device), blob)
	if err != nil {
		return err
	}
	if clip.id != id {
		return errors.New("clip id mismatch")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	path := c.path(device, id)
	if err := os.WriteFile(path+".tmp", blob, 0600); err != nil {
		return err
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		return err
	}
	return nil
}

// trim drops the clips that were not used for longest.
func (c *voiceCache) trim(device string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entries, _ := os.ReadDir(c.dir(device))
	var files []os.FileInfo
	total := int64(0)
	for _, e := range entries {
		if i, err := e.Info(); err == nil && strings.HasSuffix(e.Name(), ".clip") {
			files = append(files, i)
			total += i.Size()
		}
	}
	slices.SortFunc(files, func(a, b os.FileInfo) int { return a.ModTime().Compare(b.ModTime()) })
	for _, f := range files {
		if total <= c.limit {
			return
		}
		if os.Remove(filepath.Join(c.dir(device), f.Name())) == nil {
			total -= f.Size()
		}
	}
}

func (c *voiceCache) load(device, id string) *voiceClip {
	path := c.path(device, id)
	blob, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	clip, err := openClip(c.key(device), blob)
	if err != nil || clip.id != id {
		os.Remove(path)
		return nil
	}
	os.Chtimes(path, time.Time{}, time.Now())
	return clip
}

func (c *voiceCache) forget(device string) {
	if !isHexID(device, 32) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.keys, device)
	os.RemoveAll(c.dir(device))
}

// ---- requests ----

type voiceServer struct {
	devices *deviceStore
	cache   *voiceCache
	audio   *voiceAudio

	mu        sync.Mutex
	cancelled map[string]time.Time
}

func newVoiceServer(devices *deviceStore) *voiceServer {
	root, err := os.UserCacheDir()
	if err != nil {
		root = os.TempDir()
	}
	v := &voiceServer{devices: devices, audio: &voiceAudio{}, cancelled: map[string]time.Time{},
		cache: &voiceCache{root: filepath.Join(root, "trucksim-gps-linux/voice"), limit: maxVoiceCache, keys: map[string][]byte{}}}
	devices.revoked = v.cache.forget
	return v
}

type voiceFx struct {
	ID     string            `json:"id"`
	Values map[string]int    `json:"values"`
	Seed   *uint32           `json:"seed"`
	Sounds map[string]string `json:"sounds"`
}

func (f *voiceFx) valid() bool {
	if effects[f.ID] == nil || f.Seed == nil {
		return false
	}
	for _, s := range (fxSettings{f.ID, f.Values}).sounds() {
		if !isHexID(f.Sounds[s], 32) {
			return false
		}
	}
	return true
}

func (v *voiceServer) handle(action, device string, body []byte) (reply, bool) {
	invalid := errorReply(400, "invalid_request")
	parse := func(into any) bool { return len(body) > 0 && json.Unmarshal(body, into) == nil }
	if action == "hello" {
		return v.hello(device, body), true
	}
	if !slices.Contains([]string{"play", "effect", "clips", "stop"}, action) {
		return reply{}, false
	}
	if device == "" || v.cache.key(device) == nil {
		return errorReply(401, "hello_required"), true
	}
	switch action {
	case "effect":
		q := struct {
			ID   string
			Gain float32
		}{Gain: 1}
		if !parse(&q) || !isHexID(q.ID, 32) {
			return invalid, true
		}
		clips, missing := v.resolve(device, []string{q.ID})
		if missing != nil {
			return *missing, true
		}
		samples, rate, err := joinClips([]*voiceClip{clips[q.ID]}, nil, 0)
		pcm := toPCM(samples, 0, rate, q.Gain)
		if err == nil {
			err = v.audio.play(&v.audio.effect, "", pcm, rate)
		}
		if err != nil {
			logOnce("voice", "voice effect failed: %v", err)
			return errorReply(503, "audio"), true
		}
		return jsonReply(200, map[string]int{"durationMs": len(pcm) * 1000 / rate}), true
	case "clips":
		var q struct{ Clips []*struct{ ID, Blob string } }
		if !parse(&q) || len(q.Clips) == 0 || len(q.Clips) > 256 || slices.Contains(q.Clips, nil) {
			return invalid, true
		}
		stored, rejected := []string{}, []string{}
		for _, c := range q.Clips {
			blob, err := unb64(c.Blob)
			if err == nil && !isHexID(c.ID, 32) {
				err = errors.New("not a clip id")
			}
			if err == nil {
				err = v.cache.store(device, c.ID, blob)
			}
			if err != nil {
				logOnce("voice clip", "voice clip rejected: %v", err)
				rejected = append(rejected, c.ID)
			} else {
				stored = append(stored, c.ID)
			}
		}
		v.cache.trim(device)
		return jsonReply(200, map[string][]string{"stored": stored, "rejected": rejected}), true
	case "stop":
		var q struct {
			ReqID  *string
			FadeMs int
		}
		parse(&q)
		if q.ReqID != nil && len(*q.ReqID) > 64 {
			return invalid, true
		}
		v.mu.Lock()
		defer v.mu.Unlock()
		for id, at := range v.cancelled {
			if time.Since(at) > 30*time.Second {
				delete(v.cancelled, id)
			}
		}
		if q.ReqID != nil {
			v.cancelled[*q.ReqID] = time.Now()
		}
		v.audio.stopPrompt(q.ReqID, min(max(q.FadeMs, 0), 2000))
		return jsonReply(200, struct{}{}), true
	}
	return v.play(device, body), true
}

func (v *voiceServer) hello(device string, body []byte) reply {
	var q struct{ PcID, Env string }
	if json.Unmarshal(body, &q) != nil {
		return errorReply(400, "invalid_request")
	}
	refused := errorReply(403, "not_linked")
	key := v.devices.key(device)
	if key == nil || q.PcID != v.devices.file.PcID {
		return refused
	}
	// HKDF-SHA256 with an empty salt; one block is enough for 32 bytes.
	helloKey := hmacSHA256(hmacSHA256(nil, key), []byte(voiceInfo), []byte{1})
	plain, err := openEnvelope(helloKey, q.Env)
	if err != nil {
		return refused
	}
	var payload struct{ CacheKey string }
	json.Unmarshal(plain, &payload)
	cacheKey, err := unb64(payload.CacheKey)
	if err != nil || len(cacheKey) != 32 {
		return refused
	}
	ids, err := v.cache.hello(device, cacheKey)
	if err != nil {
		logOnce("voice", "cannot use the voice cache: %v", err)
		return errorReply(503, "audio")
	}
	logf("the app connected its voice (%d clips stored here)", len(ids))
	return jsonReply(200, map[string]any{"v": 1, "ids": ids})
}

func (v *voiceServer) resolve(device string, ids []string) (map[string]*voiceClip, *reply) {
	clips, missing := map[string]*voiceClip{}, []string{}
	for _, id := range ids {
		if _, done := clips[id]; done {
			continue
		}
		if clips[id] = v.cache.load(device, id); clips[id] == nil {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		return nil, ptr(jsonReply(409, map[string]any{"error": "missing", "ids": missing}))
	}
	return clips, nil
}

func (v *voiceServer) isCancelled(id string) bool {
	_, ok := v.cancelled[id]
	return ok && id != ""
}

func (v *voiceServer) play(device string, body []byte) reply {
	started := time.Now()
	q := struct {
		ReqID                 string
		IDs                   []string
		ThenID                *string
		LeadInMs, ThenPauseMs int
		Gain                  float32
		Fx                    *voiceFx
	}{Gain: 1}
	if json.Unmarshal(body, &q) != nil || len(q.IDs) == 0 || len(q.IDs) > 8 || len(q.ReqID) > 64 || q.Fx != nil && !q.Fx.valid() {
		return errorReply(400, "invalid_request")
	}
	needed := slices.Clone(q.IDs)
	if q.ThenID != nil {
		needed = append(needed, *q.ThenID)
	}
	var fx fxSettings
	if q.Fx != nil {
		fx = fxSettings{q.Fx.ID, q.Fx.Values}
		for _, s := range fx.sounds() {
			needed = append(needed, q.Fx.Sounds[s])
		}
	}
	for _, id := range needed {
		if !isHexID(id, 32) {
			return errorReply(400, "invalid_request")
		}
	}
	v.mu.Lock()
	gone := v.isCancelled(q.ReqID)
	v.mu.Unlock()
	if gone {
		return errorReply(410, "cancelled")
	}
	clips, missing := v.resolve(device, needed)
	if missing != nil {
		return *missing
	}
	pcm, rate, err := func() ([]int16, int, error) {
		main := make([]*voiceClip, len(q.IDs))
		for i, id := range q.IDs {
			main[i] = clips[id]
		}
		var then *voiceClip
		if q.ThenID != nil {
			then = clips[*q.ThenID]
		}
		samples, rate, err := joinClips(main, then, q.ThenPauseMs)
		if err != nil {
			return nil, 0, err
		}
		if q.Fx != nil {
			sounds := map[string][]float32{}
			for _, s := range fx.sounds() {
				clip := clips[q.Fx.Sounds[s]]
				if clip.rate != rate {
					return nil, 0, errors.New("effect sound " + s + " is not at the voice's sample rate")
				}
				if sounds[s], err = clip.decode(); err != nil {
					return nil, 0, err
				}
			}
			if samples, _, err = fx.render(samples, rate, *q.Fx.Seed, sounds); err != nil {
				return nil, 0, err
			}
		}
		return toPCM(samples, q.LeadInMs, rate, q.Gain), rate, nil
	}()
	if err == nil {
		v.mu.Lock()
		defer v.mu.Unlock()
		if v.isCancelled(q.ReqID) {
			return errorReply(410, "cancelled")
		}
		err = v.audio.play(&v.audio.prompt, q.ReqID, pcm, rate)
	}
	if err != nil {
		logOnce("voice", "voice prompt failed: %v", err)
		return errorReply(503, "audio")
	}
	return jsonReply(200, map[string]int{"durationMs": len(pcm) * 1000 / rate, "startMs": int(time.Since(started).Milliseconds())})
}
