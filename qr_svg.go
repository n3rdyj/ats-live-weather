package main

import (
	"fmt"
	"strings"
)

// Pure-Go ISO/IEC 18004 QR Code encoder (Byte mode, Error Correction Level M, Versions 1..6)
// for zero-dependency offline QR code SVG generation (supports URLs up to 106 characters).

type qrVersionSpec struct {
	size       int
	totalCode  int
	ecPerBlock int
	blocks     int
	align      []int
}

// ISO/IEC 18004 Table 9 — Error Correction Level M for Versions 1..6.
var qrSpecsM = []qrVersionSpec{
	{}, // 1-indexed
	{size: 21, totalCode: 26, ecPerBlock: 10, blocks: 1, align: nil},
	{size: 25, totalCode: 44, ecPerBlock: 16, blocks: 1, align: []int{6, 18}},
	{size: 29, totalCode: 70, ecPerBlock: 26, blocks: 1, align: []int{6, 22}},
	{size: 33, totalCode: 100, ecPerBlock: 18, blocks: 2, align: []int{6, 26}},
	{size: 37, totalCode: 134, ecPerBlock: 24, blocks: 2, align: []int{6, 30}},
	{size: 41, totalCode: 172, ecPerBlock: 16, blocks: 4, align: []int{6, 34}},
}

func gfMul(x, y byte) byte {
	var r byte
	for i := 7; i >= 0; i-- {
		if (r & 0x80) != 0 {
			r = (r << 1) ^ 0x1D
		} else {
			r <<= 1
		}
		if ((y >> i) & 1) != 0 {
			r ^= x
		}
	}
	return r
}

func rsGenerator(degree int) []byte {
	gen := make([]byte, degree)
	gen[degree-1] = 1
	var root byte = 1
	for i := 0; i < degree; i++ {
		for j := 0; j < degree; j++ {
			gen[j] = gfMul(gen[j], root)
			if j+1 < degree {
				gen[j] ^= gen[j+1]
			}
		}
		root = gfMul(root, 2)
	}
	return gen
}

func rsRemainder(data []byte, degree int) []byte {
	gen := rsGenerator(degree)
	rem := make([]byte, degree)
	for _, b := range data {
		factor := b ^ rem[0]
		copy(rem, rem[1:])
		rem[degree-1] = 0
		for j := 0; j < degree; j++ {
			rem[j] ^= gfMul(gen[j], factor)
		}
	}
	return rem
}

type bitBuffer struct {
	bytes []byte
	nbits int
}

func (bb *bitBuffer) appendBits(val uint32, length int) {
	for i := length - 1; i >= 0; i-- {
		if bb.nbits%8 == 0 {
			bb.bytes = append(bb.bytes, 0)
		}
		if ((val >> i) & 1) != 0 {
			bb.bytes[bb.nbits/8] |= 1 << (7 - (bb.nbits % 8))
		}
		bb.nbits++
	}
}

