package desktop

import "testing"

func TestApplyTemplate(t *testing.T) {
	for body, want := range map[string]string{
		"$1 ${@:2:2} $5":  "one two three ",
		"$ARGUMENTS / $@": "one two three / one two three",
		"Review":          "Review\n\none two three",
		"$$ $2":           "$ two",
	} {
		if got := applyTemplate(body, "one two three"); got != want {
			t.Errorf("%q -> %q", body, got)
		}
	}
}
