package javasession

import (
	"cmp"
	"math"
	"sort"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/java/javamap"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/ezchr/delta/bedrockpack/anim"
	"github.com/ezchr/delta/bedrockpack/javapack"
	"github.com/ezchr/delta/bedrockpack/molang"
	jitem "github.com/ezchr/go-mcjava/item"
	"github.com/ezchr/go-mcjava/play"
	v778 "github.com/ezchr/go-mcjava/v778"
	"github.com/ezchr/go-mcjava/wire"
	"github.com/go-gl/mathgl/mgl64"
)

// Models converted from a Bedrock pack (github.com/ezchr/delta/bedrockpack), with the pack's own
// animations: one item display per part that moves.
//
// What is sent is as little as the motion allows. The animation is known ahead (anim.Ahead), so a
// part is sent where it will be up to two seconds later and the client interpolates the way there,
// as far as that straight way stays within animError of the animation: a bob costs a packet per
// swing, a steady spin one per third of a turn or more. A part that stands still costs nothing.
//
// The parts ride the entity's invisible stand-in where its passenger height is known
// (standInSeat): the client moves them with it, so a walking mob is the one move packet any mob
// is, and the parts are only told when it turns.
//
// Only the nearest models are animated, while their displays fit animMaxParts; the others, and
// those further than animRange, stand still: as the one display of the whole model, or, for a
// model without one, as their parts.

// ConvertedModel is the EntityModel of an entity converted by javapack.Convert (Result.Entities).
func ConvertedModel(e javapack.Entity) *EntityModel {
	m := &EntityModel{Yaw: 180, Tint: true}
	if e.Model != "" {
		m.Parts = []ModelPart{{ItemModel: e.Model, Offset: mgl64.Vec3(e.Translation), Scale: e.Scale, Rotation: e.Rotation}}
	}
	if e.Anim.Moves() {
		m.Anim = e.Anim
	} else if e.Anim.Emits() {
		m.Effects = e.Anim
	}
	return m
}

const (
	animRange     = 40.0 // blocks: closer models may be animated
	animRangeOut  = 48.0 // an animated model stays animated up to here
	animRankTicks = 10   // how often the models to animate are chosen again
	animError     = 0.02 // blocks a drawn part may be off at close range
	turnTicks     = 4    // how often the parts of a turning mob are turned, when they ride it
	hurtTint      = 0xff5a5a
	hurtTintTicks = 10
)

// animMaxParts is how many displays of animated models one player gets at most.
var animMaxParts = 200

// standInSeat is how high above a stand-in's feet its passengers sit, for the types whose parts
// ride them (the default attachment: the type's height).
var standInSeat = map[string]float64{"minecraft:creeper": 1.7}

// rides reports whether the parts of e's model ride its stand-in, and how high it seats them.
func rides(e world.Entity, m *EntityModel) (float64, bool) {
	if m == nil || m.Anim == nil || len(m.Anim.Parts) < 2 {
		return 0, false
	}
	typ, _ := javaTypeName(e)
	h, ok := standInSeat[typ]
	if sc, scaled := e.(interface{ Scale() float64 }); scaled {
		h *= sc.Scale()
	}
	return h, ok
}

// modelAnim is the state of a model with animations (or a tint) shown to a Java player.
type modelAnim struct {
	h     *world.EntityHandle
	m     *EntityModel
	f     float64 // modelFactor
	st    *anim.State
	on    bool // drawn as its parts
	want  bool
	play  *anim.Ahead
	rests bool // not animated for now
	// riding: the parts ride the stand-in, seat above its feet; yaw is the turn they were last
	// sent, turned when, and wantYaw where the mob looks now.
	riding       bool
	seat         float64
	yaw, wantYaw float64
	turned       int
	// to is where the stand-in of a riding model goes, if moves; sent when it last did.
	to     mgl64.Vec3
	ground bool
	moves  bool
	sent   int
	pos    mgl64.Vec3
	dist   float64
	tint   int // ticks of red left
	hurt   int
}

// trackAnim starts following a model that was just drawn.
func (s *Session) trackAnim(e world.Entity, id int32, m *EntityModel, f float64) {
	if m.Anim == nil && m.Effects == nil && !m.Tint {
		return
	}
	s.entMu.Lock()
	defer s.entMu.Unlock()
	if s.anims == nil {
		s.anims = map[int32]*modelAnim{}
	}
	a := s.anims[id]
	if a == nil || a.m != m {
		a = &modelAnim{h: e.H(), m: m}
		if am := cmp.Or(m.Anim, m.Effects); am != nil {
			a.st = am.Rig().NewState(uint64(id))
			if am.Emits() {
				s.emit(a)
			}
		}
		s.anims[id] = a
	}
	a.f, a.pos = f, e.Position()
	a.seat, a.riding = rides(e, m)
	if len(m.Parts) == 0 {
		a.on = true // it has no other look
	}
}

