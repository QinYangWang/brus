package main

import (
	"github.com/QinYangWang/brus/desktop"
	"github.com/QinYangWang/brus/internal/config"
	"log"
	"os"
)

func main() {
	c, close, e := config.Open()
	if e != nil {
		log.Fatal(e)
	}
	defer close()
	host := "Local"
	if os.Getenv("BRUS_URL") != "" {
		host = "Remote"
	}
	if e = desktop.Run(c, host); e != nil {
		log.Print(e)
	}
}
