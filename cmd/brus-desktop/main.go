package main

import (
	"flag"
	"log"
	"os"
	"sort"
	"time"

	"github.com/QinYangWang/brus/desktop"
	"github.com/QinYangWang/brus/internal/config"
	"github.com/egoist/mygo"
)

func main() {
	smoke := flag.Bool("smoke", false, "open a native desktop window briefly and exit")
	flag.Parse()
	if e := run(*smoke); e != nil {
		log.Fatal(e)
	}
}
func run(smoke bool) error {

	host := "Local"
	if os.Getenv("BRUS_URL") != "" {
		host = "Remote"
	}
	targets := []desktop.Target{{Name: host}}
	servers, err := config.Servers()
	if err != nil {
		return err
	}
	for name, remote := range servers {
		targets = append(targets, desktop.Target{Name: name, Client: remote})
	}
	rest := targets[1:]
	sort.Slice(rest, func(i, j int) bool { return rest[i].Name < rest[j].Name })
	if smoke {
		mygo.App.WhenReady(func() { time.AfterFunc(2*time.Second, mygo.App.Quit) })
	}
	c, close, e := config.Open()
	if e != nil {
		return e
	}
	defer close()
	targets[0].Client = c
	return desktop.RunTargets(targets)
}
