package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/savely-krasovsky/flydigi-vader-5-pro-flasher/internal/simchip"
)

const port = vhci + "usb1/1-1"

func must(err error) {
	if err != nil {
		fmt.Println("SIM: FAIL", err)
		off()
	}
}

func off() {
	syscall.Sync()
	_ = syscall.Reboot(syscall.LINUX_REBOOT_CMD_POWER_OFF)

	select {}
}

func read(p string) []byte {
	b, err := os.ReadFile(p)
	must(err)

	return b
}

type run struct {
	v    *vader
	n    int
	fail int
}

func (r *run) ok(what string, good bool) {
	word := "ok  "
	if !good {
		word = "FAIL"
		r.fail++
	}

	fmt.Printf("SIM: %s %s\n", word, what)
}

// tool runs the real program. during is called once in the middle of a write.
func (r *run) tool(during func(*os.Process), args ...string) (string, error) {
	var out bytes.Buffer

	c := exec.Command("/tool", args...)
	c.Stdout = io.MultiWriter(&out, os.Stdout)
	c.Stderr = c.Stdout
	must(c.Start())

	if during != nil {
		r.v.mu.Lock()
		r.v.middle = func() { during(c.Process) }
		r.v.mu.Unlock()
	}

	err := c.Wait()

	return out.String(), err
}

func (r *run) wake(during func(*os.Process), stage string, flags ...string) (string, error) {
	r.n++
	r.v.mu.Lock()
	r.v.chip.Count = 0
	r.v.mu.Unlock()

	a := append([]string{"wake"}, flags...)

	return r.tool(during, append(a, stage, "/loader", "/backup", "/image", fmt.Sprintf("/tmp/copy%d", r.n))...)
}

func (r *run) flashIs(b []byte) bool {
	r.v.mu.Lock()
	defer r.v.mu.Unlock()

	return bytes.Equal(r.v.chip.Flash, b)
}

func (r *run) wait(mode string) bool {
	for range 100 {
		r.v.mu.Lock()
		m := r.v.mode
		r.v.mu.Unlock()

		id, _ := os.ReadFile(port + "/idVendor")
		if m == mode && len(id) > 0 {
			time.Sleep(2500 * time.Millisecond)
			return true
		}

		time.Sleep(100 * time.Millisecond)
	}

	return false
}

func (r *run) authorized() bool {
	return strings.TrimSpace(string(read("/sys/bus/usb/devices/usb1/interface_authorized_default"))) == "1"
}

// desktop reads every mouse, as a desktop does.
func desktop() {
	busy := map[string]bool{}

	var mu sync.Mutex

	for ; ; time.Sleep(50 * time.Millisecond) {
		all, _ := filepath.Glob("/dev/hidraw*")
		for _, p := range all {
			b, _ := os.ReadFile("/sys/class/hidraw/" + filepath.Base(p) + "/device/report_descriptor")

			mu.Lock()
			if len(b) < 4 || b[0] != 5 || b[1] != 1 || b[3] != 2 || busy[p] {
				mu.Unlock()
				continue
			}

			busy[p] = true
			mu.Unlock()

			go func() {
				if f, err := os.Open(p); err == nil {
					_, _ = io.Copy(io.Discard, f)
					f.Close()
				}

				mu.Lock()
				delete(busy, p)
				mu.Unlock()
			}()
		}
	}
}

