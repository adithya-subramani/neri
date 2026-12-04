extern fn printf(fmt: str, ...) -> int

pub fn main() -> int {
    res := fib(20)
    printf("fib(20) = %d\n", res)
    return 0
}

fn fib(n: int) -> int {
    if n <= 1 {
        return n
    }
    return fib(n - 1) + fib(n - 2)
}