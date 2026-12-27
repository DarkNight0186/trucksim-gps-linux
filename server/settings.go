package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const (
	methodDirect     = "direct"
	methodManual     = "manual"
	connectedWindow  = 15 * time.Second
	removedFor       = 24 * time.Hour
	saveInterval     = time.Minute
	maxUnlinked      = 20
	maxDeviceNameLen = 64
)

type linkedDevice struct {
	DeviceID   string    `json:"deviceId"`
	DeviceKey  string    `json:"deviceKey,omitempty"` // only without a keyring
	SealedKey  string    `json:"sealedKey,omitempty"` // encrypted with the master key from the keyring
	Approved   bool      `json:"approved,omitempty"`
	Name       string    `json:"name"`
	AddedAt    time.Time `json:"addedAt"`
	LastSeenAt time.Time `json:"lastSeenAt"`
	LastMethod string    `json:"lastMethod"`
}

func (d linkedDevice) linked() bool { return d.DeviceKey != "" || d.SealedKey != "" }

func (d linkedDevice) connected() bool { return time.Since(d.LastSeenAt) < connectedWindow }

type settingsFile struct {
	PcID    string               `json:"pcId"`
	Devices []linkedDevice       `json:"linkedDevices"`
	Removed map[string]time.Time `json:"removedDevices"`
}

// deviceStore keeps the linked devices. The file holds their keys, so only its owner can read it.
type deviceStore struct {
	writing  sync.Mutex // held while the file is written; taken before mu
	mu       sync.Mutex
	path     string
	master   []byte // nil without a keyring
	file     settingsFile
	dirty    bool
	lastSave time.Time
	revoked  func(id string) // called after a device is removed or unlinks itself
}

func configDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = filepath.Join(os.Getenv("HOME"), ".config")
	}
	return filepath.Join(dir, "trucksim-gps-linux")
}

func loadDevices(path string) (*deviceStore, error) {
	s := &deviceStore{path: path}
	if data, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(data, &s.file) != nil {
			s.file = settingsFile{}
			os.Rename(path, path+".broken")
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if s.file.Removed == nil {
		s.file.Removed = map[string]time.Time{}
	}
	if !isHexID(s.file.PcID, 32) {
		s.file.PcID = randomHexID()
	}
	for id, until := range s.file.Removed {
		if time.Now().After(until) {
			delete(s.file.Removed, id)
		}
	}
	s.dirty = true
	return s, s.save()
}

// writeFile replaces a file in one step: a crash or power cut leaves the old or the new content, never half of it.
func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

// save writes the file when something changed. Call it without holding mu, so that a slow disk does not hold up the app.
func (s *deviceStore) save() error {
	s.writing.Lock()
	defer s.writing.Unlock()
	s.mu.Lock()
	if !s.dirty {
		s.mu.Unlock()
		return nil
	}
	s.dirty, s.lastSave = false, time.Now()
	data, _ := json.MarshalIndent(s.file, "", "  ")
	s.mu.Unlock()
	if err := writeFile(s.path, data); err != nil {
		s.mu.Lock()
		s.dirty = true
		s.mu.Unlock()
		return err
	}
	return nil
}

func (s *deviceStore) saveLogged() {
	if err := s.save(); err != nil {
		logOnce("settings", "cannot save %s: %v", s.path, err)
	}
}

func (s *deviceStore) find(id string) *linkedDevice {
	for i := range s.file.Devices {
		if s.file.Devices[i].DeviceID == id {
			return &s.file.Devices[i]
		}
	}
	return nil
}

func (s *deviceStore) key(id string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.find(id)
	if d == nil || !d.linked() {
		return nil
	}
	var key []byte
	var err error
	if d.SealedKey != "" {
		if s.master == nil {
			return nil
		}
		key, err = openFor(s.master, d.SealedKey, []byte(d.DeviceID))
	} else {
		key, err = unb64(d.DeviceKey)
	}
	if err != nil || len(key) != 32 {
		return nil
	}
	return key
}

func (s *deviceStore) setKey(d *linkedDevice, key []byte) {
	d.DeviceKey, d.SealedKey = b64(key), ""
	if s.master != nil {
		if sealed, err := sealFor(s.master, key, []byte(d.DeviceID)); err == nil {
			d.DeviceKey, d.SealedKey = "", sealed
		}
	}
}

// protect encrypts the keys that are stored so far, and all later ones, with the master key.
func (s *deviceStore) protect(master []byte) {
	defer s.saveLogged()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.master = master
	for i := range s.file.Devices {
		d := &s.file.Devices[i]
		if key, err := unb64(d.DeviceKey); d.DeviceKey != "" && err == nil {
			s.setKey(d, key)
			s.dirty = true
		}
	}
}

// approve lets a device read game data before it has a key.
func (s *deviceStore) approve(id, name string) {
	defer s.saveLogged()
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.file.Removed, id)
	s.upsert(id, name, methodManual).Approved = true
	s.dirty = true
}

