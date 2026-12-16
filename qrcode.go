package admin

import (
	"errors"
	"fmt"
	"html/template"
	"regexp"
	"slices"
	"strings"
)

// qrCode is a QR code of ISO/IEC 18004 in byte mode, with error correction
// level M. It is a port of the PHP edition's encoder, so the setup page needs
// no other package and no outside service sees the secret.
type qrCode struct {
	version int
	size    int
	// dark and fixed are indexed by row and column. A fixed module belongs to
	// a pattern, so it holds no data and no mask changes it.
	dark  [][]bool
	fixed [][]bool
}

// The error correction codewords per block and the number of blocks of level
// M, by version.
var (
	qrECCPerBlock = []int{
		0, 10, 16, 26, 18, 24, 16, 18, 22, 22, 26, 30, 22, 22, 24, 24, 28, 28, 26, 26, 26,
		26, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28,
	}
	qrBlocks = []int{
		0, 1, 1, 1, 2, 2, 4, 4, 4, 5, 5, 5, 8, 9, 9, 10, 10, 11, 13, 14, 16,
		17, 17, 18, 20, 21, 23, 25, 26, 28, 29, 31, 33, 35, 37, 38, 40, 43, 45, 47, 49,
	}
)

// qrSVG draws text as a QR code of about 200 pixels, with a margin of 4
// modules. Each module is a whole number of pixels, so cameras read it well.
func qrSVG(text string) (template.HTML, error) {
	qr, err := newQRCode(text)
	if err != nil {
		return "", err
	}

	const margin = 4
	box := qr.size + 2*margin
	pixels := box * max(2, 200/box)
	var path strings.Builder
	for y, row := range qr.dark {
		for x, dark := range row {
			if dark {
				fmt.Fprintf(&path, "M%d,%dh1v1h-1z", x+margin, y+margin)
			}
		}
	}

	return template.HTML(fmt.Sprintf(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %[1]d %[1]d" width="%[2]d" height="%[2]d" shape-rendering="crispEdges" role="img" aria-label="QR code">`+
			`<rect width="100%%" height="100%%" fill="#ffffff"/><path d="%[3]s" fill="#000000"/></svg>`,
		box, pixels, path.String(),
	)), nil
}

func newQRCode(text string) (*qrCode, error) {
	qr := &qrCode{}
	for version := 1; version <= 40 && qr.version == 0; version++ {
		if 4+qrLengthBits(version)+8*len(text) <= 8*qrDataCodewords(version) {
			qr.version = version
		}
	}
	if qr.version == 0 {
		return nil, errors.New("super admin: the text is too long for a QR code")
	}
	qr.size = 4*qr.version + 17
	for range qr.size {
		qr.dark = append(qr.dark, make([]bool, qr.size))
		qr.fixed = append(qr.fixed, make([]bool, qr.size))
	}

	qr.drawPatterns()
	qr.drawData(qr.withErrorCorrection(qr.encode(text)))

	best, lowest := 0, -1
	for mask := range 8 {
		qr.mask(mask)
		qr.drawFormat(mask)
		if penalty := qr.penalty(); lowest < 0 || penalty < lowest {
			best, lowest = mask, penalty
		}
		qr.mask(mask)
	}
	qr.mask(best)
	qr.drawFormat(best)

	return qr, nil
}

func qrLengthBits(version int) int {
	if version < 10 {
		return 8
	}

	return 16
}

// qrModules is how many modules hold data or error correction.
func qrModules(version int) int {
	modules := (16*version+128)*version + 64
	if version >= 2 {
		alignments := version/7 + 2
		modules -= (25*alignments-10)*alignments - 55
	}
	if version >= 7 {
		modules -= 36
	}

	return modules
}

func qrDataCodewords(version int) int {
	return qrModules(version)/8 - qrECCPerBlock[version]*qrBlocks[version]
}

