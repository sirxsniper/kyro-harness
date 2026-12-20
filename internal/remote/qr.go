package remote

import (
	"errors"
	"strings"
)

// A QR code (ISO/IEC 18004) of a remote's address, so a phone opens it from
// the terminal: byte mode, error correction level M, versions 1 to 10 (up
// to 213 bytes), the mask with the lowest penalty.

// qrECC and qrBlocks are the error correction codewords per block and the
// blocks, by version, at level M.
var (
	qrECC    = [11]int{0, 10, 16, 26, 18, 24, 16, 18, 22, 22, 26}
	qrBlocks = [11]int{0, 1, 1, 1, 2, 2, 4, 4, 4, 5, 5}
	qrAlign  = [11][]int{nil, nil, {6, 18}, {6, 22}, {6, 26}, {6, 30}, {6, 34}, {6, 22, 38}, {6, 24, 42}, {6, 26, 46}, {6, 28, 50}}
)

// QRCode is a QR code's modules: true is dark.
type QRCode struct {
	Size    int
	Version int
	Mask    int
	dark    [][]bool
	fixed   [][]bool // the function patterns, which data and masks never touch
}

// Dark reports whether the module at column x, row y is dark.
func (q *QRCode) Dark(x, y int) bool { return q.dark[y][x] }

// EncodeQR is text as a QR code.
func EncodeQR(text string) (*QRCode, error) { return encodeQR([]byte(text), -1) }

// encodeQR encodes data with mask (-1: the best one).
func encodeQR(data []byte, mask int) (*QRCode, error) {
	ver := 0
	for v := 1; v <= 10; v++ {
		count := 8
		if v >= 10 {
			count = 16
		}
		if 4+count+8*len(data) <= qrDataCodewords(v)*8 {
			ver = v
			break
		}
	}
	if ver == 0 {
		return nil, errors.New("too long for a QR code here")
	}
	// The bits: byte mode, the count, the bytes, the terminator, padding.
	var bits []bool
	put := func(v, n int) {
		for i := n - 1; i >= 0; i-- {
			bits = append(bits, v>>i&1 == 1)
		}
	}
	put(0b0100, 4)
	if ver >= 10 {
		put(len(data), 16)
	} else {
		put(len(data), 8)
	}
	for _, b := range data {
		put(int(b), 8)
	}
	capBits := qrDataCodewords(ver) * 8
	put(0, min(4, capBits-len(bits)))
	put(0, (8-len(bits)%8)%8)
	for pad := 0xEC; len(bits) < capBits; pad ^= 0xEC ^ 0x11 {
		put(pad, 8)
	}
	words := make([]byte, len(bits)/8)
	for i := range words {
		for j := 0; j < 8; j++ {
			if bits[i*8+j] {
				words[i] |= 1 << (7 - j)
			}
		}
	}
	q := newQR(ver)
	q.place(qrInterleave(ver, words))
	if mask < 0 {
		best := -1
		for m := 0; m < 8; m++ {
			q.applyMask(m)
			q.format(m)
			if p := q.penalty(); best < 0 || p < best {
				best, mask = p, m
			}
			q.applyMask(m) // undone: a mask is its own inverse
		}
	}
	q.applyMask(mask)
	q.format(mask)
	q.Mask = mask
	return q, nil
}

// qrRawModules is how many modules of version v hold data and its error
// correction.
func qrRawModules(v int) int {
	n := (16*v+128)*v + 64
	if v >= 2 {
		align := v/7 + 2
		n -= (25*align-10)*align - 55
		if v >= 7 {
			n -= 36
		}
	}
	return n
}

// qrDataCodewords is how many codewords of version v hold data.
func qrDataCodewords(v int) int { return qrRawModules(v)/8 - qrECC[v]*qrBlocks[v] }

// qrInterleave splits data into blocks, adds each one's error correction,
// and interleaves them.
func qrInterleave(v int, data []byte) []byte {
	blocks, ecc := qrBlocks[v], qrECC[v]
	raw := qrRawModules(v) / 8
	short := blocks - raw%blocks
	shortLen := raw / blocks
	div := rsDivisor(ecc)
	var all [][]byte
	k := 0
	for i := 0; i < blocks; i++ {
		n := shortLen - ecc
		if i >= short {
			n++
		}
		dat := data[k : k+n]
		k += n
		block := make([]byte, shortLen+1)
		copy(block, dat)
		copy(block[len(block)-ecc:], rsRemainder(dat, div))
		all = append(all, block)
	}
	out := make([]byte, 0, raw)
	for i := 0; i < len(all[0]); i++ {
		for j := range all {
			if i != shortLen-ecc || j >= short { // the padding of short blocks is skipped
				out = append(out, all[j][i])
			}
		}
	}
	return out
}

