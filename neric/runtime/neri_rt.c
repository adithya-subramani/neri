#include <stddef.h>
#include <stdlib.h>

void *neri_alloc(size_t size) {
    void *ptr = calloc(1, size);
    if (ptr == NULL) {
        abort();
    }
    return ptr;
}

void neri_retain(void *ptr) {
    (void)ptr;
}

void neri_release(void *ptr) {
    (void)ptr;
}

void neri_spawn(void (*fn)(void *), void *arg) {
    fn(arg);
}
