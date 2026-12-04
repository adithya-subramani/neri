extern fn printf(fmt: str, ...)

struct Vec2 {
    x: int,
    y: int
}

fn observe(value: Vec2) {
    printf("%d\n", value.x)
}

pub fn main() -> int {
    point := Vec2{x: 3, y: 7}
    spawn observe(point)
    point.x = 99
    return 0
}