func main() {
	for _, m := range [][3]string{{"proc", "/proc", "proc"}, {"sys", "/sys", "sysfs"}, {"dev", "/dev", "devtmpfs"}, {"tmp", "/tmp", "tmpfs"}} {
		_ = os.MkdirAll(m[1], 0o755)
		_ = syscall.Mount(m[0], m[1], m[2], 0, "")
	}

	defer off()

	time.AfterFunc(100*time.Second, func() { fmt.Println("SIM: FAIL time is up"); off() })

	for _, m := range strings.Fields(string(read("/modules/order"))) {
		f, err := os.Open("/modules/" + m)
		must(err)

		empty := []byte{0}
		if _, _, e := syscall.Syscall(313, f.Fd(), uintptr(ptr(empty)), 0); e != 0 {
			fmt.Println("SIM: module", m, e)
		}

		f.Close()
	}

	backup, image, loader := read("/backup"), read("/image"), read("/loader")
	middle := append(bytes.Clone(backup[:0x39000]), image[0x39000:]...)
	scenario := "all"

	for _, a := range strings.Fields(string(read("/proc/cmdline"))) {
		if s, ok := strings.CutPrefix(a, "scenario="); ok {
			scenario = s
		}
	}

	v := &vader{chip: simchip.New(backup, loader), block: 40 * time.Millisecond}
	r := &run{v: v}
	v.chip.Boot()

	if scenario != "normal" {
		v.chip.Flash = bytes.Clone(middle) // the settings stage is done
	}

	go desktop()

	v.mu.Lock()
	v.show("pad")
	v.mu.Unlock()
	r.ok("pretend controller is plugged in", r.wait("pad"))

	switch scenario {
	case "normal":
		out, err := r.tool(nil, "inspect")
		r.ok("tool reads the versions", err == nil && strings.Contains(out, "3.5.1.4") && strings.Contains(out, "7.1.5.0"))
		_, err = r.wake(nil, "program", "--write")
		r.ok("program before settings is refused", err != nil && r.flashIs(backup) && len(v.chip.Erased) == 0)
		_, err = r.wake(nil, "settings")
		r.ok("settings rehearsal writes nothing", err == nil && r.flashIs(backup) && len(v.chip.Erased)+len(v.chip.Wrote) == 0)
		_, err = r.wake(nil, "settings", "--write")
		r.ok("settings written, controller back", err == nil && r.flashIs(middle) && v.mode == "pad")
	case "normal2":
		_, err := r.wake(nil, "program", "--write")
		r.ok("program written, controller back", err == nil && r.flashIs(image) && v.mode == "pad")
		_, err = r.wake(nil, "restore", "--write")
		r.ok("backup restored, controller back", err == nil && r.flashIs(backup) && v.mode == "pad")
	case "missed":
		v.misses = 2
		_, err := r.wake(nil, "program", "--write")
		r.ok("update mode missed twice, then written", err == nil && r.flashIs(image) && v.asked == 3 && v.mode == "pad")
	case "real", "real2", "real3":
		v.real = true
		if scenario == "real2" { // the computer sees no change at first
			v.stay = 1
		}

		v.chip.Flash = bytes.Clone(backup)
		out, err := r.wake(nil, "settings")
		r.ok("real way in: rehearsal writes nothing", err == nil && r.flashIs(backup) && len(v.chip.Erased)+len(v.chip.Wrote) == 0 && v.mode == "pad" && strings.Contains(out, "057e:2009"))
		_, err = r.wake(nil, "settings", "--write")
		r.ok("real way in: settings written", err == nil && r.flashIs(middle) && v.mode == "pad")

		if scenario == "real3" {
			_, err = r.wake(nil, "program", "--write")
			r.ok("real way in: program written", err == nil && r.flashIs(image) && v.mode == "pad")
			_, err = r.wake(nil, "restore", "--write")
			r.ok("real way in: backup restored", err == nil && r.flashIs(backup) && v.mode == "pad")
		}

		fmt.Println("SIM: update mode asked for", v.asked, "times")
	case "backup", "backup2":
		v.real = scenario == "backup"

		tries := 1
		if scenario == "backup2" {
			v.misses, tries = 2, 3
		}

		_, err := r.tool(nil, "backup-si", "/loader", "/tmp/backup")
		r.ok("backup saved, controller back", err == nil && bytes.Equal(read("/tmp/backup"), middle) && v.mode == "pad")
		r.ok(fmt.Sprintf("update mode asked for %d times", tries), v.asked == tries)
		r.ok("backup writes nothing", r.flashIs(middle) && len(v.chip.Erased)+len(v.chip.Wrote) == 0)
		_, err = r.tool(nil, "backup-si", "/loader", "/tmp/backup")
		r.ok("an existing backup is never overwritten", err != nil && bytes.Equal(read("/tmp/backup"), middle))
	case "never":
		v.misses = 9
		out, err := r.wake(nil, "program", "--write")
		r.ok("update mode never comes: stops, nothing written", err != nil && r.flashIs(middle) && v.asked == 4 && len(v.chip.Erased) == 0 && strings.Contains(out, "nothing written"))
		_, err = r.tool(nil, "inspect")
		r.ok("controller is usable afterwards", err == nil)
	case "power", "power-header":
		v.chip.Fault = &simchip.Fault{At: map[string]int{"power": 60, "power-header": 40}[scenario], Kind: "power"}
		out, err := r.wake(nil, "program", "--write")
		r.ok("cable pulled in the middle: tool stops and says so", err != nil && strings.Contains(out, "run restore"))
		v.chip.Fault = nil

		time.Sleep(1500 * time.Millisecond) // unplugged for a moment

		m := v.powerOn()
		r.ok("chip does not run a half-written program: "+m.String(), m == simchip.ROM && r.wait("disk"))
		_, err = r.wake(nil, "restore", "--write", "--at", port)
		r.ok("restored from there, controller starts", err == nil && r.flashIs(backup) && r.wait("pad"))
		_, err = r.tool(nil, "inspect")
		r.ok("versions read", err == nil)
	case "kill":
		_, err := r.wake(func(p *os.Process) { _ = p.Kill() }, "program", "--write")
		r.ok("tool killed in the middle", err != nil && !r.flashIs(middle) && !r.flashIs(image) && v.chip.Mode == simchip.Loader)
		time.Sleep(time.Second)
		_, err = r.wake(nil, "restore", "--write", "--at", port)
		r.ok("restored with the loader still running", err == nil && r.flashIs(backup) && r.wait("pad"))
	case "ctrl-c":
		_, err := r.wake(func(p *os.Process) {
			for range 5 {
				_ = p.Signal(syscall.SIGINT)
				_ = p.Signal(syscall.SIGTERM)
				_ = p.Signal(syscall.SIGHUP)

				time.Sleep(20 * time.Millisecond)
			}
		}, "program", "--write")
		r.ok("Ctrl-C and a closed terminal do not stop a write", r.flashIs(image) && err == nil && r.wait("pad"))
	case "fault", "fault2":
		for _, k := range map[string][]string{"fault": {"refused", "lost-reply"}, "fault2": {"half", "stuck-bit"}}[scenario] {
			v.chip.Flash = bytes.Clone(middle)
			v.chip.Fault = &simchip.Fault{At: 45, Kind: k}
			_, err := r.wake(nil, "program", "--write")
			r.ok("one write fails ("+k+"): repaired and verified", err == nil && r.flashIs(image) && r.wait("pad"))
		}
	}

	r.ok("USB setting put back", scenario == "kill" || r.authorized())
	r.ok("USB port setting put back", strings.TrimSpace(string(read("/sys/bus/usb/devices/1-0:1.0/usb1-port1/quirks"))) == "00000000")
	r.ok(fmt.Sprintf("no protocol violations %v", v.chip.Bad), len(v.chip.Bad) == 0)

	sum := sha256.Sum256(v.chip.Flash)
	fmt.Printf("SIM: RESULT %s: %d failed, final flash %x\n", scenario, r.fail, sum[:4])

}
