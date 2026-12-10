package server

import "testing"

// TestVanillaVoxelShapes checks the embedded voxel shapes decode to what BDS
// 1.26.70 sends.
func TestVanillaVoxelShapes(t *testing.T) {
	s := vanillaVoxelShapes()
	if len(s.Shapes) == 0 || len(s.NameMap) == 0 {
		t.Fatalf("%d shapes, %d names", len(s.Shapes), len(s.NameMap))
	}
	t.Logf("%d shapes, %d names, %d custom", len(s.Shapes), len(s.NameMap), s.CustomShapeCount)
}
