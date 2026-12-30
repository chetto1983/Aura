package llm

import "testing"

// The cap a model change hands forward. A provider that publishes no completion limit
// must not leave the previous provider's number in place: that number describes another
// model and is about to be read against another window. Config.Validate refuses a
// non-positive cap, so the reset is to what the NEW window affords, not to zero.
func TestDerivedMaxOutputTokensFollowsTheNewWindow(t *testing.T) {
	for window, want := range map[int]int{
		262144:  defaultMaxOutputTokens,             // room to spare: the default stands
		1000000: defaultMaxOutputTokens,             // and on a huge window too
		32768:   32768 * outputReservePercent / 100, // too small for it: a share instead
		0:       defaultMaxOutputTokens,             // unknown window: the default
	} {
		if got := DerivedMaxOutputTokens(window); got != want {
			t.Errorf("DerivedMaxOutputTokens(%d) = %d, want %d", window, got, want)
		}
	}
	// The property that matters: whatever the window, the budget it leaves is positive.
	for _, window := range []int{4096, 32768, 131072, 262144, 1000000} {
		cap := DerivedMaxOutputTokens(window)
		if budget := window - OutputReserve(window, cap) - PromptHeadroom(window); budget <= 0 {
			t.Errorf("window %d leaves prompt budget %d", window, budget)
		}
	}
}

// A thinking model spends its answer's tokens before the first word, so the default is
// wide, held to what the model accepts, and gives way to a number the operator chose.
func TestAnswerTokensIsTheOperatorsOrWhatTheModelAccepts(t *testing.T) {
	for name, tc := range map[string]struct {
		cfg  Config
		want int
	}{
		"nobody chose, a large model": {Config{MaxTokens: defaultMaxTokens, MaxOutputTokens: 262_144}, 32_768},
		"nobody chose, a small model": {Config{MaxTokens: defaultMaxTokens, MaxOutputTokens: 9_830}, 9_830},
		"the operator chose less":     {Config{MaxTokens: 512, MaxTokensConfigured: true, MaxOutputTokens: 262_144}, 512},
		"the operator chose too much": {Config{MaxTokens: 40_000, MaxTokensConfigured: true, MaxOutputTokens: 9_830}, 40_000},
	} {
		if got := tc.cfg.AnswerTokens(); got != tc.want {
			t.Errorf("%s: %d, want %d", name, got, tc.want)
		}
	}
	small := Config{ContextWindow: 32_768, MaxTokens: defaultMaxTokens, MaxOutputTokens: DerivedMaxOutputTokens(32_768), TotalTimeoutSec: 60}
	if err := small.Validate(); err != nil {
		t.Errorf("the default must not refuse a small model: %v", err)
	}
	small.MaxTokensConfigured = true
	if small.Validate() == nil {
		t.Error("an operator's number above the model's must still be refused")
	}
}