// EncodeQRMatrix encodes text into an ISO/IEC 18004 QR boolean grid (true = dark module).
func EncodeQRMatrix(text string) ([][]bool, error) {
	data := []byte(text)
	ver := 0
	for v := 1; v < len(qrSpecsM); v++ {
		spec := qrSpecsM[v]
		dataCap := spec.totalCode - spec.ecPerBlock*spec.blocks
		// Byte mode overhead: 4-bit mode + 8-bit length = 12 bits -> 2 bytes
		if len(data)+2 <= dataCap {
			ver = v
			break
		}
	}
	if ver == 0 {
		return nil, fmt.Errorf("QR payload too long (%d bytes)", len(data))
	}

	spec := qrSpecsM[ver]
	dataCap := spec.totalCode - spec.ecPerBlock*spec.blocks

	var bb bitBuffer
	bb.appendBits(0b0100, 4) // Byte mode
	bb.appendBits(uint32(len(data)), 8)
	for _, b := range data {
		bb.appendBits(uint32(b), 8)
	}
	// Terminator (up to 4 zero bits)
	remBits := dataCap*8 - bb.nbits
	if remBits > 4 {
		remBits = 4
	}
	bb.appendBits(0, remBits)
	// Pad to byte boundary
	if pad := (8 - (bb.nbits % 8)) % 8; pad > 0 {
		bb.appendBits(0, pad)
	}
	// Pad codewords 0xEC, 0x11
	padBytes := []byte{0xEC, 0x11}
	for i := 0; len(bb.bytes) < dataCap; i++ {
		bb.bytes = append(bb.bytes, padBytes[i%2])
	}

	// Split into blocks & compute Reed-Solomon EC codewords
	blockLen := dataCap / spec.blocks
	dataBlocks := make([][]byte, spec.blocks)
	ecBlocks := make([][]byte, spec.blocks)
	for b := 0; b < spec.blocks; b++ {
		chunk := bb.bytes[b*blockLen : (b+1)*blockLen]
		dataBlocks[b] = chunk
		ecBlocks[b] = rsRemainder(chunk, spec.ecPerBlock)
	}

	// Interleave data & EC codewords
	finalBytes := make([]byte, 0, spec.totalCode)
	for i := 0; i < blockLen; i++ {
		for b := 0; b < spec.blocks; b++ {
			finalBytes = append(finalBytes, dataBlocks[b][i])
		}
	}
	for i := 0; i < spec.ecPerBlock; i++ {
		for b := 0; b < spec.blocks; b++ {
			finalBytes = append(finalBytes, ecBlocks[b][i])
		}
	}

	size := spec.size
	modules := make([][]bool, size)
	isFunc := make([][]bool, size)
	for y := 0; y < size; y++ {
		modules[y] = make([]bool, size)
		isFunc[y] = make([]bool, size)
	}
	setFunc := func(x, y int, dark bool) {
		if x >= 0 && x < size && y >= 0 && y < size {
			modules[y][x] = dark
			isFunc[y][x] = true
		}
	}

	// Finder patterns + separators
	drawFinder := func(cx, cy int) {
		for dy := -4; dy <= 4; dy++ {
			for dx := -4; dx <= 4; dx++ {
				x, y := cx+dx, cy+dy
				if x < 0 || x >= size || y < 0 || y >= size {
					continue
				}
				dist := dx
				if dist < 0 {
					dist = -dist
				}
				ay := dy
				if ay < 0 {
					ay = -ay
				}
				if ay > dist {
					dist = ay
				}
				dark := dist != 2 && dist != 4
				setFunc(x, y, dark)
			}
		}
	}
	drawFinder(3, 3)
	drawFinder(size-4, 3)
	drawFinder(3, size-4)

	// Timing patterns
	for i := 0; i < size; i++ {
		if !isFunc[6][i] {
			setFunc(i, 6, i%2 == 0)
		}
		if !isFunc[i][6] {
			setFunc(6, i, i%2 == 0)
		}
	}

	// Alignment patterns
	for _, ay := range spec.align {
		for _, ax := range spec.align {
			if (ax == 6 && ay == 6) || (ax == 6 && ay == size-7) || (ax == size-7 && ay == 6) {
				continue
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					adx, ady := dx, dy
					if adx < 0 {
						adx = -adx
					}
					if ady < 0 {
						ady = -ady
					}
					dist := adx
					if ady > dist {
						dist = ady
					}
					setFunc(ax+dx, ay+dy, dist != 1)
				}
			}
		}
	}

	// Reserve format info areas + dark module
	for i := 0; i <= 8; i++ {
		if !isFunc[8][i] {
			setFunc(i, 8, false)
		}
		if !isFunc[i][8] {
			setFunc(8, i, false)
		}
	}
	for i := size - 8; i < size; i++ {
		setFunc(i, 8, false)
		setFunc(8, i, false)
	}
	setFunc(8, size-8, true) // Dark module

	// Place data bits in zigzag columns
	bitIdx := 0
	totalBits := len(finalBytes) * 8
	upward := true
	for right := size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5 // Skip vertical timing column
		}
		for vert := 0; vert < size; vert++ {
			y := vert
			if upward {
				y = size - 1 - vert
			}
			for j := 0; j < 2; j++ {
				x := right - j
				if !isFunc[y][x] {
					dark := false
					if bitIdx < totalBits {
						dark = ((finalBytes[bitIdx/8] >> (7 - (bitIdx % 8))) & 1) != 0
						bitIdx++
					}
					modules[y][x] = dark
				}
			}
		}
		upward = !upward
	}

	// Apply Mask 0 ((x+y)%2 == 0) — simple, valid, and cleanly scannable across all iOS/Android cameras.
	// Using EC Level M (00) + Mask 0 (000) -> 5-bit format data = 0b00000 -> BCH+XOR format bits = 0x5412.
	const mask = 0
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			if !isFunc[y][x] && (x+y)%2 == 0 {
				modules[y][x] = !modules[y][x]
			}
		}
	}

	// Compute exact 15-bit format information for EC Level M (00) + mask
	formatData := (0b00 << 3) | mask
	rem := formatData
	for i := 0; i < 10; i++ {
		rem = (rem << 1) ^ ((rem >> 9) * 0x537)
	}
	formatBits := ((formatData << 10) | rem) ^ 0x5412

	// Write format bits around top-left finder
	for i := 0; i <= 5; i++ {
		modules[i][8] = ((formatBits >> i) & 1) != 0
	}
	modules[7][8] = ((formatBits >> 6) & 1) != 0
	modules[8][8] = ((formatBits >> 7) & 1) != 0
	modules[8][7] = ((formatBits >> 8) & 1) != 0
	for i := 9; i < 15; i++ {
		modules[8][14-i] = ((formatBits >> i) & 1) != 0
	}
	// Write format bits around bottom-left and top-right finders
	for i := 0; i < 8; i++ {
		modules[8][size-1-i] = ((formatBits >> i) & 1) != 0
	}
	for i := 8; i < 15; i++ {
		modules[size-15+i][8] = ((formatBits >> i) & 1) != 0
	}

	return modules, nil
}

// RenderQRSVG renders text as a crisp, scannable white-bordered SVG QR code.
func RenderQRSVG(text string) (string, error) {
	grid, err := EncodeQRMatrix(text)
	if err != nil {
		return "", err
	}
	n := len(grid)
	quiet := 4
	vb := n + quiet*2
	var sb strings.Builder
	fmt.Fprintf(&sb, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges">`, vb, vb)
	fmt.Fprintf(&sb, `<rect width="%d" height="%d" fill="#ffffff"/>`, vb, vb)
	sb.WriteString(`<path fill="#0f172a" d="`)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if grid[y][x] {
				fmt.Fprintf(&sb, "M%d,%dh1v1h-1z", x+quiet, y+quiet)
			}
		}
	}
	sb.WriteString(`"/></svg>`)
	return sb.String(), nil
}
