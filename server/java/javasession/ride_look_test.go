package javasession

import (
	"context"
	"log/slog"
	"testing"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/entity"
	"github.com/df-mc/dragonfly/server/player"
	"github.com/df-mc/dragonfly/server/world"
	v778 "github.com/ezchr/go-mcjava/v778"
	"github.com/ezchr/go-mcjava/version"
	"github.com/ezchr/go-mcjava/wire"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/google/uuid"
)

// lookInput is one MoveInput a lookVehicle got.
type lookInput struct {
	move       mgl64.Vec2
	yaw, pitch float32
}

type lookBehaviour struct {
	rider  *world.EntityHandle
	inputs []lookInput
}

func (*lookBehaviour) Tick(*entity.Ent, *world.Tx) *entity.Movement { return nil }

// lookVehicle is a server-steered vehicle (as the Rainbow Carpet) that keeps every MoveInput.
type lookVehicle struct{ *entity.Ent }

func (v *lookVehicle) b() *lookBehaviour                          { return v.Behaviour().(*lookBehaviour) }
func (v *lookVehicle) SeatPositions() []mgl64.Vec3                { return []mgl64.Vec3{{}} }
func (v *lookVehicle) NextFreeSeatIndex(mgl64.Vec3) (int, bool)   { return 0, v.b().rider == nil }
func (v *lookVehicle) ControllingRider() *world.EntityHandle      { return v.b().rider }
func (v *lookVehicle) ControllingSeatIndex() int                  { return 0 }
func (v *lookVehicle) AddRider(r *world.EntityHandle, _ int) bool { v.b().rider = r; return true }
func (v *lookVehicle) RemoveRider(*world.EntityHandle)            { v.b().rider = nil }
func (v *lookVehicle) Riders() []entity.RiderSeat {
	if r := v.b().rider; r != nil {
		return []entity.RiderSeat{{Handle: r}}
	}
	return nil
}
func (v *lookVehicle) MoveInput(m mgl64.Vec2, yaw, pitch float32) {
	v.b().inputs = append(v.b().inputs, lookInput{m, yaw, pitch})
}

type lookVehicleType struct{}

func (lookVehicleType) Open(tx *world.Tx, h *world.EntityHandle, d *world.EntityData) world.Entity {
	return &lookVehicle{Ent: entity.Open(tx, h, d)}
}
func (lookVehicleType) EncodeEntity() string                        { return "test:look_vehicle" }
func (lookVehicleType) BBox(world.Entity) cube.BBox                 { return cube.Box(-0.4, 0, -0.4, 0.4, 0.2, 0.4) }
func (lookVehicleType) DecodeNBT(map[string]any, *world.EntityData) {}
func (lookVehicleType) EncodeNBT(*world.EntityData) map[string]any  { return nil }

// TestRiderLookSteersEveryMove: a Java rider sends its keys (player_input) only when they change
// and its look in every move packet. Each look reaches the vehicle with the keys held, so a
// server-steered vehicle turns with the rider's view while a key stays down.
func TestRiderLookSteersEveryMove(t *testing.T) {
	w := world.Config{Entities: entity.DefaultRegistry}.New()
	t.Cleanup(func() { _ = w.Close() })
	s := mobTestSession()
	s.ver = version.Newest
	s.log = slog.New(slog.DiscardHandler)
	var vh *world.EntityHandle
	mounted := false
	_, _ = world.Call(context.Background(), w, func(tx *world.Tx) (struct{}, error) {
		pos := mgl64.Vec3{0.5, 10, 0.5}
		p := tx.AddEntity(world.EntitySpawnOpts{Position: pos}.New(player.Type, player.Config{
			Name: "Rider", UUID: uuid.New(), GameMode: world.GameModeSurvival, Health: 20, MaxHealth: 20, Position: pos,
		})).(*player.Player)
		vh = world.EntitySpawnOpts{Position: pos}.New(lookVehicleType{}, lookConfig{})
		v := tx.AddEntity(vh).(*lookVehicle)
		p.MountEntity(tx, v, 0)
		mounted = p.RidingEntityHandle() == vh
		s.ent = p.H()
		return struct{}{}, nil
	})
	if !mounted {
		t.Fatal("not mounted")
	}
	// Riders never answer the teleports that move them: the look must still steer.
	s.pendingTeleport.Store(1)
	keys := &wire.Writer{}
	keys.Byte(inputForward)
	feed(t, s, v778.ServerboundPlayPlayerInput, keys)
	for _, yaw := range []float32{10, 45, 90} {
		rot := &wire.Writer{}
		rot.Float32(yaw)
		rot.Float32(20)
		rot.Byte(0)
		feed(t, s, v778.ServerboundPlayMovePlayerRot, rot)
	}
	var in []lookInput
	_, _ = world.Call(context.Background(), w, func(tx *world.Tx) (struct{}, error) {
		if e, ok := vh.Entity(tx); ok {
			in = append(in, e.(*lookVehicle).b().inputs...)
		}
		return struct{}{}, nil
	})
	if len(in) < 4 {
		t.Fatalf("vehicle got %d inputs, want the keys and 3 looks: %v", len(in), in)
	}
	if last := in[len(in)-1]; last.move != (mgl64.Vec2{0, 1}) || last.yaw != 90 || last.pitch != 20 {
		t.Fatalf("last input %+v, want forwards at yaw 90 pitch 20", last)
	}
}

type lookConfig struct{}

func (lookConfig) Apply(d *world.EntityData) { d.Data = &lookBehaviour{} }
