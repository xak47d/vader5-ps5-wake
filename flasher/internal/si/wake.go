package si

// Local addition: writes the "wake the PS5" change to one known controller.
//
//	settings  the own address and the NS-mode host (0x7c000-0x7efff); the program is not touched
//	program   the two program sectors 0x3000 and 0x12000; needs the settings stage first
//	restore   puts the full backup back, also after an interrupted write
//
// The chip's start-up code checks only the header at 0x3000 before it runs the program. So that
// header is erased first and written last: whenever a write is cut off, the header is invalid and
// the start-up code does not run a half-written program.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/savely-krasovsky/flydigi-vader-5-pro-flasher/internal/device"
	"github.com/savely-krasovsky/flydigi-vader-5-pro-flasher/internal/firmware"
	"github.com/savely-krasovsky/flydigi-vader-5-pro-flasher/internal/usb"
)

const (
	WakeSettings = "settings"
	WakeProgram  = "program"
	WakeRestore  = "restore"

	programStart, programEnd = 0x3000, 0x39000
	vmStart, btifStart       = 0x7c000, 0x7e000
	settingsEnd              = 0x7f000
	headerSector             = 0x3000
	codeSector               = 0x12000
	codeOffset               = 0xc0 + 0x1e0f7dc - 0x1e000c0 // "r1 = 233", within the plain program area

	// First 0x39000 bytes of the backup: start-up code and the factory 3.5.1.4 program.
	wakeStockSHA256 = "a0ab058d30071fa5e136380ff72629048872d163913296da0175e15add980e61"
)

// plainProgram removes the scrambling of the program area, 32 bytes at a time.
func plainProgram(flash []byte) []byte {
	out := bytes.Clone(flash[programStart:programEnd])
	for i := 0; i < len(out); i += 32 {
		key := uint16(0x5f0f) ^ uint16(i>>2)
		for j := i; j < i+32; j++ {
			out[j] ^= byte(key)
			hi := key&0x8000 != 0
			key <<= 1

			if hi {
				key ^= 0x1021
			}
		}
	}

	return out
}

// checkProgram verifies every checksum of the program area.
func checkProgram(flash []byte) ([]byte, error) {
	p := plainProgram(flash)
	size := le.Uint32(p[8:])

	if firmware.UFWCRC(p[2:32]) != le.Uint16(p) || size < 192 || size > uint32(len(p)) || firmware.UFWCRC(p[32:size]) != le.Uint16(p[2:]) {
		return nil, errors.New("program area checksum")
	}

	for i := 1; i < 6; i++ {
		e := p[32*i : 32*i+32]
		if firmware.UFWCRC(e[2:]) != le.Uint16(e) {
			return nil, fmt.Errorf("directory entry %d checksum", i)
		}
	}

	for i := 1; i < 3; i++ {
		e := p[32*i:]
		off, n := le.Uint32(e[4:]), le.Uint32(e[8:])

		if uint64(off)+uint64(n) > uint64(len(p)) || firmware.UFWCRC(p[off:off+n]) != le.Uint16(e[2:]) {
			return nil, fmt.Errorf("program file %d checksum", i)
		}
	}

	return p, nil
}

type setting struct{ at, id, size int } // at: first payload byte

// readSettings lists one settings log and verifies every entry and the free space after it.
func readSettings(flash []byte, from, to int) ([]setting, error) {
	var out []setting

	o := from
	for o+4 <= to && le.Uint32(flash[o:]) != 0xffffffff {
		h := le.Uint32(flash[o:])
		s := setting{o + 4, int(h >> 8 & 0xfff), int(h >> 20)}

		if s.at+s.size > to || byte(firmware.UFWCRC(flash[s.at:s.at+s.size])) != byte(h) {
			return nil, fmt.Errorf("settings entry at %#x is damaged", o)
		}

		out = append(out, s)
		o = s.at + s.size
	}

	for ; o < to; o++ {
		if flash[o] != 0xff {
			return nil, fmt.Errorf("unexpected data after the settings at %#x", o)
		}
	}

	return out, nil
}

// wakeFields are the three places of the settings change.
type wakeFields struct{ own, last, slot setting }

