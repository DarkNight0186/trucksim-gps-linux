package main

import (
	"encoding/binary"
	"math"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

const (
	telemetryName = "TSGPSTelemetry"
	telemetrySize = 32 * 1024
	busJobName    = "TSGPSBusJob"
	busJobSize    = 72 * 1024
	eventsName    = "TSGPSEvents"
	eventsSize    = eventsHeader + eventsCapacity*eventEntrySize
	truckersName  = "TSGPSTruckersMP"
	truckersSize  = 48 * 1024
)

var shmDir = "/dev/shm"

// block is one shared memory file. The game side may recreate the file, so its identity is checked once a second.
type block struct {
	name string
	size int

	mu      sync.Mutex
	data    []byte
	inode   uint64
	checked time.Time
}

var (
	telemetryBlock = &block{name: telemetryName, size: telemetrySize}
	busJobBlock    = &block{name: busJobName, size: busJobSize}
	eventsBlock    = &block{name: eventsName, size: eventsSize}
	truckersBlock  = &block{name: truckersName, size: truckersSize}
)

// view returns the mapping, or nil when the block cannot be opened.
func (b *block) view() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	if time.Since(b.checked) < time.Second && b.data != nil {
		return b.data
	}
	b.checked = time.Now()
	path := shmDir + "/" + b.name
	fd, err := syscall.Open(path, syscall.O_CREAT|syscall.O_RDWR|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0600)
	if err != nil {
		logOnce("shm "+b.name, "cannot open %s: %v", path, err)
		b.data = nil
		return nil
	}
	defer syscall.Close(fd)
	var info syscall.Stat_t
	if err := syscall.Fstat(fd, &info); err != nil || info.Uid != uint32(os.Geteuid()) {
		logOnce("shm "+b.name, "%s belongs to another user; the game and this server must run as the same user", path)
		b.data = nil
		return nil
	}
	if b.data != nil && info.Ino == b.inode {
		return b.data
	}
	if info.Size < int64(b.size) {
		if err := syscall.Ftruncate(fd, int64(b.size)); err != nil {
			return nil
		}
	}
	data, err := syscall.Mmap(fd, 0, b.size, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		logOnce("shm "+b.name, "cannot map %s: %v", path, err)
		return nil
	}
	// A replaced mapping is left mapped: another goroutine may still be reading it.
	b.data, b.inode = data, info.Ino
	return data
}

func loadU32(m []byte, at int) uint32     { return atomic.LoadUint32((*uint32)(unsafe.Pointer(&m[at]))) }
func storeU32(m []byte, at int, v uint32) { atomic.StoreUint32((*uint32)(unsafe.Pointer(&m[at])), v) }

// raw reads typed values from a copied block.
type raw []byte

func (r raw) b(at int) bool     { return r[at] != 0 }
func (r raw) u32(at int) uint32 { return binary.LittleEndian.Uint32(r[at:]) }
func (r raw) i32(at int) int32  { return int32(r.u32(at)) }
func (r raw) u64(at int) uint64 { return binary.LittleEndian.Uint64(r[at:]) }
func (r raw) i64(at int) int64  { return int64(r.u64(at)) }
func (r raw) f32(at int) float32 {
	return math.Float32frombits(r.u32(at))
}
func (r raw) f64(at int) float64 { return math.Float64frombits(r.u64(at)) }

// str reads a zero-terminated string.
func (r raw) str(at, size int) string {
	b := r[at : at+size]
	for i, c := range b {
		if c == 0 {
			b = b[:i]
			break
		}
	}
	return strings.TrimSpace(strings.ToValidUTF8(string(b), "\uFFFD"))
}

func (r raw) s(at int) *string {
	v := r.str(at, 64)
	return &v
}
