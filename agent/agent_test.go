package agent_test

import (
	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/tools"
	"os"
	"strings"
	"testing"
)

func TestLoop(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(root+"/x", []byte("original"), 0600)
	e := agent.Engine{Providers: map[string]ai.Provider{"fake": ai.Fake{}}, Tools: tools.Files()}
	var m []ai.Message
	for _, s := range []string{"write x no", "read x"} {
		var err error
		m, err = e.Run(t.Context(), root, "fake", append(m, ai.Message{Role: "user", Content: s}), func(string) error { return nil }, nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(m) != 8 || !strings.Contains(m[2].Content, "denied") || m[6].Content != "original" {
		t.Fatal(m)
	}
}
