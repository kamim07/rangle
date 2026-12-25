package motion

// A binary range coder with adaptive probabilities. Probabilities are 16-bit
// and learn quickly at first and slowly later, because a take has only a few
// thousand symbols. Everything is integer arithmetic below 2^48, so the
// JavaScript decoder reproduces it exactly.

type chance struct {
	lean int32 // probability of a zero, less a half: a new one is even
	n    uint8
}

func (c *chance) zero() uint32 { return uint32(1<<15 + c.lean) }

var learning = [...]uint32{26000, 18000, 13500, 10800, 9000, 7700, 6700, 5900, 5200, 4600, 4100, 3700, 3300, 3000, 2800, 2600, 2400}

func (c *chance) update(bit int) {
	p, rate := c.zero(), learning[c.n]
	if bit == 0 {
		p += (65535 - p) * rate >> 16
	} else {
		p -= p * rate >> 16
	}
	c.lean = int32(min(max(p, 200), 65335)) - 1<<15
	if int(c.n) < len(learning)-1 {
		c.n++
	}
}

type encoder struct {
	low     uint64
	size    uint32
	cache   byte
	pending int
	out     []byte
	started bool
}

func newEncoder() *encoder { return &encoder{size: 0xffffffff, pending: 1} }

func (e *encoder) bit(c *chance, bit int) {
	bound := uint32(uint64(e.size) * uint64(c.zero()) >> 16)
	if bit == 0 {
		e.size = bound
	} else {
		e.low += uint64(bound)
		e.size -= bound
	}
	c.update(bit)
	e.normalise()
}

// even codes a bit that is equally likely to be zero or one.
func (e *encoder) even(bit int) {
	e.size >>= 1
	if bit != 0 {
		e.low += uint64(e.size)
	}
	e.normalise()
}

func (e *encoder) normalise() {
	for e.size < 1<<24 {
		e.shift()
		e.size <<= 8
	}
}

func (e *encoder) shift() {
	if e.low < 0xff000000 || e.low > 0xffffffff {
		carry := byte(e.low >> 32)
		for ; e.pending > 0; e.pending-- {
			if e.started {
				e.out = append(e.out, e.cache+carry)
			}
			e.started = true
			e.cache = 0xff
		}
		e.cache = byte(e.low >> 24)
	}
	e.pending++
	e.low = e.low & 0x00ffffff << 8
}

// spareBytes is how far a decoder reads past the end, where it finds zeros.
const spareBytes = 3

// finish flushes only the bytes the decoder needs. Any value in [low, low+size)
// decodes the same. Files end in one way only, so that no bytes can be hidden
// there: with the one value whose last three bytes are zero and which lies less
// than 2^24 above low. The three zeros are not written.
func (e *encoder) finish() []byte {
	e.low = (e.low + 1<<24 - 1) &^ (1<<24 - 1)
	for range 5 {
		e.shift()
	}
	return e.out[:len(e.out)-spareBytes]
}

type decoder struct {
	size, code uint32
	in         []byte
	at         int
}

func newDecoder(in []byte) *decoder {
	d := &decoder{size: 0xffffffff, in: in}
	for range 4 {
		d.code = d.code<<8 | uint32(d.next())
	}
	return d
}

// ended says whether nothing but the one proper ending follows.
func (d *decoder) ended() bool { return d.at == len(d.in)+spareBytes && d.code < 1<<24 }

func (d *decoder) next() byte {
	if d.at < len(d.in) {
		d.at++
		return d.in[d.at-1]
	}
	d.at++
	return 0
}

func (d *decoder) bit(c *chance) int {
	bound := uint32(uint64(d.size) * uint64(c.zero()) >> 16)
	bit := 0
	if d.code < bound {
		d.size = bound
	} else {
		d.code -= bound
		d.size -= bound
		bit = 1
	}
	c.update(bit)
	d.normalise()
	return bit
}

func (d *decoder) even() int {
	d.size >>= 1
	bit := 0
	if d.code >= d.size {
		d.code -= d.size
		bit = 1
	}
	d.normalise()
	return bit
}

func (d *decoder) normalise() {
	for d.size < 1<<24 {
		d.size <<= 8
		d.code = d.code<<8 | uint32(d.next())
	}
}