func findWakeFields(flash []byte) (f wakeFields, err error) {
	btif, err := readSettings(flash, btifStart, settingsEnd)
	if err != nil {
		return f, err
	}

	vm, err := readSettings(flash, vmStart+4, btifStart)
	if err != nil {
		return f, err
	}

	for _, s := range btif {
		if s.id == 102 {
			f.own = s
		}
	}

	for _, s := range vm {
		switch s.id {
		case 116:
			f.last = s
		case 119:
			f.slot = s
		}
	}

	if f.own.size != 6 || f.last.size != 22 || f.slot.size != 88 {
		return f, errors.New("the expected settings are missing")
	}

	// 116 is the latest pairing of any mode, slot 1 of 119 the one of NS mode.
	if !bytes.Equal(flash[f.last.at:f.last.at+22], flash[f.slot.at+22:f.slot.at+44]) {
		return f, errors.New("the latest pairing was not made in NS mode")
	}

	return f, nil
}

func putSetting(flash []byte, s setting, at int, b []byte) {
	copy(flash[s.at+at:], b)
	flash[s.at-4] = byte(firmware.UFWCRC(flash[s.at : s.at+s.size]))
}

func wakeAddresses(flash []byte) (own, host []byte, err error) {
	f, err := findWakeFields(flash)
	if err != nil {
		return nil, nil, err
	}

	own = bytes.Clone(flash[f.own.at : f.own.at+6])
	host = bytes.Clone(flash[f.last.at+16 : f.last.at+22])

	if !bytes.Equal(host, flash[f.slot.at+22+16:f.slot.at+22+22]) {
		return own, host, errors.New("the two saved NS hosts differ")
	}

	return own, host, nil
}

// wakeFiles are the backup of this controller and the image made from it.
type wakeFiles struct{ backup, image, own, host []byte }

// checkWakeFiles accepts only this controller's factory program and, relative to it, one changed
// instruction operand with its checksums, and the three settings.
func checkWakeFiles(backup, image []byte, stockSHA string) (*wakeFiles, error) {
	if len(backup) != physicalFlashSize || len(image) != physicalFlashSize {
		return nil, errors.New("backup and image must be 512 KiB")
	}

	if fmt.Sprintf("%x", sha256.Sum256(backup[:programEnd])) != stockSHA {
		return nil, errors.New("the backup does not hold the known program")
	}

	if !bytes.Equal(backup[:programStart], image[:programStart]) {
		return nil, errors.New("image changes the start-up code")
	}

	if _, err := findWakeFields(backup); err != nil {
		return nil, fmt.Errorf("backup: %w", err)
	}

	a, err := checkProgram(backup)
	if err != nil {
		return nil, fmt.Errorf("backup: %w", err)
	}

	b, err := checkProgram(image)
	if err != nil {
		return nil, fmt.Errorf("image: %w", err)
	}

	changed := 0

	for i := range a {
		if a[i] == b[i] {
			continue
		}

		changed++
		// The checksums of the header, of the program's entry and of the instruction.
		if i >= 4 && (i < 32 || i >= 36) && i != codeOffset && i != codeOffset+1 {
			return nil, fmt.Errorf("image changes the program at %#x", i)
		}
	}

	if changed == 0 {
		return nil, errors.New("image has the factory program")
	}

	own, host, err := wakeAddresses(image)
	if err != nil {
		return nil, fmt.Errorf("image: %w", err)
	}

	w := &wakeFiles{backup, image, own, host}
	// The image must be exactly what this program makes of the backup.
	want := bytes.Clone(backup)
	copy(want[:programEnd], image[:programEnd])

	if err := w.patchSettings(want); err != nil || !bytes.Equal(want, image) {
		return nil, errors.New("image differs from the backup in an unexpected place")
	}

	return w, nil
}

func (w *wakeFiles) patchSettings(flash []byte) error {
	f, err := findWakeFields(flash)
	if err != nil {
		return err
	}

	putSetting(flash, f.own, 0, w.own)
	putSetting(flash, f.last, 16, w.host)
	putSetting(flash, f.slot, 22+16, w.host)

	return nil
}

