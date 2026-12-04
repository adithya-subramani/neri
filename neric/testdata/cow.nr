extern fn printf(fmt: str, ...) -> int

struct Vec2 {
    x: int,
    y: int
}

struct Entity {
    position: Vec2
}

fn increment_x(value: Vec2) -> Vec2 {
    value.x = value.x + 1
    return value
}

pub fn main() -> int {
    original := Vec2{x: 3, y: 7}
    alias := original
    alias.x = 11
    printf("%d %d %d %d\n", original.x, original.y, alias.x, alias.y)

    updated := increment_x(original)
    printf("%d %d %d %d\n", original.x, original.y, updated.x, updated.y)

    first := Entity{position: Vec2{x: 5, y: 9}}
    second := first
    second.position.x = 13
    printf("%d %d\n", first.position.x, second.position.x)
    return 0
}
