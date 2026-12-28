package si

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/savely-krasovsky/flydigi-vader-5-pro-flasher/internal/simchip"
)

type wakeFixture struct {
	files         *wakeFiles
	backup, image []byte
	loader        []byte
}

var loadWake = sync.OnceValues(func() (*wakeFixture, error) {
	dir := os.Getenv("VADER5_WAKE_DIR")

	var in [3][]byte
	for i, n := range []string{"SI-backup.bin", "SI-wake-image.bin", "br23loader.bin"} {
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			return nil, err
		}

		in[i] = b
	}

	w, err := checkWakeFiles(in[0], in[1], wakeStockSHA256)

	return &wakeFixture{w, in[0], in[1], in[2]}, err
})

func wakeData(t *testing.T) *wakeFixture {
	t.Helper()

	if os.Getenv("VADER5_WAKE_DIR") == "" {
		t.Skip("VADER5_WAKE_DIR is not set")
	}

	f, err := loadWake()
	if err != nil {
		t.Fatal(err)
	}

	return f
}

// runWake runs one stage on a chip and then does what Wake does with the result.
func (f *wakeFixture) runWake(c *simchip.Chip, stage string, found, write bool) (error, []byte) {
	var (
		saved []byte
		gate  writeGate
	)

	job := wakeJob{f.files, stage, write, found, f.loader, func(b []byte) error { saved = bytes.Clone(b); return nil }}
	xfer := func(_ context.Context, out bool, cdb [16]byte, data []byte) error {
		if err := gate.validate(out, cdb, data); err != nil {
			return fmt.Errorf("GATE: %w", err)
		}

		r := c.Command(out, cdb[:], data)
		if r.Gone {
			return errors.New("gone")
		}

		if r.Failed {
			return errors.New("command failed")
		}

		return nil
	}
	check := func() error {
		if c.Mode == simchip.Off || c.Mode == simchip.Dead {
			return errors.New("attachment changed")
		}

		return nil
	}

	err := job.run(context.Background(), xfer, check, &gate)
	if !errors.Is(err, errWakeStay) && c.Mode == simchip.Loader {
		c.Boot()
	}

	return err, saved
}

func quiet(t *testing.T) {
	t.Helper()

	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	go func() { _, _ = io.Copy(io.Discard, r) }()

	t.Cleanup(func() { os.Stdout = old; w.Close() })
}

func appended(flash []byte, id int, payload []byte) []byte {
	out := bytes.Clone(flash)
	s, _ := readSettings(out, vmStart+4, btifStart)
	last := s[len(s)-1]
	o := last.at + last.size
	le.PutUint32(out[o:], uint32(id)<<8|uint32(len(payload))<<20)
	putSetting(out, setting{o + 4, id, len(payload)}, 0, payload)

	return out
}

func TestWakeStages(t *testing.T) {
	f := wakeData(t)
	quiet(t)

	c := simchip.New(f.backup, f.loader)
	step := func(stage string, want []byte, sectors int) {
		t.Helper()

		c.Mode, c.Erased, c.Wrote = simchip.ROM, map[uint32]int{}, map[uint32]int{}
		before := bytes.Clone(c.Flash)

		if err, _ := f.runWake(c, stage, false, false); err != nil || len(c.Erased)+len(c.Wrote) != 0 || !bytes.Equal(c.Flash, before) || c.Mode != simchip.App {
			t.Fatalf("%s rehearsal: %v, mode %v", stage, err, c.Mode)
		}

		c.Mode = simchip.ROM

		err, saved := f.runWake(c, stage, false, true)
		if err != nil || !bytes.Equal(c.Flash, want) || !bytes.Equal(saved, before) || c.Mode != simchip.App || len(c.Bad) != 0 || len(c.Erased) != sectors {
			t.Fatalf("%s: %v, mode %v, sectors %v, %v", stage, err, c.Mode, c.Erased, c.Bad)
		}
	}

	settingsOnly := bytes.Clone(f.image)
	copy(settingsOnly[:programEnd], f.backup[:programEnd])
	step(WakeSettings, settingsOnly, 2)
	step(WakeProgram, f.image, 2)
	step(WakeRestore, f.backup, 4)
	step(WakeSettings, settingsOnly, 2)
	step(WakeRestore, f.backup, 2)

	// Once more changes nothing.
	c.Mode, c.Erased = simchip.ROM, map[uint32]int{}
	if err, _ := f.runWake(c, WakeRestore, false, true); !errors.Is(err, errWakeDone) || len(c.Erased) != 0 || c.Mode != simchip.App {
		t.Fatal(err)
	}
}

