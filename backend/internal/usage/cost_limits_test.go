package usage

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestEvaluate(t *testing.T) {
	cases := []struct {
		limit, spent float64
		want         AlertState
	}{
		{0, 500, AlertNone},
		{100, 0, AlertOK},
		{100, 79.9, AlertOK},
		{100, 80, AlertWarn},
		{100, 99.99, AlertWarn},
		{100, 100, AlertExceeded},
		{100, 250, AlertExceeded},
	}
	for _, c := range cases {
		if got := Evaluate("daily", c.limit, c.spent).State; got != c.want {
			t.Errorf("limit %v spent %v: %s want %s", c.limit, c.spent, got, c.want)
		}
	}
}

func TestLimitsValidate(t *testing.T) {
	for _, l := range []Limits{{DailyINR: -1}, {MonthlyINR: -0.01}, {DailyINR: math.NaN()},
		{MonthlyINR: math.Inf(1)}, {DailyINR: MaxLimitINR + 1}} {
		if l.Validate() == nil {
			t.Errorf("%+v accepted", l)
		}
	}
	if err := (Limits{DailyINR: 0, MonthlyINR: MaxLimitINR}).Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestLimitStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	st := NewLimitStore(LimitsPath(dir))
	got, err := st.Load()
	if err != nil || got != (Limits{}) {
		t.Fatalf("missing file: %+v %v", got, err)
	}
	want := Limits{DailyINR: 500, MonthlyINR: 10000}
	if err := st.Save(want); err != nil {
		t.Fatal(err)
	}
	if got, err := st.Load(); err != nil || got != want {
		t.Fatalf("got %+v %v", got, err)
	}
	if err := st.Save(Limits{DailyINR: -5}); err == nil {
		t.Fatal("invalid saved")
	}
	if got, _ := st.Load(); got != want {
		t.Fatalf("invalid save clobbered: %+v", got)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("temp files left: %v", entries)
	}
	if err := os.WriteFile(filepath.Join(dir, "spend_limits.json"), []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Load(); err == nil {
		t.Fatal("corrupt file accepted")
	}
}
