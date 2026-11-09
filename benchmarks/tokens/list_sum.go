//go:build ignore

package main

type Node struct {
	Value int
	Next  *Node
}

func sum(head *Node) int {
	total := 0
	for cur := head; cur != nil; cur = cur.Next {
		total += cur.Value
	}
	return total
}
