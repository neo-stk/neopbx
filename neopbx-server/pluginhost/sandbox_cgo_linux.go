//go:build linux && (amd64 || arm64) && cgo

package pluginhost

/*
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <stdint.h>
#include <stdio.h>
#include <string.h>
#include <sys/prctl.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <sys/un.h>
#include <unistd.h>

#ifndef PR_CAP_AMBIENT
#define PR_CAP_AMBIENT 47
#endif
#ifndef PR_CAP_AMBIENT_CLEAR_ALL
#define PR_CAP_AMBIENT_CLEAR_ALL 4
#endif
#ifndef PR_CAPBSET_DROP
#define PR_CAPBSET_DROP 24
#endif
#ifndef PR_SET_NO_NEW_PRIVS
#define PR_SET_NO_NEW_PRIVS 38
#endif
#ifndef SYS_landlock_create_ruleset
#define SYS_landlock_create_ruleset 444
#endif
#ifndef SYS_landlock_restrict_self
#define SYS_landlock_restrict_self 446
#endif

struct np_cap_header {
	uint32_t version;
	int pid;
};

struct np_cap_data {
	uint32_t effective;
	uint32_t permitted;
	uint32_t inheritable;
};

struct np_landlock_attr {
	uint64_t handled_access_fs;
	uint64_t handled_access_net;
};

static int neopbx_cgo_ran = 0;
static int neopbx_cgo_caps_dropped = 0;
static int neopbx_cgo_no_new_privs = 0;
static int neopbx_cgo_landlock_abi = -1; // -1 = not run, 0 = unavailable, >=1 = abi
static int neopbx_cgo_sock_fd = -1;
static char neopbx_cgo_sock_err[256];
static char neopbx_cgo_sandbox_err[256];

static void set_err(char *dst, size_t n, const char *prefix, int errnum) {
	snprintf(dst, n, "%s: %s", prefix, strerror(errnum));
}

// Runs on the single initial OS thread before Go spawns any worker threads so
// zero capabilities, PR_SET_NO_NEW_PRIVS, and the deny-all Landlock domain are
// inherited by every thread in cgo-linked builds (such as go test -race).
__attribute__((constructor))
static void neopbx_helper_early_sandbox(void) {
	int fd = open("/proc/self/cmdline", O_RDONLY | O_CLOEXEC);
	if (fd < 0) {
		return;
	}
	char buf[4096];
	ssize_t n = read(fd, buf, sizeof(buf) - 1);
	close(fd);
	if (n <= 0) {
		return;
	}
	buf[n] = '\0';

	// Parse NUL-separated argv from /proc/self/cmdline.
	char *p = buf;
	char *end = buf + n;
	// Skip argv[0].
	while (p < end && *p != '\0') p++;
	if (p >= end) {
		return;
	}
	p++;
	if (p >= end || strcmp(p, "plugin-helper-exec") != 0) {
		return;
	}

	const char *sock_path = NULL;
	int fail_sandbox = 0;
	while (p < end) {
		char *arg = p;
		while (p < end && *p != '\0') p++;
		p++;
		if (strcmp(arg, "--test-fail-sandbox") == 0) {
			fail_sandbox = 1;
		} else if (strcmp(arg, "--socket") == 0 && p < end) {
			sock_path = p;
			while (p < end && *p != '\0') p++;
			p++;
		} else if (strncmp(arg, "--socket=", 9) == 0) {
			sock_path = arg + 9;
		}
	}
	if (fail_sandbox) {
		return;
	}

	neopbx_cgo_ran = 1;

	// Best-effort oom_score_adj before Landlock blocks /proc opens.
	int oom = open("/proc/self/oom_score_adj", O_WRONLY | O_CLOEXEC);
	if (oom >= 0) {
		if (write(oom, "1000\n", 5) < 0) {
			// ignore best-effort write error
		}
		close(oom);
	}

	// Pre-bind the private IPC Unix socket before Landlock blocks filesystem access.
	if (sock_path != NULL && sock_path[0] != '\0') {
		struct sockaddr_un addr;
		memset(&addr, 0, sizeof(addr));
		addr.sun_family = AF_UNIX;
		size_t slen = strlen(sock_path);
		if (slen >= sizeof(addr.sun_path)) {
			snprintf(neopbx_cgo_sock_err, sizeof(neopbx_cgo_sock_err), "socket path too long");
		} else {
			memcpy(addr.sun_path, sock_path, slen);
			unlink(sock_path);
			int sfd = socket(AF_UNIX, SOCK_STREAM | SOCK_NONBLOCK | SOCK_CLOEXEC, 0);
			if (sfd < 0) {
				set_err(neopbx_cgo_sock_err, sizeof(neopbx_cgo_sock_err), "socket", errno);
			} else if (bind(sfd, (struct sockaddr *)&addr, sizeof(addr)) != 0) {
				set_err(neopbx_cgo_sock_err, sizeof(neopbx_cgo_sock_err), "bind", errno);
				close(sfd);
			} else {
				(void)chmod(sock_path, 0600);
				if (listen(sfd, 128) != 0) {
					set_err(neopbx_cgo_sock_err, sizeof(neopbx_cgo_sock_err), "listen", errno);
					close(sfd);
				} else {
					neopbx_cgo_sock_fd = sfd;
				}
			}
		}
	}

	// 1. Drop all capabilities on the initial thread before any other thread exists.
	(void)prctl(PR_CAP_AMBIENT, PR_CAP_AMBIENT_CLEAR_ALL, 0, 0, 0);
	for (unsigned long cap = 0; cap <= 63; cap++) {
		if (prctl(PR_CAPBSET_DROP, cap, 0, 0, 0) != 0) {
			if (errno == EINVAL || errno == EPERM) {
				break;
			}
		}
	}
	struct np_cap_header hdr;
	hdr.version = 0x20080522; // _LINUX_CAPABILITY_VERSION_3
	hdr.pid = 0;
	struct np_cap_data data[2];
	memset(data, 0, sizeof(data));
	if (syscall(SYS_capset, &hdr, data) != 0) {
		set_err(neopbx_cgo_sandbox_err, sizeof(neopbx_cgo_sandbox_err), "drop capabilities", errno);
		return;
	}
	neopbx_cgo_caps_dropped = 1;

	// 2. Enable PR_SET_NO_NEW_PRIVS on the initial thread.
	if (prctl(PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0) != 0) {
		set_err(neopbx_cgo_sandbox_err, sizeof(neopbx_cgo_sandbox_err), "set no_new_privs", errno);
		return;
	}
	neopbx_cgo_no_new_privs = 1;

	// 3. Apply deny-all Landlock ruleset on the initial thread when supported.
	long abi = syscall(SYS_landlock_create_ruleset, NULL, 0, 1);
	if (abi < 0) {
		if (errno == ENOSYS || errno == EOPNOTSUPP) {
			neopbx_cgo_landlock_abi = 0;
			return;
		}
		set_err(neopbx_cgo_sandbox_err, sizeof(neopbx_cgo_sandbox_err), "landlock probe abi", errno);
		return;
	}
	if (abi < 1) {
		neopbx_cgo_landlock_abi = 0;
		return;
	}

	uint64_t fs_mask = (1ULL << 13) - 1;
	if (abi >= 2) fs_mask |= (1ULL << 13);
	if (abi >= 3) fs_mask |= (1ULL << 14);
	if (abi >= 5) fs_mask |= (1ULL << 15);
	uint64_t net_mask = 0;
	size_t attr_size = 8;
	if (abi >= 4) {
		net_mask = (1ULL << 0) | (1ULL << 1);
		attr_size = 16;
	}
	struct np_landlock_attr attr;
	attr.handled_access_fs = fs_mask;
	attr.handled_access_net = net_mask;
	long rfd = syscall(SYS_landlock_create_ruleset, &attr, attr_size, 0);
	if (rfd < 0) {
		set_err(neopbx_cgo_sandbox_err, sizeof(neopbx_cgo_sandbox_err), "landlock create ruleset", errno);
		return;
	}
	if (syscall(SYS_landlock_restrict_self, rfd, 0) != 0) {
		int e = errno;
		close((int)rfd);
		set_err(neopbx_cgo_sandbox_err, sizeof(neopbx_cgo_sandbox_err), "landlock restrict self", e);
		return;
	}
	close((int)rfd);
	neopbx_cgo_landlock_abi = (int)abi;
}

static int neopbx_take_prebound_sock(void) {
	int fd = neopbx_cgo_sock_fd;
	neopbx_cgo_sock_fd = -1;
	return fd;
}
static int neopbx_get_cgo_ran(void) { return neopbx_cgo_ran; }
static int neopbx_get_cgo_caps_dropped(void) { return neopbx_cgo_caps_dropped; }
static int neopbx_get_cgo_no_new_privs(void) { return neopbx_cgo_no_new_privs; }
static int neopbx_get_cgo_landlock_abi(void) { return neopbx_cgo_landlock_abi; }
static const char *neopbx_get_cgo_sock_err(void) { return neopbx_cgo_sock_err; }
static const char *neopbx_get_cgo_sandbox_err(void) { return neopbx_cgo_sandbox_err; }
*/
import "C"

