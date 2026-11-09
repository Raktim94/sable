/* Sable runtime v0.1 — single-threaded precise mark-sweep collector.
 *
 * Roots: a shadow stack of frames linked from `sable_top`; compiled code keeps
 * every GC pointer in such a frame, so no machine-stack scanning is needed.
 * Objects never move (non-moving), so raw pointers stay valid across GC.
 * Not thread-safe: multithreading is Phase 3.                              */
#include <inttypes.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <errno.h>
#include <unistd.h>
#include <sys/socket.h>
#include <netinet/in.h>
#include <signal.h>
#include <sys/stat.h>
#include <sys/prctl.h>
#include <sys/time.h>

typedef struct Obj {
    struct Obj *next;
    uint32_t mark;
    uint32_t kind; /* 0 struct, 1 heap string, 2 static string (rodata) */
    uint64_t n;    /* field count or byte length */
    uint64_t refmask;
} Obj;
#define HDR 32
enum { K_STRUCT = 0, K_STRING = 1, K_STATIC = 2, K_ARRAY = 3 };

/* Array payload (kind K_ARRAY, header refmask bit 0 = elements are GC pointers):
   [len][cap][data*]; data is a separate malloc block, so push never moves the object. */
typedef struct ArrP { uint64_t len, cap; uint64_t *data; } ArrP;
#define ARR(o) ((ArrP *)((char *)(o) + HDR))

typedef struct Frame {
    struct Frame *prev;
    uint64_t n;
    Obj *slots[];
} Frame;

Frame *sable_top = 0;

static Obj *all = 0;
static uint64_t live_bytes = 0, live_objs = 0, since_gc = 0, threshold = 1u << 20;
static uint64_t cycles = 0, total_alloc = 0, freed_objs = 0;
static int stress = 0, stats = 0;
static Obj **mstack = 0;
static size_t msp = 0, mcap = 0;

extern void *sable_fn_main(void);
extern int64_t sable_main_fallible;

typedef struct Dbg { struct Dbg *prev; const char *name; int64_t line; } Dbg;
Dbg *sable_dbg_top = 0;            /* call stack, maintained only by `-g` builds */
extern const char *sable_dbg_file;

static void die(int code, const char *msg) {
    fflush(stdout);
    fprintf(stderr, "panic: %s\n", msg);
    for (Dbg *d = sable_dbg_top; d; d = d->prev)
        fprintf(stderr, "  at %s (%s:%" PRId64 ")\n", d->name, sable_dbg_file, d->line);
    exit(code);
}
void sable_panic_overflow(void) { die(101, "integer overflow"); }
void sable_panic_divzero(void) { die(101, "division by zero"); }
void sable_assert(int64_t c) { if (!c) die(101, "assertion failed"); }
int64_t sable_div(int64_t a, int64_t b) {
    if (b == 0) die(101, "division by zero");
    if (b == -1) { if (a == INT64_MIN) die(101, "integer overflow"); return -a; }
    return a / b;
}
int64_t sable_mod(int64_t a, int64_t b) {
    if (b == 0) die(101, "division by zero");
    if (b == -1) return 0;
    return a % b;
}

static void push(Obj *o) {
    if (!o || o->kind == K_STATIC || o->mark) return;
    o->mark = 1;
    if (o->kind == K_STRING) return; /* no children */
    if (o->kind == K_ARRAY && !(o->refmask & 1)) return;
    if (msp == mcap) {
        mcap = mcap ? mcap * 2 : 1024;
        mstack = realloc(mstack, mcap * sizeof *mstack);
        if (!mstack) die(102, "out of memory (mark stack)");
    }
    mstack[msp++] = o;
}