func rsMul(x, y int) int {
	z := 0
	for i := 7; i >= 0; i-- {
		z = z<<1 ^ (z>>7)*0x11D
		z ^= (y >> i & 1) * x
	}
	return z
}

func rsDivisor(degree int) []byte {
	r := make([]byte, degree)
	r[degree-1] = 1
	root := 1
	for i := 0; i < degree; i++ {
		for j := range r {
			r[j] = byte(rsMul(int(r[j]), root))
			if j+1 < len(r) {
				r[j] ^= r[j+1]
			}
		}
		root = rsMul(root, 2)
	}
	return r
}

func rsRemainder(data, div []byte) []byte {
	r := make([]byte, len(div))
	for _, b := range data {
		f := int(b ^ r[0])
		copy(r, r[1:])
		r[len(r)-1] = 0
		for i := range r {
			r[i] ^= byte(rsMul(int(div[i]), f))
		}
	}
	return r
}

// newQR draws the function patterns of version v.
func newQR(v int) *QRCode {
	size := 17 + 4*v
	q := &QRCode{Size: size, Version: v, dark: make([][]bool, size), fixed: make([][]bool, size)}
	for i := range q.dark {
		q.dark[i] = make([]bool, size)
		q.fixed[i] = make([]bool, size)
	}
	for i := 0; i < size; i++ {
		q.set(6, i, i%2 == 0)
		q.set(i, 6, i%2 == 0)
	}
	for _, c := range [][2]int{{3, 3}, {size - 4, 3}, {3, size - 4}} {
		for dy := -4; dy <= 4; dy++ {
			for dx := -4; dx <= 4; dx++ {
				x, y := c[0]+dx, c[1]+dy
				if x >= 0 && x < size && y >= 0 && y < size {
					d := max(abs(dx), abs(dy))
					q.set(x, y, d != 2 && d != 4)
				}
			}
		}
	}
	pos := qrAlign[v]
	for i := range pos {
		for j := range pos {
			if i == 0 && j == 0 || i == 0 && j == len(pos)-1 || i == len(pos)-1 && j == 0 {
				continue
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					q.set(pos[i]+dx, pos[j]+dy, max(abs(dx), abs(dy)) != 1)
				}
			}
		}
	}
	q.format(0) // reserves the format areas; drawn again with the mask
	if v >= 7 {
		rem := v
		for i := 0; i < 12; i++ {
			rem = rem<<1 ^ (rem>>11)*0x1F25
		}
		bits := v<<12 | rem
		for i := 0; i < 18; i++ {
			bit := bits>>i&1 == 1
			a, b := size-11+i%3, i/3
			q.set(a, b, bit)
			q.set(b, a, bit)
		}
	}
	return q
}

func (q *QRCode) set(x, y int, dark bool) {
	q.dark[y][x] = dark
	q.fixed[y][x] = true
}

// format draws the format bits: level M and mask.
func (q *QRCode) format(mask int) {
	data := 0<<3 | mask // level M is 00
	rem := data
	for i := 0; i < 10; i++ {
		rem = rem<<1 ^ (rem>>9)*0x537
	}
	bits := (data<<10 | rem) ^ 0x5412
	bit := func(i int) bool { return bits>>i&1 == 1 }
	for i := 0; i <= 5; i++ {
		q.set(8, i, bit(i))
	}
	q.set(8, 7, bit(6))
	q.set(8, 8, bit(7))
	q.set(7, 8, bit(8))
	for i := 9; i < 15; i++ {
		q.set(14-i, 8, bit(i))
	}
	for i := 0; i < 8; i++ {
		q.set(q.Size-1-i, 8, bit(i))
	}
	for i := 8; i < 15; i++ {
		q.set(8, q.Size-15+i, bit(i))
	}
	q.set(8, q.Size-8, true)
}

