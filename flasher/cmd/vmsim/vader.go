package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/savely-krasovsky/flydigi-vader-5-pro-flasher/internal/simchip"
)

// vader is the pretend controller: Main, RF and the SI chip with its USB mode.
type vader struct {
	mu     sync.Mutex
	chip   *simchip.Chip
	l      *link
	mode   string // what is on the USB bus
	starts int    // normal starts of the SI program
	noBack bool   // power stays away after a cut
	block  time.Duration
	misses int // so many requests for the update mode end in normal mode again
	asked  int
	middle func() // runs once, in the middle of a write; the chip waits for it

	// real makes the way into the update mode that of the real controller: the SI chip takes over
	// the USB line without a disconnect and obeys the order after four seconds only if the
	// computer has configured it as a Pro Controller.
	real       bool
	phase      bool // the SI chip has the line and waits for the order
	fresh      bool // the computer has seen the chip's own packet size
	confused   bool // asked for too much at once; no answers until the end
	configured bool
	stay       int // so many hand-overs end in normal mode without the computer seeing any change
	errors     int
}

func (v *vader) handOver() {
	v.phase, v.fresh, v.confused, v.configured, v.errors = true, false, false, false, 0
	v.l.fail()

	go func() {
		time.Sleep(4 * time.Second)
		v.mu.Lock()
		defer v.mu.Unlock()

		if v.configured {
			v.chip.Mode = simchip.ROM
		}

		fmt.Printf("SIM: order comes: configured %v, %d requests failed, now %v\n", v.configured, v.errors, v.chip.Mode)

		v.phase = false
		if v.stay > 0 && !v.fresh {
			v.stay--
			return
		}

		v.leave()
	}()
}

// takeOver answers for the SI chip on the link of the old device. setup is nil for other endpoints.
func (v *vader) takeOver(l *link, setup []byte) (status int32, taken bool) {
	v.mu.Lock()
	defer v.mu.Unlock()

	if !v.phase || v.l != l {
		return 0, false
	}

	device := len(setup) == 8 && setup[0] == 0x80 && setup[1] == 6 && setup[3] == 1

	switch {
	case v.fresh:
		if len(setup) == 8 && setup[0] == 0 && setup[1] == 9 && setup[2] == 1 {
			v.configured = true
		}

		return 0, false // the link has the new descriptors
	case v.confused || !device:
		v.errors++
		return -71, true
	case binary.LittleEndian.Uint16(setup[6:]) > 8:
		v.errors++
		v.confused = true

		return -75, true // 18 bytes in one packet, the computer expects 8
	}

	v.fresh = true
	l.g = &pro{pad{v}}

	return 0, false
}

// pro is the SI chip on the USB line in its normal program.
type pro struct{ pad }

func (p *pro) device() []byte { return deviceDescriptor(0x057e, 0x2009, 64) }
func (p *pro) config() []byte {
	n := byte(len(p.hidReport(1)))
	return configDescriptor(1, []byte{9, 4, 0, 0, 2, 3, 0, 0, 0, 9, 0x21, 0x11, 1, 0, 1, 0x22, n, 0, 7, 5, 0x81, 3, 64, 0, 8, 7, 5, 1, 3, 64, 0, 8})
}
func (p *pro) hidReport(int) []byte { return p.pad.hidReport(1) }
func (p *pro) out(int, []byte)      {}

func (v *vader) show(mode string) {
	var (
		g    gadget
		over func(*link, []byte) (int32, bool)
	)

	v.mode = mode

	switch mode {
	case "pad":
		g = &pad{v}
		over = v.takeOver
	case "disk":
		g = &disk{v: v}
	default:
		v.l = nil
		return
	}

	l, err := plug(g, 2, over)
	if err != nil {
		fmt.Println("SIM:", err)
		os.Exit(9)
	}

	v.l = l
}

// leave takes the device off the bus and lets what is on the chip now come back.
func (v *vader) leave() {
	v.l.unplug()

	v.mode = "none"

	go func() {
		time.Sleep(700 * time.Millisecond)
		v.mu.Lock()
		defer v.mu.Unlock()

		switch v.chip.Mode {
		case simchip.App:
			v.starts++
			v.show("pad")
		case simchip.ROM, simchip.Loader:
			v.show("disk")
		}
	}()
}

// powerOn is the cable and battery coming back.
func (v *vader) powerOn() simchip.Mode {
	v.mu.Lock()
	defer v.mu.Unlock()

	v.chip.Boot()

	switch v.chip.Mode {
	case simchip.App:
		v.starts++
		v.show("pad")
	case simchip.ROM:
		v.show("disk")
	}

	return v.chip.Mode
}

// pad is the normal mode: two HID interfaces and a mouse, which the desktop reads all the time.
type pad struct{ v *vader }

func (p *pad) device() []byte { return deviceDescriptor(0x37d7, 0x2401, 8) }

func (p *pad) hidReport(i int) []byte {
	if i == 0 {
		return []byte{0x06, 0xa0, 0xff, 9, 1, 0xa1, 1, 9, 2, 0x15, 0, 0x26, 255, 0, 0x75, 8, 0x95, 32, 0x81, 2, 9, 3, 0x95, 32, 0x91, 2, 0xc0}
	}

	if i == 2 {
		return []byte{5, 1, 9, 2, 0xa1, 1, 9, 1, 0xa1, 0, 5, 9, 0x19, 1, 0x29, 8, 0x15, 0, 0x25, 1, 0x75, 1, 0x95, 8, 0x81, 2, 5, 1, 9, 0x30, 9, 0x31, 0x15, 0x81, 0x25, 0x7f, 0x75, 8, 0x95, 2, 0x81, 6, 0xc0, 0xc0}
	}

	return []byte{0x06, 0xef, 0xff, 9, 0, 0xa1, 1, 0x85, 5, 9, 2, 0x15, 0, 0x26, 255, 0, 0x75, 8, 0x95, 63, 0x81, 2, 9, 3, 0x95, 63, 0x91, 2, 0xc0}
}

