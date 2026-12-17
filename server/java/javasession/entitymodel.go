package javasession

import (
	"math"
	"sync"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/java/javamap"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/ezchr/delta/bedrockpack/anim"
	jitem "github.com/ezchr/go-mcjava/item"
	v778 "github.com/ezchr/go-mcjava/v778"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/google/uuid"
)

// Entities drawn for Java players as a model of item displays, the way BetterModel draws a
// Blockbench model on Paper: the entity's Java stand-in (RegisterEntityAlias) is made invisible,
// and each part of the model is an item_display showing one item model of the server's Java
// resource pack. The displays move and turn with the entity (the same move packets, so the
// client interpolates them alike); a part's place and turn relative to the entity are set once.

// ModelPart is one part of an EntityModel.
type ModelPart struct {
	// ItemModel is the minecraft:item_model the part shows, e.g. "bettermodel:model/gubby_head":
	// a model whose (8, 8, 8) is the part's pivot.
	ItemModel string
	// Offset is where the part's pivot is relative to the entity's position, in blocks, for an
	// entity facing south (yaw 0, +z).
	Offset mgl64.Vec3
	// Display is which of the item model's display transforms the part is drawn with (an
	// ItemDisplayContext id, e.g. DisplayFixed); 0: none.
	Display byte
	// Scale is how much bigger than its item model the part is drawn (0: 1).
	Scale float64
	// Rotation turns the part about its pivot, instead of the model's Yaw: a quaternion x y z w
	// (all 0: none), as a display's left rotation.
	Rotation [4]float32
}

// DisplayFixed draws a part with its item model's "fixed" display transform (as in item frames).
const DisplayFixed = 8

// EntityModel is the model a Java player sees instead of an entity's stand-in.
type EntityModel struct {
	Parts []ModelPart
	// Yaw turns every part about its pivot, in degrees (counter-clockwise seen from above, +x
	// towards -z): the model's root rotation.
	Yaw float64
	// Scale is the entity scale the parts and offsets are made for (0: 1). An entity drawn at
	// another scale has its parts and their offsets scaled by its scale over this one.
	Scale float64
	// Anim animates the model with its Bedrock pack's animations (ConvertedModel): near the
	// player, the model is drawn as Anim's parts instead of Parts.
	Anim *anim.Model
	// Effects is a model no animation moves, but whose animations start particle effects.
	Effects *anim.Model
	// Tint says the item models take a colour from their custom model data, so the model turns
	// red when the entity is hurt.
	Tint bool
}

var (
	entityModelsMu sync.RWMutex
	entityModels   = map[string]func(world.Entity) *EntityModel{}
)

// RegisterEntityModel draws the entities with the Bedrock identifier bedrock as the model pick
// returns for each (nil: the stand-in as it is). The entity needs a Java stand-in.
func RegisterEntityModel(bedrock string, pick func(world.Entity) *EntityModel) {
	entityModelsMu.Lock()
	defer entityModelsMu.Unlock()
	entityModels[bedrock] = pick
}

func entityModelFor(e world.Entity) *EntityModel {
	name := e.H().Type().EncodeEntity()
	entityModelsMu.RLock()
	pick := entityModels[name]
	entityModelsMu.RUnlock()
	if pick == nil {
		return nil
	}
	return pick(e)
}

// Entity data of the displays (26.2 and 26.3 ids): Entity.DATA_SHARED_FLAGS_ID, Display's
// interpolation durations, translation and left rotation, and ItemDisplay's item.
const (
	flagInvisible = 0x20
)

