package chunk

import "github.com/sandertv/gophertunnel/minecraft/protocol"

// SubChunkHeightMaps holds the height map of a Chunk, prepared once for the
// network height maps of several of its sub chunks. It must be created again
// after editing the Chunk.
type SubChunkHeightMaps struct {
	c               *Chunk
	heights         HeightMap
	lowest, highest int16
}

// NewSubChunkHeightMaps prepares the height map of c.
func NewSubChunkHeightMaps(c *Chunk) SubChunkHeightMaps {
	heights := c.HeightMap()
	lowest := c.SubIndex(heights[0])
	highest := lowest
	for _, y := range heights[1:] {
		index := c.SubIndex(y)
		lowest, highest = min(lowest, index), max(highest, index)
	}
	return SubChunkHeightMaps{c: c, heights: heights, lowest: lowest, highest: highest}
}

// At returns the height map type of the sub chunk at the index passed, and its
// heights if the type is protocol.HeightMapDataHasData.
func (m SubChunkHeightMaps) At(index int16) (byte, protocol.Optional[protocol.HeightMap]) {
	var none protocol.Optional[protocol.HeightMap]
	switch {
	case index < m.lowest:
		return protocol.HeightMapDataTooHigh, none
	case index > m.highest:
		return protocol.HeightMapDataTooLow, none
	}
	var heights protocol.HeightMap
	for z := uint8(0); z < 16; z++ {
		for x := uint8(0); x < 16; x++ {
			y := m.heights.At(x, z)
			columnIndex := m.c.SubIndex(y)
			switch {
			case columnIndex > index:
				heights[z][x] = 16
			case columnIndex < index:
				heights[z][x] = -1
			default:
				heights[z][x] = int8(y - m.c.SubY(columnIndex))
			}
		}
	}
	return protocol.HeightMapDataHasData, protocol.Option(heights)
}
