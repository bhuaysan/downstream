package store_test

import (
	"bytes"
	"testing"

	"downstream/internal/store"
)

func TestNewBitmapSize(t *testing.T) {
	tests := []struct {
		bits    int
		wantLen int
	}{
		{0, 0},
		{1, 1},
		{7, 1},
		{8, 1},
		{9, 2},
		{16, 2},
		{17, 3},
		{1000, 125},
	}
	for _, tt := range tests {
		b := store.NewBitmap(tt.bits)
		if len(b) != tt.wantLen {
			t.Errorf("len(NewBitmap(%d)) = %d, want %d", tt.bits, len(b), tt.wantLen)
		}
		if b.Count() != 0 {
			t.Errorf("NewBitmap(%d).Count() = %d, want 0", tt.bits, b.Count())
		}
	}
}

func TestBitmapLayoutLSBFirst(t *testing.T) {
	tests := []struct {
		name string
		bits int
		set  []int
		want []byte
	}{
		{"bit 0 is 0x01 of byte 0", 16, []int{0}, []byte{0x01, 0x00}},
		{"bit 7 is 0x80 of byte 0", 16, []int{7}, []byte{0x80, 0x00}},
		{"bit 8 is 0x01 of byte 1", 16, []int{8}, []byte{0x00, 0x01}},
		{"bit 9 is 0x02 of byte 1", 16, []int{9}, []byte{0x00, 0x02}},
		{"bits 0 and 9", 16, []int{0, 9}, []byte{0x01, 0x02}},
		{"all of 9 bits", 9, []int{0, 1, 2, 3, 4, 5, 6, 7, 8}, []byte{0xff, 0x01}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := store.NewBitmap(tt.bits)
			for _, i := range tt.set {
				b.Set(i)
			}
			if !bytes.Equal(b, tt.want) {
				t.Errorf("bytes = % x, want % x", []byte(b), tt.want)
			}
		})
	}
}

func TestBitmapSetClearHasCount(t *testing.T) {
	b := store.NewBitmap(20)
	for _, i := range []int{0, 5, 8, 19} {
		b.Set(i)
	}
	b.Set(5) // setting twice changes nothing
	if got := b.Count(); got != 4 {
		t.Errorf("Count() = %d, want 4", got)
	}
	for i := range 20 {
		want := i == 0 || i == 5 || i == 8 || i == 19
		if b.Has(i) != want {
			t.Errorf("Has(%d) = %v, want %v", i, b.Has(i), want)
		}
	}
	b.Clear(5)
	b.Clear(6) // clearing an unset bit changes nothing
	if b.Has(5) {
		t.Error("Has(5) after Clear(5) = true")
	}
	if got := b.Count(); got != 3 {
		t.Errorf("Count() after Clear = %d, want 3", got)
	}
}

func TestBitmapHasOutOfRange(t *testing.T) {
	b := store.NewBitmap(8)
	for i := range 8 {
		b.Set(i)
	}
	tests := []struct {
		name string
		i    int
	}{
		{"just past the last byte", 8},
		{"far past the end", 1000},
		{"negative", -1},
		{"very negative", -100},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if b.Has(tt.i) {
				t.Errorf("Has(%d) = true, want false", tt.i)
			}
		})
	}
	if store.Bitmap(nil).Has(0) {
		t.Error("nil bitmap: Has(0) = true")
	}
}

func TestBitmapSetOutOfRangePanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("Set(8) on an 8-bit bitmap did not panic")
		}
	}()
	store.NewBitmap(8).Set(8)
}

func TestBitmapClone(t *testing.T) {
	b := store.NewBitmap(16)
	b.Set(3)
	b.Set(12)
	c := b.Clone()
	if !bytes.Equal(b, c) {
		t.Fatalf("clone = % x, want % x", []byte(c), []byte(b))
	}
	c.Set(0)
	c.Clear(3)
	if b.Has(0) || !b.Has(3) {
		t.Errorf("changing the clone changed the original: % x", []byte(b))
	}
	b.Set(15)
	if c.Has(15) {
		t.Errorf("changing the original changed the clone: % x", []byte(c))
	}
}
