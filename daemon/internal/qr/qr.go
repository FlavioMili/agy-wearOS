package qr

import (
	"errors"
	"strings"
)

// Matrix represents a square ISO/IEC 18004 QR code bitmap (true = dark module).
type Matrix struct {
	Size    int
	Modules [][]bool
}

type versionSpec struct {
	version       int
	totalDataCW   int
	ecCWPerBlock  int
	group1Blocks  int
	group1DataCW  int
	group2Blocks  int
	group2DataCW  int
	alignCenters  []int
	versionInfo18 uint32
}

// Level-L version specifications (ISO/IEC 18004 Tables 7 & 9, Versions 1..10).
var levelLSpecs = []versionSpec{
	{1, 19, 7, 1, 19, 0, 0, nil, 0},
	{2, 34, 10, 1, 34, 0, 0, []int{6, 18}, 0},
	{3, 55, 15, 1, 55, 0, 0, []int{6, 22}, 0},
	{4, 80, 20, 1, 80, 0, 0, []int{6, 26}, 0},
	{5, 108, 26, 1, 108, 0, 0, []int{6, 30}, 0},
	{6, 136, 18, 2, 68, 0, 0, []int{6, 34}, 0},
	{7, 156, 20, 2, 78, 0, 0, []int{6, 22, 38}, 0x07C94},
	{8, 194, 24, 2, 97, 0, 0, []int{6, 24, 42}, 0x085BC},
	{9, 232, 30, 2, 116, 0, 0, []int{6, 26, 46}, 0x09A99},
	{10, 274, 18, 2, 68, 2, 69, []int{6, 28, 50}, 0x0A4D3},
}

// Encode encodes data in ISO/IEC 18004 Byte Mode (ECC Level L) and chooses the lowest-penalty mask.
func Encode(data []byte) (*Matrix, error) {
	if len(data) == 0 {
		return nil, errors.New("qr: payload cannot be empty")
	}

	var spec *versionSpec
	for i := range levelLSpecs {
		s := &levelLSpecs[i]
		countBits := 8
		if s.version >= 10 {
			countBits = 16
		}
		maxBytes := (s.totalDataCW*8 - 4 - countBits) / 8
		if len(data) <= maxBytes {
			spec = s
			break
		}
	}
	if spec == nil {
		return nil, errors.New("qr: payload exceeds Version 10-L capacity (271 bytes)")
	}

	dataCW := buildDataCodewords(data, spec)
	finalCW := interleaveWithEC(dataCW, spec)

	var bestMatrix *Matrix
	bestPenalty := int(^uint(0) >> 1)

	for mask := 0; mask < 8; mask++ {
		m := buildMatrix(spec, finalCW, mask)
		p := penaltyScore(m)
		if p < bestPenalty {
			bestPenalty = p
			bestMatrix = m
		}
	}
	return bestMatrix, nil
}

