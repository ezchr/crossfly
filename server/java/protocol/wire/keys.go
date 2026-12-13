package wire

import (
	"crypto/aes"
	"errors"

	"github.com/df-mc/dragonfly/server/java/protocol/internal/cfb8"
)

// EnableEncryptionKeys starts AES/CFB8 with a key and IV per direction (Java 26.4 and later: the
// keys come from the X25519 key exchange, see server/keyexchange.go). Bytes already buffered from
// the network are decrypted too.
func (c *Conn) EnableEncryptionKeys(inKey, inIV, outKey, outIV []byte) error {
	if len(inKey) != 16 || len(outKey) != 16 || len(inIV) != 16 || len(outIV) != 16 {
		return errors.New("wire: keys and IVs must be 16 bytes")
	}
	in, err := aes.NewCipher(inKey)
	if err != nil {
		return err
	}
	out, err := aes.NewCipher(outKey)
	if err != nil {
		return err
	}
	c.rmu.Lock()
	c.wmu.Lock()
	defer c.wmu.Unlock()
	defer c.rmu.Unlock()
	if err := c.bw.Flush(); err != nil {
		return err
	}
	c.encrypt = cfb8.NewCFB8Encrypt(out, outIV)
	c.decrypt = cfb8.NewCFB8Decrypt(in, inIV)
	if n := c.br.Buffered(); n > 0 {
		pending, _ := c.br.Peek(n)
		c.decrypt.XORKeyStream(pending, pending)
	}
	return nil
}
