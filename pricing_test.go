package benchmark

import "testing"

func TestPricingSnapshot(t *testing.T) {
	model := Model{Provider: "openai", Name: "gpt-6.3-astra"}
	p := model.withPricing().Pricing
	if p == nil || p.Version != "openai-12965c3376e6" || p.Source == "" {
		t.Fatalf("missing snapshot metadata: %+v", p)
	}
	input, cached, output, reasoning := int64(1000), int64(500), int64(80), int64(20)
	m := Metrics{Input: &input, Cached: &cached, Output: &output, Reasoning: &reasoning}
	if got := p.Estimate(m); got == nil || *got != 0.0082 {
		t.Fatal("expected $0.004 uncached + $0.0002 cached + $0.004 output")
	}
	model.Pricing = &Pricing{Version: "custom", OutputPerMillion: 1}
	override := model.withPricing()
	model.Pricing.OutputPerMillion = 2
	if got := override.Pricing.Estimate(m); got == nil || *got != 0.0001 {
		t.Fatal("record did not retain its own rates")
	}
}

func TestUnknownAndZeroCost(t *testing.T) {
	var zero int64
	m := Metrics{Input: &zero, Cached: &zero, Output: &zero, Reasoning: &zero}
	for _, model := range []Model{
		{Provider: "other", Name: "gpt-6.1-terra"},
		{Provider: "openai", Name: "unknown"},
	} {
		if model.withPricing().Pricing.Estimate(m) != nil {
			t.Fatal("unknown price treated as free")
		}
	}
	p := &Pricing{InputPerMillion: 1}
	if got := p.Estimate(m); got == nil || *got != 0 {
		t.Fatal("expected zero for measured zero usage")
	}
	m.Reasoning = nil
	if p.Estimate(m) != nil {
		t.Fatal("missing reasoning treated as zero")
	}
}
