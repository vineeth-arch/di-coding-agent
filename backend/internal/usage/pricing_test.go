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

func TestOpenAIMatching(t *testing.T) {
	row := func(key string) Price { return openaiPrices[key] }
	cases := []struct {
		id   string
		want string // row key, or "" for unknown
	}{
		{"gpt-5", "gpt-5"},
		{"gpt-5-pro", "gpt-5-pro"},
		{"gpt-5.2", "gpt-5.2"},
		{"gpt-5.2-2026-01-01", "gpt-5.2"},
		{"o3", "o3"},
		{"o3-mini", "o3-mini"},
		{"o3-pro", "o3-pro"},
		{"o3-mini-2025-01-31", "o3-mini"},
		{"gpt-4.1-nano", "gpt-4.1-nano"},
		{"gpt-4.1", "gpt-4.1"},
		{"gpt-5-codex-mini", "gpt-5-codex-mini"},
		{"gpt-5-codex", "gpt-5-codex"},
		{"openai/gpt-5-mini", "gpt-5-mini"},
		{"azure/openai/gpt-4o", "gpt-4o"},
		{"gpt-4o-2024-08-06", "gpt-4o"},
		{"bio3-model", ""},
		{"foo-o3", ""},
		{"gpt-50", ""},
		{"xo3", ""},
	}
	for _, c := range cases {
		p, known, _ := LookupPrice("openai", c.id)
		if c.want == "" {
			if known {
				t.Errorf("%s: want unknown, got %+v", c.id, p)
			}
			continue
		}
		if !known || p != row(c.want) {
			t.Errorf("%s: got %+v known=%v want row %s", c.id, p, known, c.want)
		}
	}
}

func TestPriceMicroUSD(t *testing.T) {
	p := Price{Input: 3, CachedRead: 0.3, CacheWrite: 3.75, Output: 15}
	// input 1M includes 200k cache read and 100k cache write -> 700k fresh.
	u := UsageTotals{InputTokens: 1_000_000, CachedInputTokens: 200_000, CachedWriteTokens: 100_000, OutputTokens: 100_000}
	want := int64(0.7*3e6 + 0.2*0.3e6 + 0.1*3.75e6 + 0.1*15e6)
	if got := priceMicroUSD(p, u); got != want {
		t.Fatalf("micro = %d want %d", got, want)
	}
}

func TestReasoningOutsideOutput(t *testing.T) {
	p := Price{Output: 10}
	// subset of output: not added.
	if got := priceMicroUSD(p, UsageTotals{OutputTokens: 1000, ReasoningOutputTokens: 400}); got != 10_000 {
		t.Fatalf("subset: %d", got)
	}
	// reasoning larger than output can only be disjoint: excess billed as output.
	if got := priceMicroUSD(p, UsageTotals{OutputTokens: 100, ReasoningOutputTokens: 900}); got != 9_000 {
		t.Fatalf("excess: %d", got)
	}
}

func TestHaiku55Tiers(t *testing.T) {
	p, known, _ := LookupPrice("anthropic", "claude-haiku-5-5")
	if !known {
		t.Fatal("unknown")
	}
	low := priceMicroUSD(p, UsageTotals{InputTokens: 100_000, OutputTokens: 100_000})
	if want := int64(100_000*0.10 + 100_000*0.50); low != want {
		t.Fatalf("low tier %d want %d", low, want)
	}
	high := priceMicroUSD(p, UsageTotals{InputTokens: 100_001, OutputTokens: 100_000})
	if want := int64(math.Round(100_001*0.50 + 100_000*2.50)); high != want {
		t.Fatalf("high tier %d want %d", high, want)
	}
}

func TestCostUnknownIsNotZero(t *testing.T) {
	if c := EstimateCost("openai", "mystery", UsageTotals{InputTokens: 10}); c.Known {
		t.Fatalf("unknown model priced: %+v", c)
	}
	free := EstimateCost("ollama", "x", UsageTotals{InputTokens: 10})
	if !free.Known || free.INR != 0 || free.Label != LabelEstimate {
		t.Fatalf("local = %+v", free)
	}
}

func TestReportedCost(t *testing.T) {
	t.Setenv("DI_USD_INR", "90")
	usd := 2.0
	c := CostWithReported("openai", "mystery", UsageTotals{InputTokens: 10}, &usd)
	if !c.Known || c.Label != LabelReported || c.INR != 180 || c.USD != 2 {
		t.Fatalf("reported = %+v", c)
	}
	for _, bad := range []float64{math.NaN(), math.Inf(1), -1} {
		bad := bad
		if c := CostWithReported("openai", "mystery", UsageTotals{InputTokens: 10}, &bad); c.Known {
			t.Errorf("%v accepted: %+v", bad, c)
		}
	}
}

func TestMoneyRounding(t *testing.T) {
	t.Setenv("DI_USD_INR", "88")
	c := newCost(1_234_567, LabelEstimate, CurrentRate())
	if c.USD != 1.234567 || c.INR != 108.64 || c.Paise != 10864 {
		t.Fatalf("%+v", c)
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
	for _, v := range []string{"1", "1000"} {
		t.Setenv("DI_USD_INR", v)
		if r := CurrentRate(); r.Source != "env" {
			t.Fatalf("%s rejected", v)
		}
	}
	for _, bad := range []string{"abc", "-3", "0", "0.5", "NaN", "Inf", "+Inf", "1e9", "1000.5"} {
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
		{"claude-haiku-5-5", 0.10, 0.50, 0.01},
		{"claude-haiku-4-5", 1, 5, 0.1},
	}
	prefixes := []string{"", "anthropic.", "anthropic/", "us.anthropic.", "eu.anthropic.", "apac.anthropic.", "global.anthropic.", "vertex/"}
	suffixes := []string{"", "-20261001", "@20261001", "-20261001-v1:0"}
	for _, r := range rows {
		for _, pre := range prefixes {
			for _, suf := range suffixes {
				id := pre + r.id + suf
				p, known, free := LookupPrice("anthropic", id)
				if !known || free || !near(p.Input, r.in) || !near(p.Output, r.out) || !near(p.CachedRead, r.cacheRead) || !near(p.CacheWrite, r.in*1.25) {
					t.Errorf("%s: %+v known=%v", id, p, known)
				}
			}
		}
	}
}

func TestAnthropicExactVersionMatching(t *testing.T) {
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
