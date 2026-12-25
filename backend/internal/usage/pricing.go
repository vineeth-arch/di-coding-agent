package usage

import (
	"log/slog"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// Cost labels. Every money figure carries one of these.
const (
	LabelEstimate = "estimate" // tokens x price table
	LabelReported = "reported" // provider/runtime-reported cost
)

const (
	// DefaultUSDINR is a rough rate, not a quote. Override with DI_USD_INR.
	DefaultUSDINR = 88.0
	USDINRAsOf    = "2026-12-01"
	EnvUSDINR     = "DI_USD_INR"
	minUSDINR     = 1.0
	maxUSDINR     = 1000.0
)

// Rate is the USD to INR conversion used for every figure in a response.
type Rate struct {
	USDINR float64 `json:"usd_inr"`
	AsOf   string  `json:"as_of,omitempty"`
	Source string  `json:"source"` // "default" or "env"
}

// CurrentRate reads DI_USD_INR (1..1000, finite). A rejected value is logged
// and the default is used. Call it once per request.
func CurrentRate() Rate {
	if raw := strings.TrimSpace(os.Getenv(EnvUSDINR)); raw != "" {
		v, err := strconv.ParseFloat(raw, 64)
		if err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) && v >= minUSDINR && v <= maxUSDINR {
			return Rate{USDINR: v, Source: "env"}
		}
		slog.Warn("ignoring invalid "+EnvUSDINR, "value", raw, "want", "number between 1 and 1000")
	}
	return Rate{USDINR: DefaultUSDINR, AsOf: USDINRAsOf, Source: "default"}
}

// Price is USD per million tokens. Long, when set, replaces the price for a
// single turn whose input exceeds LongAbove tokens.
type Price struct {
	Input      float64
	CachedRead float64
	CacheWrite float64
	Output     float64
	Long       *Price
	LongAbove  int64
}

// anthropic builds a Claude price: cache read 0.1x input, cache write 1.25x
// input (ASSUMPTION: 5-minute cache).
func anthropic(in, out float64) Price { return anthropicRead(in, in*0.1, out) }

func anthropicRead(in, cachedRead, out float64) Price {
	return Price{Input: in, CachedRead: cachedRead, CacheWrite: in * 1.25, Output: out}
}

// openai builds an OpenAI price; cache writes are not billed separately.
func openai(in, cached, out float64) Price {
	return Price{Input: in, CachedRead: cached, CacheWrite: in, Output: out}
}

func haiku55() Price {
	long := anthropic(0.50, 2.50)
	p := anthropic(0.10, 0.50)
	p.Long, p.LongAbove = &long, 100_000
	return p
}

// claudePrices are matched on the exact normalized model id, so
// claude-opus-5-5 never falls into the claude-opus-5 row. Unlisted versions
// are unknown.
//
// Source: Anthropic model pricing table as relayed by the coordinator
// (cached 2026-11-03). Cache write is not listed there: ASSUMPTION of 1.25x
// input. Cache read is 0.1x input unless the table gives a figure.
// Rows marked "remembered" are older models not in that table.
var claudePrices = map[string]Price{
	"claude-fable-5-2":  anthropicRead(8, 0.20, 40),
	"claude-mythos-5-2": anthropicRead(8, 0.20, 40),
	"claude-fable-5-1":  anthropic(10, 50),
	"claude-fable-5":    anthropic(10, 50),
	"claude-mythos-5-1": anthropic(10, 50),
	"claude-opus-5-5":   anthropicRead(4, 0.20, 20),
	"claude-opus-5":     anthropic(5, 25),
	"claude-opus-4-8":   anthropic(5, 25),
	"claude-opus-4-7":   anthropic(5, 25),
	"claude-opus-4-6":   anthropic(5, 25),
	"claude-sonnet-5-5": anthropicRead(2, 0.10, 10),
	"claude-sonnet-5":   anthropic(2, 10),
	"claude-sonnet-4-6": anthropic(3, 15),
	// 0.10/0.50 up to 100K prompt tokens, 0.50/2.50 above; the tier is chosen
	// per usage event (one event is one turn).
	"claude-haiku-5-5": haiku55(),
	"claude-haiku-4-5": anthropic(1, 5),
	// Remembered public prices, not in the coordinator table.
	"claude-opus-4-5":   anthropic(5, 25),
	"claude-opus-4-1":   anthropic(15, 75),
	"claude-opus-4":     anthropic(15, 75),
	"claude-sonnet-4-5": anthropic(3, 15),
	"claude-sonnet-4":   anthropic(3, 15),
	"claude-3-7-sonnet": anthropic(3, 15),
	"claude-3-5-haiku":  anthropic(0.8, 4),
}

// openaiPrices: UNVERIFIED GUESSES for the whole GPT/Codex set. Check against
// https://openai.com/api/pricing/ before relying on these. A key matches an id
// equal to it or followed by "-" or "."; the longest matching key wins.
var openaiPrices = map[string]Price{
	"gpt-5.4-mini":     openai(0.25, 0.025, 2),
	"gpt-5.4":          openai(2.5, 0.25, 15),
	"gpt-5.2":          openai(1.75, 0.175, 14),
	"gpt-5-pro":        openai(15, 15, 120),
	"gpt-5-mini":       openai(0.25, 0.025, 2),
	"gpt-5-nano":       openai(0.05, 0.005, 0.4),
	"gpt-5-codex-mini": openai(0.25, 0.025, 2),
	"gpt-5-codex":      openai(1.25, 0.125, 10),
	"codex-mini":       openai(1.5, 0.375, 6),
	"gpt-5":            openai(1.25, 0.125, 10),
	"gpt-4.1-nano":     openai(0.1, 0.025, 0.4),
	"gpt-4.1-mini":     openai(0.4, 0.1, 1.6),
	"gpt-4.1":          openai(2, 0.5, 8),
	"gpt-4o-mini":      openai(0.15, 0.075, 0.6),
	"gpt-4o":           openai(2.5, 1.25, 10),
	"o4-mini":          openai(1.1, 0.275, 4.4),
	"o3-pro":           openai(20, 20, 80),
	"o3-mini":          openai(1.1, 0.55, 4.4),
	"o3":               openai(2, 0.5, 8),
}