func (s *deviceStore) hasKeyring() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.master != nil
}

func (s *deviceStore) allowed(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.find(id)
	return d != nil && (d.Approved || d.linked())
}

func (s *deviceStore) link(id, name string) []byte {
	key := randomBytes(32)
	defer s.saveLogged()
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.file.Removed, id)
	d := s.upsert(id, name, methodDirect)
	d.Approved = true
	s.setKey(d, key)
	s.dirty = true
	return key
}

func (s *deviceStore) touch(id, name, method string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	name = capName(name)
	d := s.find(id)
	changed := d == nil || d.LastMethod != method || name != "" && d.Name != name
	s.upsert(id, name, method)
	s.dirty = true
	if changed || time.Since(s.lastSave) > saveInterval {
		s.lastSave = time.Now()
		go s.saveLogged()
	}
}

func (s *deviceStore) upsert(id, name, method string) *linkedDevice {
	now := time.Now().UTC()
	d := s.find(id)
	if d == nil {
		s.dropStaleUnlinked()
		s.file.Devices = append(s.file.Devices, linkedDevice{DeviceID: id, AddedAt: now})
		d = &s.file.Devices[len(s.file.Devices)-1]
	}
	if name != "" {
		d.Name = capName(name)
	}
	d.LastSeenAt, d.LastMethod = now, method
	return d
}

func (s *deviceStore) dropStaleUnlinked() {
	for {
		count, oldest := 0, -1
		for i, d := range s.file.Devices {
			if d.linked() {
				continue
			}
			count++
			if oldest < 0 || d.LastSeenAt.Before(s.file.Devices[oldest].LastSeenAt) {
				oldest = i
			}
		}
		if count < maxUnlinked {
			return
		}
		s.file.Devices = append(s.file.Devices[:oldest], s.file.Devices[oldest+1:]...)
	}
}

func capName(name string) string {
	if r := []rune(name); len(r) > maxDeviceNameLen {
		return string(r[:maxDeviceNameLen])
	}
	return name
}

func (s *deviceStore) drop(id string) bool {
	for i, d := range s.file.Devices {
		if d.DeviceID == id {
			s.file.Devices = append(s.file.Devices[:i], s.file.Devices[i+1:]...)
			return true
		}
	}
	return false
}

// remove is the user's own removal: the device is refused until it pairs again.
func (s *deviceStore) remove(id string) {
	defer s.notifyRevoked(id)
	defer s.saveLogged()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.drop(id) {
		s.file.Removed[id] = time.Now().UTC().Add(removedFor)
		s.dirty = true
	}
}

func (s *deviceStore) notifyRevoked(id string) {
	if s.revoked != nil {
		s.revoked(id)
	}
}

func (s *deviceStore) isRemoved(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	until, ok := s.file.Removed[id]
	if ok && time.Now().After(until) {
		delete(s.file.Removed, id)
		s.dirty = true
		return false
	}
	return ok
}

func (s *deviceStore) clearRemoved(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.file.Removed[id]; ok {
		delete(s.file.Removed, id)
		s.dirty = true
	}
}

func (s *deviceStore) unlink(id, proof, nonce string) bool {
	key := s.key(id)
	if key == nil || !validProof(key, id, proof, nonce) {
		return false
	}
	defer s.notifyRevoked(id)
	defer s.saveLogged()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drop(id)
	s.dirty = true
	return true
}

func (s *deviceStore) list() []linkedDevice {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]linkedDevice{}, s.file.Devices...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.connected() != b.connected() {
			return a.connected()
		}
		if a.connected() {
			return a.AddedAt.Before(b.AddedAt)
		}
		return a.LastSeenAt.After(b.LastSeenAt)
	})
	return out
}
