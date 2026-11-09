struct Node {
    value: i64,
    next: Option<Box<Node>>,
}

fn sum(head: &Option<Box<Node>>) -> i64 {
    let mut total = 0;
    let mut cur = head;
    while let Some(n) = cur {
        total += n.value;
        cur = &n.next;
    }
    total
}
