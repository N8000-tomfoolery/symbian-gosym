package streampb

import "hash/crc32"

// NewChunk makes chunk seq with size bytes of a pattern that depends on seq, and its CRC-32.
func NewChunk(seq, size int) *Chunk {
	d := make([]byte, size)
	for i := range d {
		d[i] = byte(seq*31 + i*7)
	}
	return &Chunk{Seq: int32(seq), Data: d, Crc32: crc32.ChecksumIEEE(d)}
}

// Valid reports whether the chunk's data matches its CRC-32.
func (c *Chunk) Valid() bool { return crc32.ChecksumIEEE(c.GetData()) == c.GetCrc32() }

// Expected reports whether the chunk is exactly NewChunk(seq, size).
func (c *Chunk) Expected(seq, size int) bool {
	if int(c.GetSeq()) != seq || len(c.GetData()) != size || !c.Valid() {
		return false
	}
	for i, b := range c.GetData() {
		if b != byte(seq*31+i*7) {
			return false
		}
	}
	return true
}
