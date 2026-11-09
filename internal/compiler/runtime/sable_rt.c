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

extern void sable_fn_main(void);

static void die(int code, const char *msg) {
    fflush(stdout);
    fprintf(stderr, "panic: %s\n", msg);
    exit(code);
}
void sable_panic_overflow(void) { die(101, "integer overflow"); }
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

static Obj *alloc(uint32_t kind, uint64_t n, uint64_t payload, uint64_t mask) {
    if (stress || since_gc >= threshold) sable_gc_collect();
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
    sable_fn_main();
    fflush(stdout);
    if (stats)
        fprintf(stderr, "[sable gc] cycles=%" PRIu64 " live_objs=%" PRIu64 " live_bytes=%" PRIu64
                        " total_alloc=%" PRIu64 " freed_objs=%" PRIu64 "\n",
                cycles, live_objs, live_bytes, total_alloc, freed_objs);
    return 0;
}
