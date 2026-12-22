package main

import (
	"context"
	"github.com/QinYangWang/brus/internal/config"
	"github.com/QinYangWang/brus/server"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	key, view := os.Getenv("BRUS_TOKEN"), os.Getenv("BRUS_OBSERVER")
	if len(key) < 16 || key == view || (view != "" && len(view) < 16) {
		log.Fatal("set distinct tokens (16+ characters)")
	}
	r, e := config.Local()
	if e != nil {
		log.Fatal(e)
	}
	defer r.Close()
	s := http.Server{Addr: "127.0.0.1:7331", Handler: server.Handler(r, key, view), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	s.BaseContext = func(net.Listener) context.Context { return ctx }
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		<-ctx.Done()
		deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if s.Shutdown(deadline) != nil {
			s.Close()
		}
	}()
	log.Print(s.Addr)
	if e = s.ListenAndServe(); e != http.ErrServerClosed {
		log.Print(e)
		return
	}
	<-finished
}
