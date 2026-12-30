/*
 * LADSPA-Plugin "afterparty_viz_tap": reicht Stereo-Ton unverändert durch und legt eine Mono-Kopie in einen
 * Ringpuffer im gemeinsamen Speicher (/dev/shm/afterparty-viz). afterpartyd liest ihn für den Leuchtring-Visualizer.
 *
 * Eingebunden in asound-music.conf vor dem Softvol-Regler "Afterparty Music" (Pegel unabhängig von der Lautstärke).
 * Schreibt nur in den Speicher (tmpfs) und wartet nie. Die Datei steht jedem Player-Benutzer offen, auch Player mit root
 * laden das Plugin: einem Verweis wird nie gefolgt, und geschrieben wird mit pwrite statt über mmap (kürzt sie jemand,
 * endete sonst der Player). Fehlt /dev/shm, wird nur
 * durchgereicht. Mehrere gleichzeitige Quellen schreiben in denselben Puffer (für eine Anzeige ausreichend).
 *
 * Pufferaufbau (little endian): u32 Magie "IVZ1", u32 Abtastrate, u32 Schreibposition (Anzahl geschriebener
 * Werte, läuft über), u32 reserviert, danach VIZ_N float-Werte.
 */
#include <fcntl.h>
#include <stddef.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <unistd.h>

#include "ladspa.h"

#ifndef VIZ_PATH /* tests/viztap_test.c */
#define VIZ_PATH "/dev/shm/afterparty-viz"
#endif
#define VIZ_N 8192 /* Zweierpotenz */
#define VIZ_MAGIC 0x315a5649u /* "IVZ1" */

struct viz_shm {
    uint32_t magic, rate, pos, reserved;
    float buf[VIZ_N];
};

enum { P_IN_L, P_IN_R, P_OUT_L, P_OUT_R, P_COUNT };

struct tap {
    LADSPA_Data *port[P_COUNT];
    int fd; /* 0: keine */
    unsigned long rate;
};

static int put(int fd, const void *p, size_t n, size_t off) { return pwrite(fd, p, n, (off_t)off) == (ssize_t)n; }

static int open_shm(unsigned long rate) {
    const uint32_t head[2] = {VIZ_MAGIC, (uint32_t)rate};
    struct stat st;
    mode_t old = umask(0);
    int fd = open(VIZ_PATH, O_RDWR | O_CREAT | O_CLOEXEC | O_NOFOLLOW | O_NONBLOCK, 0666);
    umask(old);
    if (fd < 0) return 0;
    if (fd == 0 || fstat(fd, &st) < 0 || !S_ISREG(st.st_mode) || ftruncate(fd, sizeof(struct viz_shm)) < 0 ||
        !put(fd, head, sizeof head, 0)) {
        close(fd);
        return 0;
    }
    return fd;
}

static LADSPA_Handle instantiate(const LADSPA_Descriptor *d, unsigned long rate) {
    (void)d;
    struct tap *t = calloc(1, sizeof *t);
    if (t) t->rate = rate;
    return t;
}

static void connect_port(LADSPA_Handle h, unsigned long port, LADSPA_Data *data) {
    if (port < P_COUNT) ((struct tap *)h)->port[port] = data;
}

static void activate(LADSPA_Handle h) {
    struct tap *t = h;
    if (t->fd <= 0) t->fd = open_shm(t->rate);
}

static void run(LADSPA_Handle h, unsigned long n) {
    struct tap *t = h;
    const LADSPA_Data *l = t->port[P_IN_L], *r = t->port[P_IN_R];
    LADSPA_Data *ol = t->port[P_OUT_L], *or_ = t->port[P_OUT_R];
    if (ol != l) memmove(ol, l, n * sizeof *ol);
    if (or_ != r) memmove(or_, r, n * sizeof *or_);
    if (t->fd <= 0) return;
    /* aus den Ausgängen lesen: bei Puffern an derselben Stelle sind die Eingänge schon überschrieben */
    uint32_t pos, rate = (uint32_t)t->rate;
    if (pread(t->fd, &pos, sizeof pos, offsetof(struct viz_shm, pos)) != sizeof pos) pos = 0;
    float mono[256];
    for (unsigned long done = 0; done < n;) {
        uint32_t at = pos & (VIZ_N - 1), k = VIZ_N - at; /* bis zum Ende des Rings */
        if (k > n - done) k = (uint32_t)(n - done);
        if (k > 256) k = 256;
        for (uint32_t i = 0; i < k; i++) mono[i] = 0.5f * (ol[done + i] + or_[done + i]);
        if (!put(t->fd, mono, k * sizeof *mono, offsetof(struct viz_shm, buf) + at * sizeof *mono)) return;
        pos += k;
        done += k;
    }
    if (put(t->fd, &rate, sizeof rate, offsetof(struct viz_shm, rate))) put(t->fd, &pos, sizeof pos, offsetof(struct viz_shm, pos));
}

static void cleanup(LADSPA_Handle h) {
    struct tap *t = h;
    if (t->fd > 0) close(t->fd);
    free(t);
}

static const LADSPA_PortDescriptor port_desc[P_COUNT] = {
    LADSPA_PORT_INPUT | LADSPA_PORT_AUDIO, LADSPA_PORT_INPUT | LADSPA_PORT_AUDIO,
    LADSPA_PORT_OUTPUT | LADSPA_PORT_AUDIO, LADSPA_PORT_OUTPUT | LADSPA_PORT_AUDIO,
};
static const char *const port_names[P_COUNT] = {"In L", "In R", "Out L", "Out R"};
static const LADSPA_PortRangeHint port_hints[P_COUNT];

static const LADSPA_Descriptor desc = {
    .UniqueID = 0x1e5a1, /* privat, nur auf dem Lautsprecher benutzt */
    .Label = "afterparty_viz_tap",
    .Properties = LADSPA_PROPERTY_HARD_RT_CAPABLE,
    .Name = "Invoke visualizer tap",
    .Maker = "Afterparty",
    .Copyright = "MIT",
    .PortCount = P_COUNT,
    .PortDescriptors = port_desc,
    .PortNames = port_names,
    .PortRangeHints = port_hints,
    .instantiate = instantiate,
    .connect_port = connect_port,
    .activate = activate,
    .run = run,
    .cleanup = cleanup,
};

const LADSPA_Descriptor *ladspa_descriptor(unsigned long i) { return i == 0 ? &desc : NULL; }
