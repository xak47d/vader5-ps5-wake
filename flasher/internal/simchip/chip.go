// Package simchip is a software copy of the SI chip in its USB update mode, for tests. It is
// written from the protocol and the chip's own start-up code, not from the code it tests.
package simchip

import (
	"bytes"
	"encoding/binary"
	"math/rand"
)

// Mode is what runs on the chip.
type Mode int

const (
	App    Mode = iota // the normal program
	ROM                // the built-in USB mode, before a loader was uploaded
	Loader             // the uploaded RAM loader
	Dead               // a valid header with a damaged program behind it: the chip hangs
	Off                // no power
)

func (m Mode) String() string { return [...]string{"app", "rom", "loader", "dead", "off"}[m] }

// Fault happens at one command, counted from the first erase or write.
type Fault struct {
	At   int
	Kind string
}

// Kinds lists the faults.
var Kinds = []string{"refused", "lost-reply", "half", "silent-half", "stuck-bit", "read-noise", "power"}

// Chip holds the state.
type Chip struct {
	Flash  []byte
	Mode   Mode
	Loader []byte // the RAM loader that may be started
	Fault  *Fault
	More   map[int]string // further faults, by command
	Count  int            // commands since the first erase or write
	Erased map[uint32]int
	Wrote  map[uint32]int
	Bad    []string // protocol violations
	Worn   uint32   // an address whose lowest bit stays 0 (0: none)
	ram    map[uint32][]byte
	rnd    *rand.Rand
	// Snapshot is called after every change of the flash, also after half of one.
	Snapshot func(c *Chip)
}

// New returns a chip whose program has just been asked to enter USB mode.
func New(flash, loader []byte) *Chip {
	return &Chip{Flash: bytes.Clone(flash), Mode: ROM, Loader: loader, Erased: map[uint32]int{}, Wrote: map[uint32]int{}, ram: map[uint32][]byte{}, rnd: rand.New(rand.NewSource(1))}
}

var crcTable = func() (t [256]uint16) {
	for i := range t {
		c := uint16(i) << 8
		for range 8 {
			if c&0x8000 != 0 {
				c = c<<1 ^ 0x1021
			} else {
				c <<= 1
			}
		}

		t[i] = c
	}

	return
}()

func crc(b []byte) (c uint16) {
	for _, x := range b {
		c = c<<8 ^ crcTable[byte(c>>8)^x]
	}

	return
}

func unscramble(b []byte, key uint16) []byte {
	out := make([]byte, len(b))
	for i, x := range b {
		out[i] = x ^ byte(key)
		top := key >> 15
		key = key<<1 ^ top*0x1021
	}

	return out
}

// Boot starts the chip like its start-up code at flash 0xa0: find "app_dir_head", check the 32-byte
// header at 0x3000 and nothing else, run the program. Whether that program is whole is checked here
// with the area checksum, which the start-up code does not look at.
func (c *Chip) Boot() Mode {
	c.ram = map[uint32][]byte{}
	c.Mode = ROM

	head := unscramble(c.Flash[:32], 0xffff)
	if crc(head[2:]) != binary.LittleEndian.Uint16(head) {
		return c.Mode
	}

	for i := 1; i < 5; i++ {
		e := unscramble(c.Flash[32*i:32*i+32], 0xffff)
		if crc(e[2:]) != binary.LittleEndian.Uint16(e) {
			return c.Mode
		}

		if !bytes.HasPrefix(e[16:], []byte("app_dir_head\x00")) {
			continue
		}

		at := binary.LittleEndian.Uint32(e[4:])
		h := unscramble(c.Flash[at:at+32], 0x5f0f)

		if crc(h[2:]) != binary.LittleEndian.Uint16(h) {
			return c.Mode
		}

		n := binary.LittleEndian.Uint32(h[8:])

		area := make([]byte, 0, n+32)
		for o := uint32(0); o < n; o += 32 {
			area = append(area, unscramble(c.Flash[at+o:at+o+32], 0x5f0f^uint16(o>>2))...)
		}

		if c.Mode = App; crc(area[32:n]) != binary.LittleEndian.Uint16(h[2:]) {
			c.Mode = Dead
		}

		return c.Mode
	}

	return c.Mode
}

// Result of one command: Gone means that the chip left the bus.
type Result struct{ Failed, Gone bool }

func (c *Chip) changed() {
	if c.Snapshot != nil {
		c.Snapshot(c)
	}
}

func (c *Chip) violation(s string) Result {
	c.Bad = append(c.Bad, s)
	return Result{Failed: true}
}

