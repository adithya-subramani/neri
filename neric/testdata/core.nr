extern fn printf(fmt: str, ...) -> int

struct Point {
    x: int,
    y: int
}

struct Rect {
    top_left: Point,
    bottom_right: Point
}

fn identity(p: Point) -> Point {
    return p
}

fn announce() {
    printf("void\n")
}

fn announce_again() {
    return announce()
}

pub fn main() -> int {
    i := 1
    if true {
        sibling := 50
        i += 0
    } else {
        sibling := 60
        i += sibling - 60
    }

    if false and (1 / 0 > 0) {
        i = 99
    }
    if true or (1 / 0 > 0) {
        i *= 3
    }

    for i < 4 {
        i += 1
    }
    i -= 1

    point := Point{x: i, y: 4}
    point.x = 7
    result := identity(point)
    printf("%d %d %d\n", result.x, result.y, i)
    rect := Rect{top_left: Point{x: 1, y: 2}, bottom_right: Point{x: 3, y: 4}}
    rect.top_left = result
    rect.top_left.x = result.y
    printf("%d\n", rect.top_left.x)
    announce_again()
    return 0
}
