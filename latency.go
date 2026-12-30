package benchmark

import "time"

// Latency separates CLI-visible progress from debugger model and tool spans.
type Latency struct {
	ModelTiming
	FirstAction, LongestGap *time.Duration
}

type ModelTiming struct {
	FirstToken, FirstEdit, ModelDuration, ToolDuration *time.Duration
	OutputPerSecond                                    *float64
}
