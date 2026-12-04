extern fn printf(fmt: str, ...) -> int

enum Result {
    Ok(int),
    Err(str)
}

struct Vec2 {
    x: int,
    y: int
}

enum Shape {
    Empty,
    Point(Vec2)
}

fn divide(numerator: int, denominator: int) -> Result {
    if denominator == 0 {
        return Err("division by zero")
    }
    return Ok(numerator / denominator)
}

fn point_x(shape: Shape) -> int {
    if shape is Point(point) {
        return point.x
    }
    return 0
}

pub fn main() -> int {
    success := divide(10, 2)
    if success is Ok(value) {
        printf("got %d\n", value)
    } else if success is Err(message) {
        printf("error: %s\n", message)
    }

    failure := divide(10, 0)
    if failure is Ok(value) {
        printf("got %d\n", value)
    } else if failure is Err(message) {
        printf("error: %s\n", message)
    }

    point := Vec2{x: 6, y: 8}
    shape := Point(point)
    shape = shape
    printf("point %d\n", point_x(shape))
    shape = Empty()
    printf("still %d\n", point.x)
    return 0
}
