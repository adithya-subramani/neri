extern fn printf(fmt: str, ...) -> int

struct Vec2 {
    x: int,
    y: int
}

fn make_vec(x: int, y: int) -> Vec2 {
    return Vec2 { x: x, y: y }
}

fn step(v: Vec2, dx: int, dy: int) -> int {
    v.x += dx
    v.y = v.y + dy
    return v.x + v.y
}

pub fn main() -> int {
    v := make_vec(2, 3)
    i := 0
    zero := 0

    for i < 4 and not (v.x > 10) {
        if zero != 0 and (10 / zero) == 1 {
            return 99
        }
        sum := step(v, 2, 3)
        printf("iter=%d x=%d y=%d sum=%d\n", i, v.x, v.y, sum)
        i += 1
    }

    if i == 4 or zero == 1 {
        i := 77
        printf("shadowed i=%d\n", i)
    }

    printf("final i=%d\n", i)
    return 0
}