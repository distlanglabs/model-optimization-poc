package benchmark

import (
	_ "embed"
	"encoding/json"
)

// Pricing records USD per million tokens and the source of the rates.
type Pricing struct {
	InputPerMillion       float64 `json:"input"`
	CachedInputPerMillion float64 `json:"cached"`
	OutputPerMillion      float64 `json:"output"`
	Version               string  `json:"version"`
	Source                string  `json:"source"`
}

//go:embed pricing/openai.json
var snapshot []byte

var catalog struct {
	Provider, Version, Source string
	Models                    map[string]Pricing
}

func init() {
	if err := json.Unmarshal(snapshot, &catalog); err != nil {
		panic(err)
	}
}

// Resolve a private copy so an override cannot change other runs.
func (m Model) withPricing() Model {
	if m.Pricing != nil {
		p := *m.Pricing
		m.Pricing = &p
	} else if p, ok := catalog.Models[m.Name]; ok && m.Provider == catalog.Provider {
		p.Version, p.Source = catalog.Version, catalog.Source
		m.Pricing = &p
	}
	return m
}

// Estimate returns nil when rates or usage are missing. Debugger input includes
// cache reads, while output excludes separately recorded reasoning tokens.
func (p *Pricing) Estimate(m Metrics) *float64 {
	if p == nil || m.Input == nil || m.Cached == nil || m.Output == nil || m.Reasoning == nil {
		return nil
	}
	uncached := max(*m.Input-*m.Cached, 0)
	usd := (float64(uncached)*p.InputPerMillion +
		float64(*m.Cached)*p.CachedInputPerMillion +
		float64(*m.Output+*m.Reasoning)*p.OutputPerMillion) / 1_000_000
	return &usd
}
