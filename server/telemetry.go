package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	protocolVersion = 8
	// The Windows release this port matches. The app may compare it to decide which features to use.
	compatVersion = "2.1.1"

	quickSaveAt          = 30720
	quickSaveRevision    = 14
	infotainmentAt       = 30736
	infotainmentRecipeAt = infotainmentAt + 64
	infotainmentRecipe   = 1024
	infotainmentRevision = 17

	eventsHeader     = 32
	eventsCapacity   = 512
	eventsAttributes = 24
	eventEntrySize   = 72 + eventsAttributes*(64+48)
	eventsVersion    = 2

	truckersHeader = 56
	truckersPlayer = 180
	truckersMax    = 256
)

var (
	jobMarkets   = []string{"NoValue", "cargo_market", "quick_job", "freight_market", "external_contracts", "external_market"}
	offences     = []string{"NoValue", "Crash", "Avoid_sleeping", "Wrong_way", "Speeding_camera", "No_lights", "Red_signal", "Avoid_weighting", "Speeding", "Illegal_trailer", "Avoid_Inspection", "Illegal_Border_Crossing", "Hard_Shoulder_Violation", "Damaged_Vehicle_Usage", "Generic"}
	shifterTypes = []string{"unknown", "arcade", "automatic", "manual", "hshifter"}
)

type vectorV1 struct {
	X F `json:"x"`
	Y F `json:"y"`
	Z F `json:"z"`
}

type placementV1 struct {
	X       F `json:"x"`
	Y       F `json:"y"`
	Z       F `json:"z"`
	Heading F `json:"heading"`
	Pitch   F `json:"pitch"`
	Roll    F `json:"roll"`
}

type gameV1 struct {
	Connected              bool      `json:"connected"`
	GameName               *string   `json:"gameName"`
	Time                   gameDate  `json:"time"`
	Paused                 bool      `json:"paused"`
	Version                *string   `json:"version"`
	GameProductVersion     *string   `json:"gameProductVersion"`
	TelemetryPluginVersion *string   `json:"telemetryPluginVersion"`
	TimeScale              F         `json:"timeScale"`
	NextRestStopTime       gameDate  `json:"nextRestStopTime"`
	MandatoryBreakTime     *gameDate `json:"mandatoryBreakTime"`
	MultiplayerTimeOffset  int64     `json:"multiplayerTimeOffset"`
}

type busJobV1 struct {
	ID                  string         `json:"id"`
	Count               uint32         `json:"count"`
	AverageSatisfaction *F             `json:"averageSatisfaction"`
	Attributes          []busJobAttrV1 `json:"attributes"`
}