void sable_gc_collect(void) {
    cycles++;
    for (Frame *f = sable_top; f; f = f->prev)
        for (uint64_t i = 0; i < f->n; i++) push(f->slots[i]);
    while (msp) { /* iterative: deep structures cannot overflow the C stack */
        Obj *o = mstack[--msp];
        if (o->kind == K_ARRAY) {
            ArrP *a = ARR(o);
            for (uint64_t i = 0; i < a->len; i++) push((Obj *)a->data[i]);
            continue;
        }
        Obj **fields = (Obj **)((char *)o + HDR);
        for (uint64_t i = 0; i < o->n; i++)
            if (o->refmask >> i & 1) push(fields[i]);
    }
    Obj **pp = &all;
    while (*pp) {
        Obj *o = *pp;
        if (o->mark) { o->mark = 0; pp = &o->next; continue; }
        *pp = o->next;
        if (o->kind == K_ARRAY) {
            live_bytes -= HDR + sizeof(ArrP) + 8 * ARR(o)->cap;
            free(ARR(o)->data);
        } else {
            live_bytes -= HDR + (o->kind == K_STRUCT ? 8 * o->n : o->n + 1);
        }
        live_objs--; freed_objs++;
        free(o);
    }
    since_gc = 0;
    uint64_t t = live_bytes * 2;
    threshold = t > (1u << 20) ? t : (1u << 20);
}

static int inhibit = 0; /* >0: allocation must not collect (multi-object helpers) */
static Obj *alloc(uint32_t kind, uint64_t n, uint64_t payload, uint64_t mask) {
    if (!inhibit && (stress || since_gc >= threshold)) sable_gc_collect();
    Obj *o = calloc(1, HDR + payload);
    if (!o) { sable_gc_collect(); o = calloc(1, HDR + payload); }
    if (!o) die(102, "out of memory");
    o->kind = kind; o->n = n; o->refmask = mask;
    o->next = all; all = o;
    live_bytes += HDR + payload; since_gc += HDR + payload; total_alloc += HDR + payload; live_objs++;
    return o;
}

void *sable_alloc_struct(int64_t nfields, uint64_t refmask) {
    return alloc(K_STRUCT, (uint64_t)nfields, 8 * (uint64_t)nfields, refmask);
}

void *sable_arr_new(void) { return alloc(K_ARRAY, 3, sizeof(ArrP), 0); }
static void oob(int64_t i, uint64_t len) {
    char m[96];
    snprintf(m, sizeof m, "index out of bounds: index %" PRId64 ", length %" PRIu64, i, len);
    die(101, m);
}
void sable_arr_push(Obj *a, int64_t v, int64_t isref) {
    ArrP *p = ARR(a);
    if (isref) a->refmask = 1;
    if (p->len == p->cap) {
        uint64_t nc = p->cap ? p->cap * 2 : 4;
        uint64_t *nd = realloc(p->data, nc * 8);
        if (!nd) die(102, "out of memory");
        live_bytes += 8 * (nc - p->cap); since_gc += 8 * (nc - p->cap); total_alloc += 8 * (nc - p->cap);
        p->data = nd; p->cap = nc;
    }
    p->data[p->len++] = (uint64_t)v;
}
int64_t sable_arr_get(Obj *a, int64_t i) {
    ArrP *p = ARR(a);
    if (i < 0 || (uint64_t)i >= p->len) oob(i, p->len);
    return (int64_t)p->data[i];
}
void sable_arr_set(Obj *a, int64_t i, int64_t v) {
    ArrP *p = ARR(a);
    if (i < 0 || (uint64_t)i >= p->len) oob(i, p->len);
    p->data[i] = (uint64_t)v;
}
int64_t sable_arr_len(Obj *a) { return (int64_t)ARR(a)->len; }

/* ---- errors / results ----
   Result object: fields [ok, value, error]; Error object: [message, trace, code]. */