func (qr *qrCode) encode(text string) []byte {
	var bits []bool
	add := func(value, length int) {
		for i := length - 1; i >= 0; i-- {
			bits = append(bits, value>>i&1 == 1)
		}
	}
	add(4, 4)
	add(len(text), qrLengthBits(qr.version))
	for _, b := range []byte(text) {
		add(int(b), 8)
	}
	capacity := qrDataCodewords(qr.version)
	add(0, min(4, 8*capacity-len(bits)))
	add(0, (8-len(bits)%8)%8)

	codewords := make([]byte, 0, capacity)
	for part := range slices.Chunk(bits, 8) {
		var codeword byte
		for _, bit := range part {
			codeword <<= 1
			if bit {
				codeword |= 1
			}
		}
		codewords = append(codewords, codeword)
	}
	for padding := byte(0xec); len(codewords) < capacity; padding ^= 0xec ^ 0x11 {
		codewords = append(codewords, padding)
	}

	return codewords
}

// withErrorCorrection splits the data into blocks, adds each block's error
// correction, and takes the blocks' codewords in turns.
func (qr *qrCode) withErrorCorrection(data []byte) []byte {
	blocks, perBlock := qrBlocks[qr.version], qrECCPerBlock[qr.version]
	total := qrModules(qr.version) / 8
	short := blocks - total%blocks
	shortData := total/blocks - perBlock

	divisor := reedSolomonDivisor(perBlock)
	parts := make([][]byte, blocks)
	corrections := make([][]byte, blocks)
	for i := range parts {
		length := shortData
		if i >= short {
			length++
		}
		parts[i], data = data[:length], data[length:]
		corrections[i] = reedSolomonRemainder(parts[i], divisor)
	}

	result := make([]byte, 0, total)
	for i := range shortData + 1 {
		for _, part := range parts {
			if i < len(part) {
				result = append(result, part[i])
			}
		}
	}
	for i := range perBlock {
		for _, correction := range corrections {
			result = append(result, correction[i])
		}
	}

	return result
}

func reedSolomonDivisor(degree int) []byte {
	result := make([]byte, degree)
	result[degree-1] = 1
	root := byte(1)
	for range degree {
		for j := range result {
			result[j] = multiply(result[j], root)
			if j+1 < degree {
				result[j] ^= result[j+1]
			}
		}
		root = multiply(root, 2)
	}

	return result
}

func reedSolomonRemainder(data, divisor []byte) []byte {
	result := make([]byte, len(divisor))
	for _, b := range data {
		factor := b ^ result[0]
		copy(result, result[1:])
		result[len(result)-1] = 0
		for i, coefficient := range divisor {
			result[i] ^= multiply(coefficient, factor)
		}
	}

	return result
}

// multiply multiplies in the field GF(2^8) with the polynomial 0x11d.
func multiply(x, y byte) byte {
	z := 0
	for i := 7; i >= 0; i-- {
		z = z<<1 ^ z>>7*0x11d
		z ^= int(y>>i&1) * int(x)
	}

	return byte(z)
}

func (qr *qrCode) fix(x, y int, dark bool) { qr.dark[y][x], qr.fixed[y][x] = dark, true }

func (qr *qrCode) drawPatterns() {
	for i := range qr.size {
		qr.fix(6, i, i%2 == 0)
		qr.fix(i, 6, i%2 == 0)
	}

	for _, center := range [][2]int{{3, 3}, {qr.size - 4, 3}, {3, qr.size - 4}} {
		for dy := -4; dy <= 4; dy++ {
			for dx := -4; dx <= 4; dx++ {
				x, y := center[0]+dx, center[1]+dy
				if x >= 0 && x < qr.size && y >= 0 && y < qr.size {
					distance := max(dx, -dx, dy, -dy)
					qr.fix(x, y, distance != 2 && distance != 4)
				}
			}
		}
	}

	positions := qr.alignments()
	last := len(positions) - 1
	for i, x := range positions {
		for j, y := range positions {
			if i == 0 && j == 0 || i == 0 && j == last || i == last && j == 0 {
				continue
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					qr.fix(x+dx, y+dy, max(dx, -dx, dy, -dy) != 1)
				}
			}
		}
	}

	qr.drawFormat(0)
	qr.drawVersion()
}

func (qr *qrCode) alignments() []int {
	if qr.version == 1 {
		return nil
	}
	count := qr.version/7 + 2
	step := (qr.version*8 + count*3 + 5) / (count*4 - 4) * 2
	positions := []int{6}
	for i := count - 2; i >= 0; i-- {
		positions = append(positions, qr.size-7-i*step)
	}

	return positions
}

