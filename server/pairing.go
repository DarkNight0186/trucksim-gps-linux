package main

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/skip2/go-qrcode"
)

const pairingTTL = 2 * time.Minute

type pairingSession struct {
	secret  []byte
	uri     string
	png     string // base64
	expires time.Time
}

// pairing holds the one live QR code. The secret travels only inside the QR code: nothing is sent to a cloud service.
type pairing struct {
	mu      sync.Mutex
	current *pairingSession
	pcID    string
	port    int
}

func pcName() string {
	name, err := os.Hostname()
	if err != nil || name == "" {
		return "Linux PC"
	}
	return name
}

func (p *pairing) start() *pairingSession {
	secret := randomBytes(32)
	// The app expects the hash of the six-letter cloud code here. This server has no cloud code, so it is random.
	hash := sha256.Sum256(randomBytes(16))
	s := &pairingSession{secret: secret, expires: time.Now().Add(pairingTTL)}
	s.uri = fmt.Sprintf("trucksimgps://connect?v=2&pc=%s&s=%s&n=%s&p=%d&i=%s&h=%s", p.pcID, b64(secret),
		strings.ReplaceAll(url.QueryEscape(pcName()), "+", "%20"), p.port, strings.Join(connectCandidates(), ","), b64(hash[:12]))
	if png, err := qrcode.Encode(s.uri, qrcode.Medium, 600); err == nil {
		s.png = base64.StdEncoding.EncodeToString(png)
	}
	p.mu.Lock()
	p.current = s
	p.mu.Unlock()
	return s
}

func (p *pairing) live() *pairingSession {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.current != nil && time.Now().After(p.current.expires) {
		p.current = nil
	}
	return p.current
}

func (p *pairing) cancel() {
	p.mu.Lock()
	p.current = nil
	p.mu.Unlock()
}

// complete spends the live code when the proof is right.
func (p *pairing) complete(deviceID, proof, nonce string) []byte {
	s := p.live()
	if s == nil || !validProof(s.secret, deviceID, proof, nonce) {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.current != s {
		return nil
	}
	p.current = nil
	return s.secret
}

// connectCandidates lists "ip/prefix" for the addresses a phone could reach, the default route's first. VPN tunnels come
// last: a phone in the same Wi-Fi cannot use them, but one in the same VPN can.
func connectCandidates() []string {
	preferred := ""
	// Connecting a UDP socket sends nothing; it only asks the kernel which address it would use.
	if c, err := net.Dial("udp4", "192.0.2.1:9"); err == nil {
		preferred = c.LocalAddr().(*net.UDPAddr).IP.String()
		c.Close()
	}
	var first, rest, tunnels []string
	interfaces, _ := net.Interfaces()
	for _, i := range interfaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 || virtualInterface(i.Name) {
			continue
		}
		addresses, _ := i.Addrs()
		for _, a := range addresses {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil || n.IP.IsLinkLocalUnicast() {
				continue
			}
			bits, _ := n.Mask.Size()
			entry := fmt.Sprintf("%s/%d", n.IP, bits)
			if i.Flags&net.FlagPointToPoint != 0 {
				tunnels = append(tunnels, entry)
			} else if n.IP.String() == preferred {
				first = append(first, entry)
			} else {
				rest = append(rest, entry)
			}
		}
	}
	return append(append(first, rest...), tunnels...)
}

func virtualInterface(name string) bool {
	for _, p := range []string{"docker", "br-", "veth", "virbr", "vnet", "podman", "lxc", "waydroid"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}