// viewModel draws e (Java id id) as its model, if it has one.
func (s *Session) viewModel(e world.Entity, id int32, pos mgl64.Vec3, rot cube.Rotation) {
	m := entityModelFor(e)
	if m == nil || len(m.Parts) == 0 && m.Anim == nil {
		return
	}
	typ := s.ver.BuiltinID("minecraft:entity_type", "minecraft:item_display")
	base, ok := javamap.ItemID("minecraft:paper", 0)
	if typ < 0 || !ok {
		return
	}
	w := s.packet()
	w.VarInt(id)
	if s.dataEntry(w, edEntitySharedFlags) {
		w.Byte(flagInvisible)
	}
	w.Byte(0xff)
	s.queue(v778.ClientboundPlaySetEntityData, w)

	// ItemDisplayRenderer turns the item half a turn about Y before drawing it (so items face
	// the viewer, as in item frames): undone here, so the model faces the way Yaw says.
	q := yawQuat(m.Yaw + 180)
	partRot := cube.Rotation{rot.Yaw(), 0}
	f := modelFactor(e, m)
	s.trackAnim(e, id, m, f)
	s.entMu.Lock()
	a := s.anims[id]
	s.entMu.Unlock()
	ids := make([]int32, 0, len(m.Parts))
	parts := m.Parts
	if a != nil && a.on {
		ids, parts = s.viewAnimated(a, typ, base, pos, partRot.Yaw()), nil
	}
	for _, p := range parts {
		pid := s.spawnPart(typ, pos, partRot.Yaw())
		ids = append(ids, pid)

		js := jitem.Stack{Count: 1, ID: base, ItemModel: p.ItemModel}
		js.Add(jitem.CompItemModel)
		if a != nil {
			js = a.stack(base, p.ItemModel, 0, false)
		}
		w := s.packet()
		w.VarInt(pid)
		if s.dataEntry(w, edDisplayPosRotDur) {
			w.VarInt(3) // moves and turns are interpolated over 3 ticks, like the stand-in's
		}
		if s.dataEntry(w, edDisplayTranslation) {
			off := p.Offset.Mul(f)
			w.Float32(float32(off[0]))
			w.Float32(float32(off[1]))
			w.Float32(float32(off[2]))
		}
		if sc := f * max(p.Scale, 0); sc != 0 && sc != 1 || p.Scale == 0 && f != 1 {
			if p.Scale == 0 {
				sc = f
			}
			// An entity drawn at another size than its model (a projectile's Scale): every part
			// with it.
			if s.dataEntry(w, edDisplayScale) {
				w.Float32(float32(sc))
				w.Float32(float32(sc))
				w.Float32(float32(sc))
			}
		}
		q := q
		if r := p.Rotation; r != ([4]float32{}) {
			q = [4]float64{float64(r[0]), float64(r[1]), float64(r[2]), float64(r[3])}
		}
		if s.dataEntry(w, edDisplayLeftRotation) {
			w.Float32(float32(q[0]))
			w.Float32(float32(q[1]))
			w.Float32(float32(q[2]))
			w.Float32(float32(q[3]))
		}
		if s.dataEntry(w, edItemDisplayItem) {
			js.EncodeFor(w, s.items().proto)
		}
		if p.Display != 0 {
			if s.dataEntry(w, edItemDisplayContext) {
				w.Byte(p.Display)
			}
		}
		w.Byte(0xff)
		s.queue(v778.ClientboundPlaySetEntityData, w)
	}
	s.entMu.Lock()
	s.modelParts[id] = ids
	if s.modelDrawn == nil {
		s.modelDrawn = map[int32]drawnModel{}
	}
	s.modelDrawn[id] = drawnModel{m, f}
	s.entMu.Unlock()
	if a != nil && a.on && a.riding {
		s.sendPassengers(e.H())
	}
}

// spawnPart adds an item display at pos for a part of a model.
func (s *Session) spawnPart(typ int32, pos mgl64.Vec3, yaw float64) int32 {
	pid := s.clientEntityID()
	w := s.packet()
	w.VarInt(pid)
	w.UUID(uuid.New())
	w.VarInt(typ)
	w.Float64(pos[0])
	w.Float64(pos[1])
	w.Float64(pos[2])
	w.LpVec3(0, 0, 0)
	w.Angle(0)
	w.Angle(float32(yaw))
	w.Angle(float32(yaw))
	w.VarInt(0)
	s.queue(v778.ClientboundPlayAddEntity, w)
	s.setTrack(pid, pos, cube.Rotation{yaw, 0})
	return pid
}

// drawnModel is the model an entity is drawn as for a Java player, and the factor its parts
// were scaled by.
type drawnModel struct {
	m *EntityModel
	f float64
}

// modelFactor is what the parts of m are scaled by to draw e: the entity's scale over the
// scale the parts are made at.
func modelFactor(e world.Entity, m *EntityModel) float64 {
	sc, ok := e.(interface{ Scale() float64 })
	if !ok {
		return 1
	}
	base := m.Scale
	if base == 0 {
		base = 1
	}
	return sc.Scale() / base
}