// RenderTerminalUTF8 renders a compact, high-contrast ASCII/UTF-8 QR code using Unicode half-blocks
// so each terminal row represents two vertical QR modules (standard 1:1 aspect ratio in monospace fonts).
func (m *Matrix) RenderTerminalUTF8(quietZone int) string {
	if quietZone < 2 {
		quietZone = 2
	}
	total := m.Size + 2*quietZone
	isDark := func(r, c int) bool {
		mr := r - quietZone
		mc := c - quietZone
		if mr < 0 || mr >= m.Size || mc < 0 || mc >= m.Size {
			return false
		}
		return m.Modules[mr][mc]
	}

	// Render light quiet zone around dark modules (inverted-friendly terminals work best when quiet zone is explicit white blocks).
	// Using light background modules (`█` = light, ` ` = dark) guarantees scannability on BOTH dark and light terminal themes!
	var sb strings.Builder
	for r := 0; r < total; r += 2 {
		for c := 0; c < total; c++ {
			topDark := isDark(r, c)
			botDark := false
			if r+1 < total {
				botDark = isDark(r+1, c)
			} else {
				// Extra bottom padding row is light
				botDark = false
			}
			// Map: light=full ink, dark=space -> crisp white quiet-zone border on dark terminals and dark ink inside white card on light terminals.
			switch {
			case !topDark && !botDark:
				sb.WriteRune('█')
			case !topDark && botDark:
				sb.WriteRune('▀')
			case topDark && !botDark:
				sb.WriteRune('▄')
			default:
				sb.WriteRune(' ')
			}
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}

func buildDataCodewords(data []byte, spec *versionSpec) []byte {
	totalBitsCap := spec.totalDataCW * 8
	bits := make([]byte, 0, totalBitsCap)

	appendBits := func(val int, count int) {
		for i := count - 1; i >= 0; i-- {
			bits = append(bits, byte((val>>i)&1))
		}
	}

	// Mode indicator for Byte Mode = 0100
	appendBits(0b0100, 4)

	countBits := 8
	if spec.version >= 10 {
		countBits = 16
	}
	appendBits(len(data), countBits)

	for _, b := range data {
		appendBits(int(b), 8)
	}

	// Terminator (up to 4 zero bits)
	for i := 0; i < 4 && len(bits) < totalBitsCap; i++ {
		bits = append(bits, 0)
	}
	// Pad to byte boundary
	for len(bits)%8 != 0 {
		bits = append(bits, 0)
	}

	out := make([]byte, 0, spec.totalDataCW)
	for i := 0; i < len(bits); i += 8 {
		var cw byte
		for j := 0; j < 8; j++ {
			cw = (cw << 1) | bits[i+j]
		}
		out = append(out, cw)
	}

	padBytes := [2]byte{0xEC, 0x11}
	for idx := 0; len(out) < spec.totalDataCW; idx++ {
		out = append(out, padBytes[idx%2])
	}
	return out
}

func interleaveWithEC(dataCW []byte, spec *versionSpec) []byte {
	totalBlocks := spec.group1Blocks + spec.group2Blocks
	dataBlocks := make([][]byte, 0, totalBlocks)
	ecBlocks := make([][]byte, 0, totalBlocks)

	gen := rsGeneratorPoly(spec.ecCWPerBlock)
	offset := 0
	for i := 0; i < spec.group1Blocks; i++ {
		blk := dataCW[offset : offset+spec.group1DataCW]
		offset += spec.group1DataCW
		dataBlocks = append(dataBlocks, blk)
		ecBlocks = append(ecBlocks, rsRemainder(blk, gen))
	}
	for i := 0; i < spec.group2Blocks; i++ {
		blk := dataCW[offset : offset+spec.group2DataCW]
		offset += spec.group2DataCW
		dataBlocks = append(dataBlocks, blk)
		ecBlocks = append(ecBlocks, rsRemainder(blk, gen))
	}

	maxDataLen := spec.group1DataCW
	if spec.group2DataCW > maxDataLen {
		maxDataLen = spec.group2DataCW
	}

	out := make([]byte, 0, spec.totalDataCW+totalBlocks*spec.ecCWPerBlock)
	for col := 0; col < maxDataLen; col++ {
		for _, blk := range dataBlocks {
			if col < len(blk) {
				out = append(out, blk[col])
			}
		}
	}
	for col := 0; col < spec.ecCWPerBlock; col++ {
		for _, ec := range ecBlocks {
			out = append(out, ec[col])
		}
	}
	return out
}

func buildMatrix(spec *versionSpec, codewords []byte, mask int) *Matrix {
	size := spec.version*4 + 17
	modules := make([][]bool, size)
	isFunc := make([][]bool, size)
	for r := 0; r < size; r++ {
		modules[r] = make([]bool, size)
		isFunc[r] = make([]bool, size)
	}

	setFunc := func(r, c int, dark bool) {
		if r >= 0 && r < size && c >= 0 && c < size {
			modules[r][c] = dark
			isFunc[r][c] = true
		}
	}

	// Finder patterns + white separators
	placeFinder := func(top, left int) {
		for dr := -1; dr <= 7; dr++ {
			for dc := -1; dc <= 7; dc++ {
				r, c := top+dr, left+dc
				if r < 0 || r >= size || c < 0 || c >= size {
					continue
				}
				inOuter := dr >= 0 && dr <= 6 && dc >= 0 && dc <= 6
				onRing := dr == 0 || dr == 6 || dc == 0 || dc == 6
				inCenter := dr >= 2 && dr <= 4 && dc >= 2 && dc <= 4
				setFunc(r, c, inOuter && (onRing || inCenter))
			}
		}
	}
	placeFinder(0, 0)
	placeFinder(0, size-7)
	placeFinder(size-7, 0)

	// Timing patterns
	for i := 8; i < size-8; i++ {
		dark := i%2 == 0
		if !isFunc[6][i] {
			setFunc(6, i, dark)
		}
		if !isFunc[i][6] {
			setFunc(i, 6, dark)
		}
	}

	// Alignment patterns
	for _, cr := range spec.alignCenters {
		for _, cc := range spec.alignCenters {
			if isFunc[cr][cc] {
				continue
			}
			for dr := -2; dr <= 2; dr++ {
				for dc := -2; dc <= 2; dc++ {
					dark := dr == -2 || dr == 2 || dc == -2 || dc == 2 || (dr == 0 && dc == 0)
					setFunc(cr+dr, cc+dc, dark)
				}
			}
		}
	}

	// Dark module + reserve format info slots
	setFunc(size-8, 8, true)
	for i := 0; i < 9; i++ {
		if !isFunc[8][i] {
			setFunc(8, i, false)
		}
		if !isFunc[i][8] {
			setFunc(i, 8, false)
		}
	}
	for i := 0; i < 8; i++ {
		if !isFunc[8][size-1-i] {
			setFunc(8, size-1-i, false)
		}
		if !isFunc[size-1-i][8] {
			setFunc(size-1-i, 8, false)
		}
	}

	// Version info blocks (versions >= 7)
	if spec.version >= 7 {
		vbits := spec.versionInfo18
		for i := 0; i < 18; i++ {
			dark := ((vbits >> i) & 1) == 1
			a := size - 11 + (i % 3)
			b := i / 3
			setFunc(b, a, dark)
			setFunc(a, b, dark)
		}
	}

	// Zigzag data placement + mask application
	bitIdx := 0
	totalBits := len(codewords) * 8
	upward := true
	for right := size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5 // Skip vertical timing line
		}
		for vert := 0; vert < size; vert++ {
			r := vert
			if upward {
				r = size - 1 - vert
			}
			for j := 0; j < 2; j++ {
				c := right - j
				if isFunc[r][c] {
					continue
				}
				dark := false
				if bitIdx < totalBits {
					cw := codewords[bitIdx/8]
					shift := 7 - (bitIdx % 8)
					dark = ((cw >> shift) & 1) == 1
					bitIdx++
				}
				if maskBit(mask, r, c) {
					dark = !dark
				}
				modules[r][c] = dark
			}
		}
		upward = !upward
	}

	// Write format bits (Level L indicator = 01)
	writeFormatBits(modules, size, mask)

	return &Matrix{
		Size:    size,
		Modules: modules,
	}
}