func allowedSectors(stage string) []uint32 {
	settings := []uint32{vmStart, vmStart + sectorSize, btifStart}
	program := []uint32{headerSector, codeSector}

	switch stage {
	case WakeSettings:
		return settings
	case WakeProgram:
		return program
	case WakeRestore:
		return append(program, settings...)
	}

	return nil
}

// target returns the wanted flash and the sectors to write, header sector first.
func (w *wakeFiles) target(stage string, now []byte) ([]byte, []uint32, error) {
	allowed := allowedSectors(stage)
	if allowed == nil || len(now) != physicalFlashSize {
		return nil, nil, errors.New("unknown stage or flash size")
	}

	// Outside the sectors of this change the flash must still be the backup.
	all := allowedSectors(WakeRestore)
	for a := uint32(0); a < physicalFlashSize; a += sectorSize {
		if !contains(all, a) && !bytes.Equal(now[a:a+sectorSize], w.backup[a:a+sectorSize]) {
			return nil, nil, fmt.Errorf("the chip differs from the backup at %#x", a)
		}
	}

	stock := bytes.Equal(now[:programEnd], w.backup[:programEnd])
	done := bytes.Equal(now[:programEnd], w.image[:programEnd])
	want := bytes.Clone(now)

	switch stage {
	case WakeSettings:
		if !stock && !done {
			return nil, nil, errors.New("the program on the chip is incomplete, use restore")
		}

		if err := w.patchSettings(want); err != nil {
			return nil, nil, err
		}
	case WakeProgram:
		if !stock && !done {
			return nil, nil, errors.New("the program on the chip is incomplete, use restore")
		}

		if own, _, err := wakeAddresses(now); err != nil || !bytes.Equal(own, w.own) {
			return nil, nil, errors.New("the settings stage has to be done first")
		}

		copy(want[:programEnd], w.image[:programEnd])
	case WakeRestore:
		copy(want, w.backup)
	}

	var sectors []uint32

	for a := uint32(0); a < physicalFlashSize; a += sectorSize {
		if bytes.Equal(now[a:a+sectorSize], want[a:a+sectorSize]) {
			continue
		}

		if !contains(allowed, a) {
			return nil, nil, fmt.Errorf("stage %s would change %#x", stage, a)
		}

		sectors = append(sectors, a)
	}
	// Any change of the program sectors also rewrites the header, last.
	if contains(sectors, codeSector) && !contains(sectors, headerSector) {
		sectors = append([]uint32{headerSector}, sectors...)
	}

	return want, sectors, nil
}

func contains(s []uint32, a uint32) bool {
	for _, x := range s {
		if x == a {
			return true
		}
	}

	return false
}

// writeGate is the last check before the chip. It lets an erase or a write through only while
// enabled, only in the listed sectors, and only with the bytes of the new or the previous flash.
type writeGate struct {
	enabled      bool
	sectors      []uint32
	before, want []byte
}

func (g *writeGate) validate(out bool, c [16]byte, data []byte) error {
	op, addr := binary.BigEndian.Uint16(c[:2]), binary.BigEndian.Uint32(c[2:6])
	if op != 0xfb01 && op != 0xfb04 {
		return validateCommand(out, c, data, false)
	}

	if !g.enabled || !contains(g.sectors, addr&^(sectorSize-1)) || len(g.before) != physicalFlashSize || len(g.want) != physicalFlashSize {
		return fmt.Errorf("write at %#x is not allowed", addr)
	}

	if op == 0xfb01 {
		if out || len(data) != 16 || addr%sectorSize != 0 || c != loaderCDB(op, addr, 0, nil) {
			return errors.New("invalid erase command")
		}

		return nil
	}

	if !out || len(data) != 256 || addr%256 != 0 || c != loaderCDB(op, addr, 256, data) ||
		blank(data) {
		return errors.New("invalid write command")
	}

	for _, known := range [][]byte{g.want, g.before} {
		page := known[addr : addr+256]
		if bytes.Equal(data, page) || (addr == headerSector && bytes.Equal(data, withoutHeader(page))) {
			return nil
		}
	}

	return errors.New("write of unexpected bytes")
}

const writeAttempts = 3