// viewAnimated draws an animated model's parts (viewModel's part loop for them).
func (s *Session) viewAnimated(a *modelAnim, typ, base int32, pos mgl64.Vec3, yaw float64) []int32 {
	a.play = anim.NewAhead(a.st, a.m.Anim.Parts, a.f)
	a.yaw, a.wantYaw = yaw, yaw
	posDur := int32(3)
	if a.riding {
		posDur = turnTicks
	}
	ids := make([]int32, 0, len(a.m.Anim.Parts))
	for i, p := range a.m.Anim.Parts {
		pid := s.spawnPart(typ, pos, yaw)
		ids = append(ids, pid)
		js := a.stack(base, p.Model, float32(p.Index), true)
		w := s.packet()
		w.VarInt(pid)
		if s.dataEntry(w, edDisplayPosRotDur) {
			w.VarInt(posDur)
		}
		s.writePose(w, a, anim.PartPose{}, a.play.Now(i))
		if s.dataEntry(w, edItemDisplayItem) {
			js.EncodeFor(w, s.items().proto)
		}
		w.Byte(0xff)
		s.queue(v778.ClientboundPlaySetEntityData, w)
	}
	return ids
}

// stack is the item a part of the model shows.
func (a *modelAnim) stack(base int32, model string, index float32, indexed bool) jitem.Stack {
	js := jitem.Stack{Count: 1, ID: base, ItemModel: model}
	js.Add(jitem.CompItemModel)
	if indexed {
		js.CustomModelData.Floats = append(js.CustomModelData.Floats, index)
	}
	if a.tint > 0 {
		// A pack made with hurt models shows its red ones on the flag; the colour is for one without.
		js.CustomModelData.Flags = append(js.CustomModelData.Flags, true)
		js.CustomModelData.Colors = append(js.CustomModelData.Colors, hurtTint)
	}
	if indexed || a.tint > 0 {
		js.Add(jitem.CompCustomModelData)
	}
	return js
}

// writePose writes what of the pose ps of a part is not as in was.
func (s *Session) writePose(w *wire.Writer, a *modelAnim, was, ps anim.PartPose) {
	if ps.T != was.T && s.dataEntry(w, edDisplayTranslation) {
		w.Float32(ps.T[0])
		w.Float32(ps.T[1] - float32(a.sits()))
		w.Float32(ps.T[2])
	}
	if ps.S != was.S && s.dataEntry(w, edDisplayScale) {
		w.Float32(ps.S[0])
		w.Float32(ps.S[1])
		w.Float32(ps.S[2])
	}
	if ps.Q != was.Q && s.dataEntry(w, edDisplayLeftRotation) {
		w.Float32(ps.Q[0])
		w.Float32(ps.Q[1])
		w.Float32(ps.Q[2])
		w.Float32(ps.Q[3])
	}
}

// sits is how high above the entity's feet its displays are.
func (a *modelAnim) sits() float64 {
	if a.riding {
		return a.seat
	}
	return 0
}

func (s *Session) bundle() { s.queue(v778.ClientboundPlayBundleDelimiter, s.packet()) }

