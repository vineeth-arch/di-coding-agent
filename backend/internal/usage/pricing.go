package usage

import (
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
	maxUSDINR     = 1000.0
)

// Rate is the USD to INR conversion used for every figure in a response.
type Rate struct {
	USDINR float64 `json:"usd_inr"`
	AsOf   string  `json:"as_of,omitempty"`
	Source string  `json:"source"` // "default" or "env"
}

// CurrentRate reads DI_USD_INR (1..1000, finite) and falls back to the default.
func CurrentRate() Rate {
	if raw := strings.TrimSpace(os.Getenv(EnvUSDINR)); raw != "" {
		if v, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsNaN(v) && v > 0 && v <= maxUSDINR {
			return Rate{USDINR: v, Source: "env"}
		}
	}
	return Rate{USDINR: DefaultUSDINR, AsOf: USDINRAsOf, Source: "default"}
}

// Price is USD per million tokens.
type Price struct {
	Input      float64
	CachedRead float64
	CacheWrite float64
	Output     float64
}

// anthropic builds a Claude price with the standard cache multipliers
// (read 0.1x, 5-minute write 1.25x of input).
func anthropic(in, out float64) Price { return anthropicRead(in, in*0.1, out) }

func anthropicRead(in, cachedRead, out float64) Price {
	return Price{Input: in, CachedRead: cachedRead, CacheWrite: in * 1.25, Output: out}
}

// openai builds an OpenAI price; cache writes are not billed separately.
func openai(in, cached, out float64) Price {
	return Price{Input: in, CachedRead: cached, CacheWrite: in, Output: out}
}

// claudePrices are matched on the exact normalized model id (after stripping
// provider prefixes, date and bedrock suffixes), so claude-opus-5-5 never
// falls into the claude-opus-5 row. Unlisted versions are unknown.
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
	// ponytail: the table prices haiku-5-5 at 0.10/0.50 only for prompts up to
	// 100K tokens. Usage is aggregated across events here, so per-prompt size
	// is lost; price at the higher (>100K) tier, 0.50/2.50, so it never
	// understates spend.
	"claude-haiku-5-5": anthropic(0.50, 2.50),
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

type priceRule struct {
	match string // substring of the normalized model id
	price Price
}

// openaiRules are checked in order; put specific ids before general ones.
// UNVERIFIED GUESSES for the whole GPT/Codex set: check against
// https://openai.com/api/pricing/ before relying on these.
var openaiRules = []priceRule{
	{"gpt-5-4-mini", openai(0.25, 0.025, 2)},
	{"gpt-5-4", openai(2.5, 0.25, 15)},
	{"gpt-5-mini", openai(0.25, 0.025, 2)},
	{"gpt-5-nano", openai(0.05, 0.005, 0.4)},
	{"gpt-5-codex", openai(1.25, 0.125, 10)},
	{"codex-mini", openai(1.5, 0.375, 6)},
	{"gpt-5", openai(1.25, 0.125, 10)},
	{"gpt-4-1-mini", openai(0.4, 0.1, 1.6)},
	{"gpt-4-1", openai(2, 0.5, 8)},
	{"gpt-4o-mini", openai(0.15, 0.075, 0.6)},
	{"gpt-4o", openai(2.5, 1.25, 10)},
	{"o4-mini", openai(1.1, 0.275, 4.4)},
	{"o3", openai(2, 0.5, 8)},
}

var localProviders = map[string]bool{"ollama": true, "lmstudio": true, "mlx": true}

var (
	dateSuffix    = regexp.MustCompile(`-\d{8}$`)
	bedrockSuffix = regexp.MustCompile(`-v\d+(:\d+)?$`)
)

func normalizeID(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimPrefix(strings.TrimPrefix(s, "us."), "anthropic.")
	return strings.ReplaceAll(s, ".", "-")
}

// claudeID strips provider prefixes and date/bedrock suffixes.
func claudeID(id string) string {
	id = bedrockSuffix.ReplaceAllString(id, "")
	return dateSuffix.ReplaceAllString(id, "")
}

// LookupPrice returns the price for a provider/model. Local providers are known
// and free. An unmatched model is not known (cost unknown, not zero).
func LookupPrice(provider, model string) (price Price, known, free bool) {
	if localProviders[normalizeID(provider)] {
		return Price{}, true, true
	}
	id := normalizeID(model)
	if id == "" {
		return Price{}, false, false
	}
	if cid := claudeID(id); strings.HasPrefix(cid, "claude-") {
		p, ok := claudePrices[cid]
		return p, ok, false
	}
	for _, r := range openaiRules {
		if strings.Contains(id, r.match) {
			return r.price, true, false
		}
	}
	return Price{}, false, false
}

// priceUSD costs usage. InputTokens includes cache reads and writes, so the
// fresh part is what remains; reasoning tokens are already in OutputTokens.
func priceUSD(p Price, u UsageTotals) float64 {
	fresh := max(0, u.InputTokens-u.CachedInputTokens-u.CachedWriteTokens)
	return (float64(fresh)*p.Input + float64(u.CachedInputTokens)*p.CachedRead +
		float64(u.CachedWriteTokens)*p.CacheWrite + float64(u.OutputTokens)*p.Output) / 1e6
}

// Cost is one money figure. Known is false when the model has no price.
type Cost struct {
	USD   float64 `json:"usd"`
	INR   float64 `json:"inr"`
	Label string  `json:"label,omitempty"`
	Known bool    `json:"known"`
}

func (c *Cost) add(o Cost) {
	c.USD += o.USD
	c.INR += o.INR
	c.Known = true
	// A sum is reported only if every part is; any estimate makes it an estimate.
	if c.Label == "" && o.Label == LabelReported {
		c.Label = LabelReported
	} else if c.Label != o.Label {
		c.Label = LabelEstimate
	}
}

func newCost(usd float64, label string) Cost {
	return Cost{USD: usd, INR: usd * CurrentRate().USDINR, Label: label, Known: true}
}

// EstimateCost costs a UsageTotals for a model from the price table.
func EstimateCost(provider, model string, u UsageTotals) Cost {
	return CostWithReported(provider, model, u, nil)
}

// CostWithReported prefers a provider-reported USD cost over the estimate.
func CostWithReported(provider, model string, u UsageTotals, reportedUSD *float64) Cost {
	if reportedUSD != nil && *reportedUSD >= 0 {
		return newCost(*reportedUSD, LabelReported)
	}
	p, known, _ := LookupPrice(provider, model)
	if !known {
		return Cost{}
	}
	return newCost(priceUSD(p, u), LabelEstimate)
}