import (
	"errors"
	"fmt"
	"net"
	"os"
)

func init() {
	preboundHelperListener = cgoPreboundHelperListener
	installPerThreadSandbox = cgoInstallPerThreadSandbox
}

func cgoPreboundHelperListener() (*net.UnixListener, error) {
	if msg := C.GoString(C.neopbx_get_cgo_sock_err()); msg != "" {
		return nil, errors.New(msg)
	}
	fd := int(C.neopbx_take_prebound_sock())
	if fd < 0 {
		return nil, nil
	}
	f := os.NewFile(uintptr(fd), "plugin-helper-socket")
	if f == nil {
		return nil, errors.New("invalid prebound socket fd")
	}
	ln, err := net.FileListener(f)
	_ = f.Close()
	if err != nil {
		return nil, err
	}
	ul, ok := ln.(*net.UnixListener)
	if !ok {
		_ = ln.Close()
		return nil, errors.New("prebound listener is not a UnixListener")
	}
	return ul, nil
}

func cgoInstallPerThreadSandbox() (capsDropped, noNewPrivs bool, landlock string, err error) {
	if C.neopbx_get_cgo_ran() == 0 {
		return false, false, "", errors.New("early helper sandbox initializer did not run")
	}
	if msg := C.GoString(C.neopbx_get_cgo_sandbox_err()); msg != "" {
		return C.neopbx_get_cgo_caps_dropped() != 0, C.neopbx_get_cgo_no_new_privs() != 0, "", errors.New(msg)
	}
	if C.neopbx_get_cgo_caps_dropped() == 0 || C.neopbx_get_cgo_no_new_privs() == 0 {
		return false, false, "", errors.New("early helper sandbox did not complete")
	}
	abi := int(C.neopbx_get_cgo_landlock_abi())
	switch {
	case abi == 0:
		landlock = "unavailable"
	case abi >= 1:
		landlock = fmt.Sprintf("abi-v%d", abi)
	default:
		return true, true, "", errors.New("landlock did not initialize")
	}
	return true, true, landlock, nil
}
