package main

import "testing"

func TestTotal(t *testing.T) {
	if total([]string{"tea"}) != 1 {
		t.Fatal("one line is one")
	}
}