// tickModels steps the animated models around the player, in the player's transaction.
func (s *Session) tickModels(tx *world.Tx, at mgl64.Vec3) {
	s.entMu.Lock()
	if len(s.anims) == 0 {
		s.entMu.Unlock()
		return
	}
	type item struct {
		id int32
		a  *modelAnim
	}
	list := make([]item, 0, len(s.anims))
	for id, a := range s.anims {
		list = append(list, item{id, a})
	}
	s.entMu.Unlock()
	s.animTick++
	rank := s.animTick%animRankTicks == 0
	if rank {
		for _, it := range list {
			it.a.dist = it.a.pos.Sub(at).Len()
		}
		sort.Slice(list, func(i, j int) bool {
			if list[i].a.dist != list[j].a.dist {
				return list[i].a.dist < list[j].a.dist
			}
			return list[i].id < list[j].id
		})
		parts := 0
		for _, it := range list {
			a := it.a
			a.want = false
			if a.m.Anim == nil {
				continue
			}
			limit := animRange
			if a.on {
				limit = animRangeOut
			}
			if parts += len(a.m.Anim.Parts); a.dist <= limit && parts <= animMaxParts {
				a.want = true
			}
		}
	}
	s.lockEffects() // the animations start some
	defer s.running.mu.Unlock()
	for _, it := range list {
		a := it.a
		if a.hurt > 0 {
			a.hurt--
		}
		if a.tint > 0 {
			if a.tint--; a.tint == 0 {
				s.sendModelItems(it.id, a)
			}
		}
		if a.m.Effects != nil {
			if e, ok := a.h.Entity(tx); ok {
				pos := e.Position()
				if a.dist = pos.Sub(at).Len(); a.dist <= effectRange {
					a.inputs(tx, e, pos, 0.05)
					a.st.Step(0.05)
				}
				a.pos = pos
			}
			continue
		}
		if a.m.Anim == nil || (!a.on && !a.want && !rank) {
			continue
		}
		e, ok := a.h.Entity(tx)
		if !ok {
			continue
		}
		pos := e.Position()
		if a.on && a.riding {
			if a.moves && s.animTick-a.sent >= standInTicks {
				s.sendStandIn(it.id, a, standInTicks)
			}
			s.turnModel(it.id, a)
		}
		if !a.want && (!a.on || len(a.m.Parts) == 0) {
			a.pos, a.rests = pos, true
			continue
		}
		a.inputs(tx, e, pos, 0.05)
		a.pos = pos
		if a.on != a.want {
			// Its other displays: in one bundle, so the client never draws both or neither.
			a.on = a.want
			s.bundle()
			s.hideModelParts(it.id)
			s.viewModel(e, it.id, pos, e.Rotation())
			s.bundle()
			continue
		}
		s.stepModel(it.id, a)
	}
}

// stepModel advances the animation and sends the parts that need it their next way.
func (s *Session) stepModel(id int32, a *modelAnim) {
	s.entMu.Lock()
	ids := s.modelParts[id]
	s.entMu.Unlock()
	if len(ids) != len(a.m.Anim.Parts) || a.play == nil {
		return
	}
	if a.rests {
		a.rests = false
		a.play.Rest()
	}
	// How far off a part may be, from where the player stands.
	allow := animError * math.Max(1, a.dist/6)
	a.play.Step(allow, func(i int, from, to anim.PartPose, dur int, newDur bool) {
		w := s.packet()
		w.VarInt(ids[i])
		if s.dataEntry(w, edDisplayInterpStart) {
			w.VarInt(0)
		}
		if newDur && s.dataEntry(w, edDisplayInterpDur) {
			w.VarInt(int32(dur))
		}
		s.writePose(w, a, from, to)
		w.Byte(0xff)
		s.queue(v778.ClientboundPlaySetEntityData, w)
	})
}

// standInTicks is how often the stand-in of a riding model is moved: the update interval of most
// mobs. An entity may tell its viewers of a move every tick (entity.Movement).
const standInTicks = 3

// sendStandIn moves the stand-in of a riding model, over ticks ticks. Nobody sees it turn.
func (s *Session) sendStandIn(id int32, a *modelAnim, ticks int) {
	a.moves, a.sent = false, s.animTick
	s.syncEntitySteps(id, a.to, cube.Rotation{}, 0, a.ground, ticks)
}

// turnModel turns the parts of a model that ride its stand-in the way the mob looks: passengers
// move with their vehicle, but do not turn with it.
func (s *Session) turnModel(id int32, a *modelAnim) {
	if s.animTick-a.turned < turnTicks || angleByte(a.yaw) == angleByte(a.wantYaw) {
		return
	}
	a.turned, a.yaw = s.animTick, a.wantYaw
	s.entMu.Lock()
	ids := s.modelParts[id]
	s.entMu.Unlock()
	for _, pid := range ids {
		w := s.packet()
		play.MoveEntityRot(w, s.ver, &play.Move{ID: pid, Yaw: angleByte(a.yaw)})
		s.queue(v778.ClientboundPlayMoveEntityRot, w)
	}
}

// ridingModel is the model animation of the entity with Java id id, if its parts ride it.
func (s *Session) ridingModel(id int32) *modelAnim {
	s.entMu.Lock()
	defer s.entMu.Unlock()
	if a := s.anims[id]; a != nil && a.riding && a.on {
		return a
	}
	return nil
}

