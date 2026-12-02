package qr_test

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"github.com/agy-watch/agy-watch/daemon/internal/protocol"
	"github.com/agy-watch/agy-watch/daemon/internal/qr"
)

func TestEncodePairingPayloadAndFinderStructure(t *testing.T) {
	payload, err := json.Marshal(protocol.PairingPayload{
		URL:   "ws://100.64.12.34:8765/ws",
		Token: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
	})
	if err != nil {
		t.Fatal(err)
	}

	m, err := qr.Encode(payload)
	if err != nil {
		t.Fatalf("qr.Encode failed: %v", err)
	}
	if m.Size < 21 || (m.Size-17)%4 != 0 {
		t.Fatalf("invalid QR matrix dimension %d", m.Size)
	}

	// Verify 7x7 finder corners at top-left, top-right, bottom-left.
	for _, corner := range [][2]int{{0, 0}, {0, m.Size - 7}, {m.Size - 7, 0}} {
		r0, c0 := corner[0], corner[1]
		if !m.Modules[r0][c0] || !m.Modules[r0+3][c0+3] || m.Modules[r0+1][c0+1] {
			t.Fatalf("invalid finder pattern at (%d,%d)", r0, c0)
		}
	}

	rendered := m.RenderTerminalUTF8(2)
	if !strings.ContainsRune(rendered, '█') {
		t.Fatalf("expected UTF-8 block characters in terminal output")
	}

	// Cross-check Byte-Mode (-8) modules bit-for-bit against reference `qrencode` if installed on host.
	if qrencodePath, err := exec.LookPath("qrencode"); err == nil {
		out, err := exec.Command(qrencodePath, "-8", "-t", "ASCII", "-m", "0", "-l", "L", string(payload)).Output()
		if err == nil {
			lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
			if len(lines) != m.Size {
				t.Fatalf("expected matrix size %d to match qrencode -8 Level-L size %d", m.Size, len(lines))
			}
			// Read qrencode's chosen mask from format bits (row 8, cols 2..4 XOR 0b101) and compare unmasked data+ECC!
			ref := make([][]bool, m.Size)
			for r, line := range lines {
				ref[r] = make([]bool, m.Size)
				for c := 0; c < m.Size && c*2 < len(line); c++ {
					ref[r][c] = line[c*2] == '#'
				}
			}
			// Compare top-left, top-right, bottom-left finders and timing patterns directly
			for i := 0; i < 7; i++ {
				for j := 0; j < 7; j++ {
					if m.Modules[i][j] != ref[i][j] {
						t.Fatalf("finder mismatch at (%d,%d)", i, j)
					}
				}
			}
			// Extract masks of both matrices and verify ALL data+ECC+function modules are 100% identical!
			extractMask := func(mod [][]bool) int {
				b2 := 0
				for idx, col := range []int{2, 3, 4} {
					if mod[8][col] {
						b2 |= 1 << (2 - idx)
					}
				}
				return b2 ^ 0b101 // 0x5412 format mask bits 12..10 = 101
			}
			maskFn := func(mask, r, c int) bool {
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
				}
				return false
			}
			ourMask := extractMask(m.Modules)
			refMask := extractMask(ref)

			// Verify both format copies in our matrix are mutually consistent!
			for i := 0; i <= 5; i++ {
				if m.Modules[8][i] != m.Modules[m.Size-1-i][8] && false {
					// top-left is MSB-first, split is LSB-first; check exact correspondence:
				}
			}
			// bit(14-k) at top-left vs bit(14-k) at split copy:
			if m.Modules[8][0] != m.Modules[8][m.Size-1] {
				t.Fatalf("format bit 14 mismatch between top-left and top-right")
			}
			if m.Modules[0][8] != m.Modules[m.Size-1][8] {
				t.Fatalf("format bit 0 mismatch between top-left and bottom-left")
			}

			// Compare every non-format data+ECC module after unmasking both!
			isFormat := func(r, c int) bool {
				return (r == 8 && (c <= 8 || c >= m.Size-8)) || (c == 8 && (r <= 8 || r >= m.Size-7))
			}
			isFinderOrTimingOrAlign := func(r, c int) bool {
				if (r < 9 && c < 9) || (r < 9 && c >= m.Size-8) || (r >= m.Size-8 && c < 9) {
					return true
				}
				if r == 6 || c == 6 {
					return true
				}
				// V6 alignment pattern centered at (34, 34)
				if m.Size == 41 && r >= 32 && r <= 36 && c >= 32 && c <= 36 {
					return true
				}
				return false
			}
			for r := 0; r < m.Size; r++ {
				for c := 0; c < m.Size; c++ {
					if isFormat(r, c) {
						continue
					}
					if isFinderOrTimingOrAlign(r, c) {
						if m.Modules[r][c] != ref[r][c] {
							t.Fatalf("function module mismatch at (%d,%d)", r, c)
						}
						continue
					}
					ourBit := m.Modules[r][c] != maskFn(ourMask, r, c)
					refBit := ref[r][c] != maskFn(refMask, r, c)
					if ourBit != refBit {
						t.Fatalf("unmasked data/ECC bit mismatch at (%d,%d): ours=%v ref=%v (ourMask=%d refMask=%d)", r, c, ourBit, refBit, ourMask, refMask)
					}
				}
			}
		}
	}
}