type busJobAttrV1 struct {
	Index uint32 `json:"index"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

type truckersMpV1 struct {
	AgeMs     int64  `json:"ageMs"`
	Connected bool   `json:"connected"`
	Faulted   bool   `json:"faulted"`
	ServerID  uint64 `json:"serverId"`
	AccountID uint64 `json:"accountId"`
	CompanyID uint64 `json:"companyId"`
}

type quickSaveV1 struct {
	Counter      uint32 `json:"counter"`
	PressRequest uint32 `json:"pressRequest"`
	PressAck     uint32 `json:"pressAck"`
	PressCount   uint32 `json:"pressCount"`
	InputActive  bool   `json:"inputActive"`
}

type saveV1 struct {
	Now        int64         `json:"now"`
	Profile    *string       `json:"profile"`
	QuickSave  *quickSaveV1  `json:"quickSave"`
	Read       *saveReadV1   `json:"read"`
	FailedRead *saveFailedV1 `json:"failedRead"`
}

type eventsV1 struct {
	Session int64     `json:"session"`
	Now     int64     `json:"now"`
	Entries []eventV1 `json:"entries"`
}

type eventV1 struct {
	Seq        uint32            `json:"seq"`
	Kind       string            `json:"kind"`
	Utc        int64             `json:"utc"`
	GameTime   uint32            `json:"gameTime"`
	X          D                 `json:"x"`
	Z          D                 `json:"z"`
	Attributes map[string]string `json:"attributes"`
}

type infotainmentV1 struct {
	Status           uint32 `json:"status"`
	StatusSerial     uint32 `json:"statusSerial"`
	Page             uint32 `json:"page"`
	Pages            uint32 `json:"pages"`
	TruckConfigCount uint32 `json:"truckConfigCount"`
	PressCount       uint32 `json:"pressCount"`
	RequestAck       uint32 `json:"requestAck"`
	RequestResult    uint32 `json:"requestResult"`
}

type telemetryV1 struct {
	ServerVersion    int                `json:"serverVersion"`
	ServerAppVersion string             `json:"serverAppVersion"`
	Game             gameV1             `json:"game"`
	Truck            truckV1            `json:"truck"`
	Trailers         []trailerV1        `json:"trailers"`
	Job              jobV1              `json:"job"`
	CarJob           *carJobV1          `json:"carJob"`
	BusJob           *busJobV1          `json:"busJob"`
	Navigation       navigationV1       `json:"navigation"`
	Gameplay         gameplayV1         `json:"gameplay"`
	TruckersMp       *truckersMpV1      `json:"truckersMp"`
	Save             *saveV1            `json:"save"`
	Config           map[string]*string `json:"config"`
	Log              *linesV1           `json:"log"`
	Modules          map[string]string  `json:"modules"`
	Files            map[string]linesV1 `json:"files"`
	Events           *eventsV1          `json:"events"`
	Infotainment     *infotainmentV1    `json:"infotainment"`
}

func ptr[T any](v T) *T        { return &v }
func boolPtr(v bool) *bool     { return &v }
func kph(metres float32) F     { return F(metres * 3.6) }
func unixMs(t time.Time) int64 { return t.UnixMilli() }

func toInt(v float32) int32 {
	if v != v || v >= 1<<31 || v <= -(1<<31) {
		return -1 << 31
	}
	return int32(v)
}

func vector(r raw, at int) vectorV1 {
	return vectorV1{F(r.f32(at)), F(r.f32(at + 4)), F(r.f32(at + 8))}
}

func placement(r raw, at int) placementV1 {
	f := func(i int) F { return F(float32(r.f64(at + 8*i))) }
	return placementV1{f(0), f(1), f(2), f(3), f(4), f(5)}
}

func enumName(value string, names []string) *string {
	for _, n := range names {
		if strings.EqualFold(n, value) {
			return ptr(n)
		}
	}
	return ptr(names[0])
}

func shifterType(r raw) *string { return enumName(r.str(o_config_s_shifterType, 16), shifterTypes) }

func remaining(r raw, delivery uint32) gameDate {
	now := r.u32(o_common_ui_time_abs)
	if now > 0 && now < 4000000000 && delivery > 0 {
		return signedMinutesDate(int32(delivery - now))
	}
	return signedMinutesDate(0)
}

func (r raw) active() bool { return r != nil && r.b(o_sdkActive) }

func (r raw) gameKey() string {
	if r != nil && r.u32(o_scs_values_game) == 2 {
		return "ats"
	}
	return "ets2"
}

// sample copies the telemetry map. A crashed game can leave sdkActive set, so the process scan decides first.
func sample() raw {
	if !game.running() {
		return nil
	}
	m := telemetryBlock.view()
	if m == nil {
		return nil
	}
	return append(raw(nil), m...)
}

func readTelemetry(q *appRequest) telemetryV1 {
	r := sample()
	live := r.active()
	key := r.gameKey()
	t := telemetryV1{ServerVersion: protocolVersion, ServerAppVersion: compatVersion, Trailers: []trailerV1{}}
	t.Game = gameV1{Connected: live, Time: noDate(), NextRestStopTime: noDate(), GameProductVersion: game.version()}
	t.Job = jobV1{DeadlineTime: noDate(), RemainingTime: noDate()}
	t.Navigation = navigationV1{EstimatedTime: noDate()}
	t.Gameplay = gameplayV1{FinedDetails: finedV1{Offence: ptr(offences[0])}}
	if r != nil {
		t.Truck, t.Job, t.Navigation = mapTruck(r), mapJob(r), mapNavigation(r)
		for i := 0; i < 10; i++ {
			t.Trailers = append(t.Trailers, mapTrailer(r, o_trailer+i*trailerSize))
		}
		g := &t.Game
		switch r.u32(o_scs_values_game) {
		case 1:
			g.GameName = ptr("ETS2")
		case 2:
			g.GameName = ptr("ATS")
		}
		now := r.u32(o_common_ui_time_abs)
		g.Time, g.Paused, g.TimeScale = minutesDate(now), r.b(o_paused), F(r.f32(o_common_f_scale))
		g.Version = ptr(fmt.Sprintf("%d.%d", r.u32(o_scs_values_version_major), r.u32(o_scs_values_version_minor)))
		g.TelemetryPluginVersion = ptr(fmt.Sprint(r.u32(o_scs_values_telemetry_plugin_revision)))
		g.NextRestStopTime = minutesDate(addMinutes(now, r.i32(o_common_i_restStop)))
		g.MultiplayerTimeOffset = int64(int32(r.i64(o_multiplayerTimeOffset)))
	}
	profileDir := ""
	if live {
		if r.b(o_sdk115_channels_mandatoryBreakRegistered) && r.b(o_sdk115_channels_mandatoryBreakHasValue) {
			t.Game.MandatoryBreakTime = ptr(minutesDate(addMinutes(r.u32(o_common_ui_time_abs), r.i32(o_sdk115_channels_mandatoryBreak))))
		}
		t.Gameplay = mapGameplay(r)
		t.CarJob = ptr(mapCarJob(r))
		t.BusJob = readBusJob(r)
		t.Infotainment = infotainmentFor(q, r)
		if q.profileID != "" {
			profileDir = profiles.dir(key, q.profileType, q.profileID)
		}
		if q.hasEvents {
			t.Events = readEvents(q.eventsSession, q.eventsSeq)
		}
	}
	t.TruckersMp = readTruckersHeader()
	if q.hasQuickSave {
		saveDir := ""
		s := &saveV1{Now: unixMs(time.Now())}
		if profileDir != "" {
			saveDir = filepath.Join(profileDir, "save")
			s.Profile = ptr(q.profileType + "/" + q.profileID)
		}
		saves.asked(q, saveDir)
		s.QuickSave = quickSave.handle(q, r)
		s.Read, s.FailedRead = saves.readFor(q)
		t.Save = s
	}
	if q.config != nil {
		t.Config = profiles.configFor(q.config, profileDir)
	}
	if q.log != nil {
		t.Log = gameLog.ask("", "", q.log, q.logSession, q.logNext)
	}
	if q.modules != nil {
		t.Modules = modules.forNames(q.modules)
	}
	if q.files != nil {
		t.Files = map[string]linesV1{}
		for _, f := range q.files {
			if l := gameFiles.ask(f.name, f.template, f.patterns, f.session, f.next); l != nil {
				t.Files[f.name] = *l
			}
		}
	}
	return t
}

func infotainmentFor(q *appRequest, r raw) *infotainmentV1 {
	m := telemetryBlock.view()
	if m == nil || r.u32(o_scs_values_telemetry_plugin_revision) < infotainmentRevision {
		return nil
	}
	at := func(i int) int { return infotainmentAt + 4*i }
	if q.recipe != nil && (loadU32(m, at(0)) != q.recipeSerial || loadU32(m, at(4)) == 0) {
		copy(m[infotainmentRecipeAt:], q.recipe)
		storeU32(m, at(1), uint32(len(q.recipe)))
		storeU32(m, at(0), q.recipeSerial)
	}
	if q.pressRequest != 0 && loadU32(m, at(2)) != q.pressRequest {
		storeU32(m, at(3), q.pressTarget)
		storeU32(m, at(2), q.pressRequest)
	}
	v := func(i int) uint32 { return loadU32(m, at(i)) }
	return &infotainmentV1{v(4), v(5), v(6), v(7), v(8), v(9), v(10), v(11)}
}

// quickSaver turns a changed counter from the app into one press of the game's quick save.
type quickSaver struct {
	mu       sync.Mutex
	counters map[string]uint32
}

var quickSave = &quickSaver{counters: map[string]uint32{}}

func (s *quickSaver) handle(q *appRequest, r raw) *quickSaveV1 {
	s.mu.Lock()
	defer s.mu.Unlock()
	last, known := s.counters[q.deviceID]
	if !known && len(s.counters) >= 256 {
		s.counters = map[string]uint32{}
	}
	s.counters[q.deviceID] = q.quickSave
	m := telemetryBlock.view()
	if m == nil || !r.active() || r.u32(o_scs_values_telemetry_plugin_revision) < quickSaveRevision {
		return nil
	}
	if known && q.quickSave != last && q.quickSave != 0 {
		storeU32(m, quickSaveAt, loadU32(m, quickSaveAt)+1)
		logf("quick save requested by the app")
	}
	return &quickSaveV1{q.quickSave, loadU32(m, quickSaveAt), loadU32(m, quickSaveAt+4), loadU32(m, quickSaveAt+8), loadU32(m, quickSaveAt+12) != 0}
}

// stable copies a block whose first word is odd while the game writes it.
func stable(m []byte, size func() int) raw {
	for attempt := 0; attempt < 5; attempt++ {
		before := loadU32(m, 0)
		if before&1 != 0 {
			runtime.Gosched()
			continue
		}
		c := append(raw(nil), m[:size()]...)
		if loadU32(m, 0) == before {
			return c
		}
	}
	return nil
}

func readBusJob(r raw) *busJobV1 {
	m := busJobBlock.view()
	if m == nil || loadU32(m, 4) == 0 {
		return nil
	}
	const attributes, size = 8 + 12 + 64, 8 + 2*64
	c := stable(m, func() int { return attributes + int(min(loadU32(m, 16), 512))*size })
	if c == nil {
		return nil
	}
	job := &busJobV1{ID: c.str(20, 64), Count: c.u32(12), Attributes: []busJobAttrV1{}}
	for at := attributes; at < len(c); at += size {
		job.Attributes = append(job.Attributes, busJobAttrV1{c.u32(at), c.str(at+8, 64), c.str(at+72, 64)})
	}
	if r.b(o_sdk115_channels_busJobAverageSatisfactionRegistered) && r.b(o_sdk115_channels_busJobAverageSatisfactionHasValue) {
		job.AverageSatisfaction = ptr(F(r.f32(o_sdk115_channels_busJobAverageSatisfaction)))
	}
	return job
}

func readEvents(seenSession int64, seenSeq uint32) *eventsV1 {
	m := eventsBlock.view()
	if m == nil || loadU32(m, 0) != eventsVersion {
		return nil
	}
	last := loadU32(m, 8)
	e := &eventsV1{Session: raw(m).i64(16), Now: unixMs(time.Now()), Entries: []eventV1{}}
	first := uint32(1)
	if seenSession == e.Session && seenSeq <= last {
		first = seenSeq + 1
	}
	if last > eventsCapacity {
		first = max(first, last-eventsCapacity+1)
	}
	for seq := first; seq <= last && seq != 0; seq++ {
		at := eventsHeader + int((seq-1)%eventsCapacity)*eventEntrySize
		if loadU32(m, at) != seq {
			continue
		}
		c := append(raw(nil), m[at:at+eventEntrySize]...)
		if loadU32(m, at) != seq {
			continue
		}
		v := eventV1{seq, c.str(40, 32), c.i64(8), c.u32(16), D(c.f64(24)), D(c.f64(32)), map[string]string{}}
		for i := 0; i < int(min(c.u32(4), eventsAttributes)); i++ {
			v.Attributes[c.str(72+i*112, 64)] = c.str(72+i*112+64, 48)
		}
		e.Entries = append(e.Entries, v)
	}
	return e
}

func readTruckersHeader() *truckersMpV1 {
	m := truckersBlock.view()
	if m == nil || loadU32(m, 4) == 0 {
		return nil
	}
	r := raw(m)
	return &truckersMpV1{unixMs(time.Now()) - r.i64(8), r.u32(40) != 0, r.u32(44) != 0, r.u64(16), r.u64(24), r.u64(32)}
}

// readTruckersPlayers is the raw block behind the current time, in the clock the plugin stamps the block with.
func readTruckersPlayers() []byte {
	out := make([]byte, 8, 8+truckersHeader)
	now := uint64(unixMs(time.Now()))
	for i := range out {
		out[i] = byte(now >> (8 * i))
	}
	if m := truckersBlock.view(); m != nil {
		if c := stable(m, func() int { return truckersHeader + int(min(loadU32(m, 48), truckersMax))*truckersPlayer }); c != nil {
			return append(out, c...)
		}
	}
	return append(out, make([]byte, truckersHeader)...)
}
