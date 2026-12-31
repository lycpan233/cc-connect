package config

import "testing"

func TestEffectiveCardModeFinal(t *testing.T) {
	mode := "final"
	cfg := &Config{Display: DisplayConfig{CardMode: &mode}}
	if got := EffectiveCardMode(cfg, nil); got != "final" {
		t.Fatalf("EffectiveCardMode = %q, want final", got)
	}
}