var localProviders = map[string]bool{"ollama": true, "lmstudio": true, "mlx": true}

var (
	regionPrefix = regexp.MustCompile(`^((eu|us|apac|global)\.)?anthropic\.`)
	bedrockTail  = regexp.MustCompile(`-v\d+(:\d+)?$`)
	dateTail     = regexp.MustCompile(`([-@]\d{8}|-\d{4}-\d{2}-\d{2})$`)
)

// normalizeID lowercases and strips vendor/region prefixes, bedrock version
// tails and date suffixes. Dots are kept.
func normalizeID(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if i := strings.LastIndex(s, "/"); i >= 0 {
		s = s[i+1:]
	}
	s = regionPrefix.ReplaceAllString(s, "")
	s = bedrockTail.ReplaceAllString(s, "")
	return dateTail.ReplaceAllString(s, "")
}

func lookupOpenAI(id string) (Price, bool) {
	best, found := "", false
	for key := range openaiPrices {
		if id == key || strings.HasPrefix(id, key+"-") || strings.HasPrefix(id, key+".") {
			if len(key) > len(best) {
				best, found = key, true
			}
		}
	}
	return openaiPrices[best], found
}

// LookupPrice returns the price for a provider/model. Local providers are known
// and free. An unmatched model is not known (cost unknown, not zero).
func LookupPrice(provider, model string) (price Price, known, free bool) {
	if localProviders[strings.ToLower(strings.TrimSpace(provider))] {
		return Price{}, true, true
	}
	id := normalizeID(model)
	if id == "" {
		return Price{}, false, false
	}
	if cid := strings.ReplaceAll(id, ".", "-"); strings.HasPrefix(cid, "claude-") {
		p, ok := claudePrices[cid]
		return p, ok, false
	}
	p, ok := lookupOpenAI(id)
	return p, ok, false
}

// reasoningOutsideOutput is the part of ReasoningOutputTokens that cannot be
// inside OutputTokens. acp/usage.go parses reasoning as its own field: the
// OpenAI-style shapes report it as a subset of output, but the
// `tokens:{input,output,reasoning,cache}` shape (usageFromTokens) reports it
// disjoint. Stored events do not record the shape, so only the excess of
// reasoning over output is certainly outside; that excess is billed as output.
// This can undercount disjoint reasoning that is smaller than output.
func reasoningOutsideOutput(u UsageTotals) int64 {
	return max(0, u.ReasoningOutputTokens-u.OutputTokens)
}

// priceMicroUSD costs one turn's usage in integer micro-USD. InputTokens
// includes cache reads and writes, so the fresh part is what remains.
func priceMicroUSD(p Price, u UsageTotals) int64 {
	if p.Long != nil && u.InputTokens > p.LongAbove {
		p = *p.Long
	}
	fresh := max(0, u.InputTokens-u.CachedInputTokens-u.CachedWriteTokens)
	out := u.OutputTokens + reasoningOutsideOutput(u)
	// tokens x (USD per million tokens) is micro-USD.
	f := float64(fresh)*p.Input + float64(u.CachedInputTokens)*p.CachedRead +
		float64(u.CachedWriteTokens)*p.CacheWrite + float64(out)*p.Output
	return int64(math.Round(f))
}

// Cost is one money figure. Known is false when nothing could be priced; the
// numeric fields are then meaningless. USD has 6 decimals, INR 2.
type Cost struct {
	MicroUSD      int64    `json:"-"`
	Paise         int64    `json:"-"`
	USD           float64  `json:"usd"`
	INR           float64  `json:"inr"`
	Label         string   `json:"label,omitempty"`
	Known         bool     `json:"known"`
	Partial       bool     `json:"partial,omitempty"`
	UnknownModels []string `json:"unknown_models,omitempty"`
}

// newCost converts micro-USD to INR once, at the edge.
func newCost(micro int64, label string, rate Rate) Cost {
	paise := int64(math.Round(float64(micro) * rate.USDINR / 1e4))
	return Cost{MicroUSD: micro, Paise: paise, USD: float64(micro) / 1e6, INR: float64(paise) / 100, Label: label, Known: true}
}

// EstimateCost costs u, treated as a single turn, from the price table.
func EstimateCost(provider, model string, u UsageTotals) Cost {
	return estimateCost(provider, model, u, CurrentRate())
}

func estimateCost(provider, model string, u UsageTotals, rate Rate) Cost {
	p, known, _ := LookupPrice(provider, model)
	if !known {
		return Cost{}
	}
	return newCost(priceMicroUSD(p, u), LabelEstimate, rate)
}

// CostWithReported prefers a provider-reported USD cost over the estimate.
// A negative, NaN or infinite reported amount is ignored.
func CostWithReported(provider, model string, u UsageTotals, reportedUSD *float64) Cost {
	rate := CurrentRate()
	if reportedUSD != nil && *reportedUSD >= 0 && !math.IsNaN(*reportedUSD) && !math.IsInf(*reportedUSD, 0) {
		return newCost(int64(math.Round(*reportedUSD*1e6)), LabelReported, rate)
	}
	return estimateCost(provider, model, u, rate)
}