func eraseSector(ctx context.Context, xfer exchange, a uint32) error {
	var err error
	for range writeAttempts {
		// The reply is not trusted either way, only the bytes read back.
		reply := make([]byte, 16)
		sent := xfer(ctx, false, loaderCDB(0xfb01, a, 0, nil), reply)

		var got []byte
		if got, err = readSector(ctx, xfer, a); err == nil {
			if bytes.Equal(got, bytes.Repeat([]byte{0xff}, sectorSize)) {
				return nil
			}

			err = fmt.Errorf("sector %#x is not empty after erasing (%v)", a, sent)
		}
	}

	return err
}

// readSector reads with a pattern in the buffer that differs from any stale data twice.
func readSector(ctx context.Context, xfer exchange, a uint32) ([]byte, error) {
	var got [2][]byte
	for i, fill := range []byte{0xa5, 0x5a} {
		b := bytes.Repeat([]byte{fill}, sectorSize)
		for o := 0; o < sectorSize; o += 256 {
			if err := xfer(ctx, false, loaderCDB(0xfd05, a+uint32(o), 256, nil), b[o:o+256]); err != nil {
				return nil, fmt.Errorf("read %#x: %w", a+uint32(o), err)
			}
		}

		got[i] = b
	}

	if !bytes.Equal(got[0], got[1]) {
		return nil, fmt.Errorf("two reads of %#x differ", a)
	}

	return got[0], nil
}

// headerSize bytes at 0x3000 decide whether the start-up code runs the program.
const headerSize = 32

func blank(b []byte) bool { return bytes.Equal(b, bytes.Repeat([]byte{0xff}, len(b))) }

// withoutHeader leaves the header bytes empty; the same page can be written once more to add them.
func withoutHeader(page []byte) []byte {
	return append(bytes.Repeat([]byte{0xff}, headerSize), page[headerSize:]...)
}

// writeSector programs an erased sector. In the header sector the 32 header bytes come last, alone,
// and only after everything else in the sector was read back.
func writeSector(ctx context.Context, xfer exchange, a uint32, data []byte) error {
	page := func(o int, p []byte) error {
		return xfer(ctx, true, loaderCDB(0xfb04, a+uint32(o), 256, p), p)
	}
	verify := func(want []byte, sent error) error {
		got, err := readSector(ctx, xfer, a)
		if err != nil {
			return err
		}

		if !bytes.Equal(got, want) {
			return fmt.Errorf("sector %#x does not hold what was written (%v)", a, sent)
		}

		return nil
	}

	first := bytes.Clone(data)
	if a == headerSector {
		copy(first, withoutHeader(data[:256]))
	}

	var err error

	for try := range writeAttempts {
		if try > 0 {
			if err = eraseSector(ctx, xfer, a); err != nil {
				return err
			}
		}

		var sent error
		for o := 0; o < sectorSize && sent == nil; o += 256 {
			if !blank(first[o : o+256]) {
				sent = page(o, bytes.Clone(first[o:o+256]))
			}
		}

		if err = verify(first, sent); err != nil {
			continue
		}

		if a != headerSector {
			return nil
		}

		sent = page(0, bytes.Clone(data[:256]))
		if err = verify(data, sent); err == nil {
			return nil
		}
	}

	return err
}

// writeSectors brings the sectors to data. The header is erased first and written last.
func writeSectors(ctx context.Context, xfer exchange, sectors []uint32, data []byte) error {
	header := contains(sectors, headerSector)
	if header {
		if err := eraseSector(ctx, xfer, headerSector); err != nil {
			return err
		}
	}

	for _, a := range sectors {
		if a == headerSector {
			continue
		}

		if err := eraseSector(ctx, xfer, a); err != nil {
			return err
		}

		if err := writeSector(ctx, xfer, a, data[a:a+sectorSize]); err != nil {
			return err
		}
	}

	if header {
		return writeSector(ctx, xfer, headerSector, data[headerSector:headerSector+sectorSize])
	}

	return nil
}

