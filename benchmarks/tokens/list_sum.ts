interface Node {
  value: number;
  next: Node | null;
}

function sum(head: Node | null): number {
  let total = 0;
  for (let cur = head; cur !== null; cur = cur.next) {
    total += cur.value;
  }
  return total;
}
