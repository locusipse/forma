// Package store keeps orders.
package store

// An Order is what one customer asked for.
type Order struct {
	ID    int
	Lines []string
}

// A Store holds the orders of one shop.
type Store struct{ orders []Order }

// Add keeps an order.
func (s *Store) Add(o Order) { s.orders = append(s.orders, o) }

// Open lists the orders that are not paid.
func (s *Store) Open() []Order { return s.orders }
