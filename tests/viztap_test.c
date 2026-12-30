/* The light ring's sound tap (device/src/afterparty-viz-tap.c): layout of the file, no links, a shortened file does no harm.
 *   cc -O2 -Wall -Wextra -Werror -o /tmp/t tests/viztap_test.c && /tmp/t */
#define VIZ_PATH "/tmp/afterparty-viztap-test"
#include "../device/src/afterparty-viz-tap.c"
#include <stdio.h>

static int fail;
static void check(const char *what, int ok) {
    printf("%s %s\n", ok ? "ok    " : "FEHLER", what);
    if (!ok) fail = 1;
}

#define N 1000
static float l[N], r[N], ol[N], or_[N];

static LADSPA_Handle start(void) {
    const LADSPA_Descriptor *d = ladspa_descriptor(0);
    LADSPA_Handle h = d->instantiate(d, 48000);
    d->connect_port(h, P_IN_L, l), d->connect_port(h, P_IN_R, r);
    d->connect_port(h, P_OUT_L, ol), d->connect_port(h, P_OUT_R, or_);
    d->activate(h);
    return h;
}

static struct viz_shm got;
static int slurp(const char *path) {
    int fd = open(path, O_RDONLY);
    int ok = fd >= 0 && read(fd, &got, sizeof got) == (ssize_t)sizeof got;
    close(fd);
    return ok;
}

int main(void) {
    const LADSPA_Descriptor *d = ladspa_descriptor(0);
    const char *victim = VIZ_PATH ".victim";
    unlink(VIZ_PATH);
    LADSPA_Handle h = start();
    float n = 0;
    for (int k = 0; k < 9; k++) { /* 9000 values: once around the ring of 8192 */
        for (int i = 0; i < N; i++, n++) l[i] = n + 1, r[i] = n - 1;
        d->run(h, N);
    }
    int same = slurp(VIZ_PATH) && got.magic == VIZ_MAGIC && got.rate == 48000 && got.pos == 9000;
    for (int i = 9000 - VIZ_N; same && i < 9000; i++) same = got.buf[i & (VIZ_N - 1)] == (float)i;
    check("the last 8192 values, in place, with rate and position", same);
    check("sound passes unchanged", !memcmp(l, ol, sizeof l) && !memcmp(r, or_, sizeof r));
    check("shortened while in use", truncate(VIZ_PATH, 0) == 0);
    d->run(h, N);
    check("still running", !memcmp(l, ol, sizeof l));
    d->cleanup(h);

    unlink(VIZ_PATH);
    int fd = open(victim, O_WRONLY | O_CREAT | O_TRUNC, 0600);
    check("(file behind a link)", fd >= 0 && write(fd, "keep", 4) == 4 && symlink(victim, VIZ_PATH) == 0);
    close(fd);
    h = start();
    d->run(h, N);
    d->cleanup(h);
    struct stat st;
    check("a link is not followed", stat(victim, &st) == 0 && st.st_size == 4);
    unlink(VIZ_PATH), unlink(victim);
    return fail;
}
