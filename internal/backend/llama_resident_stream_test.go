package backend

import (
	"strings"
	"testing"
)

func TestResidentCompletionRequiresFinalEvent(t *testing.T) {
	for _, body := range []string{
		"data: {\"content\":\"partial\",\"stop\":false}\n\n",
		"data: {\"content\":\"invalid\",\"stop\":true}\n\n",
		"data: {\"error\":{\"message\":\"failed\"}}\n\n",
	} {
		if _, err := readResidentCompletion(strings.NewReader(body), TextRequest{}); err == nil {
			t.Fatalf("accepted an incomplete stream %q", body)
		}
	}
}