#define F(o) ((int64_t *)((char *)(o) + HDR))
static Obj *new_str(const char *p, uint64_t n);
void *sable_result_alloc(int64_t mask) {
    Obj *r = alloc(K_STRUCT, 3, 24, (uint64_t)mask);
    F(r)[0] = 1;
    return r;
}
void *sable_fail_code(int64_t code, Obj *msg) { /* msg is rooted by the caller */
    inhibit++;
    Obj *e = alloc(K_STRUCT, 3, 24, 3);
    F(e)[0] = (int64_t)msg;
    F(e)[1] = (int64_t)new_str("", 0);
    F(e)[2] = code;
    Obj *r = alloc(K_STRUCT, 3, 24, 4);
    F(r)[2] = (int64_t)e;
    inhibit--;
    return r;
}
void *sable_fail(Obj *msg, int64_t zero) { (void)zero; return sable_fail_code(0, msg); }
void *sable_fail_err(Obj *e) { /* re-raise an existing Error */
    inhibit++;
    Obj *r = alloc(K_STRUCT, 3, 24, 4);
    F(r)[2] = (int64_t)e;
    inhibit--;
    return r;
}
void *sable_err_msg(Obj *e) { return (void *)F(e)[0]; }
void *sable_err_trace_of(Obj *e) { return (void *)F(e)[1]; }
int64_t sable_err_code(Obj *e) { return F(e)[2]; }
/* Append "\n  at <loc>" to the error's trace. err (via the caller's result) and loc are rooted. */
void sable_err_add_trace(Obj *err, Obj *loc) {
    Obj *old = (Obj *)F(err)[1];
    uint64_t n = old->n + 6 + loc->n;
    Obj *s = alloc(K_STRING, n, n + 1, 0);
    char *d = (char *)s + HDR;
    memcpy(d, (char *)old + HDR, old->n);
    memcpy(d + old->n, "\n  at ", 6);
    memcpy(d + old->n + 6, (char *)loc + HDR, loc->n);
    F(err)[1] = (int64_t)s;
}

static Obj *new_str(const char *p, uint64_t n) {
    Obj *o = alloc(K_STRING, n, n + 1, 0);
    memcpy((char *)o + HDR, p, n);
    return o;
}
static const char *sdata(Obj *s) { return (const char *)s + HDR; }

void *sable_str_concat(Obj *a, Obj *b) {
    /* a and b are rooted by the caller's shadow frame, so alloc() may collect. */
    uint64_t n = a->n + b->n;
    Obj *o = alloc(K_STRING, n, n + 1, 0);
    memcpy((char *)o + HDR, sdata(a), a->n);
    memcpy((char *)o + HDR + a->n, sdata(b), b->n);
    return o;
}
int64_t sable_str_eq(Obj *a, Obj *b) { return a->n == b->n && memcmp(sdata(a), sdata(b), a->n) == 0; }
int64_t sable_str_len(Obj *a) { return (int64_t)a->n; }
void *sable_str_from_int(int64_t v) {
    char buf[32];
    int n = snprintf(buf, sizeof buf, "%" PRId64, v);
    return new_str(buf, (uint64_t)n);
}

/* ---- strings ---- */
void *sable_substr(Obj *s, int64_t start, int64_t n) {
    if (start < 0 || n < 0 || (uint64_t)start > s->n || (uint64_t)n > s->n - (uint64_t)start)
        die(101, "substr out of range");
    return new_str(sdata(s) + start, (uint64_t)n);
}
int64_t sable_index_of(Obj *s, Obj *sub) {
    if (sub->n == 0) return 0;
    if (sub->n > s->n) return -1;
    for (uint64_t i = 0; i + sub->n <= s->n; i++)
        if (memcmp(sdata(s) + i, sdata(sub), sub->n) == 0) return (int64_t)i;
    return -1;
}
int64_t sable_starts_with(Obj *s, Obj *p) { return p->n <= s->n && memcmp(sdata(s), sdata(p), p->n) == 0; }
int64_t sable_char_at(Obj *s, int64_t i) {
    if (i < 0 || (uint64_t)i >= s->n) oob(i, s->n);
    return (unsigned char)sdata(s)[i];
}
int64_t sable_is_int(Obj *s) {
    uint64_t i = 0;
    if (s->n && (sdata(s)[0] == '-')) i = 1;
    if (i == s->n || s->n - i > 18) return 0;
    for (; i < s->n; i++) if (sdata(s)[i] < '0' || sdata(s)[i] > '9') return 0;
    return 1;
}
int64_t sable_parse_int(Obj *s) { /* 0 when not a valid int (<=18 digits); check is_int first */
    if (!sable_is_int(s)) return 0;
    int64_t v = 0; uint64_t i = sdata(s)[0] == '-';
    for (; i < s->n; i++) v = v * 10 + (sdata(s)[i] - '0');
    return sdata(s)[0] == '-' ? -v : v;
}

