package usage

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func spend(paise int64, partial bool) Cost {
	return Cost{Known: true, Paise: paise, Partial: partial, UnknownModels: map[bool][]string{true: {"x"}}[partial]}
}

func TestEvaluate(t *testing.T) {
	cases := []struct {
		name  string
		limit float64
		spent Cost
		want  AlertState
	}{
		{"no limit", 0, spend(50000, false), AlertNone},
		{"zero spend", 100, spend(0, false), AlertOK},
		{"below warn", 100, spend(7999, false), AlertOK},
		{"at warn", 100, spend(8000, false), AlertWarn},
		{"just under 100", 100, spend(9999, false), AlertWarn},
		{"at limit", 100, spend(10000, false), AlertExceeded},
		{"over", 100, spend(25000, false), AlertExceeded},
		{"partial below warn", 100, spend(100, true), AlertUnknown},
		{"partial at warn", 100, spend(8000, true), AlertWarn},
		{"partial exceeded", 100, spend(10000, true), AlertExceeded},
		{"nothing priced", 100, Cost{Partial: true, UnknownModels: []string{"x"}}, AlertUnknown},
		{"fractional limit", 0.10, spend(8, false), AlertWarn},
	}
	for _, c := range cases {
		if got := Evaluate("daily", c.limit, c.spent).State; got != c.want {
			t.Errorf("%s: %s want %s", c.name, got, c.want)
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
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("temp files left: %v", entries)
	}
}

func TestLimitStoreCorrupt(t *testing.T) {
	dir := t.TempDir()
	st := NewLimitStore(LimitsPath(dir))
	if err := os.WriteFile(filepath.Join(dir, "spend_limits.json"), []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Load(); !errors.Is(err, ErrCorruptLimits) {
		t.Fatalf("err = %v", err)
	}
	// Patch replaces a corrupt file.
	d := 10.0
	got, err := st.Patch(&d, nil)
	if err != nil || got.DailyINR != 10 {
		t.Fatalf("patch = %+v %v", got, err)
	}
	if _, err := st.Load(); err != nil {
		t.Fatal(err)
	}
}

func TestLimitStorePatchMergesConcurrently(t *testing.T) {
	st := NewLimitStore(LimitsPath(t.TempDir()))
	d, m := 5.0, 7.0
	var wg sync.WaitGroup
	for _, p := range [][2]*float64{{&d, nil}, {nil, &m}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := st.Patch(p[0], p[1]); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if got, _ := st.Load(); got != (Limits{DailyINR: 5, MonthlyINR: 7}) {
		t.Fatalf("lost update: %+v", got)
	}
	bad := -1.0
	if _, err := st.Patch(&bad, nil); err == nil {
		t.Fatal("negative accepted")
	}
}