// Command runs one 16-byte command. For out it takes data, otherwise it fills data.
func (c *Chip) Command(out bool, cdb []byte, data []byte) Result {
	op := binary.BigEndian.Uint16(cdb)
	addr := binary.BigEndian.Uint32(cdb[2:])
	size := int(binary.BigEndian.Uint16(cdb[6:]))

	if c.Mode != ROM && c.Mode != Loader {
		return Result{Gone: true}
	}

	switch op {
	case 0xfb06:
		if c.Mode == Loader {
			c.Mode = Dead // it overwrote itself
			return c.violation("loader uploaded over a running loader")
		}

		if !out || size != len(data) || crc(data) != binary.LittleEndian.Uint16(cdb[9:]) {
			return c.violation("bad RAM write")
		}

		c.ram[addr] = bytes.Clone(data)

		return Result{}
	case 0xfd07:
		clear(data)
		copy(data, c.ram[addr])

		return Result{}
	case 0xfb08:
		var got []byte
		for a := addr; len(got) < len(c.Loader) && c.ram[a] != nil; a += 512 {
			got = append(got, c.ram[a]...)
		}

		if c.Mode != ROM || !bytes.Equal(got, c.Loader) {
			return c.violation("jump into something else than the loader")
		}

		c.Mode = Loader

		clear(data)
		copy(data, cdb[:2])

		return Result{}
	}

	if c.Mode != Loader {
		return Result{Failed: true} // the ROM does not know the rest
	}

	mutates := op == 0xfb01 || op == 0xfb04
	if mutates || c.Count > 0 {
		c.Count++
	}

	kind := ""
	if c.Fault != nil && c.Count == c.Fault.At {
		kind = c.Fault.Kind
	} else if k, ok := c.More[c.Count]; ok && c.Count > 0 {
		kind = k
	}

	switch op {
	case 0xfc0a:
		clear(data)
		copy(data, []byte{0xfc, 0x0a, 3, 0, 0x13, 0x70, 0xcd, 0})
	case 0xfc14:
		clear(data)
		copy(data, []byte{0xfc, 0x14, 0, 0, 2, 0})
	case 0xfc0c:
		c.Boot()
		return Result{Gone: true}
	case 0xfd05:
		if out || int(addr)+len(data) > len(c.Flash) {
			return c.violation("read outside the flash")
		}

		if kind == "refused" {
			return Result{Failed: true}
		}

		n := len(data)
		if kind == "half" || kind == "silent-half" {
			n /= 2
		}

		copy(data[:n], c.Flash[addr:])

		if kind == "read-noise" || kind == "stuck-bit" {
			data[c.rnd.Intn(len(data))] ^= 1 << c.rnd.Intn(8)
		}

		if kind == "power" {
			c.Mode = Off
			return Result{Gone: true}
		}

		return Result{Failed: kind == "half" || kind == "lost-reply"}
	case 0xfb01, 0xfb04:
		return c.mutate(op, addr, out, cdb, data, kind)
	default:
		return c.violation("unknown command")
	}

	if kind == "refused" || kind == "lost-reply" {
		return Result{Failed: true}
	}

	return Result{}
}

func (c *Chip) mutate(op uint16, addr uint32, out bool, cdb, data []byte, kind string) Result {
	var next []byte

	if op == 0xfb01 {
		if out || addr%4096 != 0 || int(addr) >= len(c.Flash) {
			return c.violation("bad erase")
		}

		c.Erased[addr]++

		next = bytes.Repeat([]byte{0xff}, 4096)
	} else {
		if !out || addr%256 != 0 || len(data) != 256 || int(addr)+256 > len(c.Flash) || crc(data) != binary.LittleEndian.Uint16(cdb[9:]) {
			return c.violation("bad write")
		}

		c.Wrote[addr]++

		next = make([]byte, 256)
		for i := range next { // writing can only clear bits
			next[i] = c.Flash[int(addr)+i] & data[i]
		}
	}

	if kind == "refused" {
		return Result{Failed: true}
	}

	n := len(next)
	half := kind == "half" || kind == "silent-half" || kind == "power"
	if half {
		n = c.rnd.Intn(len(next))
	}

	copy(c.Flash[addr:], next[:n])

	if half && n < len(next) { // the cell at the edge is only partly changed
		c.Flash[int(addr)+n] = next[n] ^ byte(c.rnd.Intn(256))&(next[n]^c.Flash[int(addr)+n])
	}

	if kind == "stuck-bit" {
		c.Flash[int(addr)+c.rnd.Intn(len(next))] ^= 1 << c.rnd.Intn(8)
	}

	if c.Worn != 0 {
		c.Flash[c.Worn] &^= 1
	}

	c.changed()

	if kind == "power" {
		c.Mode = Off
		return Result{Gone: true}
	}

	if op == 0xfb01 {
		clear(data)
		copy(data, cdb[:2])
	}

	return Result{Failed: kind == "half" || kind == "lost-reply"}
}
