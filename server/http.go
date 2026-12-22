package server

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/durable"
	"net/http"
	"strconv"
	"time"
)

func Handler(c client.Client, token, observer string) http.Handler {
	mux := http.NewServeMux()
	type W = http.ResponseWriter
	type R = *http.Request
	reply := func(w W) func(any, error) {
		return func(v any, e error) {
			if e != nil {
				http.Error(w, "request rejected", 409)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(v)
		}
	}
	read := func(w W, r R, v any) bool {
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v) != nil {
			http.Error(w, "invalid JSON", 400)
			return false
		}
		return true
	}
	mux.HandleFunc("GET /v1/health", func(w W, r R) { reply(w)("ok", nil) })
	mux.HandleFunc("GET /v1/info", func(w W, r R) { reply(w)(c.Info(r.Context())) })
	mux.HandleFunc("GET /v1/workspaces", func(w W, r R) { i, e := c.Info(r.Context()); reply(w)(i.Workspaces, e) })
	mux.HandleFunc("GET /v1/sessions", func(w W, r R) { reply(w)(c.List(r.Context())) })
	mux.HandleFunc("POST /v1/sessions", func(w W, r R) {
		var v durable.Session
		if read(w, r, &v) {
			reply(w)(c.Create(r.Context(), v))
		}
	})
	mux.HandleFunc("GET /v1/sessions/{id}", func(w W, r R) { snap, e := c.Snapshot(r.Context(), r.PathValue("id"), 0); reply(w)(snap.Session, e) })
	mux.HandleFunc("POST /v1/sessions/{id}/fork", func(w W, r R) {
		var title string
		if read(w, r, &title) {
			reply(w)(c.Fork(r.Context(), r.PathValue("id"), title))
		}
	})
	mux.HandleFunc("GET /v1/sessions/{id}/snapshot", func(w W, r R) {
		b, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
		reply(w)(c.Snapshot(r.Context(), r.PathValue("id"), b))
	})
	mux.HandleFunc("POST /v1/sessions/{id}/submissions", func(w W, r R) {
		var v client.Submission
		if read(w, r, &v) {
			reply(w)(c.Schedule(r.Context(), r.PathValue("id"), v))
		}
	})
	mux.HandleFunc("POST /v1/runs/{id}/cancel", func(w W, r R) { reply(w)(true, c.Abort(r.Context(), r.PathValue("id"))) })
	mux.HandleFunc("POST /v1/approvals/{id}/decision", func(w W, r R) {
		var a bool
		if read(w, r, &a) {
			reply(w)(true, c.Decide(r.Context(), r.PathValue("id"), a))
		}
	})
	mux.HandleFunc("GET /v1/sessions/{id}/events", func(w W, r R) {
		seq, _ := strconv.ParseInt(r.Header.Get("Last-Event-ID"), 10, 64)
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		rc := http.NewResponseController(w)
		rc.Flush()
		c.Watch(r.Context(), r.PathValue("id"), seq, func(v durable.Event) error {
			rc.SetWriteDeadline(time.Now().Add(15 * time.Second))
			b, _ := json.Marshal(v)
			if _, e := fmt.Fprintf(w, "id: %d\ndata: %s\n\n", v.Sequence, b); e != nil {
				return e
			}
			return rc.Flush()
		})
	})
	return http.HandlerFunc(func(w W, r R) {
		match := func(k string) bool {
			return k != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+k)) == 1
		}
		if !match(token) {
			if !match(observer) {
				http.Error(w, "unauthorized", 401)
				return
			}
			if r.Method != "GET" {
				http.Error(w, "observer", 403)
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}
