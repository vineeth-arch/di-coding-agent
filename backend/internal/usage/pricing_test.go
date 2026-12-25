package usage

import (
	"math"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestLookupPrice(t *testing.T) {
	cases := []struct {
		provider, model string
		known, free     bool
	}{
		{"anthropic", "claude-opus-5-0", true, false},
		{"anthropic", "Claude-Sonnet-5.1-20260101", true, false},
		{"anthropic", "claude-haiku-5", true, false},
		{"anthropic", "claude-fable-5", true, false},
		{"openai", "gpt-5.4", true, false},
		{"openai", "gpt-5-codex", true, false},
		{"ollama", "llama3", true, true},
		{"LMStudio", "anything", true, true},
		{"mlx", "qwen", true, true},
		{"openai", "mystery-model", false, false},
		{"", "", false, false},
	}
	for _, c := range cases {
		_, known, free := LookupPrice(c.provider, c.model)
		if known != c.known || free != c.free {
			t.Errorf("%s/%s: known=%v free=%v", c.provider, c.model, known, free)
		}
	}
}

func TestEstimateCostMath(t *testing.T) {
	t.Setenv("DI_USD_INR", "100")
	p := Price{Input: 3, CachedRead: 0.3, CacheWrite: 3.75, Output: 15}
	// input 1M includes 200k cache read and 100k cache write -> 700k fresh.
	u := UsageTotals{InputTokens: 1_000_000, CachedInputTokens: 200_000, CachedWriteTokens: 100_000, OutputTokens: 100_000}
	got := priceUSD(p, u)
	want := 0.7*3 + 0.2*0.3 + 0.1*3.75 + 0.1*15
	if !near(got, want) {
		t.Fatalf("usd = %v want %v", got, want)
	}
}

func TestCostUnknownIsNotZero(t *testing.T) {
	c := EstimateCost("openai", "mystery", UsageTotals{InputTokens: 10})
	if c.Known {
		t.Fatalf("unknown model priced: %+v", c)
	}
	free := EstimateCost("ollama", "x", UsageTotals{InputTokens: 10})
	if !free.Known || free.INR != 0 || free.Label != LabelEstimate {
		t.Fatalf("local = %+v", free)
	}
}

func TestReportedCostWins(t *testing.T) {
	t.Setenv("DI_USD_INR", "90")
	usd := 2.0
	c := CostWithReported("openai", "mystery", UsageTotals{InputTokens: 10}, &usd)
	if !c.Known || c.Label != LabelReported || !near(c.INR, 180) {
		t.Fatalf("reported = %+v", c)
	}
}

func TestUSDINRRate(t *testing.T) {
	t.Setenv("DI_USD_INR", "")
	r := CurrentRate()
	if r.USDINR != DefaultUSDINR || r.AsOf != USDINRAsOf || r.Source != "default" {
		t.Fatalf("default rate = %+v", r)
	}
	t.Setenv("DI_USD_INR", "91.5")
	if r := CurrentRate(); r.USDINR != 91.5 || r.Source != "env" {
		t.Fatalf("env rate = %+v", r)
	}
	for _, bad := range []string{"abc", "-3", "0", "NaN", "1e9"} {
		t.Setenv("DI_USD_INR", bad)
		if r := CurrentRate(); r.USDINR != DefaultUSDINR {
			t.Fatalf("%q accepted: %+v", bad, r)
		}
	}
}