// refreshModel draws e (Java id id) again if its model or scale changed since it was drawn. A
// mob loaded from disk (a saved Gubby) gets its component groups, and with them its scale and
// whether it is a baby, only on its first tick: drawn as it was when first seen, a Gubby kept
// scale 1 over the 0.6 its parts are made for (1.67 times too big), and babies the adult model.
func (s *Session) refreshModel(e world.Entity, id int32) {
	s.entMu.Lock()
	d, ok := s.modelDrawn[id]
	s.entMu.Unlock()
	if !ok {
		return
	}
	m := entityModelFor(e)
	if m == d.m && (m == nil || modelFactor(e, m) == d.f) {
		return
	}
	s.hideModel(id)
	s.viewModel(e, id, e.Position(), e.Rotation())
}

// yawQuat is the rotation by deg degrees about +Y as a quaternion (x, y, z, w).
func yawQuat(deg float64) [4]float64 {
	h := deg * math.Pi / 360
	return [4]float64{0, math.Sin(h), 0, math.Cos(h)}
}

// clientEntityID is a new Java entity id for an entity only the client has (a model part).
func (s *Session) clientEntityID() int32 {
	s.entMu.Lock()
	defer s.entMu.Unlock()
	s.nextEntityID++
	if s.nextEntityID == selfEntityID {
		s.nextEntityID++
	}
	return s.nextEntityID
}

// moveModel moves the parts of the model of the entity with Java id id along with it.
func (s *Session) moveModel(id int32, pos mgl64.Vec3, rot cube.Rotation, onGround bool) {
	if s.ridingModel(id) != nil {
		return // the client moves them; turnModel turns them
	}
	s.entMu.Lock()
	ids := s.modelParts[id]
	s.entMu.Unlock()
	for _, pid := range ids {
		s.syncEntity(pid, pos, cube.Rotation{rot.Yaw(), 0}, onGround)
	}
}

// hideModel removes the parts of the model of the entity with Java id id.
func (s *Session) hideModel(id int32) {
	s.entMu.Lock()
	a := s.anims[id]
	delete(s.anims, id)
	s.entMu.Unlock()
	if a != nil {
		s.stopEffects(a)
	}
	s.hideModelParts(id)
}

// hideModelParts is hideModel for a model about to be drawn again.
func (s *Session) hideModelParts(id int32) {
	s.entMu.Lock()
	ids := s.modelParts[id]
	delete(s.modelParts, id)
	delete(s.modelDrawn, id)
	for _, pid := range ids {
		delete(s.tracks, pid)
		delete(s.textModelIDs, pid)
	}
	s.entMu.Unlock()
	if len(ids) == 0 {
		return
	}
	w := s.packet()
	w.VarInt(int32(len(ids)))
	for _, pid := range ids {
		w.VarInt(pid)
	}
	s.queue(v778.ClientboundPlayRemoveEntities, w)
}

// SetModelItem shows part i of the model e is drawn as (RegisterEntityModel) as the item model
// itemModel to every Java player who sees e, until it is set again; "" shows the part's own item
// again. A model of item displays cannot flash red when hurt, for example: a red-tinted item
// model for a moment can stand in for it.
func SetModelItem(e world.Entity, i int, itemModel string) {
	javaSessions.Range(func(_, v any) bool {
		v.(*Session).setModelItem(e, i, itemModel)
		return true
	})
}

func (s *Session) setModelItem(e world.Entity, i int, itemModel string) {
	id, ok := s.entityID(e)
	if !ok {
		return
	}
	s.entMu.Lock()
	ids := s.modelParts[id]
	s.entMu.Unlock()
	if i < 0 || i >= len(ids) {
		return
	}
	if itemModel == "" {
		m := entityModelFor(e)
		if m == nil || i >= len(m.Parts) {
			return
		}
		itemModel = m.Parts[i].ItemModel
	}
	base, ok := javamap.ItemID("minecraft:paper", 0)
	if !ok {
		return
	}
	js := jitem.Stack{Count: 1, ID: base, ItemModel: itemModel}
	js.Add(jitem.CompItemModel)
	w := s.packet()
	w.VarInt(ids[i])
	if s.dataEntry(w, edItemDisplayItem) {
		js.EncodeFor(w, s.items().proto)
	}
	w.Byte(0xff)
	s.queue(v778.ClientboundPlaySetEntityData, w)
}
