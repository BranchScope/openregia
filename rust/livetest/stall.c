// A disk that stops answering: while the file /dev/shm/stall is there, whatever touches the folder of the data waits.
#define _GNU_SOURCE
#include <dlfcn.h>
#include <fcntl.h>
#include <stdarg.h>
#include <stdio.h>
#include <string.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <sys/types.h>
#include <sys/uio.h>
#include <unistd.h>

static void by_path(const char *p) {
	if (p && (p[0] != '/' || !strncmp(p, "/var/openregia", 14)))
		while (!syscall(SYS_faccessat, AT_FDCWD, "/dev/shm/stall", F_OK)) usleep(10000);
}
static void by_fd(int fd) {
	char a[40], b[64];
	snprintf(a, sizeof a, "/proc/self/fd/%d", fd);
	long n = syscall(SYS_readlinkat, AT_FDCWD, a, b, sizeof b - 1);
	if (n > 14) b[n] = 0, by_path(b[0] == '/' ? b : "/");
}
#define REAL(name) static __typeof__(name) *real; if (!real) real = dlsym(RTLD_NEXT, #name)
#define FD(type, name, args, pass) type name args { REAL(name); by_fd(fd); return real pass; }
#define PATH(type, name, args, pass) type name args { REAL(name); by_path(p); return real pass; }
FD(ssize_t, write, (int fd, const void *b, size_t n), (fd, b, n))
FD(ssize_t, pwrite64, (int fd, const void *b, size_t n, off64_t o), (fd, b, n, o))
FD(ssize_t, writev, (int fd, const struct iovec *v, int n), (fd, v, n))
FD(ssize_t, read, (int fd, void *b, size_t n), (fd, b, n))
FD(ssize_t, pread64, (int fd, void *b, size_t n, off64_t o), (fd, b, n, o))
FD(int, fsync, (int fd), (fd))
FD(int, fdatasync, (int fd), (fd))
FD(int, ftruncate64, (int fd, off64_t n), (fd, n))
PATH(int, unlink, (const char *p), (p))
PATH(int, rmdir, (const char *p), (p))
PATH(int, mkdir, (const char *p, mode_t m), (p, m))
PATH(int, rename, (const char *p, const char *q), (p, q))
int open64(const char *p, int f, ...) { REAL(open64); va_list l; va_start(l, f); mode_t m = va_arg(l, mode_t); va_end(l); by_path(p); return real(p, f, m); }
int open(const char *p, int f, ...) { REAL(open); va_list l; va_start(l, f); mode_t m = va_arg(l, mode_t); va_end(l); by_path(p); return real(p, f, m); }
int openat64(int d, const char *p, int f, ...) { REAL(openat64); va_list l; va_start(l, f); mode_t m = va_arg(l, mode_t); va_end(l); by_path(p[0] == '/' ? p : "/"); return real(d, p, f, m); }
