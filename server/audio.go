package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"sync"
	"time"

	"github.com/jfreymuth/pulse"
	"github.com/jfreymuth/pulse/proto"
)

const soundWait = 5 * time.Second

// voiceAudio plays one prompt and one effect sound at a time. A new one replaces the old one of its kind.
type voiceAudio struct {
	mu             sync.Mutex
	prompt, effect *sound
}

type sound struct {
	id   string
	rate int
	mu   sync.Mutex
	pcm  []int16
	pos  int
	fade int // samples of the fade-out, 0 while playing normally
	left int
	stop chan struct{}
	once sync.Once

	ended   chan struct{} // closed when everything was read
	endOnce sync.Once
}

func (s *sound) close() { s.once.Do(func() { close(s.stop) }) }

func (s *sound) finish() int {
	s.endOnce.Do(func() { close(s.ended) })
	return 0
}

// read fills the buffer and reports how much it wrote; 0 at the end.
func (s *sound) read(out []int16) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	// A sound server may drop what is still buffered when the data ends, so a short silence follows the voice.
	total := len(s.pcm) + s.rate/5
	if s.fade > 0 && s.left == 0 || s.pos >= total {
		return s.finish()
	}
	n := min(len(out), total-s.pos)
	clear(out[:n])
	copy(out[:n], s.pcm[min(s.pos, len(s.pcm)):])
	s.pos += n
	if s.fade > 0 {
		for i := range out[:n] {
			out[i] = int16(math.Round(float64(out[i]) * float64(s.left) / float64(s.fade)))
			s.left = max(0, s.left-1)
		}
	}
	return n
}

func (a *voiceAudio) play(slot **sound, id string, pcm []int16, rate int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := &sound{id: id, rate: rate, pcm: pcm, stop: make(chan struct{}), ended: make(chan struct{})}
	if *slot != nil {
		(*slot).close()
	}
	*slot = nil
	err := s.playPulse()
	if err != nil {
		if s.playALSA() != nil {
			return fmt.Errorf("no sound server: %w", err)
		}
	}
	*slot = s
	return nil
}

func (a *voiceAudio) stopPrompt(id *string, fadeMs int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.prompt
	if s == nil || id != nil && *id != s.id {
		return
	}
	a.prompt = nil
	if fadeMs <= 0 {
		s.close()
		return
	}
	s.mu.Lock()
	s.fade = max(1, fadeMs*s.rate/1000)
	s.left = s.fade
	s.mu.Unlock()
	time.AfterFunc(time.Duration(fadeMs+200)*time.Millisecond, s.close)
}

// playPulse speaks to PipeWire or PulseAudio over the socket that both offer.
func (s *sound) playPulse() error {
	type connection struct {
		c      *pulse.Client
		stream *pulse.PlaybackStream
		err    error
	}
	// A sound server that hangs must not hold up every later prompt too.
	connected, late := make(chan connection), make(chan struct{})
	go func() {
		c, stream, err := s.connect()
		select {
		case connected <- connection{c, stream, err}:
		case <-late:
			if err == nil {
				c.Close()
			}
		}
	}()
	var n connection
	select {
	case n = <-connected:
	case <-time.After(soundWait):
		close(late)
		return errors.New("the sound server does not answer")
	}
	if n.err != nil {
		return n.err
	}
	go func() {
		defer n.c.Close()
		go n.stream.Start() // blocks until the speaker is awake
		select {
		case <-s.ended:
			// The last samples are still in the buffers.
			select {
			case <-time.After(400 * time.Millisecond):
			case <-s.stop:
			}
		case <-s.stop:
		case <-time.After(s.length() + 10*time.Second):
		}
	}()
	return nil
}

func (s *sound) connect() (*pulse.Client, *pulse.PlaybackStream, error) {
	c, err := pulse.NewClient(pulse.ClientApplicationName(appName))
	if err != nil {
		return nil, nil, err
	}
	reader := pulse.Int16Reader(func(out []int16) (int, error) {
		if n := s.read(out); n > 0 {
			return n, nil
		}
		return 0, pulse.EndOfData
	})
	stream, err := c.NewPlayback(reader, pulse.PlaybackMono, pulse.PlaybackSampleRate(s.rate), pulse.PlaybackLatency(0.1),
		pulse.PlaybackMediaName("Voice"), pulse.PlaybackRawOption(func(o *proto.CreatePlaybackStream) {
			o.Properties["media.role"] = proto.PropListString("a11y")
		}))
	if err != nil {
		c.Close()
		return nil, nil, err
	}
	return c, stream, nil
}

func (s *sound) length() time.Duration {
	return time.Duration(len(s.pcm)) * time.Second / time.Duration(s.rate)
}

// playALSA is for systems without a sound server.
func (s *sound) playALSA() error {
	cmd := exec.Command("aplay", "-q", "-t", "raw", "-f", "S16_LE", "-c", "1", "-r", itoa(s.rate), "--buffer-time=100000")
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan struct{})
	go func() {
		buffer := make([]int16, s.rate/50)
		for n := s.read(buffer); n > 0; n = s.read(buffer) {
			if binary.Write(in, binary.LittleEndian, buffer[:n]) != nil {
				break
			}
		}
		in.Close()
		cmd.Wait()
		close(exited)
	}()
	go func() {
		select {
		case <-s.stop:
			cmd.Process.Kill()
		case <-exited:
		}
	}()
	return nil
}

// testSound is two soft notes, for the button on the control page.
func testSound() ([]int16, int) {
	const rate = 44100
	pcm := make([]int16, rate*7/10)
	for i := range pcm {
		t := float64(i) / rate
		hz, start := 660.0, 0.0
		if t >= 0.25 {
			hz, start = 880, 0.25
		}
		pcm[i] = int16(9000 * math.Sin(2*math.Pi*hz*t) * math.Exp(-6*(t-start)) * min(1, (t-start)*200))
	}
	return pcm, rate
}