/* ---- OS access (blocking, single-threaded) ---- */
void *sable_read_file(Obj *path) {
    char *p = strndup(sdata(path), path->n);
    FILE *f = p ? fopen(p, "rb") : 0;
    free(p);
    if (!f) return new_str("", 0);
    char *buf = 0; size_t cap = 0, len = 0, r;
    do {
        if (len + 4096 > cap) { cap = cap ? cap * 2 : 8192; buf = realloc(buf, cap); if (!buf) die(102, "out of memory"); }
        r = fread(buf + len, 1, 4096, f); len += r;
    } while (r > 0 && len < (64u << 20));
    fclose(f);
    Obj *o = new_str(buf, len);
    free(buf);
    return o;
}
void *sable_env(Obj *name) {
    char *n = strndup(sdata(name), name->n);
    const char *v = n ? getenv(n) : 0;
    free(n);
    return new_str(v ? v : "", v ? strlen(v) : 0);
}
int64_t sable_tcp_listen(int64_t port) {
    signal(SIGPIPE, SIG_IGN);
    int fd = socket(AF_INET, SOCK_STREAM, 0);
    if (fd < 0) return -1;
    int one = 1;
    setsockopt(fd, SOL_SOCKET, SO_REUSEADDR, &one, sizeof one);
    struct sockaddr_in a = {0};
    a.sin_family = AF_INET; a.sin_addr.s_addr = htonl(INADDR_ANY); a.sin_port = htons((uint16_t)port);
    if (bind(fd, (struct sockaddr *)&a, sizeof a) < 0 || listen(fd, 128) < 0) { close(fd); return -1; }
    return fd;
}
int64_t sable_tcp_accept(int64_t fd) {
    int c;
    do { c = accept((int)fd, 0, 0); } while (c < 0 && errno == EINTR);
    return c;
}
void *sable_tcp_read(int64_t fd) { /* one read of up to 64 KiB; "" on EOF/error */
    static char buf[65536];
    ssize_t n;
    do { n = read((int)fd, buf, sizeof buf); } while (n < 0 && errno == EINTR);
    return new_str(buf, n > 0 ? (uint64_t)n : 0);
}
void sable_tcp_write(int64_t fd, Obj *s) {
    uint64_t off = 0;
    while (off < s->n) {
        ssize_t w = write((int)fd, sdata(s) + off, s->n - off);
        if (w < 0) { if (errno == EINTR) continue; return; }
        off += (uint64_t)w;
    }
}
void sable_tcp_close(int64_t fd) { close((int)fd); }

void *sable_chr(int64_t c) { char b = (char)(c & 0xff); return new_str(&b, 1); }
void *sable_to_lower(Obj *s) {
    Obj *o = alloc(K_STRING, s->n, s->n + 1, 0);
    for (uint64_t i = 0; i < s->n; i++) { char c = sdata(s)[i]; ((char *)o + HDR)[i] = (c >= 'A' && c <= 'Z') ? c + 32 : c; }
    return o;
}
void *sable_str_from_bool(int64_t v) { return v ? new_str("true", 4) : new_str("false", 5); }
void *sable_html_escape(Obj *s) { /* & < > " ' -> entities; the SSR/SSG defence against HTML injection */
    uint64_t n = 0;
    const char *p = sdata(s);
    for (uint64_t i = 0; i < s->n; i++)
        switch (p[i]) { case '&': n += 5; break; case '<': case '>': n += 4; break; case '"': n += 6; break; case '\'': n += 5; break; default: n++; }
    Obj *o = alloc(K_STRING, n, n + 1, 0);
    char *d = (char *)o + HDR;
    p = sdata(s);
    for (uint64_t i = 0; i < s->n; i++)
        switch (p[i]) {
        case '&': memcpy(d, "&amp;", 5); d += 5; break;
        case '<': memcpy(d, "&lt;", 4); d += 4; break;
        case '>': memcpy(d, "&gt;", 4); d += 4; break;
        case '"': memcpy(d, "&quot;", 6); d += 6; break;
        case '\'': memcpy(d, "&#39;", 5); d += 5; break;
        default: *d++ = p[i];
        }
    return o;
}
static void *io_fail(const char *what, Obj *path) { /* builds "what: path"; no GC between creation and use */
    inhibit++;
    uint64_t n = strlen(what) + 2 + path->n;
    Obj *m = alloc(K_STRING, n, n + 1, 0);
    char *d = (char *)m + HDR;
    memcpy(d, what, strlen(what)); memcpy(d + strlen(what), ": ", 2); memcpy(d + strlen(what) + 2, sdata(path), path->n);
    inhibit--;
    return sable_fail_code(errno, m);
}
void *sable_write_file(Obj *path, Obj *content) {
    char *p = strndup(sdata(path), path->n);
    FILE *f = p ? fopen(p, "wb") : 0;
    free(p);
    if (!f) return io_fail("cannot write", path);
    size_t w = fwrite(sdata(content), 1, content->n, f);
    if (fclose(f) != 0 || w != content->n) return io_fail("write failed", path);
    return sable_result_alloc(4);
}
void *sable_mkdir_p(Obj *path) {
    char *p = strndup(sdata(path), path->n);
    if (!p) die(102, "out of memory");
    for (char *q = p + 1; *q; q++)
        if (*q == '/') { *q = 0; mkdir(p, 0755); *q = '/'; }
    int r = mkdir(p, 0755);
    int bad = r != 0 && errno != EEXIST;
    free(p);
    return bad ? io_fail("cannot create directory", path) : sable_result_alloc(4);
}
/* Pre-fork scaling: returns 0 in the parent and 1..n-1 in children. Call after tcp_listen so all
   workers share the listening socket; the kernel balances accept() across them. */
