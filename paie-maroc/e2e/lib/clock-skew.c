// Test-only clock offset for e2e postes (spec 36): DYLD_INSERT_LIBRARIES=<dylib>
// E2E_CLOCK_OFFSET_S=<seconds> shifts CLOCK_REALTIME / gettimeofday of the
// process (Go's time.Now on darwin goes through libSystem). Built at run time
// into the run dir with clang; never shipped.
#include <stdlib.h>
#include <time.h>
#include <sys/time.h>
static long off(void){ const char*s=getenv("E2E_CLOCK_OFFSET_S"); return s?atol(s):0; }
static int my_clock_gettime(clockid_t id, struct timespec *tp){ int r=clock_gettime(id,tp); if(!r && id==CLOCK_REALTIME) tp->tv_sec+=off(); return r; }
static int my_gettimeofday(struct timeval *tv, void *tz){ int r=gettimeofday(tv,tz); if(!r && tv) tv->tv_sec+=off(); return r; }
__attribute__((used)) static struct { const void* n; const void* o; } interposers[] __attribute__((section("__DATA,__interpose"))) = {
 { (const void*)my_clock_gettime, (const void*)clock_gettime },
 { (const void*)my_gettimeofday, (const void*)gettimeofday },
};
