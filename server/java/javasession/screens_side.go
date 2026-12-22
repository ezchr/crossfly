package javasession

import (
	"bytes"
	"strconv"
	"strings"

	"github.com/ezchr/delta/bedrockpack/javapack"
	"github.com/ezchr/go-mcjava/text"
	v778 "github.com/ezchr/go-mcjava/v778"
	"github.com/ezchr/go-mcjava/wire"
)

// The drawn sidebar, as Delta draws it (its core/bridge/sidebar.go): an objective of its own whose
// title and lines are the pack's glyphs. The plain one is kept up to date under it, only not
// displayed, and has the sidebar back when the drawn one goes. It is drawn between ticks (tickScreens),
// not in the world's transaction, and only the lines that changed are sent.

const drawnObjective = "df_drawn_side"

type drawnSide struct {
	dirty bool
	data  *javapack.SideData // nil: no sidebar
	on    bool
	title []byte
	lines [][]byte
	why   string
}

// noteSidebar keeps what the sidebar shows now. ts.mu is held.
func (ts *textState) noteSidebar(d *javapack.SideData) { ts.side.data, ts.side.dirty = d, true }

// plainSide is a text of the plain sidebar without the pack's markers.
func (s *Session) plainSide(t string) string {
	if sc := packScreens.Load(); sc != nil {
		for _, m := range sc.SideMarkers {
			t = strings.Replace(t, m, "", 1)
		}
	}
	return t
}

func (s *Session) tickSide(sc *Screens) {
	if sc.Side == nil {
		return
	}
	ts := s.txt()
	ts.mu.Lock()
	st := &ts.side
	if !st.dirty {
		ts.mu.Unlock()
		return
	}
	data := st.data
	st.dirty = false
	ts.mu.Unlock()

	var view *javapack.SideView
	if data != nil {
		var why string
		if view, why = sc.Side.View(data); why != st.why {
			st.why = why
			if why != "" {
				s.log.Info("the pack's sidebar is shown plain", "why", why)
			}
		}
	}
	if view != nil {
		s.drawSide(st, view)
		return
	}
	if !st.on {
		return
	}
	w := s.packet()
	w.String(drawnObjective)
	w.Byte(objectiveRemove)
	s.queue(v778.ClientboundPlaySetObjective, w)
	st.on, st.title, st.lines = false, nil, nil
	if data != nil {
		s.displaySidebar(sidebarObjective)
	}
}

func (s *Session) displaySidebar(objective string) {
	w := s.packet()
	w.VarInt(slotSidebar)
	w.String(objective)
	s.queue(v778.ClientboundPlaySetDisplayObjective, w)
}

// drawSide sends what differs from the sidebar the client has, as one change on its screen.
func (s *Session) drawSide(st *drawnSide, v *javapack.SideView) {
	title := drawnRuns(v.Title)
	lines := make([][]byte, len(v.Lines))
	same := st.on && bytes.Equal(title, st.title) && len(lines) == len(st.lines)
	for i, l := range v.Lines {
		lines[i] = drawnRuns(l)
		same = same && bytes.Equal(lines[i], st.lines[i])
	}
	if same {
		return
	}
	s.bundle()
	if !st.on || !bytes.Equal(title, st.title) {
		mode := byte(objectiveUpdate)
		if !st.on {
			mode = objectiveAdd
		}
		w := s.packet()
		w.String(drawnObjective)
		w.Byte(mode)
		w.Raw(title)
		w.VarInt(0)  // integer
		w.Bool(true) // a number format: blank
		w.VarInt(0)
		s.queue(v778.ClientboundPlaySetObjective, w)
	}
	for i := range lines {
		if i < len(st.lines) && bytes.Equal(lines[i], st.lines[i]) {
			continue
		}
		w := s.packet()
		w.String(drawnHolder(i))
		w.String(drawnObjective)
		w.VarInt(int32(javapack.SideMaxLines - i))
		w.Bool(true)
		w.Raw(lines[i])
		w.Bool(true)
		w.VarInt(0) // blank: no number
		s.queue(v778.ClientboundPlaySetScore, w)
	}
	for i := len(lines); i < len(st.lines); i++ {
		w := s.packet()
		w.String(drawnHolder(i))
		w.Bool(true)
		w.String(drawnObjective)
		s.queue(v778.ClientboundPlayResetScore, w)
	}
	if !st.on {
		s.displaySidebar(drawnObjective)
	}
	s.bundle()
	st.on, st.title, st.lines = true, title, lines
}

func drawnHolder(i int) string { return "df_drawn_" + strconv.Itoa(i) }

// drawnRuns is a line's runs as a text component.
func drawnRuns(runs []javapack.DrawRun) []byte {
	w := &wire.Writer{}
	w.Byte(text.TagCompound)
	text.StringTag(w, "text", "")
	if len(runs) > 0 {
		text.ListStart(w, "extra", text.TagCompound, len(runs))
		for _, r := range runs {
			text.StringTag(w, "text", r.Text)
			text.StringTag(w, "font", r.Font)
			text.StringTag(w, "color", hexColour(r.Color))
			if r.Bold {
				text.BoolTag(w, "bold", true)
			}
			if r.Italic {
				text.BoolTag(w, "italic", true)
			}
			shadow := uint32(0)
			if r.Shadow { // a quarter of the colour, as the client's own
				shadow = 0xFF000000 | r.Color>>2&0x3F3F3F
			}
			text.IntTag(w, "shadow_color", int32(shadow))
			w.Byte(text.TagEnd)
		}
	}
	w.Byte(text.TagEnd)
	return w.B
}
