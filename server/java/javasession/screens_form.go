package javasession

import (
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/df-mc/dragonfly/server/session"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/ezchr/delta/bedrockpack/javapack"
	"github.com/ezchr/go-mcjava/text"
	v778 "github.com/ezchr/go-mcjava/v778"
	"github.com/ezchr/go-mcjava/wire"
)

// Drawn forms, as Delta draws them (its core/bridge/forms_drawn.go): the body of a dialog holds the
// pack's screen as lines of glyphs, and a button is a click area of that text. Toggles, scrolling and
// a custom form's values are kept here and change with a redraw; the form gets one answer.
//
// A form is laid out on a goroutine of its own, never in the world's transaction. seq counts the forms
// sent: a drawing that is ready after another form was sent is dropped, and a clicked screen closes
// as soon as the form's Submit returns without having sent another.

const (
	drawAction = "dragonfly:fd/" // + form/area: the id of a drawn dialog's click events
	// drawnSlack is how much wider than its lines a drawn dialog is: a line that does not fit wraps.
	drawnSlack = 16
	// The buttons of a drawn custom form's text dialog: its text taken, or not.
	drawnTextDone   = -10
	drawnTextCancel = -11
)

type drawnScreen struct {
	seq atomic.Uint64

	mu    sync.Mutex
	shown bool
	form  int32
	at    uint64 // seq when it was sent
	data  *javapack.DrawData
	hits  []javapack.DrawHit
	npc   bool // an NPC dialogue
	text  int  // the element whose text dialog is open, + 1
}

// sendDrawn draws the form (or dialogue) id with data, or calls plain if it cannot be drawn.
func (s *Session) sendDrawn(id int32, seq uint64, data *javapack.DrawData, npc bool, plain func()) {
	sc := s.screens()
	if sc == nil || sc.Draw == nil {
		plain()
		return
	}
	data.Small, data.ItemTexture, data.NPC = !s.originalSize(sc), itemTexture, npc
	s.goSafe("drawing a form", func() {
		d := &s.txt().drawn
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.seq.Load() != seq {
			return
		}
		if d.shown && d.data != nil && d.data.Title == data.Title && d.npc == npc && data.Custom == nil {
			data.Toggles, data.Scroll = d.data.Toggles, d.data.Scroll // the same screen again
		}
		if data.Toggles == nil {
			data.Toggles = map[string]bool{}
		}
		if data.Scroll == nil {
			data.Scroll = map[string]int{}
		}
		if !s.drawScreen(d, id, seq, data, npc) && d.seq.Load() == seq {
			d.shown = false
			plain()
		}
	})
}

// drawScreen lays data out and shows it. d.mu is held.
func (s *Session) drawScreen(d *drawnScreen, id int32, seq uint64, data *javapack.DrawData, npc bool) bool {
	sc := s.screens()
	if sc == nil || sc.Draw == nil {
		return false
	}
	dl, ok := sc.Draw.LayoutForm(data)
	if !ok {
		if dl != nil && len(dl.Missing) > 0 {
			s.log.Debug("form screen not drawn", "missing", strings.Join(dl.Missing, ", "))
		}
		return false
	}
	c := sc.Draw.Compile(dl)
	if sc.Wants != nil {
		if icons, pics := sc.Draw.Wants(), sc.Draw.PicWants(); len(icons)+len(pics) > 0 {
			sc.Wants(icons, pics)
		}
	}
	if d.seq.Load() != seq {
		return true // another form was sent meanwhile
	}
	action := formAction
	if npc {
		action = dialogueAction
	}
	w := s.packet()
	w.VarInt(0) // a dialog given inline
	w.Byte(text.TagCompound)
	text.StringTag(w, "type", "minecraft:notice")
	title := text.Plain(" ")
	text.ComponentTag(w, "title", &title)
	text.BoolTag(w, "pause", false)
	text.StringTag(w, "after_action", "none")
	text.ListStart(w, "body", text.TagCompound, 1)
	text.StringTag(w, "type", "minecraft:plain_message")
	text.Key(w, text.TagCompound, "contents")
	writeDrawnLines(w, c, id)
	text.IntTag(w, "width", int32(min(1024, c.Width+9+drawnSlack)))
	w.Byte(text.TagEnd)
	text.Key(w, text.TagCompound, "action")
	label := "gui.done"
	if data.Custom != nil {
		label = "gui.cancel" // a custom form has a submit button of its own; this one closes it
	}
	writeButtonBody(w, text.Translatable(label), action, id, -2)
	w.Byte(text.TagEnd)
	s.queue(v778.ClientboundPlayShowDialog, w)
	d.shown, d.form, d.at, d.data, d.hits, d.npc, d.text = true, id, seq, data, c.Hits, npc, 0
	return true
}