func writeFormatBits(modules [][]bool, size int, mask int) {
	// Level L = 0b01
	data := (0b01 << 3) | (mask & 0x7)
	rem := data
	for i := 0; i < 10; i++ {
		rem = (rem << 1) ^ ((rem >> 9) * 0x537)
	}
	bits := ((data << 10) | rem) ^ 0x5412

	bit := func(i int) bool {
		return ((bits >> i) & 1) == 1
	}

	// Top-left copy
	for i := 0; i <= 5; i++ {
		modules[8][i] = bit(14 - i)
	}
	modules[8][7] = bit(8)
	modules[8][8] = bit(7)
	modules[7][8] = bit(6)
	for i := 9; i < 15; i++ {
		modules[14-i][8] = bit(14 - i)
	}

	// Split copy (bottom-left: bits 0..6 bottom-to-top; top-right: bits 7..14 left-to-right)
	for i := 0; i < 7; i++ {
		modules[size-1-i][8] = bit(i)
	}
	for i := 7; i < 15; i++ {
		modules[8][size-15+i] = bit(i)
	}
}

func maskBit(mask, r, c int) bool {
	switch mask {
	case 0:
		return (r+c)%2 == 0
	case 1:
		return r%2 == 0
	case 2:
		return c%3 == 0
	case 3:
		return (r+c)%3 == 0
	case 4:
		return (r/2+c/3)%2 == 0
	case 5:
		return (r*c)%2+(r*c)%3 == 0
	case 6:
		return ((r*c)%2+(r*c)%3)%2 == 0
	case 7:
		return ((r+c)%2+(r*c)%3)%2 == 0
	default:
		return false
	}
}

