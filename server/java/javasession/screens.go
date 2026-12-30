package javasession

import (
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/player"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/ezchr/delta/bedrockpack/javapack"
	jitem "github.com/ezchr/go-mcjava/item"
	"github.com/google/uuid"
)

// Screens are the screens a converted Bedrock pack (javapack.Convert) has of its own, for Java
// players who loaded it: forms (screens_form.go), the sidebar (screens_side.go) and the HUD
// (screens_hud.go) are then drawn as the pack draws them for Bedrock players.
type Screens struct {
	// Draw draws forms and NPC dialogues (Result.Draw), Side the sidebar (Result.Side) and HUD the
	// pack's HUD (Result.HudOverlay). Each may be nil.
	Draw *javapack.DrawAtlas
	Side *javapack.SideAtlas
	HUD  *javapack.HudOverlay
	// HUDMarkers are the texts that make a title data for the pack's HUD (javapack.HudOf): such a
	// title is not shown. SideMarkers are cut out of a sidebar shown plain (Result.SideMarkers).
	HUDMarkers, SideMarkers []string
	// Original draws forms at the pack's own size, not made to fit a small window.
	// It is what a player sees who has not chosen (Command).
	Original bool
	// Command, if set, is the command that lets a player choose the size of drawn forms.
	// LoadOriginal and SaveOriginal, if set, keep the choices; ok is false for a player without one.
	Command      string
	LoadOriginal func(id uuid.UUID) (original, ok bool)
	SaveOriginal func(id uuid.UUID, original bool)
	// Wants, if set, is told the pictures and sizes screens needed and the pack does not have: the
	// next conversion's Input.IconWants and PicWants.
	Wants func(icons, pics []string)
}

// screens are the pack screens the client can show, nil if there are none.
func (s *Session) screens() *Screens {
	v := s.packScreens
	if v == nil || s.jp == nil || !s.jp.Info.PacksLoaded {
		return nil
	}
	return v
}

// DrawsScreens reports whether p is a Java player who sees forms as the server's Bedrock pack draws
// them (Config.Screens).
func DrawsScreens(p *player.Player) bool {
	v, ok := javaSessions.Load(p.UUID())
	if !ok {
		return false
	}
	sc := v.(*Session).screens()
	return sc != nil && sc.Draw != nil
}

// JavaItemName is the Java item players see a Bedrock item as ("" for none): javapack.Input.JavaItem.
func JavaItemName(id string) string {
	it, ok := world.ItemByName(id, 0)
	if !ok {
		return ""
	}
	return javaNameOf(it)
}

func javaNameOf(it world.Item) string {
	var js jitem.Stack
	javaStack(item.NewStack(it, 1), &js)
	if js.ID == 0 {
		return ""
	}
	return jitem.Name(js.ID)
}

// itemTexture is the picture of the Bedrock item with the network id and aux value idAux
// (id*65536 + aux), for a screen's item renderer.
func itemTexture(idAux int) string {
	it, ok := world.ItemByRuntimeID(int32(idAux/65536), int16(idAux%65536))
	if !ok {
		return ""
	}
	if n := javaNameOf(it); n != "" {
		return "java/" + n[len("minecraft:"):]
	}
	return ""
}
