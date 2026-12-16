// Package desk is the librarian's command line.
package desk

import "example.test/lending/src/lending/loans"

// Run lends the book named in args.
func Run(args []string) bool { return loans.Borrow(args[0]) }
