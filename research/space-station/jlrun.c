/* jlrun: runs Flydigi's own SI-chip updater library under Wine.
 *
 *   jlrun query X F.ufw      ask drive X: whether it is the chip; blocks everything but reads
 *   jlrun rehearse X F.ufw   the real update, stopped at the first flash erase or write
 *   jlrun update X F.ufw     the real update, called exactly as FirmwareConsole.exe calls it
 *   jlrun model X F.ufw FLASH OUT   the update against a software copy of the chip: FLASH is a
 *                            backup file, OUT gets the flash afterwards. X only has to exist; it is not used.
 *
 * Wine answers "what kind of disk is this" with an empty CD drive. The library
 * wants the USB bus type and the disk's names, so that one answer is made here
 * from the disk's own INQUIRY data. Every other request goes through unchanged
 * and is written to the log on standard output. */
#include <windows.h>
#include <stdio.h>
#include <string.h>

typedef struct { USHORT Length; UCHAR ScsiStatus, PathId, TargetId, Lun, CdbLength, SenseInfoLength, DataIn;
    ULONG DataTransferLength, TimeOutValue; PVOID DataBuffer; ULONG SenseInfoOffset; UCHAR Cdb[16]; } SPTD;
enum { PASS_DIRECT = 0x4d014, QUERY_PROPERTY = 0x2d1400 };
enum { QUERY, REHEARSE, UPDATE, MODEL } mode;
typedef BOOL (WINAPI *Ioctl)(HANDLE, DWORD, LPVOID, DWORD, LPVOID, DWORD, LPDWORD, LPOVERLAPPED);
static Ioctl real;
static unsigned long count, blocked, erased, written, odd;
static UCHAR *flash, ram[0x20000];
enum { FLASH = 0x80000 };

static USHORT crc16(const UCHAR *b, ULONG n)
{
    USHORT c = 0;
    while (n--) { c ^= *b++ << 8; for (int i = 0; i < 8; ++i) c = c & 0x8000 ? c << 1 ^ 0x1021 : c << 1; }
    return c;
}

/* The chip's loader as far as the flasher's source and the real copy run describe it. */
static BOOL model(SPTD *s)
{
    const UCHAR *c = s->Cdb; UCHAR *d = s->DataBuffer; ULONG n = s->DataTransferLength;
    USHORT op = c[0] << 8 | c[1]; ULONG a = c[2] << 24 | c[3] << 16 | c[4] << 8 | c[5], len = c[6] << 8 | c[7];
    s->ScsiStatus = 0;
    if (s->DataIn == 1 && n >= 2 && op != 0xfd05 && op != 0xfd07) { memset(d, 0, n); d[0] = c[0]; d[1] = c[1]; }
    switch (op) {
    case 0xfb06: if (a < 0x10000 || a - 0x10000 + len > sizeof ram || len > n) break; memcpy(ram + a - 0x10000, d, len); return TRUE;
    case 0xfd07: if (a < 0x10000 || a - 0x10000 + len > sizeof ram || len > n) break; memcpy(d, ram + a - 0x10000, len); return TRUE;
    case 0xfb08: return TRUE;
    case 0xfc0a: d[2] = 3; d[4] = 0x13; d[5] = 0x71; d[6] = 0xcd; return TRUE;
    case 0xfc14: d[2] = 0; d[3] = 0; d[4] = 2; d[5] = 0; return TRUE;
    case 0xfc13: { if (a + len > FLASH) break; USHORT k = crc16(flash + a, len); d[2] = k >> 8; d[3] = k; return TRUE; }
    case 0xfd05: if (a + len > FLASH || len > n) break; memcpy(d, flash + a, len); return TRUE;
    case 0xfb01: if (a + 0x1000 > FLASH || a & 0xfff) break; memset(flash + a, 0xff, 0x1000); ++erased; return TRUE;
    case 0xfb04: if (a + len > FLASH || len > n) break; for (ULONG i = 0; i < len; ++i) flash[a + i] &= d[i]; ++written; return TRUE;
    case 0xfc0c: return TRUE;
    }
    ++odd; printf("  the model does not know this one:\n"); s->ScsiStatus = 2; return TRUE;
}


