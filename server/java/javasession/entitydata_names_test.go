package javasession

import "github.com/ezchr/go-mcjava/version"

// newestIndex is the index of f in the newest version, which the tests read back.
func newestIndex(f edField) byte {
	i, _, _ := version.Newest.EntityDataField(f.class, f.field)
	return i
}

func newestSer(name string) int32 { return version.Newest.EntityDataSerializer(name) }

var (
	dataCustomName         = newestIndex(edEntityCustomName)
	dataCustomNameVisible  = newestIndex(edEntityCustomNameVisible)
	dataSilent             = newestIndex(edEntitySilent)
	dataFireworkItem       = newestIndex(edFireworkItem)
	dataFireworkAttachedTo = newestIndex(edFireworkAttached)

	dataTypeByte               = newestSer("BYTE")
	dataTypeBoolean            = newestSer("BOOLEAN")
	dataTypeItemStack          = newestSer("ITEM_STACK")
	dataTypeOptComponent       = newestSer("OPTIONAL_COMPONENT")
	dataTypeOptUnsignedInt     = newestSer("OPTIONAL_UNSIGNED_INT")
	dataTypeOptionalBlockState = newestSer("OPTIONAL_BLOCK_STATE")
)
