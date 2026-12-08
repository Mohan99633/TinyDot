package backend

import (
	"slices"
	"testing"
)

func TestDecodeRankScores(t *testing.T) {
	scores, err := decodeRankScores([]byte("-0.1000000\r\n0.7500000\r\n\r\n"), 2)
	if err != nil || !slices.Equal(scores, []float64{-.1, .75}) {
		t.Fatalf("scores: %v, error: %v", scores, err)
	}
	for _, input := range []string{"0.5\n", "NaN\n0.5", "Inf\n0.5", "0.5 0.9\n0.7", "0.1\n0.2\n0.3"} {
		if _, err := decodeRankScores([]byte(input), 2); err == nil {
			t.Errorf("accepted invalid scores %q", input)
		}
	}
}