int64_t sable_fork_workers(int64_t n) {
    if (n < 1) n = 1;
    if (n > 256) n = 256;
    fflush(stdout);
    signal(SIGCHLD, SIG_IGN);
    for (int64_t i = 1; i < n; i++) {
        pid_t pid = fork();
        if (pid < 0) break;
        if (pid == 0) { prctl(PR_SET_PDEATHSIG, SIGKILL); return i; }
    }
    return 0;
}
int64_t sable_cpu_count(void) { long c = sysconf(_SC_NPROCESSORS_ONLN); return c > 0 ? c : 1; }
void sable_tcp_timeout(int64_t fd, int64_t ms) { /* read/write timeout: stops slow clients pinning a worker */
    struct timeval tv = { (time_t)(ms / 1000), (suseconds_t)((ms % 1000) * 1000) };
    setsockopt((int)fd, SOL_SOCKET, SO_RCVTIMEO, &tv, sizeof tv);
    setsockopt((int)fd, SOL_SOCKET, SO_SNDTIMEO, &tv, sizeof tv);
}

void sable_print_int(int64_t v) { printf("%" PRId64, v); }
void sable_println_int(int64_t v) { printf("%" PRId64 "\n", v); }
void sable_print_bool(int64_t v) { fputs(v ? "true" : "false", stdout); }
void sable_println_bool(int64_t v) { puts(v ? "true" : "false"); }
void sable_print_str(Obj *s) { fwrite(sdata(s), 1, s->n, stdout); }
void sable_println_str(Obj *s) { fwrite(sdata(s), 1, s->n, stdout); putchar('\n'); }

int64_t sable_heap_objects(void) { return (int64_t)live_objs; }
int64_t sable_heap_bytes(void) { return (int64_t)live_bytes; }
int64_t sable_gc_cycles(void) { return (int64_t)cycles; }

int main(void) {
    const char *e;
    if ((e = getenv("SABLE_GC_STRESS")) && *e == '1') stress = 1;
    if ((e = getenv("SABLE_GC_STATS")) && *e == '1') stats = 1;
    if ((e = getenv("SABLE_GC_THRESHOLD"))) { long v = atol(e); if (v > 0) threshold = (uint64_t)v; }
    void *mr = sable_fn_main();
    fflush(stdout);
    if (sable_main_fallible && mr && F(mr)[0] == 0) {
        Obj *e = (Obj *)F(mr)[2];
        Obj *m = (Obj *)F(e)[0], *t = (Obj *)F(e)[1];
        fprintf(stderr, "error: %.*s", (int)m->n, (char *)m + HDR);
        if (F(e)[2]) fprintf(stderr, " (code %" PRId64 ")", F(e)[2]);
        fprintf(stderr, "%.*s\n", (int)t->n, (char *)t + HDR);
        return 1;
    }
    if (stats)
        fprintf(stderr, "[sable gc] cycles=%" PRIu64 " live_objs=%" PRIu64 " live_bytes=%" PRIu64
                        " total_alloc=%" PRIu64 " freed_objs=%" PRIu64 "\n",
                cycles, live_objs, live_bytes, total_alloc, freed_objs);
    return 0;
}
