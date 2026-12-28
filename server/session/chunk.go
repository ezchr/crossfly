package session

import (
	"bytes"

	"github.com/cespare/xxhash/v2"
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/df-mc/dragonfly/server/world/chunk"
	"github.com/sandertv/gophertunnel/minecraft/nbt"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// subChunkRequests is set to true to enable the sub-chunk request system. This can (likely) cause unexpected issues,
// but also solves issues with block entities such as item frames and lecterns as of v1.19.10.
const subChunkRequests = true

const (
	// pendingBlobThreshold is the maximum number of pending client-cache blobs before terrain payloads fall back to
	// being sent inline until client acknowledgements free space.
	pendingBlobThreshold = 4096
	// maxOpenChunkTransactions is the number of sub-chunk responses that may be awaiting blob statuses before terrain
	// is sent inline. Clients that send statuses stay far below this, even with a latency of several seconds.
	maxOpenChunkTransactions = 256
)

// ViewChunk ...
func (s *Session) ViewChunk(pos world.ChunkPos, dim world.Dimension, blockEntities map[cube.Pos]world.Block, c *chunk.Chunk) {
	defer s.showBlockPreviews(pos.X(), pos.Z(), -2048, 2047)
	if !subChunkRequests {
		if s.conn.ClientCacheEnabled() {
			s.sendBlobHashes(pos, dim, c, blockEntities)
		} else {
			s.sendNetworkChunk(pos, dim, c, blockEntities)
		}
		return
	}

	biomes := chunk.EncodeBiomes(c, chunk.NetworkEncoding)
	pk := &packet.LevelChunk{
		Dimension:     s.dimensionID(dim),
		SubChunkCount: 0,
		Position:      protocol.ChunkPos(pos),
		SubChunkLimit: protocol.Option(s.subChunkLimit(pos, c)),
	}
	if hash, ok := s.trackBlob(biomes); ok {
		pk.CacheEnabled = true
		pk.BlobHashes = []uint64{hash}
		pk.RawPayload = borderPayload(c, s.ignoreBorders.Load())
	} else {
		pk.RawPayload = append(biomes, borderPayload(c, s.ignoreBorders.Load())...)
	}
	s.writePacket(pk)
}

// ViewSubChunks ...
func (s *Session) ViewSubChunks(centre world.SubChunkPos, offsets []protocol.SubChunkOffset, tx *world.Tx) {
	r := tx.Range()
	// Until sendChunks handles a world switch, the chunk loader holds columns owned by the previous world of the player.
	switched := s.chunkLoader.World() != tx.World()

	entries := make([]protocol.SubChunkEntry, 0, len(offsets))
	transaction := make(map[uint64]struct{})
	heightMaps := make(map[*chunk.Chunk]chunk.SubChunkHeightMaps, 1)
	seen := make(map[protocol.SubChunkOffset]struct{}, len(offsets))
	for _, offset := range offsets {
		if _, ok := seen[offset]; ok {
			// Encoding a sub-chunk is expensive, so only do it once per request.
			continue
		}
		seen[offset] = struct{}{}

		ind := int16(centre.Y()) + int16(offset[1]) - int16(r[0])>>4
		if ind < 0 || ind > int16(r.Height()>>4) {
			entries = append(entries, protocol.SubChunkEntry{Result: protocol.SubChunkResultIndexOutOfBounds, Offset: offset})
			continue
		}
		var col *world.Column
		if !switched {
			col, _ = s.chunkLoader.Chunk(world.ChunkPos{
				centre.X() + int32(offset[0]),
				centre.Z() + int32(offset[2]),
			})
		}
		if col == nil {
			entries = append(entries, protocol.SubChunkEntry{Result: protocol.SubChunkResultChunkNotFound, Offset: offset})
			continue
		}
		maps, ok := heightMaps[col.Chunk]
		if !ok {
			maps = chunk.NewSubChunkHeightMaps(col.Chunk)
			heightMaps[col.Chunk] = maps
		}
		entries = append(entries, s.subChunkEntry(offset, ind, col, maps, transaction))
	}
	if s.conn.ClientCacheEnabled() && len(transaction) > 0 {
		s.blobMu.Lock()
		s.openChunkTransactions = append(s.openChunkTransactions, transaction)
		s.blobMu.Unlock()
	}
	dim, _ := world.DimensionID(tx.World().Dimension())
	s.writePacket(&packet.SubChunk{
		Dimension:       int32(dim),
		Position:        protocol.SubChunkPos(centre),
		CacheEnabled:    s.conn.ClientCacheEnabled(),
		SubChunkEntries: entries,
	})
	for _, offset := range offsets {
		y := int(centre.Y()) + int(offset[1])
		s.showBlockPreviews(centre.X()+int32(offset[0]), centre.Z()+int32(offset[2]), y<<4, (y<<4)+15)
	}
}

func (s *Session) subChunkEntry(offset protocol.SubChunkOffset, ind int16, col *world.Column, heightMaps chunk.SubChunkHeightMaps, transaction map[uint64]struct{}) protocol.SubChunkEntry {
	subMapType, subMapData := heightMaps.At(ind)

	sub := col.Sub()[ind]
	if sub.Empty() {
		return protocol.SubChunkEntry{
			Result:              protocol.SubChunkResultSuccessAllAir,
			HeightMapType:       subMapType,
			HeightMapData:       subMapData,
			RenderHeightMapType: subMapType,
			RenderHeightMapData: subMapData,
			Offset:              offset,
		}
	}

	serialisedSubChunk := chunk.EncodeSubChunk(col.Chunk, chunk.NetworkEncoding, int(ind))

	blockEntityBuf := bytes.NewBuffer(nil)
	enc := nbt.NewEncoderWithEncoding(blockEntityBuf, nbt.NetworkLittleEndian)
	for pos, b := range col.BlockEntities {
		if n, ok := b.(world.NBTer); ok && col.SubIndex(int16(pos.Y())) == ind {
			d := world.NetworkNBT(n)
			if d == nil {
				continue // a block entity with nothing to send (the block update path skips these too)
			}
			d["x"], d["y"], d["z"] = int32(pos[0]), int32(pos[1]), int32(pos[2])
			_ = enc.Encode(d)
		}
	}

	entry := protocol.SubChunkEntry{
		Result:              protocol.SubChunkResultSuccess,
		RawPayload:          protocol.Option(append(serialisedSubChunk, blockEntityBuf.Bytes()...)),
		HeightMapType:       subMapType,
		HeightMapData:       subMapData,
		RenderHeightMapType: subMapType,
		RenderHeightMapData: subMapData,
		Offset:              offset,
	}
	if hash, ok := s.trackBlob(serialisedSubChunk); ok {
		transaction[hash] = struct{}{}

		entry.BlobHash = protocol.Option(hash)
		entry.RawPayload = protocol.Option(blockEntityBuf.Bytes())
	}
	return entry
}

// dimensionID returns the dimension ID of the world that the session is in.
func (s *Session) dimensionID(dim world.Dimension) int32 {
	d, _ := world.DimensionID(dim)
	return int32(d)
}

// sendBlobHashes sends chunk blob hashes of the data of the chunk and stores the data in a map of blobs. Only
// data that the client doesn't yet have will be sent over the network.
func (s *Session) sendBlobHashes(pos world.ChunkPos, dim world.Dimension, c *chunk.Chunk, blockEntities map[cube.Pos]world.Block) {
	var (
		data   = chunk.Encode(c, chunk.NetworkEncoding)
		count  = uint32(len(data.SubChunks))
		blobs  = append(data.SubChunks, data.Biomes)
		hashes = make([]uint64, len(blobs))
		m      = make(map[uint64]struct{}, len(blobs))
	)
	for i, blob := range blobs {
		h := xxhash.Sum64(blob)
		hashes[i], m[h] = h, struct{}{}
	}

	s.blobMu.Lock()
	if len(s.blobs) >= pendingBlobThreshold || len(s.openChunkTransactions) >= maxOpenChunkTransactions {
		s.blobMu.Unlock()
		s.sendNetworkChunk(pos, dim, c, blockEntities)
		return
	}
	s.openChunkTransactions = append(s.openChunkTransactions, m)
	for i := range hashes {
		s.blobs[hashes[i]] = blobs[i]
	}
	s.blobMu.Unlock()

	// The border block count and columns.
	raw := bytes.NewBuffer(append(make([]byte, 0, 32), borderPayload(c, s.ignoreBorders.Load())...))
	enc := nbt.NewEncoderWithEncoding(raw, nbt.NetworkLittleEndian)
	for bp, b := range blockEntities {
		if n, ok := b.(world.NBTer); ok {
			d := world.NetworkNBT(n)
			if d == nil {
				continue // a block entity with nothing to send (the block update path skips these too)
			}
			d["x"], d["y"], d["z"] = int32(bp[0]), int32(bp[1]), int32(bp[2])
			_ = enc.Encode(d)
		}
	}

	s.writePacket(&packet.LevelChunk{
		Dimension:     s.dimensionID(dim),
		Position:      protocol.ChunkPos{pos.X(), pos.Z()},
		SubChunkCount: count,
		CacheEnabled:  true,
		BlobHashes:    hashes,
		RawPayload:    raw.Bytes(),
	})
}

// sendNetworkChunk sends a network encoded chunk to the client.
func (s *Session) sendNetworkChunk(pos world.ChunkPos, dim world.Dimension, c *chunk.Chunk, blockEntities map[cube.Pos]world.Block) {
	data := chunk.Encode(c, chunk.NetworkEncoding)
	chunkBuf := bytes.NewBuffer(nil)
	for _, s := range data.SubChunks {
		_, _ = chunkBuf.Write(s)
	}
	_, _ = chunkBuf.Write(data.Biomes)

	// The border block count and columns.
	_, _ = chunkBuf.Write(borderPayload(c, s.ignoreBorders.Load()))

	enc := nbt.NewEncoderWithEncoding(chunkBuf, nbt.NetworkLittleEndian)
	for bp, b := range blockEntities {
		if n, ok := b.(world.NBTer); ok {
			d := world.NetworkNBT(n)
			if d == nil {
				continue // a block entity with nothing to send (the block update path skips these too)
			}
			d["x"], d["y"], d["z"] = int32(bp[0]), int32(bp[1]), int32(bp[2])
			_ = enc.Encode(d)
		}
	}

	s.writePacket(&packet.LevelChunk{
		Dimension:     s.dimensionID(dim),
		Position:      protocol.ChunkPos{pos.X(), pos.Z()},
		SubChunkCount: uint32(len(data.SubChunks)),
		RawPayload:    append([]byte(nil), chunkBuf.Bytes()...),
	})
}

// trackBlob returns the hash to advertise for blob, or false if the payload must be sent inline.
func (s *Session) trackBlob(blob []byte) (uint64, bool) {
	if !s.conn.ClientCacheEnabled() {
		return 0, false
	}
	hash := xxhash.Sum64(blob)
	s.blobMu.Lock()
	defer s.blobMu.Unlock()
	if len(s.openChunkTransactions) >= maxOpenChunkTransactions {
		return 0, false
	}
	if _, ok := s.blobs[hash]; !ok && len(s.blobs) >= pendingBlobThreshold {
		return 0, false
	}
	s.blobs[hash] = blob
	return hash, true
}

// subChunkLimit is how many sub-chunks of the chunk at pos the client is told
// to ask for: up to its highest filled one, but never fewer than it was told
// before. Clients only ask for sub-chunks up to the limit and keep what they
// had above it, so a chunk emptied from the top (a structure pasted and then
// undone) would otherwise keep its old blocks floating on the client.
func (s *Session) subChunkLimit(pos world.ChunkPos, c *chunk.Chunk) int32 {
	n := int32(c.HighestFilledSubChunk())
	s.blobMu.Lock()
	defer s.blobMu.Unlock()
	if s.subLimits == nil {
		s.subLimits = make(map[world.ChunkPos]int32)
	}
	if prev := s.subLimits[pos]; prev > n {
		n = prev
	}
	s.subLimits[pos] = n
	return n
}

// borderPayload returns the border block section of a LevelChunk payload: the number of columns of the chunk that
// hold a border block, then one byte per column, x | z<<4 (BDS LevelChunk::serializeBorderBlocks). The client
// makes these columns walls over the full height of the world.
func borderPayload(c *chunk.Chunk, ignore bool) []byte {
	if ignore {
		return []byte{0} // a world builder walks through border columns
	}
	cols := world.BorderColumns(c)
	return append([]byte{byte(len(cols))}, cols...)
}
