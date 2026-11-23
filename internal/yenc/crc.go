package yenc

// CombineCRC returns the CRC32 (IEEE) of A followed by B, given crcA,
// crcB and the length of B (the zlib crc32_combine algorithm). The engine
// uses it to check the whole-file crc32 from the part CRCs without reading
// the assembled file again.
func CombineCRC(crcA, crcB uint32, lenB int64) uint32 {
	if lenB <= 0 {
		return crcA
	}
	// odd starts as the operator that advances a CRC over one zero bit.
	// Squaring it repeatedly gives the operators for 2, 4, 8, ... zero
	// bits; each loop pass below applies the operator for 2^k zero bytes
	// when bit k of lenB is set.
	var even, odd [32]uint32
	odd[0] = 0xedb88320 // reflected IEEE polynomial
	row := uint32(1)
	for n := 1; n < 32; n++ {
		odd[n] = row
		row <<= 1
	}
	gf2MatrixSquare(&even, &odd) // two zero bits
	gf2MatrixSquare(&odd, &even) // four zero bits

	for {
		gf2MatrixSquare(&even, &odd) // first pass: one zero byte
		if lenB&1 != 0 {
			crcA = gf2MatrixTimes(&even, crcA)
		}
		lenB >>= 1
		if lenB == 0 {
			break
		}
		gf2MatrixSquare(&odd, &even)
		if lenB&1 != 0 {
			crcA = gf2MatrixTimes(&odd, crcA)
		}
		lenB >>= 1
		if lenB == 0 {
			break
		}
	}
	return crcA ^ crcB
}

func gf2MatrixTimes(mat *[32]uint32, vec uint32) uint32 {
	var sum uint32
	for i := 0; vec != 0; i, vec = i+1, vec>>1 {
		if vec&1 != 0 {
			sum ^= mat[i]
		}
	}
	return sum
}

func gf2MatrixSquare(square, mat *[32]uint32) {
	for n := range square {
		square[n] = gf2MatrixTimes(mat, mat[n])
	}
}
