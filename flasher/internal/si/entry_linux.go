package si

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/savely-krasovsky/flydigi-vader-5-pro-flasher/internal/device"
	"github.com/savely-krasovsky/flydigi-vader-5-pro-flasher/internal/usb"
)

// Refuse to alter interface defaults on a bus with unrelated devices.
// Only the target, its ancestor hub chain and the root hub may be present.
func isolatedUSBTree(entries []string, target string) bool {
	if target == "" || strings.Contains(target, ":") {
		return false
	}

	seen := false

	for _, entry := range entries {
		if strings.Contains(entry, ":") {
			continue
		}

		if entry == target {
			seen = true
			continue
		}

		if !strings.HasPrefix(target, entry+".") {
			return false
		}
	}

	return seen
}

// The controller gave up the update mode and started normally again.
var errEntryReturned = errors.New("the controller came back in normal mode")

// The port never showed anything but the old device.
var errEntryUnnoticed = errors.New("the computer saw no change on the USB port")

// entryTry selects the row of resetTimes.
var entryTry int

// unblockInterfaces repairs what a failed entry leaves behind: the controller came back while new
// interfaces were not authorized, or never left while its drivers were detached.
func unblockInterfaces(ctx context.Context, loc string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	for {
		if id, _, err := usb.Numbers(loc); err == nil && id == fmt.Sprintf("%04x:%04x", usb.VendorID, usb.ProductID) {
			all, _ := filepath.Glob(filepath.Join(loc, filepath.Base(loc)+":*"))
			for _, p := range all {
				v, err := usb.Attribute(p, "authorized")
				if err != nil {
					continue
				}

				if v == "0" {
					if err := os.WriteFile(filepath.Join(p, "authorized"), []byte("1\n"), 0); err != nil {
						return err
					}
				}

				if _, err := os.Stat(filepath.Join(p, "driver")); err == nil {
					continue
				}

				if err := os.WriteFile("/sys/bus/usb/drivers_probe", []byte(filepath.Base(p)+"\n"), 0); err != nil {
					return err
				}
			}

			if len(all) > 0 {
				return nil
			}
		}

		select {
		case <-ctx.Done():
			return errors.New("the controller did not come back on USB")
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func enterBR23(ctx context.Context, s *device.Session) error {
	return enterBR23With(ctx, s, requestEntry)
}

func enterBR23With(ctx context.Context, s *device.Session, request func(context.Context, *device.Session) error) (err error) {
	loc, err := filepath.EvalSymlinks(s.Location)
	if err != nil {
		return err
	}

	bus, err := usb.Attribute(loc, "busnum")
	if err != nil || bus == "" {
		return errors.New("cannot establish F5 USB bus")
	}

	base := filepath.Base(loc)
	if !strings.HasPrefix(base, bus+"-") {
		return errors.New("unexpected F5 USB location")
	}

	entries, err := filepath.Glob("/sys/bus/usb/devices/" + bus + "-*")
	if err != nil {
		return err
	}

	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, filepath.Base(e))
	}

	// Local change: this laptop's internal devices share the only bus the
	// controller can reach. Devices that are already configured keep working
	// while the default below is 0; only one plugged in meanwhile would not.
	if !isolatedUSBTree(names, base) {
		fmt.Printf("Other devices share USB bus %s. Do not plug or unplug anything until this ends.\n", bus)
	}

	root := filepath.Join("/sys/bus/usb/devices", "usb"+bus, "interface_authorized_default")

	old, err := usb.Attribute(filepath.Dir(root), filepath.Base(root))
	if err != nil || old != "1" {
		return errors.New("unexpected USB interface authorization default")
	}

	// An interrupt would otherwise end the process at once and leave the
	// whole bus without interface authorization until a restart.
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, unix.SIGTERM)
	defer stop()

	if err := os.WriteFile(root, []byte("0\n"), 0); err != nil {
		return fmt.Errorf("authorize exact SI loader requires root: %w", err)
	}
	defer func() {
		if restore := os.WriteFile(root, []byte("1\n"), 0); restore != nil {
			err = errors.Join(err, fmt.Errorf("restore USB interface authorization default: %w", restore))
		}
	}()

	normal, devnum, err := usb.Numbers(loc)
	if err != nil {
		return err
	}

	if err := detachDrivers(loc, true); err != nil {
		return err
	}

	port, err := filepath.EvalSymlinks(filepath.Join(loc, "port"))
	if err != nil {
		return err
	}

	normalScheme, err := addQuirk(port)
	if err != nil {
		return fmt.Errorf("set up the USB port: %w", err)
	}
	defer func() {
		if e := normalScheme(); e != nil {
			err = errors.Join(err, fmt.Errorf("restore the USB port setting: %w", e))
		}
	}()

	start := time.Now()

	if err := request(ctx, s); err != nil {
		return err
	}

	s.Close()

	if err := detachDrivers(loc, false); err != nil {
		return err
	}

	wait, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	seen := normal + " " + devnum
	resets := resetTimes[entryTry]
	busy := make(chan struct{}, 1)
	iface := filepath.Join(loc, base+":1.0")

	for {
		id, now, idErr := usb.Numbers(loc)
		if idErr == nil && now == "0" { // in the middle of a reset
			idErr = errors.New("no device number")
		}

		at := time.Since(start)
		if what := strings.TrimSpace(id + " " + now); what != seen {
			fmt.Printf("  %4.1f s: port shows %q\n", at.Seconds(), what)
			seen = what
		}

		if idErr == nil && id == normal && now != devnum {
			return errEntryReturned
		}

		if idErr == nil && id != normal {
			if err := normalScheme(); err != nil { // the update mode comes up the usual way
				return fmt.Errorf("restore the USB port setting: %w", err)
			}
		}

		if idErr == nil && now == devnum {
			if len(resets) > 0 && at > resets[0] {
				resets = resets[1:]

				select {
				case busy <- struct{}{}:
					fmt.Printf("  %4.1f s: port reset\n", at.Seconds())

					go func() {
						_ = resetPort(loc, devnum)
						<-busy
					}()
				default: // the last one still hangs
				}
			}

			if at > giveUpAt {
				// Linux never noticed anything. Make it look at the port again.
				if err := resetPort(loc, devnum); err != nil {
					fmt.Printf("  %4.1f s: reset: %v\n", time.Since(start).Seconds(), err)
				}

				return errEntryUnnoticed
			}
		}

		if idErr == nil && id == loaderUSB {
			class, classErr := usb.Attribute(iface, "bInterfaceClass")

			auth, authErr := usb.Attribute(iface, "authorized")
			if classErr == nil && authErr == nil {
				if class != "08" || auth != "0" {
					return errors.New("unexpected BR23 interface identity or authorization")
				}

				break
			}
		}

		select {
		case <-wait.Done():
			if err := ctx.Err(); err != nil {
				return err
			}

			return errors.New("SI BR23 did not appear at the verified port")
		case <-time.After(100 * time.Millisecond):
		}
	}

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(2 * time.Second):
	}

	id, _, err := usb.Numbers(loc)
	if err != nil || id != loaderUSB {
		return errors.New("BR23 changed before interface authorization")
	}

	if err := os.WriteFile(filepath.Join(iface, "authorized"), []byte("1\n"), 0); err != nil {
		return err
	}

	if _, err := os.Stat(filepath.Join(iface, "driver")); os.IsNotExist(err) {
		if err := os.WriteFile("/sys/bus/usb/drivers_probe", []byte(base+":1.0\n"), 0); err != nil {
			return err
		}
	}

	waitSG, cancelSG := context.WithTimeout(ctx, 15*time.Second)
	defer cancelSG()

	for {
		if _, err := findSG(loc, "/sys/class/scsi_generic"); err == nil {
			return nil
		}

		select {
		case <-waitSG.Done():
			if err := ctx.Err(); err != nil {
				return err
			}

			return errors.New("BR23 SCSI node unavailable; stop without flash write")
		case <-time.After(250 * time.Millisecond):
		}
	}
}
