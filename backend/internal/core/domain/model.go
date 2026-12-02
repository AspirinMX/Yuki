package domain

import "fmt"

const (
	// DefaultModelName is the default OpenAI Responses API model for Yuki.
	DefaultModelName = "gpt-6.2-astra"

	// AstraMaxInputTokens is the hard input token ceiling for gpt-6.2-astra (272k).
	AstraMaxInputTokens = 272_000

	// AstraMaxOutputTokens is the hard output token ceiling for gpt-6.2-astra (128k).
	AstraMaxOutputTokens = 128_000

	// DefaultCompactRatio triggers self-sent synchronous Compact at 80% of max input (217,600 tokens).
	DefaultCompactRatio = 0.80

	// DefaultSoftStepWarn injects a <system-reminder> warning after 500 consecutive loop steps.
	DefaultSoftStepWarn = 500

	// DefaultHardStepGrace force-stops the loop if it has not terminated this many steps after the soft warning.
	DefaultHardStepGrace = 50

	// DefaultCoalesceMS is the user-message debounce window when the assistant is idle.
	DefaultCoalesceMS = 800
)

// ReasoningEffort enumerates all six reasoning levels supported across OpenAI models.
type ReasoningEffort string

const (
	ReasoningNone   ReasoningEffort = "none"
	ReasoningLow    ReasoningEffort = "low"
	ReasoningMedium ReasoningEffort = "medium"
	ReasoningHigh   ReasoningEffort = "high"
	ReasoningXHigh  ReasoningEffort = "xhigh"
	ReasoningMax    ReasoningEffort = "max"
)

// ValidReasoningEfforts lists all permitted reasoning effort levels in ascending order.
var ValidReasoningEfforts = []ReasoningEffort{
	ReasoningNone,
	ReasoningLow,
	ReasoningMedium,
	ReasoningHigh,
	ReasoningXHigh,
	ReasoningMax,
}

// Validate checks whether the effort belongs to the 6-level OpenAI enum.
func (e ReasoningEffort) Validate() error {
	switch e {
	case ReasoningNone, ReasoningLow, ReasoningMedium, ReasoningHigh, ReasoningXHigh, ReasoningMax:
		return nil
	default:
		return ValidationError("unsupported reasoning_effort %q (must be one of: none, low, medium, high, xhigh, max)", string(e))
	}
}

// ParseReasoningEffort validates a string into a ReasoningEffort.
func ParseReasoningEffort(raw string) (ReasoningEffort, error) {
	e := ReasoningEffort(raw)
	if err := e.Validate(); err != nil {
		return "", err
	}
	return e, nil
}

// ValidateModelLimits enforces platform limits for gpt-6.2-astra and safe bounds for custom configs.
func ValidateModelLimits(maxInput, maxOutput int, compactRatio float64) error {
	if maxInput <= 0 || maxInput > AstraMaxInputTokens {
		return ValidationError("max_input_tokens must be in (0, %d], got %d", AstraMaxInputTokens, maxInput)
	}
	if maxOutput <= 0 || maxOutput > AstraMaxOutputTokens {
		return ValidationError("max_output_tokens must be in (0, %d], got %d", AstraMaxOutputTokens, maxOutput)
	}
	if compactRatio <= 0 || compactRatio > 0.95 {
		return ValidationError("compact_ratio must be in (0, 0.95], got %v", compactRatio)
	}
	return nil
}

// CompactThresholdTokens calculates the token threshold that triggers synchronous Compact.
func CompactThresholdTokens(maxInput int, compactRatio float64) int {
	if maxInput <= 0 {
		maxInput = AstraMaxInputTokens
	}
	if compactRatio <= 0 {
		compactRatio = DefaultCompactRatio
	}
	return int(float64(maxInput) * compactRatio)
}

func (e ReasoningEffort) String() string {
	return fmt.Sprint(string(e))
}
