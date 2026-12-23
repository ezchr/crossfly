package session

import (
	"image/color"

	"github.com/df-mc/dragonfly/server/entity"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

const (
	// textShapeID keeps the shapes of text entities apart from those of the debug renderer, which
	// count up from 1.
	textShapeID = uint64(1) << 40
	// textShapeHeight is how far above a text entity its text is drawn: where clients draw a name tag.
	textShapeHeight = 0.5
	// textShapeDistance is how far away, in blocks, the text is still drawn.
	textShapeDistance = 64
)

// textEntity returns e as a text entity (entity.NewText), if it is one. The client has no entity for
// those: it draws the text by itself, as a shape.
func textEntity(e world.Entity) (*entity.Ent, bool) {
	ent, ok := e.(*entity.Ent)
	return ent, ok && e.H().Type() == entity.TextType
}

// viewText shows a text entity's text at pos, or takes it away if there is nothing to show. A shape
// sent again under its ID replaces the one before.
func (s *Session) viewText(e *entity.Ent, id uint64, pos mgl64.Vec3) {
	meta := s.entityMetadata(e)
	text, _ := meta[protocol.EntityDataKeyName].(string)
	if text == "" || meta.Flag(protocol.EntityDataKeyFlags, protocol.EntityDataFlagInvisible) {
		s.hideText(id)
		return
	}
	var on protocol.Optional[int64]
	if a, ok := e.Behaviour().(interface {
		AttachedTo() (*world.EntityHandle, mgl64.Vec3)
	}); ok {
		// Attached to an entity the client has, the place is relative to that entity.
		if to, offset := a.AttachedTo(); s.handleRuntimeID(to) != 0 {
			on, pos = protocol.Option(int64(s.handleRuntimeID(to))), offset
		}
	}
	pos[1] += textShapeHeight
	s.writePacket(&packet.PrimitiveShapes{Shapes: []protocol.PrimitiveShape{{
		NetworkID:          textShapeID | id,
		DimensionID:        protocol.Option(s.dimensionID(e.Tx().World().Dimension())),
		Type:               protocol.Option(uint8(protocol.PrimitiveShapeText)),
		Location:           protocol.Option(vec64To32(pos)),
		Scale:              protocol.Option(float32(1)),
		MaxRenderDistance:  protocol.Option(float32(textShapeDistance)),
		Colour:             protocol.Option(color.RGBA{R: 255, G: 255, B: 255, A: 255}),
		AttachedToEntityID: on,
		ExtraShapeData:     &protocol.TextShape{Text: text, ShowBackface: true, ShowBackfaceText: true},
	}}})
}

// hideText takes the text of the text entity with the runtime ID passed away.
func (s *Session) hideText(id uint64) {
	s.writePacket(&packet.PrimitiveShapes{Shapes: []protocol.PrimitiveShape{{
		NetworkID:      textShapeID | id,
		ExtraShapeData: &protocol.LastShape{},
	}}})
}