// The controller saves settings by itself between the backup and the write, and between stages.
func TestWakeKeepsNewerSettings(t *testing.T) {
	f := wakeData(t)
	quiet(t)

	now := appended(f.backup, 121, []byte{0x53, 1, 2, 3, 4})
	c := simchip.New(now, f.loader)

	if err, _ := f.runWake(c, WakeSettings, false, true); err != nil {
		t.Fatal(err)
	}

	own, host, err := wakeAddresses(c.Flash)
	if err != nil || !bytes.Equal(own, f.files.own) || !bytes.Equal(host, f.files.host) {
		t.Fatal("addresses not set", err)
	}

	diff := 0
	for i := range now {
		if now[i] != c.Flash[i] {
			diff++
		}
	}

	if diff > 21 {
		t.Fatal("more changed than three settings:", diff)
	}

	c.Flash = appended(c.Flash, 120, []byte{0x53, 9})
	want := bytes.Clone(c.Flash)
	copy(want[:programEnd], f.image[:programEnd])

	c.Mode = simchip.ROM
	if err, _ := f.runWake(c, WakeProgram, false, true); err != nil || !bytes.Equal(c.Flash, want) || c.Mode != simchip.App {
		t.Fatal(err)
	}
}

func TestWakeRefusals(t *testing.T) {
	f := wakeData(t)
	quiet(t)

	flip := func(b []byte, at int) []byte { b = bytes.Clone(b); b[at] ^= 4; return b }
	for name, x := range map[string]struct {
		flash []byte
		stage string
	}{
		"program before settings":  {f.backup, WakeProgram},
		"other start-up code":      {flip(f.backup, 0x1234), WakeSettings},
		"other program":            {flip(f.backup, 0x20000), WakeSettings},
		"other code sector":        {flip(f.backup, 0x12100), WakeSettings},
		"other program, last step": {flip(f.image, 0x20000), WakeProgram},
		"other code, last step":    {flip(f.image, 0x12100), WakeProgram},
		"damaged setting":          {flip(f.backup, 0x7c020), WakeSettings},
		"damaged address":          {flip(f.backup, 0x7e005), WakeSettings},
		"latest pairing, not NS":   {appended(f.backup, 116, bytes.Repeat([]byte{7}, 22)), WakeSettings},
		"not NS, last step":        {appended(f.image, 116, bytes.Repeat([]byte{7}, 22)), WakeProgram},
		"data after the settings":  {flip(f.backup, 0x7d800), WakeSettings},
		"data elsewhere":           {flip(f.backup, 0x50000), WakeRestore},
		"key area":                 {flip(f.backup, 0x7f000), WakeRestore},
	} {
		c := simchip.New(x.flash, f.loader)
		if err, _ := f.runWake(c, x.stage, false, true); err == nil || len(c.Erased)+len(c.Wrote) != 0 || !bytes.Equal(c.Flash, x.flash) {
			t.Errorf("%s: not refused (%v)", name, err)
		}
	}

	for name, x := range map[string][2][]byte{
		"backup of another program": {flip(f.backup, 0x20000), f.image},
		"unchanged image":           {f.backup, f.backup},
		"image without checksum":    {f.backup, flip(f.image, 0x12000+codeOffset-0xf000+0x40)},
		"image, other setting":      {f.backup, flip(f.image, 0x7c020)},
		"image, unused area":        {f.backup, flip(f.image, 0x60000)},
		"image, start-up code":      {f.backup, flip(f.image, 0x200)},
		"short image":               {f.backup, f.image[:0x7ffff]},
	} {
		if _, err := checkWakeFiles(x[0], x[1], wakeStockSHA256); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestWakeGate(t *testing.T) {
	f := wakeData(t)
	page := func(b []byte, a int) []byte { return bytes.Clone(b[a : a+256]) }
	other := page(f.image, 0x3000)
	other[9] ^= 1

	g := writeGate{true, []uint32{0x3000}, f.backup, f.image}
	for i, x := range []struct {
		out  bool
		op   uint16
		addr uint32
		data []byte
		off  bool
		ok   bool
	}{
		{false, 0xfb01, 0x3000, make([]byte, 16), false, true},
		{false, 0xfb01, 0x3000, make([]byte, 16), true, false},
		{false, 0xfb01, 0x3100, make([]byte, 16), false, false},
		{false, 0xfb01, 0x2000, make([]byte, 16), false, false},
		{false, 0xfb01, 0x4000, make([]byte, 16), false, false},
		{false, 0xfb01, 0x7f000, make([]byte, 16), false, false},
		{true, 0xfb04, 0x3000, page(f.image, 0x3000), false, true},
		{true, 0xfb04, 0x3000, page(f.backup, 0x3000), false, true},
		{true, 0xfb04, 0x3000, page(f.backup, 0x3000), true, false},
		{true, 0xfb04, 0x3000, other, false, false},
		{true, 0xfb04, 0x4000, page(f.backup, 0x4000), false, false},
		{false, 0xfb02, 0, make([]byte, 16), false, false},
		{false, 0xfc0c, 1, make([]byte, 16), false, false},
		{false, 0xfd05, 0x7ff00, make([]byte, 256), true, true},
	} {
		g.enabled = !x.off
		if ok := g.validate(x.out, loaderCDB(x.op, x.addr, uint16(len(x.data)), x.data), x.data) == nil; ok != x.ok {
			t.Errorf("case %d: %v", i, ok)
		}
	}
}

// One fault at every command after the first erase, of every kind, in every stage. The chip must
// end complete and running (new or as before), or stay in USB mode and be restored completely.
func TestWakeFaults(t *testing.T) {
	f := wakeData(t)
	quiet(t)

	settingsOnly := bytes.Clone(f.image)
	copy(settingsOnly[:programEnd], f.backup[:programEnd])

	var (
		mu     sync.Mutex
		counts = map[string]int{}
		wg     sync.WaitGroup
		slots  = make(chan struct{}, 12)
	)

	for _, x := range []struct {
		stage        string
		before, want []byte
	}{{WakeSettings, f.backup, settingsOnly}, {WakeProgram, settingsOnly, f.image}, {WakeRestore, f.image, f.backup}} {
		probe := simchip.New(x.before, f.loader)
		if err, _ := f.runWake(probe, x.stage, false, true); err != nil {
			t.Fatal(err)
		}

		total := probe.Count - 2*physicalFlashSize/256 // the final comparison is sampled below
		for at := 1; at <= probe.Count; at++ {
			if at > total && at%97 != 0 {
				continue
			}

			for _, kind := range simchip.Kinds {
				wg.Add(1)

				slots <- struct{}{}

				go func() {
					defer func() { <-slots; wg.Done() }()

					c := simchip.New(x.before, f.loader)
					c.Fault = &simchip.Fault{At: at, Kind: kind}
					broken := ""
					c.Snapshot = func(c *simchip.Chip) {
						// If the cable were pulled now: never a valid header with a damaged program.
						p := simchip.New(c.Flash, f.loader)
						if p.Boot() == simchip.Dead && x.stage != WakeSettings {
							broken = "a cut here would start a damaged program"
						}
					}

					err, _ := f.runWake(c, x.stage, false, true)
					name := fmt.Sprintf("%s, %s at %d", x.stage, kind, at)
					result := ""

					switch {
					case broken != "" && kind != "stuck-bit":
						t.Errorf("%s: %s", name, broken)
					case len(c.Bad) != 0:
						t.Errorf("%s: %v", name, c.Bad)
					case err != nil && strings.Contains(err.Error(), "GATE"):
						t.Errorf("%s: %v", name, err)
					case c.Mode == simchip.App && err == nil && bytes.Equal(c.Flash, x.want):
						result = "done"
					case c.Mode == simchip.App && err != nil && bytes.Equal(c.Flash, x.before):
						result = "as before"
					case errors.Is(err, errWakeStay) && (c.Mode == simchip.Off || c.Mode == simchip.Loader):
						// Power comes back, or the tool is started again with the loader still running.
						c.Fault, c.Snapshot = nil, nil
						if c.Mode == simchip.Off {
							result = "cut, starts by itself, then restored"
							if c.Boot() == simchip.ROM {
								result = "cut, in USB mode, then restored"
							} else if c.Mode == simchip.Dead {
								t.Errorf("%s: hangs after a power cut", name)
								return
							} else {
								c.Mode = simchip.ROM
							}
						} else {
							result = "stays in loader, then restored"
						}

						if err, _ := f.runWake(c, WakeRestore, true, true); (err != nil && !errors.Is(err, errWakeDone)) || !bytes.Equal(c.Flash, f.backup) || c.Mode != simchip.App {
							t.Errorf("%s: restore failed: %v, %v", name, err, c.Mode)
						}
					default:
						t.Errorf("%s: %v, mode %v", name, err, c.Mode)
					}

					mu.Lock()
					counts[x.stage+": "+result]++
					mu.Unlock()
				}()
			}
		}
	}

	wg.Wait()

	for k, n := range counts {
		t.Logf("%6d  %s", n, k)
	}
}

// A worn cell never takes the new value: the old bytes come back, or the chip stays in its loader.
func TestWakeWornCell(t *testing.T) {
	f := wakeData(t)
	quiet(t)

	settingsOnly := bytes.Clone(f.image)
	copy(settingsOnly[:programEnd], f.backup[:programEnd])

	stay, back := 0, 0
	for a := uint32(0x12000); a < 0x13000; a += 7 {
		if f.image[a]&1 == 0 {
			continue
		}

		c := simchip.New(settingsOnly, f.loader)
		c.Worn = a

		err, _ := f.runWake(c, WakeProgram, false, true)
		switch {
		case errors.Is(err, errWakeStay) && c.Mode == simchip.Loader:
			stay++
		case err != nil && bytes.Equal(c.Flash, settingsOnly) && c.Mode == simchip.App:
			back++
		default:
			t.Fatalf("%#x: %v, %v", a, err, c.Mode)
		}
	}

	t.Logf("%d stay in the loader, %d back to the previous bytes", stay, back)
}

// Several random faults in one run, also while the tool repairs an earlier one.
func TestWakeManyFaults(t *testing.T) {
	f := wakeData(t)
	quiet(t)

	settingsOnly := bytes.Clone(f.image)
	copy(settingsOnly[:programEnd], f.backup[:programEnd])

	var wg sync.WaitGroup

	for part := range 8 {
		wg.Add(1)

		go func() {
			defer wg.Done()

			rnd := rand.New(rand.NewSource(int64(part)))
			for n := range 500 {
				x := []struct {
					stage        string
					before, want []byte
				}{{WakeSettings, f.backup, settingsOnly}, {WakeProgram, settingsOnly, f.image}, {WakeRestore, f.image, f.backup}}[n%3]
				c := simchip.New(x.before, f.loader)
				c.More = map[int]string{}

				for range 2 + rnd.Intn(8) {
					c.More[1+rnd.Intn(500)] = simchip.Kinds[rnd.Intn(len(simchip.Kinds))]
				}

				noise := false
				for _, k := range c.More {
					noise = noise || k == "stuck-bit"
				}

				hang := false
				c.Snapshot = func(c *simchip.Chip) {
					hang = hang || (x.stage != WakeSettings && simchip.New(c.Flash, f.loader).Boot() == simchip.Dead)
				}

				err, _ := f.runWake(c, x.stage, false, true)
				if (hang && !noise) || len(c.Bad) != 0 || (err != nil && strings.Contains(err.Error(), "GATE")) {
					t.Errorf("%d/%d %s: hang %v, %v, %v", part, n, x.stage, hang, c.Bad, err)
				}

				if c.Mode == simchip.App && ((err == nil && bytes.Equal(c.Flash, x.want)) || (err != nil && bytes.Equal(c.Flash, x.before))) {
					continue
				}

				if !errors.Is(err, errWakeStay) || (c.Mode != simchip.Off && c.Mode != simchip.Loader) {
					t.Errorf("%d/%d %s: %v, mode %v", part, n, x.stage, err, c.Mode)
					continue
				}

				c.More, c.Snapshot = nil, nil
				if c.Mode == simchip.Off && c.Boot() == simchip.App {
					c.Mode = simchip.ROM
				}

				if err, _ := f.runWake(c, WakeRestore, true, true); (err != nil && !errors.Is(err, errWakeDone)) || !bytes.Equal(c.Flash, f.backup) || c.Mode != simchip.App {
					t.Errorf("%d/%d %s: restore failed: %v, %v", part, n, x.stage, err, c.Mode)
				}
			}
		}()
	}

	wg.Wait()
}
