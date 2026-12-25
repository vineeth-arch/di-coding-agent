package qa

import "testing"

func TestTryLock(t *testing.T) {
	rel, ok := TryLock("lk")
	if !ok {
		t.Fatal("first lock should succeed")
	}
	if _, ok2 := TryLock("lk"); ok2 {
		t.Fatal("second lock should fail")
	}
	if r, ok3 := TryLock("other"); !ok3 {
		t.Fatal("other project should lock")
	} else {
		r()
	}
	rel()
	rel()
	r, ok := TryLock("lk")
	if !ok {
		t.Fatal("lock should be free after release")
	}
	r()
}

func TestDebugPrompt(t *testing.T) {
	p := DebugPrompt("  # QA evidence\nboom ")
	for _, want := range []string{"independent debugger", "run_qa", "3 attempts", "root cause", "# QA evidence\nboom\n"} {
		if !contains(p, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
