package store

// Bitmap holds one bit per segment index, least significant bit first:
// bit i is byte i/8, mask 1<<(i%8). It is the on-disk format of
// segments_done and is shared with the engine.
type Bitmap []byte

// NewBitmap returns a zeroed bitmap for n bits.
func NewBitmap(n int) Bitmap {
	return make(Bitmap, (n+7)/8)
}

// Set sets bit i. It panics when i is out of range, like a slice index.
func (b Bitmap) Set(i int) {
	b[i/8] |= 1 << (i % 8)
}

// Clear clears bit i.
func (b Bitmap) Clear(i int) {
	b[i/8] &^= 1 << (i % 8)
}

// Has reports whether bit i is set. Out of range bits are not set.
func (b Bitmap) Has(i int) bool {
	if i < 0 || i/8 >= len(b) {
		return false
	}
	return b[i/8]&(1<<(i%8)) != 0
}

// Count returns the number of set bits.
func (b Bitmap) Count() int {
	n := 0
	for _, x := range b {
		for ; x != 0; x &= x - 1 {
			n++
		}
	}
	return n
}

// Clone returns a copy that shares no memory with b.
func (b Bitmap) Clone() Bitmap {
	return append(Bitmap(nil), b...)
}