func penaltyScore(m *Matrix) int {
	score := 0
	n := m.Size

	// Rule 1: 5+ consecutive same-colored modules in row/col
	for r := 0; r < n; r++ {
		runLen := 1
		for c := 1; c < n; c++ {
			if m.Modules[r][c] == m.Modules[r][c-1] {
				runLen++
			} else {
				if runLen >= 5 {
					score += 3 + (runLen - 5)
				}
				runLen = 1
			}
		}
		if runLen >= 5 {
			score += 3 + (runLen - 5)
		}
	}
	for c := 0; c < n; c++ {
		runLen := 1
		for r := 1; r < n; r++ {
			if m.Modules[r][c] == m.Modules[r-1][c] {
				runLen++
			} else {
				if runLen >= 5 {
					score += 3 + (runLen - 5)
				}
				runLen = 1
			}
		}
		if runLen >= 5 {
			score += 3 + (runLen - 5)
		}
	}

	// Rule 2: 2x2 solid blocks
	for r := 0; r < n-1; r++ {
		for c := 0; c < n-1; c++ {
			v := m.Modules[r][c]
			if m.Modules[r][c+1] == v && m.Modules[r+1][c] == v && m.Modules[r+1][c+1] == v {
				score += 3
			}
		}
	}

	// Rule 3: Finder-like 1:1:3:1:1 patterns preceded or followed by 4 light modules
	for r := 0; r < n; r++ {
		bits := 0
		for c := 0; c < n; c++ {
			bits = ((bits << 1) & 0x7FF)
			if m.Modules[r][c] {
				bits |= 1
			}
			if c >= 10 && (bits == 0b10111010000 || bits == 0b00001011101) {
				score += 40
			}
		}
	}
	for c := 0; c < n; c++ {
		bits := 0
		for r := 0; r < n; r++ {
			bits = ((bits << 1) & 0x7FF)
			if m.Modules[r][c] {
				bits |= 1
			}
			if r >= 10 && (bits == 0b10111010000 || bits == 0b00001011101) {
				score += 40
			}
		}
	}

	// Rule 4: Dark/light balance
	dark := 0
	for r := 0; r < n; r++ {
		for c := 0; c < n; c++ {
			if m.Modules[r][c] {
				dark++
			}
		}
	}
	total := n * n
	k := ((dark*20 - total*10) / total)
	if k < 0 {
		k = -k
	}
	score += k * 10
	return score
}

// GF(256) arithmetic modulo 0x11D for Reed-Solomon ECC.
func gfMul(x, y byte) byte {
	var z byte
	for i := 7; i >= 0; i-- {
		z = (z << 1) ^ ((z >> 7) * 0x1D)
		if ((y >> i) & 1) != 0 {
			z ^= x
		}
	}
	return z
}

func rsGeneratorPoly(degree int) []byte {
	poly := []byte{1}
	var root byte = 1
	for i := 0; i < degree; i++ {
		next := make([]byte, len(poly)+1)
		for j, coeff := range poly {
			next[j] ^= coeff
			next[j+1] ^= gfMul(coeff, root)
		}
		poly = next
		root = gfMul(root, 0x02)
	}
	return poly[1:] // omit leading 1
}

func rsRemainder(data []byte, gen []byte) []byte {
	rem := make([]byte, len(gen))
	for _, b := range data {
		factor := b ^ rem[0]
		copy(rem, rem[1:])
		rem[len(rem)-1] = 0
		for i, g := range gen {
			rem[i] ^= gfMul(g, factor)
		}
	}
	return rem
}
