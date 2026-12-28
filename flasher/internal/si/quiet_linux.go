package si

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/savely-krasovsky/flydigi-vader-5-pro-flasher/internal/usb"
)

// How the way into the update mode works, from the program of the SI chip and Linux's log:
//
// Main connects the USB line to the SI chip and gives it the order four seconds later. The chip
// shows up as a Pro Controller meanwhile. It obeys the order only if the computer has configured
// that device, and ignores it otherwise.
//
// Linux sees no disconnect, so it keeps the old device with its 8-byte packets for endpoint 0.
// The chip uses 64. Asking it for the whole descriptor fails then, and drivers that keep polling
// the old device make Linux ask again and again. So the drivers go first, and the port gets a
// clean reset with the old order of enumeration, which asks for 8 bytes only. Linux sees the new
// packet size, drops the old device and enumerates the chip.

// resetTimes are the moments of the resets after the request, one row for each try. Later ones
// are skipped once the port has changed. One that hangs must end before the order comes.
var resetTimes = [entryAttempts][]time.Duration{
	{1300 * time.Millisecond, 2200 * time.Millisecond},
	{1700 * time.Millisecond, 2500 * time.Millisecond},
	{900 * time.Millisecond, 1800 * time.Millisecond},
	{2200 * time.Millisecond},
}

const oldScheme = 1 // USB_PORT_QUIRK_OLD_SCHEME

// addQuirk sets the port to the old order of enumeration. The result puts it back.
func addQuirk(port string) (func() error, error) {
	name := filepath.Join(port, "quirks")

	b, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}

	old, err := strconv.ParseUint(strings.TrimSpace(string(b)), 16, 32)
	if err != nil {
		return nil, err
	}

	if err := os.WriteFile(name, fmt.Appendf(nil, "%x\n", old|oldScheme), 0); err != nil {
		return nil, err
	}

	return sync.OnceValue(func() error { return os.WriteFile(name, fmt.Appendf(nil, "%x\n", old), 0) }), nil
}

// giveUpAt is when the controller must have shown up in some new form.
const giveUpAt = 12 * time.Second

// detachDrivers takes the drivers off the interfaces of this one device. With idle set it leaves
// the configuration interfaces alone, which the request still needs.
func detachDrivers(loc string, idle bool) error {
	all, err := filepath.Glob(filepath.Join(loc, filepath.Base(loc)+":*"))
	if err != nil {
		return err
	}

	for _, p := range all {
		if idle {
			class, err := usb.Attribute(p, "bInterfaceClass")
			if err != nil {
				return err
			}

			protocol, err := usb.Attribute(p, "bInterfaceProtocol")
			if err != nil {
				return err
			}

			if class == "03" && protocol == "00" {
				continue
			}
		}

		err := os.WriteFile(filepath.Join(p, "driver", "unbind"), []byte(filepath.Base(p)+"\n"), 0)
		if err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, unix.ENODEV) {
			return fmt.Errorf("detach %s: %w", filepath.Base(p), err)
		}
	}

	return nil
}

// resetPort resets the device at loc once, if it is still the one with this number.
func resetPort(loc, devnum string) error {
	bus, err := usb.Attribute(loc, "busnum")
	if err != nil {
		return err
	}

	b, err := strconv.Atoi(bus)
	if err != nil {
		return err
	}

	d, err := strconv.Atoi(devnum)
	if err != nil {
		return err
	}

	fd, err := unix.Open(fmt.Sprintf("/dev/bus/usb/%03d/%03d", b, d), unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)

	const usbdevfsReset = 0x5514 // _IO('U', 20)

	return unix.IoctlSetInt(fd, usbdevfsReset, 0)
}