// inputs tells the animations about the entity.
func (a *modelAnim) inputs(tx *world.Tx, e world.Entity, pos mgl64.Vec3, dt float64) {
	in := &a.st.In
	d := pos.Sub(a.pos)
	h := math.Hypot(d[0], d[2])
	if h > 1 { // a teleport
		h, d[1] = 0, 0
	}
	in.GroundSpeed = in.GroundSpeed*0.7 + h/dt*0.3
	in.VerticalSpeed = in.VerticalSpeed*0.7 + d[1]/dt*0.3
	if in.GroundSpeed < 0.05 {
		in.GroundSpeed = 0
	}
	if math.Abs(in.VerticalSpeed) < 0.05 {
		in.VerticalSpeed = 0
	}
	if g, ok := mobAs[interface{ OnGround() bool }](e); ok {
		in.OnGround = g.OnGround()
	} else {
		in.OnGround = d[1] == 0
	}
	_, in.InWater = tx.Liquid(cube.PosFromVec3(pos))
	body, head := entityYaws(e, e.Rotation())
	in.BodyYaw, in.HeadYaw, in.HeadPitch = body, math.Remainder(head-body, 360), e.Rotation().Pitch()
	in.BodyPitch = in.HeadPitch
	if v, ok := mobAs[mobVariant](e); ok {
		in.Variant = float64(v.Variant())
	}
	if v, ok := mobAs[mobMarkVariant](e); ok {
		in.MarkVariant = float64(v.MarkVariant())
	}
	if v, ok := mobAs[interface{ Health() float64 }](e); ok {
		in.Health = v.Health()
	}
	in.HurtTime = float64(a.hurt)
	in.Flag = func(q molang.Query) bool {
		switch q {
		case molang.QIsAlive:
			v, ok := mobAs[interface{ Dead() bool }](e)
			return !ok || !v.Dead()
		case molang.QIsIgnited:
			return mobBool(e, mobIgnited.Ignited)
		case molang.QIsBaby:
			return mobBool(e, mobBaby.Baby)
		case molang.QIsCharged:
			return mobBool(e, mobCharged.Charged)
		case molang.QIsPowered:
			return mobBool(e, mobPowered.Powered)
		case molang.QIsAngry:
			return mobBool(e, mobAngry.Angry)
		case molang.QIsSitting:
			return mobBool(e, mobSitting.Sitting)
		case molang.QIsTamed:
			return mobBool(e, mobTamed.Tamed)
		case molang.QIsSheared:
			return mobBool(e, mobSheared.Sheared)
		case molang.QIsSaddled:
			return mobBool(e, mobSaddled.Saddled)
		case molang.QIsSneaking:
			return mobBool(e, mobSneaking.Sneaking)
		case molang.QIsShaking:
			return mobBool(e, mobShaking.Shaking)
		case molang.QIsOnFire:
			return onFire(e)
		}
		return false
	}
	in.Prop = func(name string) (float64, bool) {
		p, ok := mobAs[mobProperties](e)
		if !ok {
			return 0, false
		}
		switch v := p.ActorProperties()[name].(type) {
		case bool:
			return b2f(v), true
		case int32:
			return float64(v), true
		case float32:
			return float64(v), true
		case string:
			return molang.Intern(v), true
		}
		return 0, false
	}
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// flashModel turns a converted model red for a moment: its stand-in, which is invisible, gets the
// client's own hurt flash instead of it.
func (s *Session) flashModel(id int32) {
	s.entMu.Lock()
	a := s.anims[id]
	s.entMu.Unlock()
	if a == nil || !a.m.Tint {
		return
	}
	was := a.tint
	a.tint, a.hurt = hurtTintTicks, hurtTintTicks
	if was == 0 {
		s.sendModelItems(id, a)
	}
}

// sendModelItems sends a model's displays their items again (its tint changed).
func (s *Session) sendModelItems(id int32, a *modelAnim) {
	base, ok := javamap.ItemID("minecraft:paper", 0)
	if !ok {
		return
	}
	s.entMu.Lock()
	ids := s.modelParts[id]
	s.entMu.Unlock()
	for i, pid := range ids {
		var js jitem.Stack
		if a.on {
			if i >= len(a.m.Anim.Parts) {
				return
			}
			p := a.m.Anim.Parts[i]
			js = a.stack(base, p.Model, float32(p.Index), true)
		} else {
			if i >= len(a.m.Parts) {
				return
			}
			js = a.stack(base, a.m.Parts[i].ItemModel, 0, false)
		}
		w := s.packet()
		w.VarInt(pid)
		if s.dataEntry(w, edItemDisplayItem) {
			js.EncodeFor(w, s.items().proto)
		}
		w.Byte(0xff)
		s.queue(v778.ClientboundPlaySetEntityData, w)
	}
}
