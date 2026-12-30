package javasession

import (
	"bytes"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/df-mc/dragonfly/server/session"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/ezchr/delta/bedrockpack/javapack"
	"github.com/ezchr/go-mcjava/text"
	v778 "github.com/ezchr/go-mcjava/v778"
	"github.com/ezchr/go-mcjava/wire"
)

// The pack's HUD, as Delta draws it (its core/bridge/hudoverlay.go): one line in the action bar whose
// glyphs the pack's shader puts where the pack has them. It shows the last title, subtitle and action
// bar text, markers and all, as the pack's bindings read them; the server's own action bar text is in
// the same line, in the middle as usual, for as long as Java would show it alone.

const (
	hudBarEvery = 40 // ticks: sent again before Java fades it
	hudBarReal  = 60 // ticks a text of the server's stays
)

type hudState struct {
	mu      sync.Mutex
	globals javapack.HudGlobals
	bar     string
	barAge  int
	wait    int
	dirty   bool
	last    []byte

	// What the clock and the compasses show, as of the last tick.
	overworld bool
	time      int
	x, z, yaw float64
	spawn     [2]float64
}

const (
	hudTitle    = "#hud_title_text_string"
	hudSubtitle = "#hud_subtitle_text_string"
	hudBar      = "#hud_actionbar_text_string"
)

func (s *Session) hasHUD() bool {
	sc := s.screens()
	return sc != nil && sc.HUD != nil && len(sc.HUD.Elems) > 0
}

// noteHUD keeps a text the HUD may show and reports whether the text is only data for it.
func (s *Session) noteHUD(global, t string) bool {
	sc := s.screens()
	if sc == nil {
		return false
	}
	if s.hasHUD() {
		h := &s.txt().hud
		h.mu.Lock()
		if h.globals == nil {
			h.globals = javapack.HudGlobals{}
		}
		// A text the pack's HUD keeps on screen when others follow it.
		for _, k := range sc.HUD.Keeps {
			if key := javapack.HudKeptKey(k); k.Global == global && strings.Contains(t, k.Marker) && h.globals[key] != t {
				h.globals[key], h.dirty = t, true
			}
		}
		if h.globals[global] != t {
			h.globals[global], h.dirty = t, true
		}
		h.mu.Unlock()
	}
	for _, m := range sc.HUDMarkers {
		if m != "" && strings.Contains(t, m) {
			return true
		}
	}
	return false
}

// hudActionBar shows t with the HUD; false if there is none.
func (s *Session) hudActionBar(t string) bool {
	if !s.hasHUD() {
		return false
	}
	h := &s.txt().hud
	h.mu.Lock()
	h.bar, h.barAge, h.dirty = t, 0, true
	h.wait = 0 // also when it is the same text: its time starts again
	h.mu.Unlock()
	return true
}

// watchHUD keeps what the HUD's clock and compasses need, in the player's transaction.
func (s *Session) watchHUD(tx *world.Tx, c session.Controllable) {
	if !s.hasHUD() || !s.packScreens.HUD.Moving() {
		return
	}
	h := &s.txt().hud
	h.mu.Lock()
	defer h.mu.Unlock()
	pos, sp := c.Position(), tx.World().Spawn()
	h.overworld, h.time = tx.World().Dimension() == world.Overworld, tx.World().Time()
	h.x, h.z, h.yaw = pos[0], pos[2], c.Rotation().Yaw()
	h.spawn = [2]float64{float64(sp[0]) + 0.5, float64(sp[2]) + 0.5}
}

func (s *Session) tickHUD(sc *Screens) {
	if !s.hasHUD() {
		return
	}
	h := &s.txt().hud
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.bar != "" {
		if h.barAge++; h.barAge >= hudBarReal {
			h.bar, h.dirty = "", true
		}
	}
	h.wait--
	if sc.HUD.Moving() && h.wait%2 == 0 && h.frames() {
		h.dirty = true
	}
	if !h.dirty && h.wait > 0 {
		return
	}
	h.dirty = false
	var line wire.Writer
	writeHUDLine(&line, sc.HUD.Pieces(h.globals, h.bar))
	if h.wait > 0 && bytes.Equal(line.B, h.last) {
		return
	}
	h.last, h.wait = line.B, hudBarEvery
	w := s.packet()
	w.Raw(line.B)
	s.queue(v778.ClientboundPlaySetActionBarText, w)
}

func writeHUDLine(w *wire.Writer, pieces []javapack.HudPiece) {
	w.Byte(text.TagCompound)
	text.StringTag(w, "text", "")
	if len(pieces) > 0 {
		text.ListStart(w, "extra", text.TagCompound, len(pieces))
		for _, pc := range pieces {
			text.StringTag(w, "text", pc.Text)
			if pc.Font != "" {
				text.StringTag(w, "font", pc.Font)
			}
			if pc.Color != "" {
				text.StringTag(w, "color", pc.Color)
			}
			if pc.NoShadow {
				text.IntTag(w, "shadow_color", 0)
			}
			w.Byte(text.TagEnd)
		}
	}
	w.Byte(text.TagEnd)
}

// frames sets which picture of the clock and the compasses shows; true when one changed.
func (h *hudState) frames() bool {
	if h.globals == nil {
		h.globals = javapack.HudGlobals{}
	}
	// With nothing to point at, the hand goes round, a turn in two seconds.
	spin := int(time.Now().UnixMilli() / 63 % 32)
	clock, compass := spin*2, spin
	if h.overworld {
		clock = hudClock(h.time)
		compass = hudCompass(h.spawn[0]-h.x, h.spawn[1]-h.z, h.yaw)
	}
	changed := false
	for item, n := range map[string]int{"clock": clock, "compass": compass, "recovery_compass": spin} {
		k, v := javapack.HudFrameKey(item), strconv.Itoa(n)
		if h.globals[k] != v {
			h.globals[k], changed = v, true
		}
	}
	return changed
}

// hudClock is the clock's picture at a time of day: 0 is noon.
func hudClock(t int) int {
	d := unit(float64(t%24000)/24000 - 0.25)
	e := 0.5 - math.Cos(d*math.Pi)/2
	return int(math.Floor((d+(e-d)/3)*64+0.5)) % 64
}

// hudCompass is a compass's picture for a target dx, dz away seen with a yaw in degrees: 16 is
// straight ahead.
func hudCompass(dx, dz, yaw float64) int {
	v := unit(0.5 - (yaw/360 - 0.25 - math.Atan2(dz, dx)/(2*math.Pi)))
	return (16 + int(math.Floor(v*32+0.5))) % 32
}

func unit(f float64) float64 { return f - math.Floor(f) }

// tickScreens draws the sidebar and the HUD, outside the world's transaction.
func (s *Session) tickScreens() {
	if sc := s.screens(); sc != nil {
		s.tickSide(sc)
		s.tickHUD(sc)
	}
}
