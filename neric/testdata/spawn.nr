extern fn printf(fmt: str, ...)

fn worker(value: int) {
    printf("worker %d\n", value)
}

pub fn main() -> int {
    spawn worker(7)
    spawn worker(7)
    return 0
}