static BOOL inquiry(HANDLE h, UCHAR *out)
{
    struct { SPTD s; UCHAR sense[32]; } p = {0};
    DWORD got; UCHAR *data = _aligned_malloc(64, 64);
    memset(data, 0, 64);
    p.s.Length = sizeof p.s; p.s.CdbLength = 6; p.s.DataIn = 1; p.s.DataTransferLength = 36;
    p.s.TimeOutValue = 5; p.s.DataBuffer = data; p.s.Cdb[0] = 0x12; p.s.Cdb[4] = 36;
    BOOL ok = real(h, PASS_DIRECT, &p, sizeof p, &p, sizeof p, &got, NULL) && !p.s.ScsiStatus;
    memcpy(out, data, 36); _aligned_free(data);
    return ok;
}

/* STORAGE_DEVICE_DESCRIPTOR as Windows fills it for a USB disk. */
static BOOL describe(HANDLE h, void *out, DWORD size, DWORD *got)
{
    UCHAR q[36] = "\0\x80\2\2\37\0\0\0" "BR23    " "UBOOT1.00       " "1.0", d[0x60] = {0};
    q[35] = '0';
    if (mode != MODEL && !inquiry(h, q)) { printf("  names: INQUIRY failed, error %lu\n", GetLastError()); SetLastError(ERROR_NOT_SUPPORTED); return FALSE; }
    ULONG *w = (ULONG *)d;
    w[0] = 0x28; w[1] = sizeof d; d[8] = q[0] & 31; d[10] = q[1] >> 7; d[11] = 0;
    w[3] = 0x28; w[4] = 0x31; w[5] = 0x42; w[6] = 0; w[7] = 7; /* BusTypeUsb */
    memcpy(d + 0x28, q + 8, 8); memcpy(d + 0x31, q + 16, 16); memcpy(d + 0x42, q + 32, 4);
    DWORD n = size < sizeof d ? size : sizeof d;
    memcpy(out, d, n); if (got) *got = n;
    printf("  names: '%.8s' '%.16s' '%.4s'\n", d + 0x28, d + 0x31, d + 0x42);
    return TRUE;
}

static BOOL refuse(const SPTD *s)
{
    if (mode == UPDATE || mode == MODEL) return FALSE;
    /* Only commands known not to change flash; anything else, known or not, is refused. */
    USHORT op = s->Cdb[0] << 8 | s->Cdb[1];
    if (s->Cdb[0] == 0x00 || s->Cdb[0] == 0x03 || s->Cdb[0] == 0x12 || s->Cdb[0] == 0x25) return s->DataIn == 0 && s->DataTransferLength;
    if (op == 0xfc0a || op == 0xfc13 || op == 0xfc14 || op == 0xfd05 || op == 0xfd07) return s->DataIn == 0; /* id, checksum, page size, read flash, read RAM */
    return mode == QUERY || (op != 0xfb06 && op != 0xfb08 && op != 0xfc0c); /* write RAM, run it, restart */
}

static BOOL WINAPI hook(HANDLE h, DWORD code, LPVOID in, DWORD ns, LPVOID out, DWORD no, LPDWORD got, LPOVERLAPPED o)
{
    if (code == QUERY_PROPERTY && in && *(ULONG *)in == 0) return describe(h, out, no, got);
    /* Windows accepts no reply buffer for this request, Wine does not. */
    if (code == PASS_DIRECT && !out) out = in, no = ns;
    if (code != PASS_DIRECT) { printf("  ioctl %lx\n", code); return real(h, code, in, ns, out, no, got, o); }
    SPTD *s = in; UCHAR c[16]; memcpy(c, s->Cdb, 16); ULONG want = s->DataTransferLength; int dir = s->DataIn;
    ++count;
    BOOL ok = FALSE; DWORD e = 0;
    int no_go = refuse(s);
    if (no_go) { ++blocked; e = ERROR_ACCESS_DENIED; }
    else if (mode == MODEL) { ok = model(s); memmove(out, in, no < ns ? no : ns); }
    else { ok = real(h, code, in, ns, out, no, got, o); if (!ok) e = GetLastError(); }
    SPTD *r = out;
    printf("  #%lu %s %5lu ", count, dir == 1 ? "in " : dir == 0 ? "out" : "-  ", want);
    for (int i = 0; i < 16; ++i) printf("%02x", c[i]);
    if (e) printf("  %s, error %lu", no_go ? "BLOCKED" : "FAILED", e);
    else printf("  status %u, moved %lu", r->ScsiStatus, r->DataTransferLength);
    if (ok && dir == 1 && want && want <= 16) { printf("  ="); for (ULONG i = 0; i < want; ++i) printf(" %02x", ((UCHAR *)s->DataBuffer)[i]); }
    printf("\n"); fflush(stdout);
    if (!ok) SetLastError(e);
    return ok;
}

