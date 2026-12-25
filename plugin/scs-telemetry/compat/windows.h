// Just enough of <windows.h> to compile the TruckSim GPS plugin as a native Linux .so.
#ifndef TSGPS_COMPAT_WINDOWS_H
#define TSGPS_COMPAT_WINDOWS_H
#include <stdarg.h>
#include <stdint.h>
#include <stdio.h>
#include <string.h>
#include <time.h>

typedef unsigned long long ULONGLONG;
#define _TRUNCATE ((size_t)-1)
#define vsnprintf_s(buffer, size, truncate, format, args) vsnprintf(buffer, size, format, args)

static inline ULONGLONG GetTickCount64() {
  struct timespec t;
  clock_gettime(CLOCK_MONOTONIC, &t);
  return (ULONGLONG)t.tv_sec * 1000 + t.tv_nsec / 1000000;
}
static inline void* GetModuleHandle(const char*) { return nullptr; }
#define MemoryBarrier() __sync_synchronize()
static inline int InterlockedIncrement(volatile int* value) { return __sync_add_and_fetch(value, 1); }
#endif
