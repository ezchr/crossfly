package javasession

import (
	"strings"
	"sync"

	"github.com/ezchr/go-mcjava/text"
	v778 "github.com/ezchr/go-mcjava/v778"
)

// The size a player sees drawn forms at (screens_form.go): the pack's own, or made to fit a small
// window. Screens.Command opens a dialog to choose it.

const (
	sizeAction = "dragonfly:menu_size"

	sizeOriginal = 1
	sizeSmall    = 2
	sizeClose    = -2
)

type menuSize struct {
	mu               sync.Mutex
	loaded, original bool
}

// originalSize reports whether the player sees forms at the pack's own size.
func (s *Session) originalSize(sc *Screens) bool {
	m := &s.txt().size
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.loaded {
		m.loaded, m.original = true, sc.Original
		if sc.LoadOriginal != nil {
			if original, ok := sc.LoadOriginal(s.id); ok {
				m.original = original
			}
		}
	}
	return m.original
}

// sizeCommand is the command that opens the size dialog, "" if the player has none.
func (s *Session) sizeCommand() string {
	if sc := s.screens(); sc != nil && sc.Draw != nil {
		return sc.Command
	}
	return ""
}

// runSizeCommand opens the size dialog if line (without the slash) is its command.
func (s *Session) runSizeCommand(line string) bool {
	name, _, _ := strings.Cut(line, " ")
	if c := s.sizeCommand(); c == "" || !strings.EqualFold(name, c) {
		return false
	}
	s.showMenuSize()
	return true
}

func (s *Session) showMenuSize() {
	sc := s.screens()
	if sc == nil {
		return
	}
	original := s.originalSize(sc)
	w := s.packet()
	w.VarInt(0) // a dialog given inline
	w.Byte(text.TagCompound)
	text.StringTag(w, "type", "minecraft:multi_action")
	title := text.Plain("Menu size")
	text.ComponentTag(w, "title", &title)
	text.BoolTag(w, "pause", false)
	text.StringTag(w, "after_action", "none")
	writeBody(w, []string{"How big the server's menus are drawn. Small size fits a smaller window."}, nil)
	text.ListStart(w, "actions", text.TagCompound, 2)
	mark := func(on bool, name string) text.Component {
		if on {
			return bedrockText("§a> " + name + " <")
		}
		return text.Plain(name)
	}
	writeButton(w, mark(original, "Original size"), sizeAction, 0, sizeOriginal)
	writeButton(w, mark(!original, "Small size"), sizeAction, 0, sizeSmall)
	text.IntTag(w, "columns", 2)
	text.Key(w, text.TagCompound, "exit_action")
	writeButtonBody(w, text.Translatable("gui.done"), sizeAction, 0, sizeClose)
	w.Byte(text.TagEnd)
	s.queue(v778.ClientboundPlayShowDialog, w)
}

// sizeClicked is a click on a button of the size dialog.
func (s *Session) sizeClicked(button int32) {
	sc := s.screens()
	if sc == nil || button != sizeOriginal && button != sizeSmall {
		s.queue(v778.ClientboundPlayClearDialog, s.packet())
		return
	}
	original := button == sizeOriginal
	if s.originalSize(sc) != original {
		m := &s.txt().size
		m.mu.Lock()
		m.original = original
		m.mu.Unlock()
		if sc.SaveOriginal != nil {
			sc.SaveOriginal(s.id, original)
		}
	}
	s.showMenuSize()
}
