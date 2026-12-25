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
		{"anthropic", "claude-opus-5", true, false},
		{"anthropic", "Claude-Sonnet-5-20260101", true, false},
		{"anthropic", "claude-haiku-5-5", true, false},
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

func TestAnthropicPriceRows(t *testing.T) {
	rows := []struct {
		id                 string
		in, out, cacheRead float64
	}{
		{"claude-fable-5-2", 8, 40, 0.20},
		{"claude-mythos-5-2", 8, 40, 0.20},
		{"claude-fable-5-1", 10, 50, 1},
		{"claude-fable-5", 10, 50, 1},
		{"claude-mythos-5-1", 10, 50, 1},
		{"claude-opus-5-5", 4, 20, 0.20},
		{"claude-opus-5", 5, 25, 0.5},
		{"claude-opus-4-8", 5, 25, 0.5},
		{"claude-opus-4-7", 5, 25, 0.5},
		{"claude-opus-4-6", 5, 25, 0.5},
		{"claude-sonnet-5-5", 2, 10, 0.10},
		{"claude-sonnet-5", 2, 10, 0.2},
		{"claude-sonnet-4-6", 3, 15, 0.3},
		// ponytail: priced at the above-100K tier (0.50/2.50); see pricing.go.
		{"claude-haiku-5-5", 0.50, 2.50, 0.05},
		{"claude-haiku-4-5", 1, 5, 0.1},
	}
	for _, r := range rows {
		for _, id := range []string{r.id, r.id + "-20261001", "anthropic." + r.id, "us.anthropic." + r.id + "-20261001-v1:0", "Claude-" + r.id[len("claude-"):]} {
			p, known, free := LookupPrice("anthropic", id)
			if !known || free || !near(p.Input, r.in) || !near(p.Output, r.out) || !near(p.CachedRead, r.cacheRead) || !near(p.CacheWrite, r.in*1.25) {
				t.Errorf("%s: %+v known=%v", id, p, known)
			}
		}
	}
}

func TestAnthropicExactVersionMatching(t *testing.T) {
	// Unlisted versions must not fall into a neighbouring row.
	for _, id := range []string{"claude-opus-5-9", "claude-opus-5-5-5", "claude-sonnet-5-1", "claude-fable-5-3", "claude-haiku-5"} {
		if _, known, _ := LookupPrice("anthropic", id); known {
			t.Errorf("%s priced via a neighbouring row", id)
		}
	}
	a, _, _ := LookupPrice("anthropic", "claude-opus-5-5")
	b, _, _ := LookupPrice("anthropic", "claude-opus-5")
	if a == b {
		t.Fatal("opus-5-5 fell into opus-5")
	}
}
