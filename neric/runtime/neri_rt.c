#define _XOPEN_SOURCE 700

#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <pthread.h>
#include <stdatomic.h>
#include <stdint.h>
#include <ucontext.h>
#include <unistd.h>

#define NERI_WORKER_LIMIT 4
#define NERI_FIBER_STACK_SIZE (1024 * 1024)

typedef struct {
    _Atomic int rc;
    int _pad; // keeps payload 8-byte aligned
} NeriHeader;

typedef struct NeriFiber {
    ucontext_t context;
    void (*function)(void *);
    void *argument;
    void *stack;
    struct NeriFiber *next;
} NeriFiber;

static pthread_once_t neri_scheduler_once = PTHREAD_ONCE_INIT;
static pthread_mutex_t neri_scheduler_mutex = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t neri_scheduler_cond = PTHREAD_COND_INITIALIZER;
static pthread_t neri_workers[NERI_WORKER_LIMIT];
static int neri_worker_count;
static int neri_scheduler_stopping;
static size_t neri_outstanding_fibers;
static NeriFiber *neri_queue_head;
static NeriFiber *neri_queue_tail;

static void neri_wait_all(void);

void* neri_alloc(size_t size) {
    NeriHeader* hdr = (NeriHeader*)malloc(sizeof(NeriHeader) + size);
    atomic_init(&hdr->rc, 1);
    void* payload = (void*)(hdr + 1);
    memset(payload, 0, size);
    printf("[rt] alloc %zu bytes -> %p (rc=1)\n", size, payload);
    return payload;
}

void neri_retain(void* ptr) {
    if (!ptr) return;
    NeriHeader* hdr = ((NeriHeader*)ptr) - 1;
    int rc = atomic_fetch_add_explicit(&hdr->rc, 1, memory_order_relaxed) + 1;
    printf("[rt] retain %p (rc=%d)\n", ptr, rc);
}

void neri_release(void* ptr) {
    if (!ptr) return;
    NeriHeader* hdr = ((NeriHeader*)ptr) - 1;
    int previous = atomic_fetch_sub_explicit(&hdr->rc, 1, memory_order_acq_rel);
    int rc = previous - 1;
    printf("[rt] release %p (rc=%d)\n", ptr, rc);
    if (previous <= 1) {
        printf("[rt] free %p\n", ptr);
        free(hdr);
    }
}

void* neri_make_unique(void* ptr, size_t size) {
    if (!ptr) return NULL;
    NeriHeader* hdr = ((NeriHeader*)ptr) - 1;
    if (atomic_load_explicit(&hdr->rc, memory_order_acquire) == 1) return ptr;

    void* copy = neri_alloc(size);
    memcpy(copy, ptr, size);
    neri_release(ptr);
    return copy;
}

static void neri_fiber_entry(uintptr_t fiber_pointer) {
    NeriFiber *fiber = (NeriFiber *)fiber_pointer;
    fiber->function(fiber->argument);
}

static void *neri_worker_main(void *unused) {
    (void)unused;
    ucontext_t scheduler_context;

    for (;;) {
        pthread_mutex_lock(&neri_scheduler_mutex);
        while (neri_queue_head == NULL && !neri_scheduler_stopping) {
            pthread_cond_wait(&neri_scheduler_cond, &neri_scheduler_mutex);
        }
        if (neri_queue_head == NULL && neri_scheduler_stopping) {
            pthread_mutex_unlock(&neri_scheduler_mutex);
            return NULL;
        }

        NeriFiber *fiber = neri_queue_head;
        neri_queue_head = fiber->next;
        if (neri_queue_head == NULL) neri_queue_tail = NULL;
        pthread_mutex_unlock(&neri_scheduler_mutex);

        int context_ready = getcontext(&fiber->context) == 0;
        if (context_ready) {
            fiber->context.uc_stack.ss_sp = fiber->stack;
            fiber->context.uc_stack.ss_size = NERI_FIBER_STACK_SIZE;
            fiber->context.uc_stack.ss_flags = 0;
            fiber->context.uc_link = &scheduler_context;
            makecontext(&fiber->context, (void (*)(void))neri_fiber_entry, 1, (uintptr_t)fiber);
        }
        if (!context_ready || swapcontext(&scheduler_context, &fiber->context) == -1) {
            perror("neri: swapcontext");
            fiber->function(fiber->argument);
        }
        free(fiber->stack);
        free(fiber);

        pthread_mutex_lock(&neri_scheduler_mutex);
        neri_outstanding_fibers--;
        if (neri_outstanding_fibers == 0) {
            pthread_cond_broadcast(&neri_scheduler_cond);
        }
        pthread_mutex_unlock(&neri_scheduler_mutex);
    }
}

static void neri_start_scheduler(void) {
    long available = sysconf(_SC_NPROCESSORS_ONLN);
    int desired = available > 1 ? (int)available : 2;
    if (desired > NERI_WORKER_LIMIT) desired = NERI_WORKER_LIMIT;

    for (int i = 0; i < desired; i++) {
        if (pthread_create(&neri_workers[i], NULL, neri_worker_main, NULL) != 0) {
            break;
        }
        neri_worker_count++;
    }
    if (neri_worker_count > 0) {
        atexit(neri_wait_all);
    }
}

void neri_spawn(void (*function)(void *), void *argument) {
    if (!function) return;
    pthread_once(&neri_scheduler_once, neri_start_scheduler);
    if (neri_worker_count == 0) {
        function(argument);
        return;
    }

    NeriFiber *fiber = (NeriFiber *)calloc(1, sizeof(NeriFiber));
    if (!fiber) {
        function(argument);
        return;
    }
    fiber->stack = malloc(NERI_FIBER_STACK_SIZE);
    if (!fiber->stack) {
        free(fiber->stack);
        free(fiber);
        function(argument);
        return;
    }
    fiber->function = function;
    fiber->argument = argument;

    pthread_mutex_lock(&neri_scheduler_mutex);
    if (neri_queue_tail) {
        neri_queue_tail->next = fiber;
    } else {
        neri_queue_head = fiber;
    }
    neri_queue_tail = fiber;
    neri_outstanding_fibers++;
    pthread_cond_signal(&neri_scheduler_cond);
    pthread_mutex_unlock(&neri_scheduler_mutex);
}

static void neri_wait_all(void) {
    if (neri_worker_count == 0) return;

    pthread_mutex_lock(&neri_scheduler_mutex);
    while (neri_outstanding_fibers != 0) {
        pthread_cond_wait(&neri_scheduler_cond, &neri_scheduler_mutex);
    }
    neri_scheduler_stopping = 1;
    pthread_cond_broadcast(&neri_scheduler_cond);
    pthread_mutex_unlock(&neri_scheduler_mutex);

    for (int i = 0; i < neri_worker_count; i++) {
        pthread_join(neri_workers[i], NULL);
    }
    neri_worker_count = 0;
}