// writeDrawnLines writes the body's text: a compound whose children are the lines' runs.
func writeDrawnLines(w *wire.Writer, c *javapack.Compiled, form int32) {
	n := max(0, len(c.Lines)-1)
	for _, l := range c.Lines {
		n += len(l)
	}
	text.StringTag(w, "text", "")
	text.ListStart(w, "extra", text.TagCompound, n)
	prefix := drawAction + strconv.Itoa(int(form)) + "/"
	for i, l := range c.Lines {
		if i > 0 {
			text.StringTag(w, "text", "\n")
			w.Byte(text.TagEnd)
		}
		for _, r := range l {
			text.StringTag(w, "text", r.Text)
			text.StringTag(w, "font", r.Font)
			text.StringTag(w, "color", hexColour(r.Color))
			text.BoolTag(w, "bold", r.Bold)
			text.BoolTag(w, "italic", r.Italic)
			text.BoolTag(w, "underlined", false)
			text.BoolTag(w, "strikethrough", false)
			text.BoolTag(w, "obfuscated", r.Obfuscated)
			text.IntTag(w, "shadow_color", int32(r.ShadowARGB()))
			if r.Click >= 0 {
				text.Key(w, text.TagCompound, "click_event")
				text.StringTag(w, "action", "custom")
				text.StringTag(w, "id", prefix+strconv.Itoa(r.Click))
				w.Byte(text.TagEnd)
			}
			w.Byte(text.TagEnd)
		}
	}
	w.Byte(text.TagEnd)
}

func hexColour(c uint32) string {
	h := strconv.FormatUint(uint64(c&0xFFFFFF), 16)
	return "#" + strings.Repeat("0", 6-len(h)) + h
}

// drawnClicked handles a click event of a drawn dialog; false if id is not one.
func (s *Session) drawnClicked(id string) bool {
	rest, ok := strings.CutPrefix(id, drawAction)
	if !ok {
		return false
	}
	form, area, _ := strings.Cut(rest, "/")
	f, err1 := strconv.ParseInt(form, 10, 32)
	a, err2 := strconv.Atoi(area)
	if err1 != nil || err2 != nil {
		return true
	}
	d := &s.txt().drawn
	d.mu.Lock()
	if !d.shown || d.form != int32(f) || a < 0 || a >= len(d.hits) {
		d.mu.Unlock()
		return true
	}
	switch h := d.hits[a]; {
	case h.Button == javapack.HitToggle:
		on := !d.data.Toggles[h.Key]
		if h.Arg == 1 { // a radio group: this one on, the others off
			on = true
			name, _, _ := strings.Cut(h.Key, "#")
			for k := range d.data.Toggles {
				if strings.HasPrefix(k, name+"#") {
					d.data.Toggles[k] = false
				}
			}
		}
		d.data.Toggles[h.Key] = on
		s.redraw(d)
	case h.Button == javapack.HitScroll:
		d.data.Scroll[h.Key] = max(0, d.data.Scroll[h.Key]+h.Arg*5*9) // whole lines
		s.redraw(d)
	case h.Button == javapack.HitElement:
		s.drawnElement(d, h)
	case h.Button == javapack.HitSubmit, h.Button == javapack.HitClose, h.Button >= 0:
		button, vals, npc := int32(h.Button), map[string]any(nil), d.npc
		if h.Button == javapack.HitSubmit {
			if npc {
				break
			}
			button, vals = -1, customValues(d.data.Custom)
		}
		d.shown = false
		d.mu.Unlock()
		s.withPlayerSound("ui.button.click")
		s.answer(int32(f), button, vals, npc)
		s.closeDrawn(d)
		return true
	}
	d.mu.Unlock()
	return true
}

// withPlayerSound plays a sound of the interface to the player.
func (s *Session) withPlayerSound(name string) {
	s.inTxTx(func(_ *world.Tx, c session.Controllable) { s.customSound(c.Position(), name, 0.25, 1) })
}

// closeDrawn closes the drawn screen after its form was answered, unless the answer sent another form.
func (s *Session) closeDrawn(d *drawnScreen) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.at == d.seq.Load() {
		d.shown = false
		s.queue(v778.ClientboundPlayClearDialog, s.packet())
	}
}

func (s *Session) redraw(d *drawnScreen) bool {
	if d.at != d.seq.Load() {
		return true // another form is on its way
	}
	return s.drawScreen(d, d.form, d.at, d.data, d.npc)
}

// drawnElement is a click on a custom form's element: its value changes, or its text dialog opens.
func (s *Session) drawnElement(d *drawnScreen, h javapack.DrawHit) {
	if h.Arg < 0 || h.Arg >= len(d.data.Custom) {
		return
	}
	e := &d.data.Custom[h.Arg]
	switch h.Key {
	case "toggle":
		e.On = !e.On
	case "value":
		if e.Type == "step_slider" {
			e.Index = h.Val
		} else {
			e.Value = e.StepValue(h.Val)
		}
	case "open":
		if d.data.Open == h.Arg+1 {
			d.data.Open = 0
			break
		}
		d.data.Open = h.Arg + 1
		if s.redraw(d) {
			return
		}
		// The list cannot be drawn: the dropdown takes its next option instead.
		d.data.Open = 0
		if e.Type == "dropdown" && len(e.Options) > 0 {
			e.Index = (e.Index + 1) % len(e.Options)
		}
	case "pick":
		e.Index, d.data.Open = h.Val, 0
	case "multi":
		if h.Val >= 0 && h.Val < len(e.Selected) {
			e.Selected[h.Val] = !e.Selected[h.Val]
		}
	case "text":
		s.askDrawnText(d, h.Arg)
		return
	}
	s.redraw(d)
}

