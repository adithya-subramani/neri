extern fn printf(fmt: str, ...) -> int

fn value() -> int {
    for {
        return 0xFF + 0b1
    }
}

pub fn main() -> int {
    enabled := not false
    if enabled {
        printf("%d\n", value())
    }
    return 0
}
