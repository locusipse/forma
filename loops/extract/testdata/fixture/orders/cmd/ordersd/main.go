// Command ordersd serves the orders.
package main

import (
	"fmt"

	"example.test/orders/store"
)

func main() {
	s := &store.Store{}
	fmt.Println(len(s.Open()))
}
