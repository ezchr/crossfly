package entity

import (
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl64"
)

// NewText creates and returns a new Text entity with the text and position provided.
func NewText(text string, pos mgl64.Vec3) *world.EntityHandle {
	return world.EntitySpawnOpts{Position: pos, NameTag: text}.New(TextType, textConf)
}

// NewAttachedText returns a Text entity at the position passed that belongs to another entity, such as a health
// bar over it. Clients that draw texts by themselves keep it at the same place relative to that entity and move
// it as smoothly. The text entity itself does not follow: the caller moves it along for everything else.
func NewAttachedText(text string, pos mgl64.Vec3, to world.Entity) *world.EntityHandle {
	return world.EntitySpawnOpts{Position: pos, NameTag: text}.New(TextType, attachedTextConfig{to: to.H(), offset: pos.Sub(to.Position())})
}

var textConf StationaryBehaviourConfig

type attachedTextConfig struct {
	to     *world.EntityHandle
	offset mgl64.Vec3
}

func (conf attachedTextConfig) Apply(data *world.EntityData) {
	data.Data = &attachedText{StationaryBehaviour: textConf.New(), attachedTextConfig: conf}
}

// attachedText is the behaviour of a Text entity made by NewAttachedText.
type attachedText struct {
	*StationaryBehaviour
	attachedTextConfig
}

// AttachedTo returns the entity the text belongs to and where the text is relative to it.
func (t *attachedText) AttachedTo() (*world.EntityHandle, mgl64.Vec3) { return t.to, t.offset }

// TextType is a world.EntityType implementation for Text.
var TextType textType

type textType struct{}

func (t textType) Open(tx *world.Tx, handle *world.EntityHandle, data *world.EntityData) world.Entity {
	return &Ent{tx: tx, handle: handle, data: data}
}
func (textType) EncodeEntity() string        { return "dragonfly:text" }
func (textType) BBox(world.Entity) cube.BBox { return cube.BBox{} }
func (textType) NetworkEncodeEntity() string { return "minecraft:falling_block" }

func (textType) DecodeNBT(_ map[string]any, data *world.EntityData) { data.Data = textConf.New() }
func (textType) EncodeNBT(_ *world.EntityData) map[string]any       { return nil }
