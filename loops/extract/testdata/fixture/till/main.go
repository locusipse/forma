// Command till takes payment for an order.
package main

import (
	"fmt"

	"example.test/orders/store"
)

func main() {
	s := &store.Store{}
	for _, o := range s.Open() {
		fmt.Println(o.ID, total(o.Lines))
	}
}

func total(lines []string) int { return len(lines) }