// sameFlash compares two reads of the whole chip. One failed read is repeated, a difference is not.
func sameFlash(ctx context.Context, xfer exchange, want []byte) error {
	got, err := readFlashCanary(ctx, xfer)
	if err != nil {
		if got, err = readFlashCanary(ctx, xfer); err != nil {
			return err
		}
	}

	for a := 0; a < len(want); a += sectorSize {
		if !bytes.Equal(got[a:a+sectorSize], want[a:a+sectorSize]) {
			return fmt.Errorf("the chip differs at %#x", a)
		}
	}

	return nil
}

var (
	errWakeDone = errors.New("nothing to change, the chip already holds this")
	// The chip must stay in its loader: do not restart it.
	errWakeStay = errors.New("the chip was NOT restarted because its flash may be incomplete: keep the cable in and run restore")
)

type wakeJob struct {
	files *wakeFiles
	stage string
	write bool
	// found: the chip was already in USB mode, so its flash may be incomplete and the RAM loader
	// may be running or not. Otherwise its program ran until a moment ago.
	found  bool
	loader []byte
	save   func([]byte) error
}

// run is the whole work on a chip in its loader. When it returns errWakeStay the chip must not be
// restarted. In all other cases the flash is complete: verified new, verified as before, or never
// touched after the program on it ran.
func (j wakeJob) run(ctx context.Context, xfer exchange, check func() error, gate *writeGate) error {
	untouched := func(err error) error {
		if j.found {
			return errors.Join(errWakeStay, err)
		}

		return err
	}

	if !j.found || verifyRunningLoader(ctx, xfer) != nil {
		if err := prepareLoader(ctx, j.loader, xfer); err != nil {
			return untouched(err)
		}
	}

	before, err := readPrewriteCanary(ctx, xfer, check)
	if err != nil {
		return untouched(err)
	}

	if err := j.save(before); err != nil {
		return untouched(fmt.Errorf("copy of the present flash: %w", err))
	}

	want, sectors, err := j.files.target(j.stage, before)
	if err != nil {
		return untouched(err)
	}

	if len(sectors) == 0 {
		return errWakeDone
	}

	fmt.Printf("Stage %s: sectors to write", j.stage)

	for _, a := range sectors {
		n := 0
		for i := a; i < a+sectorSize; i++ {
			if before[i] != want[i] {
				n++
			}
		}

		fmt.Printf(" %#x (%d bytes differ)", a, n)
	}

	fmt.Println(".")

	if !j.write {
		fmt.Println("Rehearsal: nothing is written.")
		return nil
	}

	if err := ctx.Err(); err != nil {
		return untouched(err)
	}

	// From here on a Ctrl-C must not stop the work halfway.
	ctx = context.WithoutCancel(ctx)
	*gate = writeGate{true, sectors, before, want}
	start := time.Now()

	err = writeSectors(ctx, xfer, sectors, want)
	if err == nil {
		gate.enabled = false

		fmt.Printf("Written in %s. Comparing the whole chip.\n", time.Since(start).Round(time.Millisecond))

		if err = sameFlash(ctx, xfer, want); err == nil {
			fmt.Println("The whole chip holds exactly the wanted bytes.")
			return nil
		}
	}

	if j.stage == WakeRestore {
		return errors.Join(errWakeStay, err)
	}

	fmt.Printf("Writing failed: %v. Putting the previous bytes back.\n", err)

	gate.enabled = true
	back := writeSectors(ctx, xfer, sectors, before)
	gate.enabled = false

	if back == nil {
		back = sameFlash(ctx, xfer, before)
	}

	if back != nil {
		return errors.Join(errWakeStay, err, back)
	}

	return fmt.Errorf("not changed, the previous bytes are back and verified: %w", err)
}

// WakeOptions names the files of a write.
type WakeOptions struct {
	Stage, Loader, Backup, Image string
	Save                         string // new file for the flash as found
	Location                     string // USB port of a chip that is already in its loader
	Write                        bool
}

const entryAttempts = 4

