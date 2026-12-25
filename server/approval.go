package main

import (
	"context"
	"net"
	"net/http"
	"sort"
	"sync"
	"time"
)

// A device gets nothing until the user lets it in: by showing it a QR code, or by approving it on the control page.

const (
	maxPending   = 20
	pendingFor   = 10 * time.Minute
	refusedFor   = time.Hour
	approvalWait = 20 * time.Second
)

type pendingDevice struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address"`
	first   time.Time
	seen    time.Time
}

type approvals struct {
	mu       sync.Mutex
	pending  map[string]*pendingDevice
	approved map[string]bool // may link once; the app then gets its own key
	refused  map[string]time.Time
	changed  chan struct{} // closed and replaced on every decision
}

func newApprovals() *approvals {
	return &approvals{pending: map[string]*pendingDevice{}, approved: map[string]bool{}, refused: map[string]time.Time{}, changed: make(chan struct{})}
}

func (a *approvals) expire() {
	for id, p := range a.pending {
		if time.Since(p.seen) > pendingFor {
			delete(a.pending, id)
		}
	}
	for id, at := range a.refused {
		if time.Since(at) > refusedFor {
			delete(a.refused, id)
		}
	}
}

// ask puts the device on the control page.
func (a *approvals) ask(id string, r *http.Request, name string) {
	address, _, _ := net.SplitHostPort(r.RemoteAddr)
	name = capName(name)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.expire()
	if _, no := a.refused[id]; no || a.approved[id] {
		return
	}
	p := a.pending[id]
	if p == nil {
		if len(a.pending) >= maxPending {
			return
		}
		p = &pendingDevice{ID: id, first: time.Now()}
		a.pending[id] = p
		logf("a new device at %s asks to connect; approve or refuse it on the control page", address)
		go notify("A new device wants to connect", "Approve or refuse it on the control page.")
	}
	p.seen, p.Address = time.Now(), address
	if name != "" {
		p.Name = name
	}
}

func (a *approvals) decide(id string, yes bool) (p pendingDevice, ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	found := a.pending[id]
	if found == nil {
		return
	}
	delete(a.pending, id)
	if yes {
		a.approved[id] = true
	} else {
		a.refused[id] = time.Now()
	}
	close(a.changed)
	a.changed = make(chan struct{})
	return *found, true
}

// takeLink spends an approval for linking, waiting a moment for the user's decision.
func (a *approvals) takeLink(ctx context.Context, id string) bool {
	timeout := time.After(approvalWait)
	for {
		a.mu.Lock()
		if a.approved[id] {
			delete(a.approved, id)
			a.mu.Unlock()
			return ctx.Err() == nil
		}
		_, no := a.refused[id]
		_, waiting := a.pending[id]
		changed := a.changed
		a.mu.Unlock()
		if no || !waiting {
			return false
		}
		select {
		case <-changed:
		case <-timeout:
			return false
		case <-ctx.Done():
			return false
		}
	}
}

// forget clears earlier decisions, after a QR code or a removal.
func (a *approvals) forget(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.pending, id)
	delete(a.approved, id)
	delete(a.refused, id)
}

func (a *approvals) list() []pendingDevice {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.expire()
	out := []pendingDevice{}
	for _, p := range a.pending {
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].first.Before(out[j].first) })
	return out
}
