#include "BrokenPipeDiagnostics.h"

#include <dispatch/dispatch.h>
#include <dlfcn.h>
#include <errno.h>
#include <os/log.h>
#include <signal.h>
#include <stdatomic.h>
#include <stdint.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/ucontext.h>
#include <time.h>
#include <unistd.h>

struct SignalSample {
    struct timespec time;
    uintptr_t pc;
    uintptr_t returnAddress;
    int code;
};

_Static_assert(ATOMIC_INT_LOCK_FREE == 2, "The signal handler requires a lock-free descriptor");
static atomic_int sampleSocket = -1;

static void captureBrokenPipe(int signalNumber, siginfo_t *info, void *context) {
    int savedErrno = errno;
    struct SignalSample sample = {0};
    const ucontext_t *state = context;
    (void)signalNumber;
    (void)clock_gettime(CLOCK_REALTIME, &sample.time);
    sample.code = info->si_code;
#if defined(__arm64__)
    sample.pc = __darwin_arm_thread_state64_get_pc(state->uc_mcontext->__ss);
    uintptr_t lr = __darwin_arm_thread_state64_get_lr(state->uc_mcontext->__ss);
    sample.returnAddress = lr >= 4 ? lr - 4 : 0;
#elif defined(__x86_64__)
    sample.pc = state->uc_mcontext->__ss.__rip;
#endif
    // Keep this path nonblocking and preserve the interrupted thread's errno.
    int fd = atomic_load_explicit(&sampleSocket, memory_order_relaxed);
    (void)send(fd, &sample, sizeof(sample), MSG_DONTWAIT);
    errno = savedErrno;
}

struct CodeLocation {
    const char *image;
    const char *symbol;
    uintptr_t offset;
};

static struct CodeLocation codeLocation(uintptr_t address) {
    Dl_info info;
    if (!address || !dladdr((const void *)address, &info)) {
        return (struct CodeLocation){"unknown", "unknown", 0};
    }
    const char *slash = strrchr(info.dli_fname, '/');
    return (struct CodeLocation){
        slash ? slash + 1 : info.dli_fname,
        info.dli_sname ? info.dli_sname : "unknown",
        address - (uintptr_t)info.dli_fbase,
    };
}

static void logSamples(int receiver, os_log_t log, const char *build) {
    static struct SignalSample last;
    struct SignalSample sample;
    while (recv(receiver, &sample, sizeof(sample), MSG_DONTWAIT) == sizeof(sample)) {
        if (last.time.tv_sec == sample.time.tv_sec && last.code == sample.code
            && last.pc == sample.pc && last.returnAddress == sample.returnAddress) {
            continue;
        }
        last = sample;
        struct CodeLocation pc = codeLocation(sample.pc);
        struct CodeLocation caller = codeLocation(sample.returnAddress);
        os_log_error(log,
            "SIGPIPE build=%{public}s eventTime=%lld.%09ld code=%d "
            "pc=%{public}s+0x%llx pcSymbol=%{public}s caller=%{public}s+0x%llx callerSymbol=%{public}s",
            build, (long long)sample.time.tv_sec, sample.time.tv_nsec, sample.code,
            pc.image, (unsigned long long)pc.offset, pc.symbol,
            caller.image, (unsigned long long)caller.offset, caller.symbol);
    }
}

void ZWAIInstallBrokenPipeDiagnostics(const char *build) {
    static dispatch_once_t once;
    static char appBuild[32];
    dispatch_once(&once, ^{
        // If diagnostics cannot start, preserve the nonfatal EPIPE policy.
        (void)signal(SIGPIPE, SIG_IGN);
        strlcpy(appBuild, build, sizeof(appBuild));
        os_log_t log = os_log_create("com.lubyruffy.zwai", "BrokenPipe");
        int fds[2];
        if (socketpair(AF_UNIX, SOCK_DGRAM, 0, fds) != 0) {
            os_log_error(log, "SIGPIPE diagnostics unavailable: socketpair errno=%d", errno);
            return;
        }

        int suppressSignal = 1;
        if (setsockopt(fds[1], SOL_SOCKET, SO_NOSIGPIPE, &suppressSignal, sizeof(suppressSignal)) != 0) {
            int error = errno;
            close(fds[0]);
            close(fds[1]);
            os_log_error(log, "SIGPIPE diagnostics unavailable: setsockopt errno=%d", error);
            return;
        }

        int receiver = fds[0];
        dispatch_source_t source = dispatch_source_create(DISPATCH_SOURCE_TYPE_READ, (uintptr_t)receiver, 0,
            dispatch_get_global_queue(QOS_CLASS_UTILITY, 0));
        if (!source) {
            close(receiver);
            close(fds[1]);
            os_log_error(log, "SIGPIPE diagnostics unavailable: dispatch source");
            return;
        }
        dispatch_source_set_event_handler(source, ^{ logSamples(receiver, log, appBuild); });

        struct sigaction action = {.sa_sigaction = captureBrokenPipe, .sa_flags = SA_SIGINFO | SA_RESTART};
        sigemptyset(&action.sa_mask);
        atomic_store_explicit(&sampleSocket, fds[1], memory_order_relaxed);
        if (sigaction(SIGPIPE, &action, NULL) != 0) {
            int error = errno;
            dispatch_source_cancel(source);
            dispatch_activate(source);
            dispatch_release(source);
            close(receiver);
            close(fds[1]);
            os_log_error(log, "SIGPIPE diagnostics unavailable: sigaction errno=%d", error);
            return;
        }
        // Both endpoints and the source belong to the app process lifetime.
        dispatch_activate(source);
    });
}
