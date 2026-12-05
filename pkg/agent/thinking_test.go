package agent

import (
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
)

func TestParseThinkingLevel(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  ThinkingLevel
	}{
		{"off", "off", ThinkingOff},
		{"empty", "", ThinkingOff},
		{"low", "low", ThinkingLow},
		{"medium", "medium", ThinkingMedium},
		{"high", "high", ThinkingHigh},
		{"xhigh", "xhigh", ThinkingXHigh},
		{"adaptive", "adaptive", ThinkingAdaptive},
		{"unknown", "unknown", ThinkingOff},
		// Case-insensitive and whitespace-tolerant
		{"upper_Medium", "Medium", ThinkingMedium},
		{"upper_HIGH", "HIGH", ThinkingHigh},
		{"mixed_Adaptive", "Adaptive", ThinkingAdaptive},
		{"leading_space", " high", ThinkingHigh},
		{"trailing_space", "low ", ThinkingLow},
		{"both_spaces", " medium ", ThinkingMedium},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseThinkingLevel(tt.input); got != tt.want {
				t.Errorf("parseThinkingLevel(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestActiveThinkingSettingsOverride(t *testing.T) {
	agent := &AgentInstance{
		ThinkingOverride:    ThinkingLow,
		ThinkingOverrideSet: true,
	}
	// Override must win even when the model config sets its own level.
	got := activeThinkingSettings(agent, modelCfgWithThinking("high"))
	if !got.configured || got.level != ThinkingLow {
		t.Errorf("override: got %+v, want configured low", got)
	}
	// Without an override, the model config level applies.
	agent.ThinkingOverrideSet = false
	got = activeThinkingSettings(agent, modelCfgWithThinking("high"))
	if !got.configured || got.level != ThinkingHigh {
		t.Errorf("no override: got %+v, want configured high", got)
	}
	// An "off" override is a real configured setting, not an absence.
	agent.ThinkingOverride = ThinkingOff
	agent.ThinkingOverrideSet = true
	got = activeThinkingSettings(agent, modelCfgWithThinking("high"))
	if !got.configured || got.level != ThinkingOff {
		t.Errorf("off override: got %+v, want configured off", got)
	}
}

func modelCfgWithThinking(level string) *config.ModelConfig {
	return &config.ModelConfig{ThinkingLevel: level}
}