// place writes the codewords in the zigzag order.
func (q *QRCode) place(words []byte) {
	i := 0
	for right := q.Size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for vert := 0; vert < q.Size; vert++ {
			for j := 0; j < 2; j++ {
				x := right - j
				y := vert
				if (right+1)&2 == 0 {
					y = q.Size - 1 - vert
				}
				if !q.fixed[y][x] && i < len(words)*8 {
					q.dark[y][x] = words[i>>3]>>(7-i&7)&1 == 1
					i++
				}
			}
		}
	}
}

func (q *QRCode) applyMask(m int) {
	for y := 0; y < q.Size; y++ {
		for x := 0; x < q.Size; x++ {
			if q.fixed[y][x] {
				continue
			}
			var inv bool
			switch m {
			case 0:
				inv = (x+y)%2 == 0
			case 1:
				inv = y%2 == 0
			case 2:
				inv = x%3 == 0
			case 3:
				inv = (x+y)%3 == 0
			case 4:
				inv = (x/3+y/2)%2 == 0
			case 5:
				inv = x*y%2+x*y%3 == 0
			case 6:
				inv = (x*y%2+x*y%3)%2 == 0
			case 7:
				inv = ((x+y)%2+x*y%3)%2 == 0
			}
			if inv {
				q.dark[y][x] = !q.dark[y][x]
			}
		}
	}
}

// penalty is the standard's score of how hard the code is to read: runs
// of one colour, 2x2 blocks, finder-like 1:1:3:1:1 runs with four light
// modules (or the quiet zone) on a side, and the share of dark modules.
func (q *QRCode) penalty() int {
	n := q.Size
	p := 0
	finder := []bool{true, false, true, true, true, false, true}
	line := func(get func(i int) bool) {
		run := 1
		for i := 1; i <= n; i++ {
			if i < n && get(i) == get(i-1) {
				run++
				continue
			}
			if run >= 5 {
				p += 3 + run - 5
			}
			run = 1
		}
		light := func(from, to int) bool {
			for k := from; k < to; k++ {
				if k >= 0 && k < n && get(k) {
					return false
				}
			}
			return true
		}
		for i := 0; i+7 <= n; i++ {
			match := true
			for k, d := range finder {
				if get(i+k) != d {
					match = false
					break
				}
			}
			if match && (light(i-4, i) || light(i+7, i+11)) {
				p += 40
			}
		}
	}
	for y := 0; y < n; y++ {
		line(func(i int) bool { return q.dark[y][i] })
	}
	for x := 0; x < n; x++ {
		line(func(i int) bool { return q.dark[i][x] })
	}
	darkN := 0
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if q.dark[y][x] {
				darkN++
			}
			if x+1 < n && y+1 < n {
				c := q.dark[y][x]
				if q.dark[y][x+1] == c && q.dark[y+1][x] == c && q.dark[y+1][x+1] == c {
					p += 3
				}
			}
		}
	}
	total := n * n
	return p + 10*(abs(darkN*20-total*10)/total)
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// QR is text's QR code as terminal rows: two modules a row in upper half
// blocks, coloured black and white whatever the terminal's theme, with a
// quiet zone of two modules. nil when text is too long.
func QR(text string) []string {
	q, err := EncodeQR(text)
	if err != nil {
		return nil
	}
	const quiet = 2
	n := q.Size + 2*quiet
	dark := func(x, y int) bool {
		x, y = x-quiet, y-quiet
		if x < 0 || y < 0 || x >= q.Size || y >= q.Size {
			return false
		}
		return q.dark[y][x]
	}
	colour := func(d bool) string {
		if d {
			return "16"
		}
		return "231"
	}
	var rows []string
	for y := 0; y < n; y += 2 {
		var b strings.Builder
		fg, bg := "", ""
		for x := 0; x < n; x++ {
			top, bottom := colour(dark(x, y)), colour(y+1 < n && dark(x, y+1))
			if top != fg || bottom != bg {
				fg, bg = top, bottom
				b.WriteString(esc + "[38;5;" + fg + ";48;5;" + bg + "m")
			}
			b.WriteRune('▀')
		}
		b.WriteString(esc + "[0m")
		rows = append(rows, b.String())
	}
	return rows
}

// esc starts an escape sequence.
const esc = "\x1b"