// askDrawnText opens a dialog with one text field for element i of the drawn custom form.
func (s *Session) askDrawnText(d *drawnScreen, i int) {
	e := &d.data.Custom[i]
	w := s.packet()
	w.VarInt(0)
	w.Byte(text.TagCompound)
	text.StringTag(w, "type", "minecraft:multi_action")
	title := bedrockText(d.data.Title)
	text.ComponentTag(w, "title", &title)
	text.BoolTag(w, "pause", false)
	text.StringTag(w, "after_action", "close")
	if e.Placeholder != "" && e.Input == "" {
		writeBody(w, []string{"§7" + e.Placeholder}, nil)
	}
	text.ListStart(w, "inputs", text.TagCompound, 1)
	text.StringTag(w, "key", "t")
	text.StringTag(w, "type", "minecraft:text")
	label := bedrockText(e.Text)
	text.ComponentTag(w, "label", &label)
	text.StringTag(w, "initial", e.Input)
	text.IntTag(w, "max_length", int32(max(256, len(e.Input))))
	text.IntTag(w, "width", 300)
	w.Byte(text.TagEnd)
	text.ListStart(w, "actions", text.TagCompound, 1)
	writeButton(w, text.Translatable("gui.done"), formAction, d.form, drawnTextDone)
	text.IntTag(w, "columns", 1)
	text.Key(w, text.TagCompound, "exit_action")
	writeButtonBody(w, text.Translatable("gui.cancel"), formAction, d.form, drawnTextCancel)
	w.Byte(text.TagEnd)
	s.queue(v778.ClientboundPlayShowDialog, w)
	d.text = i + 1
}

// drawnTextAnswered is the text dialog's Done (with the field's text) or Cancel.
func (s *Session) drawnTextAnswered(id, button int32, vals map[string]any) {
	d := &s.txt().drawn
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.shown || d.form != id || d.text == 0 || d.text > len(d.data.Custom) {
		return
	}
	if t, ok := vals["t"].(string); ok && button == drawnTextDone {
		d.data.Custom[d.text-1].Input = t
	}
	d.text = 0
	s.redraw(d)
}

// drawnClosed is the drawn dialog's own close button or Escape: it stays open until told.
func (s *Session) drawnClosed(id int32) {
	d := &s.txt().drawn
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.shown && d.form == id {
		d.shown = false
		s.queue(v778.ClientboundPlayClearDialog, s.packet())
	}
}

// drawData is a form as the pack's screens show it, nil for a type they have no screen for.
func drawData(bf *bedrockForm) *javapack.DrawData {
	d := &javapack.DrawData{Title: bf.Title}
	switch bf.Type {
	case "form", "modal":
		_ = json.Unmarshal(bf.Content, &d.Body)
		if bf.Type == "modal" {
			d.Buttons = []javapack.FormButtonIn{{Text: bf.Button1}, {Text: bf.Button2}}
			break
		}
		for _, e := range bf.Elements {
			if e.Type != "button" {
				continue
			}
			b := javapack.FormButtonIn{Text: e.Text}
			if e.Image != nil {
				b.Image = e.Image.Data
			}
			d.Buttons = append(d.Buttons, b)
		}
	case "custom_form":
		d.Custom = customElements(bf)
	default:
		return nil
	}
	return d
}

// customElements are a custom form's elements with their first values.
func customElements(bf *bedrockForm) []javapack.FormElementIn {
	var elems []formElement
	_ = json.Unmarshal(bf.Content, &elems)
	out := make([]javapack.FormElementIn, len(elems))
	for i, e := range elems {
		in := javapack.FormElementIn{Type: e.Type, Text: e.Text, Placeholder: e.Placeholder, Min: e.Min, Max: e.Max, Step: e.Step, Options: e.Options}
		if e.Type == "step_slider" {
			in.Options = e.Steps
		}
		switch e.Type {
		case "toggle":
			in.On, _ = e.Default.(bool)
		case "slider":
			in.Value = e.Min
			if v, ok := e.Default.(float64); ok {
				in.Value = v
			}
		case "dropdown", "step_slider":
			v, _ := e.Default.(float64)
			in.Index = max(0, min(len(in.Options)-1, int(v)))
		case "input":
			in.Input, _ = e.Default.(string)
		}
		out[i] = in
	}
	return out
}

// customValues are a drawn custom form's values as a dialog's inputs give them (formResponse).
func customValues(es []javapack.FormElementIn) map[string]any {
	vals := map[string]any{}
	for i, e := range es {
		k := "e" + strconv.Itoa(i)
		switch e.Type {
		case "input":
			vals[k] = e.Input
		case "toggle":
			vals[k] = int8(0)
			if e.On {
				vals[k] = int8(1)
			}
		case "slider":
			vals[k] = float32(e.Value)
		case "dropdown", "step_slider":
			vals[k] = strconv.Itoa(e.Index)
		}
	}
	return vals
}