// enterForWake identifies the controller and asks for the update mode. The chip shows it only for a
// moment, so a missed one is asked for again. Nothing is written here.
func enterForWake(ctx context.Context, a device.Attachment) (device.Identity, error) {
	var first device.Identity

	for try := 1; ; try++ {
		now, err := device.Discover()
		if err != nil {
			return first, err
		}

		if now.Location != a.Location || now.Kind != a.Kind {
			return first, errors.New("the USB port changed")
		}

		s, err := device.Open(now)
		if err != nil {
			return first, err
		}

		id, err := device.Probe(ctx, s)
		if err != nil {
			s.Close()
			return first, err
		}

		if id.Main != 0x7150 || id.SI != 0x3514 || id.Version != 0x1026 || validateBackupIdentity(now, id) != nil || (try > 1 && id != first) {
			s.Close()
			return first, errors.New("not the known controller (Main 7.1.5.0, SI 3.5.1.4, RF 1.0.2.6 on a cable)")
		}

		first = id
		entryTry = try - 1
		err = enterBR23ForBackup(ctx, s, id)

		s.Close()

		if err == nil {
			return id, nil
		}

		fmt.Printf("Try %d of %d: no update mode (%v). Nothing was written.\n", try, entryAttempts, err)

		if u := unblockInterfaces(context.WithoutCancel(ctx), a.Location); u != nil {
			return id, errors.Join(errors.New("the chip did not enter its update mode, nothing written"), err, u)
		}

		if try == entryAttempts || ctx.Err() != nil {
			return id, fmt.Errorf("the chip did not enter its update mode, nothing written: %w", err)
		}

		if err := waitBackupReturn(ctx, now, id); err != nil {
			return id, err
		}

		select {
		case <-ctx.Done():
			return id, ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}

// enterForBackup asks up to four times on the controller this was made for, and once, as before, on
// the other known combinations. The caller's session is closed first: every try opens its own.
func enterForBackup(ctx context.Context, s *device.Session, id device.Identity) error {
	if id.Main != 0x7150 {
		return enterBR23ForBackup(ctx, s, id)
	}

	s.Close()

	a, err := device.Discover()
	if err != nil {
		return err
	}

	got, err := enterForWake(ctx, a)
	if err == nil && got != id {
		return errors.New("a different controller answered")
	}

	return err
}

// Wake runs one stage. Without Write it only rehearses it.
func Wake(ctx context.Context, o WakeOptions) error {
	if err := preflightEntry(); err != nil {
		return err
	}

	var in [3][]byte
	for i, p := range []string{o.Loader, o.Backup, o.Image} {
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}

		in[i] = b
	}

	if err := verifyOpenLoader(in[0]); err != nil {
		return err
	}

	files, err := checkWakeFiles(in[1], in[2], wakeStockSHA256)
	if err != nil {
		return err
	}

	if o.Location != "" && (o.Stage != WakeRestore || !o.Write) {
		return errors.New("a chip that is already in USB mode can only be restored, with --write")
	}

	d, err := prepareBackupDestination(o.Save)
	if err != nil {
		return err
	}
	defer d.close()

	if err := device.EnsureIdle(); err != nil {
		return err
	}

	release, err := usb.Lock()
	if err != nil {
		return err
	}
	defer release()

	// A closed terminal must not end the program halfway either.
	signal.Ignore(syscall.SIGHUP, syscall.SIGPIPE)

	job := wakeJob{files, o.Stage, o.Write, o.Location != "", in[0], d.save}
	location := o.Location

	var (
		a  device.Attachment
		id device.Identity
	)

	if location == "" {
		if a, err = device.Discover(); err != nil {
			return err
		}

		if id, err = enterForWake(ctx, a); err != nil {
			return err
		}

		location = a.Location
	}

	err = withWakeDevice(ctx, location, job)
	if errors.Is(err, errWakeStay) {
		fmt.Printf("WAKE_STAY port=%s\n", location)
		return err
	}

	if err != nil && !errors.Is(err, errWakeDone) {
		fmt.Printf("Stopped: %v. Restarting the chip with its complete previous flash.\n", err)
	}

	if r := resetLoaderLocked(context.WithoutCancel(ctx), location); r != nil {
		fmt.Printf("Restart reply: %v\n", r)
	}

	if o.Location != "" {
		fmt.Println("Restart requested. Read the versions next.")
		return err
	}

	return errors.Join(err, waitBackupReturn(context.WithoutCancel(ctx), a, id))
}
