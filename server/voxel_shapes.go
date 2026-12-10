package server

import (
	"bytes"
	_ "embed"
	"fmt"
	"sync"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// voxelShapes2259 is the VoxelShapes packet body BDS 1.26.70.3 (protocol
// 2259) sends before StartGame. gophertunnel sends the shapes the server puts
// in GameData.VoxelShapes; with none, the client cannot resolve the voxel
// shapes blocks refer to (the new wool and concrete stairs and slabs, calcite,
// snow and packed ice bricks and more): it logs invalid voxel shape handles
// and those blocks lose their collision.
//
//go:embed voxel_shapes_2259.bin
var voxelShapes2259 []byte

// vanillaVoxelShapes are the voxel shapes sent to players, decoded once.
var vanillaVoxelShapes = sync.OnceValue(func() protocol.VoxelShapes {
	var pk packet.VoxelShapes
	r := bytes.NewReader(voxelShapes2259)
	pk.Marshal(protocol.NewReader(r, 0, false))
	if r.Len() != 0 {
		panic(fmt.Sprintf("voxel_shapes_2259.bin: %d bytes left after decoding", r.Len()))
	}
	return protocol.VoxelShapes{Shapes: pk.Shapes, NameMap: pk.NameMap, CustomShapeCount: pk.CustomShapeCount}
})
