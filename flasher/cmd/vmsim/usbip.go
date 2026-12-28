// Command vmsim is the first process of a throwaway virtual machine. It plugs a pretend Vader 5 Pro
// into the machine's virtual USB controller and runs the real tool against it.
package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"syscall"
	"time"
)

const vhci = "/sys/devices/platform/vhci_hcd.0/"

// gadget is one USB device: its descriptors and its endpoints.
type gadget interface {
	device() []byte
	config() []byte
	hidReport(iface int) []byte
	out(ep int, data []byte) // host to device
}

type urb struct{ seq, size uint32 }

// link is one plugged-in device.
type link struct {
	g       gadget
	over    func(*link, []byte) (int32, bool) // another chip may take over the line
	conn    net.Conn
	mu      sync.Mutex
	pending map[int][]urb
	queue   map[int][][]byte
	closed  bool
}

func plug(g gadget, speed int, over func(*link, []byte) (int32, bool)) (*link, error) {
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		return nil, err
	}

	for try := 0; ; try++ {
		err = os.WriteFile(vhci+"attach", fmt.Appendf(nil, "0 %d 65538 %d", fds[0], speed), 0)
		if err == nil {
			break
		}

		if try == 50 {
			return nil, fmt.Errorf("plug in: %w", err)
		}

		time.Sleep(100 * time.Millisecond)
	}

	syscall.Close(fds[0])

	f := os.NewFile(uintptr(fds[1]), "usb")
	c, err := net.FileConn(f)
	f.Close()

	if err != nil {
		return nil, err
	}

	l := &link{g: g, over: over, conn: c, pending: map[int][]urb{}, queue: map[int][][]byte{}}
	go l.serve()

	return l, nil
}

func (l *link) unplug() {
	l.mu.Lock()
	defer l.mu.Unlock()

	if !l.closed {
		l.closed = true
		l.conn.Close()
	}
}

// reply answers one request; the lock is held.
func (l *link) reply(seq uint32, status int32, size int, data []byte) {
	h := make([]byte, 48, 48+len(data))
	binary.BigEndian.PutUint32(h, 3)
	binary.BigEndian.PutUint32(h[4:], seq)
	binary.BigEndian.PutUint32(h[20:], uint32(status))
	binary.BigEndian.PutUint32(h[24:], uint32(size))
	_, _ = l.conn.Write(append(h, data...))
}

func (l *link) pump(ep int) {
	for len(l.pending[ep]) > 0 && len(l.queue[ep]) > 0 {
		u, m := l.pending[ep][0], l.queue[ep][0]
		n := min(int(u.size), len(m))
		l.pending[ep] = l.pending[ep][1:]

		if n < len(m) {
			l.queue[ep][0] = m[n:]
		} else {
			l.queue[ep] = l.queue[ep][1:]
		}

		l.reply(u.seq, 0, n, m[:n])
	}
}

// fail ends all waiting requests with a protocol error.
func (l *link) fail() {
	l.mu.Lock()
	defer l.mu.Unlock()

	for ep, list := range l.pending {
		for _, u := range list {
			l.reply(u.seq, -71, 0, nil)
		}

		l.pending[ep] = nil
	}
}

// send queues data for the host.
func (l *link) send(ep int, data []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.queue[ep] = append(l.queue[ep], data)
	l.pump(ep)
}

func (l *link) serve() {
	h := make([]byte, 48)
	for {
		if _, err := io.ReadFull(l.conn, h); err != nil {
			return
		}

		cmd, seq := binary.BigEndian.Uint32(h), binary.BigEndian.Uint32(h[4:])
		in, ep := binary.BigEndian.Uint32(h[12:]) == 1, int(binary.BigEndian.Uint32(h[16:]))
		size := binary.BigEndian.Uint32(h[24:])

		if cmd == 2 {
			victim := binary.BigEndian.Uint32(h[20:])

			l.mu.Lock()

			status := int32(0)
			for e, list := range l.pending {
				for i, u := range list {
					if u.seq == victim {
						l.pending[e] = append(append([]urb{}, list[:i]...), list[i+1:]...)
						status = -104

						break
					}
				}
			}

			r := make([]byte, 48)
			binary.BigEndian.PutUint32(r, 4)
			binary.BigEndian.PutUint32(r[4:], seq)
			binary.BigEndian.PutUint32(r[20:], uint32(status))
			_, _ = l.conn.Write(r)
			l.mu.Unlock()

			continue
		}

		var data []byte
		if !in {
			data = make([]byte, size)
			if _, err := io.ReadFull(l.conn, data); err != nil {
				return
			}
		}

		if l.over != nil {
			var setup []byte
			if ep == 0 {
				setup = h[40:48]
			}

			if status, taken := l.over(l, setup); taken {
				l.mu.Lock()
				l.reply(seq, status, 0, nil)
				l.mu.Unlock()

				continue
			}
		}

		switch {
		case ep == 0:
			l.control(seq, h[40:48], int(size))
		case in:
			l.mu.Lock()
			l.pending[ep] = append(l.pending[ep], urb{seq, size})
			l.pump(ep)
			l.mu.Unlock()
		default:
			l.mu.Lock()
			l.reply(seq, 0, len(data), nil)
			l.mu.Unlock()
			l.g.out(ep, data)
		}
	}
}

func (l *link) control(seq uint32, s []byte, size int) {
	var data []byte

	status := int32(0)
	value, index := binary.LittleEndian.Uint16(s[2:]), int(binary.LittleEndian.Uint16(s[4:]))

	switch {
	case s[0] == 0x80 && s[1] == 6 && value>>8 == 1:
		data = l.g.device()
	case s[0] == 0x80 && s[1] == 6 && value>>8 == 2:
		data = l.g.config()
	case s[0] == 0x81 && s[1] == 6 && value>>8 == 0x22:
		data = l.g.hidReport(index)
	case s[0] == 0x80 && s[1] == 0:
		data = []byte{0, 0}
	case s[0] == 0xa1 && s[1] == 0xfe:
		data = []byte{0}
	case s[0]&0x80 == 0:
	default:
		status = -32
	}

	data = data[:min(len(data), size)]

	l.mu.Lock()
	l.reply(seq, status, len(data), data)
	l.mu.Unlock()
}

func deviceDescriptor(vid, pid uint16, ep0 byte) []byte {
	return []byte{18, 1, 0, 2, 0, 0, 0, ep0, byte(vid), byte(vid >> 8), byte(pid), byte(pid >> 8), 0, 1, 0, 0, 0, 1}
}

func configDescriptor(interfaces int, body []byte) []byte {
	return append([]byte{9, 2, byte(9 + len(body)), 0, byte(interfaces), 1, 0, 0x80, 50}, body...)
}