static BOOL patch(HMODULE m)
{
    BYTE *b = (BYTE *)m; IMAGE_NT_HEADERS *nt = (void *)(b + ((IMAGE_DOS_HEADER *)b)->e_lfanew);
    IMAGE_IMPORT_DESCRIPTOR *i = (void *)(b + nt->OptionalHeader.DataDirectory[1].VirtualAddress);
    for (; i->Name; ++i) {
        IMAGE_THUNK_DATA *n = (void *)(b + i->OriginalFirstThunk), *f = (void *)(b + i->FirstThunk);
        for (; n->u1.AddressOfData; ++n, ++f) {
            if (n->u1.Ordinal >> 63 || strcmp((char *)b + n->u1.AddressOfData + 2, "DeviceIoControl")) continue;
            DWORD old; VirtualProtect(f, 8, PAGE_READWRITE, &old);
            real = (Ioctl)f->u1.Function; f->u1.Function = (ULONG_PTR)hook;
            VirtualProtect(f, 8, old, &old); return TRUE;
        }
    }
    return FALSE;
}

static unsigned last = 101;
static void __stdcall progress(unsigned p) { if (p != last) { printf("Progress: %u%%\n", p); fflush(stdout); last = p; } }

int main(int n, char **a)
{
    if (n < 4) return puts("jlrun query|rehearse|update X FILE.ufw, or jlrun model X FILE.ufw FLASH OUT"), 2;
    mode = !strcmp(a[1], "update") ? UPDATE : !strcmp(a[1], "rehearse") ? REHEARSE : !strcmp(a[1], "model") ? MODEL : QUERY;
    if (mode == MODEL) {
        FILE *f = n == 6 ? fopen(a[4], "rb") : NULL; flash = malloc(FLASH);
        if (!f || fread(flash, 1, FLASH, f) != FLASH) return puts("needs a 512 KB flash file and an output name"), 2;
        fclose(f);
    }
    HMODULE m = LoadLibraryA("jl_firmware_upgrade_x64.dll");
    if (!m || !patch(m)) return printf("cannot load or patch the library, error %lu\n", GetLastError()), 2;
    int (__stdcall *query)(char, char *, unsigned, char *, unsigned) = (void *)GetProcAddress(m, "JL_queryDevicePidVid");
    int (__stdcall *load)(const void *, unsigned) = (void *)GetProcAddress(m, "JL_loadUfwData");
    int (__stdcall *upgrade)(char, BOOLEAN, BOOLEAN, void *) = (void *)GetProcAddress(m, "JL_upgradeDevice");
    {
        HANDLE f = CreateFileA(a[3], GENERIC_READ, FILE_SHARE_READ, 0, OPEN_EXISTING, 0, 0); DWORD size = GetFileSize(f, 0), got;
        BYTE *d = malloc(size); if (f == INVALID_HANDLE_VALUE || !ReadFile(f, d, size, &got, 0) || got != size) return puts("cannot read the file"), 2;
        int r = load(d, size); printf("load %lu bytes: %d\n", size, r); if (r) return 1;
    }
    char pid[128] = "", vid[128] = ""; int r = query(a[2][0], pid, 128, vid, 128);
    printf("query %c: result %d pid '%s' vid '%s'\n", a[2][0], r, pid, vid); fflush(stdout);
    if (mode != QUERY && !r) { r = upgrade(a[2][0], FALSE, TRUE, (void *)progress); printf("upgrade: result %d\n", r); }
    printf("%lu disk commands, %lu blocked\n", count, blocked);
    if (mode == MODEL) {
        FILE *f = fopen(a[5], "wb"); fwrite(flash, 1, FLASH, f); fwrite(ram, 1, sizeof ram, f); fclose(f);
        printf("model: %lu sectors erased, %lu writes, %lu unknown commands\n", erased, written, odd);
    }
    return r != 0;
}
