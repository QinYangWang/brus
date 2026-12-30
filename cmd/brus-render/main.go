// Command brus-render exports the MyGo plugins/render animated welcome screen
// videos (Light & Dark themes) and a showcase image of the Brus dog logo and
// Capy-style customizable bot avatars.
package main

import (
	"context"
	"flag"
	"fmt"
	"image/png"
	"os"
	"path/filepath"

	"github.com/QinYangWang/brus/components/dogart"
	"github.com/QinYangWang/brus/desktop"
)

func main() {
	mode := flag.String("mode", "welcome", "render mode: welcome or audit")
	outDir := flag.String("out", "artifacts", "output directory for rendered videos, stills, or motion audit report")
	flag.Parse()

	if *mode == "audit" {
		report, err := desktop.RunMotionAudit(desktop.MotionAuditOptions{OutDir: *outDir})
		if err != nil {
			fmt.Fprintf(os.Stderr, "motion audit: %v\n", err)
			os.Exit(1)
		}
		fmt.Print(report.Summary())
		if !report.Passed {
			os.Exit(1)
		}
		return
	}

	if err := os.MkdirAll(*outDir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "mkdir %s: %v\n", *outDir, err)
		os.Exit(1)
	}

	ctx := context.Background()
	for _, mode := range []struct {
		name string
		dark bool
	}{
		{"light", false},
		{"dark", true},
	} {
		mp4Path := filepath.Join(*outDir, fmt.Sprintf("brus-welcome-%s.mp4", mode.name))
		fmt.Printf("Rendering %s...\n", mp4Path)
		if err := dogart.RenderWelcomeVideo(ctx, mode.dark, mp4Path); err != nil {
			fmt.Fprintf(os.Stderr, "render %s: %v\n", mp4Path, err)
			os.Exit(1)
		}

		still, err := dogart.RenderWelcomeStill(mode.dark, 24, true)
		if err != nil {
			fmt.Fprintf(os.Stderr, "still %s: %v\n", mode.name, err)
			os.Exit(1)
		}
		pngPath := filepath.Join(*outDir, fmt.Sprintf("brus-welcome-still-%s.png", mode.name))
		f, err := os.Create(pngPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "create %s: %v\n", pngPath, err)
			os.Exit(1)
		}
		_ = png.Encode(f, still)
		_ = f.Close()
	}
	fmt.Println("Done.")
}
