package fix

import "testing"

func TestAddOK(t *testing.T) {
	if Add(1, 2) != 3 {
		t.Fatal("bad")
	}
}

func TestAddBroken(t *testing.T) {
	t.Log("about to fail")
	if Add(2, 2) != 5 {
		t.Errorf("Add(2,2) = %d, want 5", Add(2, 2))
	}
}

func TestSkipped(t *testing.T) { t.Skip("nope") }
