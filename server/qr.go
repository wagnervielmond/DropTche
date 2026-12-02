package server

import (
	"fmt"
	"strings"
)

// qrVersionSpec holds parameters for QR Code Versions 1-6 at Error Correction Level L.
type qrVersionSpec struct {
	version    int
	size       int
	dataBytes  int
	ecBytes    int
	alignCoord int // 0 if version 1
}

var qrSpecs = []qrVersionSpec{
	{version: 1, size: 21, dataBytes: 19, ecBytes: 7, alignCoord: 0},
	{version: 2, size: 25, dataBytes: 34, ecBytes: 10, alignCoord: 18},
	{version: 3, size: 29, dataBytes: 55, ecBytes: 15, alignCoord: 22},
	{version: 4, size: 33, dataBytes: 80, ecBytes: 20, alignCoord: 26},
	{version: 5, size: 37, dataBytes: 108, ecBytes: 26, alignCoord: 30},
	{version: 6, size: 41, dataBytes: 136, ecBytes: 18, alignCoord: 34}, // Note: V6-L uses 2 blocks of (68, 18) -> handle single-block V1-5 and 2-block V6 if needed
}

// GenerateQRSVG returns a crisp, self-contained SVG string for the given text (up to 106 bytes).
func GenerateQRSVG(text string) (string, error) {
	data := []byte(text)
	// Use Versions 1-5 (single RS block, up to 106 bytes of payload in byte mode)
	var spec *qrVersionSpec
	for i := 0; i < 5; i++ {
		// Byte mode overhead: 4 bits mode + 8 bits len + 4 bits terminator = 2 bytes
		if len(data)+2 <= qrSpecs[i].dataBytes {
			spec = &qrSpecs[i]
			break
		}
	}
	if spec == nil {
		return "", fmt.Errorf("QR payload too long (%d bytes)", len(data))
	}

	// Build bit stream: Mode 0100 (byte), 8-bit length, payload, terminator, pad bytes
	bits := make([]uint8, 0, spec.dataBytes*8)
	appendBits(&bits, 0b0100, 4)
	appendBits(&bits, len(data), 8)
	for _, b := range data {
		appendBits(&bits, int(b), 8)
	}
	// Terminator (up to 4 zero bits)
	rem := spec.dataBytes*8 - len(bits)
	if rem > 4 {
		rem = 4
	}
	appendBits(&bits, 0, rem)
	for len(bits)%8 != 0 {
		bits = append(bits, 0)
	}
	// Pack into bytes
	codewords := make([]byte, spec.dataBytes)
	for i := 0; i < len(bits)/8; i++ {
		var val byte
		for j := 0; j < 8; j++ {
			val = (val << 1) | bits[i*8+j]
		}
		codewords[i] = val
	}
	padBytes := []byte{0xEC, 0x11}
	for i, p := len(bits)/8, 0; i < spec.dataBytes; i, p = i+1, (p+1)%2 {
		codewords[i] = padBytes[p]
	}

	// Compute Reed-Solomon EC codewords
	ec := rsEncode(codewords, spec.ecBytes)
	fullData := append(codewords, ec...)

	// Initialize matrix
	n := spec.size
	grid := make([][]int8, n)    // -1 = unset, 0 = white, 1 = black
	isFunc := make([][]bool, n) // true = function pattern (not masked)
	for i := 0; i < n; i++ {
		grid[i] = make([]int8, n)
		isFunc[i] = make([]bool, n)
		for j := 0; j < n; j++ {
			grid[i][j] = -1
		}
	}

	drawFinder(grid, isFunc, 0, 0)
	drawFinder(grid, isFunc, 0, n-7)
	drawFinder(grid, isFunc, n-7, 0)
	drawTiming(grid, isFunc, n)
	if spec.alignCoord > 0 {
		drawAlignment(grid, isFunc, spec.alignCoord, spec.alignCoord)
	}
	// Dark module
	grid[n-8][8] = 1
	isFunc[n-8][8] = true
	// Reserve format info areas
	reserveFormat(isFunc, n)

	// Place data bits in zig-zag
	placeData(grid, isFunc, fullData, n)

	// Find best mask (0..7)
	bestMask := 0
	bestPenalty := int(^uint(0) >> 1)
	var bestGrid [][]int8

	for mask := 0; mask < 8; mask++ {
		cand := cloneGrid(grid)
		applyMask(cand, isFunc, mask, n)
		drawFormatInfo(cand, mask, n)
		pen := calcPenalty(cand, n)
		if pen < bestPenalty {
			bestPenalty = pen
			bestMask = mask
			bestGrid = cand
		}
	}
	_ = bestMask

	// Render SVG with 4-module quiet zone
	const quiet = 4
	total := n + quiet*2
	var sb strings.Builder
	sb.Grow(total * 32)
	fmt.Fprintf(&sb, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges">`, total, total)
	sb.WriteString(`<rect width="100%" height="100%" fill="#ffffff"/>`)
	sb.WriteString(`<path fill="#0f172a" d="`)
	for r := 0; r < n; r++ {
		for c := 0; c < n; c++ {
			if bestGrid[r][c] == 1 {
				fmt.Fprintf(&sb, "M%d %dh1v1h-1z", c+quiet, r+quiet)
			}
		}
	}
	sb.WriteString(`"/></svg>`)
	return sb.String(), nil
}

func appendBits(bits *[]uint8, val, length int) {
	for i := length - 1; i >= 0; i-- {
		*bits = append(*bits, uint8((val>>i)&1))
	}
}

func drawFinder(grid [][]int8, isFunc [][]bool, row, col int) {
	n := len(grid)
	for r := -1; r <= 7; r++ {
		for c := -1; c <= 7; c++ {
			rr, cc := row+r, col+c
			if rr < 0 || rr >= n || cc < 0 || cc >= n {
				continue
			}
			isFunc[rr][cc] = true
			if r == -1 || r == 7 || c == -1 || c == 7 {
				grid[rr][cc] = 0
			} else if r == 0 || r == 6 || c == 0 || c == 6 || (r >= 2 && r <= 4 && c >= 2 && c <= 4) {
				grid[rr][cc] = 1
			} else {
				grid[rr][cc] = 0
			}
		}
	}
}

func drawTiming(grid [][]int8, isFunc [][]bool, n int) {
	for i := 8; i < n-8; i++ {
		val := int8(1 - (i % 2))
		grid[6][i] = val
		isFunc[6][i] = true
		grid[i][6] = val
		isFunc[i][6] = true
	}
}

func drawAlignment(grid [][]int8, isFunc [][]bool, row, col int) {
	for r := -2; r <= 2; r++ {
		for c := -2; c <= 2; c++ {
			rr, cc := row+r, col+c
			isFunc[rr][cc] = true
			if r == -2 || r == 2 || c == -2 || c == 2 || (r == 0 && c == 0) {
				grid[rr][cc] = 1
			} else {
				grid[rr][cc] = 0
			}
		}
	}
}

func reserveFormat(isFunc [][]bool, n int) {
	for i := 0; i <= 8; i++ {
		if i != 6 {
			isFunc[8][i] = true
			isFunc[i][8] = true
		}
	}
	for i := n - 8; i < n; i++ {
		isFunc[8][i] = true
		isFunc[i][8] = true
	}
}

func placeData(grid [][]int8, isFunc [][]bool, data []byte, n int) {
	bitIdx := 0
	totalBits := len(data) * 8
	up := true
	for col := n - 1; col > 0; col -= 2 {
		if col == 6 {
			col--
		}
		for i := 0; i < n; i++ {
			r := n - 1 - i
			if !up {
				r = i
			}
			for dx := 0; dx < 2; dx++ {
				c := col - dx
				if isFunc[r][c] {
					continue
				}
				var bit int8
				if bitIdx < totalBits {
					bit = int8((data[bitIdx/8] >> (7 - (bitIdx % 8))) & 1)
					bitIdx++
				}
				grid[r][c] = bit
			}
		}
		up = !up
	}
}

func cloneGrid(g [][]int8) [][]int8 {
	out := make([][]int8, len(g))
	for i := range g {
		out[i] = make([]int8, len(g[i]))
		copy(out[i], g[i])
	}
	return out
}

func applyMask(grid [][]int8, isFunc [][]bool, mask, n int) {
	for r := 0; r < n; r++ {
		for c := 0; c < n; c++ {
			if isFunc[r][c] {
				continue
			}
			var invert bool
			switch mask {
			case 0:
				invert = (r+c)%2 == 0
			case 1:
				invert = r%2 == 0
			case 2:
				invert = c%3 == 0
			case 3:
				invert = (r+c)%3 == 0
			case 4:
				invert = (r/2+c/3)%2 == 0
			case 5:
				invert = (r*c)%2+(r*c)%3 == 0
			case 6:
				invert = ((r*c)%2+(r*c)%3)%2 == 0
			case 7:
				invert = ((r+c)%2+(r*c)%3)%2 == 0
			}
			if invert {
				grid[r][c] ^= 1
			}
		}
	}
}

func drawFormatInfo(grid [][]int8, mask, n int) {
	// ECC Level L = 01
	data := (0b01 << 3) | mask
	rem := data
	for i := 0; i < 10; i++ {
		rem = (rem << 1) ^ (((rem >> 9) & 1) * 0x537)
	}
	bits := ((data << 10) | rem) ^ 0x5412

	for i := 0; i < 6; i++ {
		grid[8][i] = int8((bits >> (14 - i)) & 1)
	}
	grid[8][7] = int8((bits >> 8) & 1)
	grid[8][8] = int8((bits >> 7) & 1)
	grid[7][8] = int8((bits >> 6) & 1)
	for i := 0; i < 6; i++ {
		grid[5-i][8] = int8((bits >> (5 - i)) & 1)
	}

	for i := 0; i < 8; i++ {
		grid[8][n-1-i] = int8((bits >> i) & 1)
	}
	for i := 0; i < 7; i++ {
		grid[n-1-i][8] = int8((bits >> (14 - i)) & 1)
	}
}

func calcPenalty(grid [][]int8, n int) int {
	pen := 0
	// Rule 1: runs of 5+ same color
	for r := 0; r < n; r++ {
		run := 1
		for c := 1; c < n; c++ {
			if grid[r][c] == grid[r][c-1] {
				run++
				if run == 5 {
					pen += 3
				} else if run > 5 {
					pen++
				}
			} else {
				run = 1
			}
		}
	}
	for c := 0; c < n; c++ {
		run := 1
		for r := 1; r < n; r++ {
			if grid[r][c] == grid[r-1][c] {
				run++
				if run == 5 {
					pen += 3
				} else if run > 5 {
					pen++
				}
			} else {
				run = 1
			}
		}
	}
	// Rule 2: 2x2 blocks
	for r := 0; r < n-1; r++ {
		for c := 0; c < n-1; c++ {
			v := grid[r][c]
			if v == grid[r][c+1] && v == grid[r+1][c] && v == grid[r+1][c+1] {
				pen += 3
			}
		}
	}
	// Rule 4: dark ratio
	dark := 0
	for r := 0; r < n; r++ {
		for c := 0; c < n; c++ {
			if grid[r][c] == 1 {
				dark++
			}
		}
	}
	pct := (dark * 100) / (n * n)
	diff := pct - 50
	if diff < 0 {
		diff = -diff
	}
	pen += (diff / 5) * 10
	return pen
}

// GF(256) with primitive polynomial 0x11D
var gfExp [512]byte
var gfLog [256]byte

func init() {
	x := 1
	for i := 0; i < 255; i++ {
		gfExp[i] = byte(x)
		gfLog[x] = byte(i)
		x <<= 1
		if x&0x100 != 0 {
			x ^= 0x11D
		}
	}
	for i := 255; i < 512; i++ {
		gfExp[i] = gfExp[i-255]
	}
}

func gfMul(a, b byte) byte {
	if a == 0 || b == 0 {
		return 0
	}
	return gfExp[int(gfLog[a])+int(gfLog[b])]
}

func rsGenerator(degree int) []byte {
	g := []byte{1}
	for i := 0; i < degree; i++ {
		next := make([]byte, len(g)+1)
		root := gfExp[i]
		for j := 0; j < len(g); j++ {
			next[j] ^= g[j]
			next[j+1] ^= gfMul(g[j], root)
		}
		g = next
	}
	return g
}

func rsEncode(data []byte, ecLen int) []byte {
	gen := rsGenerator(ecLen)
	rem := make([]byte, ecLen)
	for _, b := range data {
		factor := b ^ rem[0]
		copy(rem, rem[1:])
		rem[ecLen-1] = 0
		for j := 0; j < ecLen; j++ {
			rem[j] ^= gfMul(gen[j+1], factor)
		}
	}
	return rem
}
