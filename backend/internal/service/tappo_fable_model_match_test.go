package service

import "testing"

func TestIsAnthropicFableModelIncludesMythos(t *testing.T) {
	for _, m := range []string{"claude-fable-5-2", "claude-fable-5", "claude-fable-5-1", "claude-mythos-5-2", "Claude-Mythos-5-2"} {
		if !isAnthropicFableModel(m) {
			t.Fatalf("expected Fable-family model %q", m)
		}
	}
	for _, m := range []string{"claude-opus-5-6", "claude-opus-5-5", "claude-sonnet-5-6", "claude-sonnet-5", "claude-haiku-5-5"} {
		if isAnthropicFableModel(m) {
			t.Fatalf("non-Fable model %q must not match", m)
		}
	}
}