func (p *pad) config() []byte {
	var b []byte
	for i := range 3 {
		n, protocol := byte(len(p.hidReport(i))), byte(0)
		if i == 2 {
			protocol = 2
		}

		b = append(b, 9, 4, byte(i), 0, 2, 3, 0, protocol, 0, 9, 0x21, 0x11, 1, 0, 1, 0x22, n, 0,
			7, 5, 0x81+byte(i), 3, 64, 0, 1, 7, 5, 1+byte(i), 3, 64, 0, 1)
	}

	return configDescriptor(3, b)
}

func (p *pad) out(ep int, d []byte) {
	v := p.v
	v.mu.Lock()
	defer v.mu.Unlock()

	if v.l == nil {
		return
	}

	if ep == 2 {
		if len(d) == 64 && d[0] == 5 && d[1] == 1 {
			r := make([]byte, 64)
			copy(r, []byte{5, 1, 8, 0, 4, 3, 2, 1, 0x63, 0x7f, 0xe0, 0xe8})
			v.l.send(2, r)
		}

		return
	}

	if len(d) != 32 || d[0] != 0x5a || d[1] != 0xa5 {
		return
	}

	r := make([]byte, 32)
	copy(r, []byte{0x5a, 0xa5, d[2], 1, 0})

	switch d[2] {
	case 1:
		r[5], r[6] = 130, 1
		copy(r[15:], []byte{0x71, 0x50})
		copy(r[19:], []byte{0x35, 0x14})
		copy(r[27:], []byte{0x10, 0x26})
	case 4:
		copy(r[5:], []byte{0x14, 0x20, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11})
	case 0x1f:
		if d[3] == 3 && d[4] == 2 && d[5] == 0x24 && v.chip.Mode == simchip.App {
			v.asked++
			if v.real {
				v.handOver()
				return
			}

			if v.misses == 0 {
				v.chip.Mode = simchip.ROM
			} else {
				v.misses--
			}

			v.leave()
		}

		return
	default:
		return
	}

	for _, x := range r[2:31] {
		r[31] += x
	}

	v.l.send(1, r)
}

// disk is the USB mode of the SI chip.
type disk struct {
	v    *vader
	cbw  []byte
	data []byte
}

func (d *disk) device() []byte       { return deviceDescriptor(0x4c4a, 0x2342, 64) }
func (d *disk) hidReport(int) []byte { return nil }
func (d *disk) config() []byte {
	return configDescriptor(1, []byte{9, 4, 0, 0, 2, 8, 6, 0x50, 0, 7, 5, 0x81, 2, 64, 0, 0, 7, 5, 2, 2, 64, 0, 0})
}

func (d *disk) out(_ int, b []byte) {
	if d.cbw == nil {
		if len(b) != 31 || string(b[:4]) != "USBC" {
			return
		}

		d.cbw, d.data = b, nil
		if n := binary.LittleEndian.Uint32(b[8:]); n > 0 && b[12]&0x80 == 0 {
			return
		}
	} else {
		d.data = append(d.data, b...)
		if len(d.data) < int(binary.LittleEndian.Uint32(d.cbw[8:])) {
			return
		}
	}

	c := d.cbw
	d.cbw = nil
	d.run(c)
}

func (d *disk) run(cbw []byte) {
	v := d.v
	v.mu.Lock()
	defer v.mu.Unlock()

	if v.l == nil {
		return
	}

	n, in, cb := int(binary.LittleEndian.Uint32(cbw[8:])), cbw[12]&0x80 != 0, cbw[15:31]
	reply := make([]byte, n)
	failed, residue := false, 0

	switch cb[0] {
	case 0xfb, 0xfc, 0xfd:
		if cb[0] == 0xfb && cb[1] == 1 {
			time.Sleep(v.block)
		}

		if v.middle != nil && v.chip.Count > 45 {
			f := v.middle
			v.middle = nil

			f()
		}

		buf := d.data
		if in {
			buf = reply
		}

		r := v.chip.Command(!in, cb, buf)
		if r.Gone {
			v.leave()
			return
		}

		failed = r.Failed
		// The real loader reports the whole length as missing for some commands.
		if !in {
			residue = n
		}
	case 0x12:
		if cb[1]&1 != 0 {
			failed = true
			break
		}

		b := make([]byte, 36)
		copy(b, []byte{0, 0x80, 2, 2, 31})
		copy(b[8:], "BR23    UBOOT1.00       1.00")
		reply = b[:min(n, 36)]
	case 0x03:
		b := make([]byte, 18)
		b[0], b[2], b[7], b[12] = 0x70, 5, 10, 0x20
		reply = b[:min(n, 18)]
	case 0x25:
		copy(reply, []byte{0, 0, 3, 255, 0, 0, 2, 0})
	case 0x00, 0x1e, 0x28:
	default:
		failed = true
	}

	if in && n > 0 {
		if failed {
			reply = nil
		}

		v.l.send(1, append([]byte{}, reply...))
	}

	csw := make([]byte, 13)
	copy(csw, "USBS")
	copy(csw[4:8], cbw[4:8])
	binary.LittleEndian.PutUint32(csw[8:], uint32(residue))

	if failed {
		csw[12] = 1
	}

	v.l.send(1, csw)
}
