package desktop

import (
	"fmt"
	"testing"

	"github.com/QinYangWang/brus/components/theme"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

func makeBenchTreePaths(n int) []string {
	pkgs := []string{"ai", "agent", "client", "components", "desktop", "durable", "internal/config", "internal/uicatalog", "internal/uisite", "server", "tools"}
	subs := []string{"core", "ui", "wire", "store", "model", "render", "testutil", "layout"}
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		p := fmt.Sprintf("%s/%s/file_%04d.go", pkgs[i%len(pkgs)], subs[(i/len(pkgs))%len(subs)], i)
		out = append(out, p)
	}
	return out
}

func BenchmarkSideFileTreeMount2000(b *testing.B) {
	tree := makeBenchTreePaths(2000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		a := &app{
			host:     "Local",
			chosen:   true,
			sideOpen: true,
			sideTab:  "files",
			sideTabs: []string{"files"},
			sideGit: &durable.GitStatus{
				IsRepo: true,
				Branch: "main",
				Tree:   tree,
			},
		}
		a.init()
		v := ui.NewTester(func() {
			theme.Apply(theme.Light)
			a.sidePanel(func() float32 { return 680 })
		}, 680, 860)
		v.Frame()
		if len(v.Texts()) == 0 {
			b.Fatal("empty frame")
		}
	}
}

func BenchmarkSideFileTreeBump2000(b *testing.B) {
	tree := makeBenchTreePaths(2000)
	a := &app{
		host:     "Local",
		chosen:   true,
		sideOpen: true,
		sideTab:  "files",
		sideTabs: []string{"files"},
		sideGit: &durable.GitStatus{
			IsRepo: true,
			Branch: "main",
			Tree:   tree,
		},
	}
	a.init()
	v := ui.NewTester(func() {
		theme.Apply(theme.Light)
		a.sidePanel(func() float32 { return 680 })
	}, 680, 860)
	v.Frame()
	if len(v.Texts()) == 0 {
		b.Fatal("empty frame")
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		a.bump()
		v.Frame()
	}
}
