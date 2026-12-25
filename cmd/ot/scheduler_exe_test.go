package main

import "testing"

// A build replaced while the fence was gone is still seen: the ticker made after the reconnect takes the
// identity of the program the process started as for its first one.
func TestExeIdentityStaysThatOfTheStart(t *testing.T) {
	t.Parallel()
	now := "old"
	exe := &exeIdentity{read: func() (string, error) { return now, nil }}
	ask := exe.forTicker()
	if a, _ := ask(); a != "old" {
		t.Fatalf("first %q", a)
	}
	now = "new"
	ask = exe.forTicker()
	first, _ := ask()
	second, _ := ask()
	if first != "old" || second != "new" {
		t.Fatalf("after the reconnect: %q then %q, want old then new", first, second)
	}
}