func (qr *qrCode) drawFormat(mask int) {
	remainder := mask
	for range 10 {
		remainder = remainder<<1 ^ remainder>>9*0x537
	}
	bits := (mask<<10 | remainder) ^ 0x5412
	bit := func(i int) bool { return bits>>i&1 == 1 }

	for i := range 6 {
		qr.fix(8, i, bit(i))
	}
	qr.fix(8, 7, bit(6))
	qr.fix(8, 8, bit(7))
	qr.fix(7, 8, bit(8))
	for i := 9; i < 15; i++ {
		qr.fix(14-i, 8, bit(i))
	}
	for i := range 8 {
		qr.fix(qr.size-1-i, 8, bit(i))
	}
	for i := 8; i < 15; i++ {
		qr.fix(8, qr.size-15+i, bit(i))
	}
	qr.fix(8, qr.size-8, true)
}

func (qr *qrCode) drawVersion() {
	if qr.version < 7 {
		return
	}
	remainder := qr.version
	for range 12 {
		remainder = remainder<<1 ^ remainder>>11*0x1f25
	}
	bits := qr.version<<12 | remainder
	for i := range 18 {
		a, b := qr.size-11+i%3, i/3
		qr.fix(a, b, bits>>i&1 == 1)
		qr.fix(b, a, bits>>i&1 == 1)
	}
}

// drawData fills the free modules in columns of two, from the right, going up
// and down in turns.
func (qr *qrCode) drawData(codewords []byte) {
	i := 0
	for right := qr.size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for step := range qr.size {
			y := step
			if (right+1)&2 == 0 {
				y = qr.size - 1 - step
			}
			for _, x := range []int{right, right - 1} {
				if !qr.fixed[y][x] && i < 8*len(codewords) {
					qr.dark[y][x] = codewords[i/8]>>(7-i%8)&1 == 1
					i++
				}
			}
		}
	}
}

// mask inverts the modules that a mask covers. Applying it again undoes it.
func (qr *qrCode) mask(mask int) {
	for y := range qr.size {
		for x := range qr.size {
			var invert bool
			switch mask {
			case 0:
				invert = (x+y)%2 == 0
			case 1:
				invert = y%2 == 0
			case 2:
				invert = x%3 == 0
			case 3:
				invert = (x+y)%3 == 0
			case 4:
				invert = (x/3+y/2)%2 == 0
			case 5:
				invert = x*y%2+x*y%3 == 0
			case 6:
				invert = (x*y%2+x*y%3)%2 == 0
			case 7:
				invert = ((x+y)%2+x*y%3)%2 == 0
			}
			if invert && !qr.fixed[y][x] {
				qr.dark[y][x] = !qr.dark[y][x]
			}
		}
	}
}

var qrRuns = regexp.MustCompile(`0{5,}|1{5,}`)

// penalty scores how hard the code is to read, by the standard's four rules.
func (qr *qrCode) penalty() int {
	var lines []string
	dark := 0
	for i := range qr.size {
		row, column := make([]byte, qr.size), make([]byte, qr.size)
		for j := range qr.size {
			row[j], column[j] = '0', '0'
			if qr.dark[i][j] {
				row[j] = '1'
				dark++
			}
			if qr.dark[j][i] {
				column[j] = '1'
			}
		}
		lines = append(lines, string(row), string(column))
	}

	penalty := 0
	for _, line := range lines {
		for _, run := range qrRuns.FindAllString(line, -1) {
			penalty += len(run) - 2
		}
		for i := range len(line) {
			if strings.HasPrefix(line[i:], "10111010000") || strings.HasPrefix(line[i:], "00001011101") {
				penalty += 40
			}
		}
	}

	for y := range qr.size - 1 {
		for x := range qr.size - 1 {
			color := qr.dark[y][x]
			if color == qr.dark[y][x+1] && color == qr.dark[y+1][x] && color == qr.dark[y+1][x+1] {
				penalty += 3
			}
		}
	}

	total := qr.size * qr.size
	uneven := 20*dark - 10*total
	uneven = max(uneven, -uneven)

	return penalty + ((uneven+total-1)/total-1)*10
}
