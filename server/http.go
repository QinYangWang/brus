package server

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/durable"
	"net/http"
	"strconv"
	"strings"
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
	matches := func(r R, k string) bool {
		return k != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+k)) == 1
	}
	mux.HandleFunc("GET /v1/info", func(w W, r R) {
		info, err := c.Info(r.Context())
		if _, scopedCall := c.(interface{ scopedMarker() }); scopedCall || !matches(r, token) {
			info.ModelProviders = nil
		}
		reply(w)(info, err)
	})
	mux.HandleFunc("GET /v1/workspaces", func(w W, r R) { i, e := c.Info(r.Context()); reply(w)(i.Workspaces, e) })
	wc, isWC := c.(client.WorkspacesClient)
	mux.HandleFunc("POST /v1/workspaces", func(w W, r R) {
		var in struct{ Name, Root string }
		if _, scopedCall := c.(interface{ scopedMarker() }); scopedCall {
			http.Error(w, "scope denied", 403)
			return
		}
		if !isWC {
			http.NotFound(w, r)
			return
		}
		if read(w, r, &in) {
			reply(w)(wc.AddWorkspace(r.Context(), in.Name, in.Root))
		}
	})
	mux.HandleFunc("POST /v1/workspaces/remove", func(w W, r R) {
		var in struct{ Name string }
		if _, scopedCall := c.(interface{ scopedMarker() }); scopedCall {
			http.Error(w, "scope denied", 403)
			return
		}
		if !isWC {
			http.NotFound(w, r)
			return
		}
		if read(w, r, &in) {
			reply(w)(wc.RemoveWorkspace(r.Context(), in.Name))
		}
	})
	gc, isGit := c.(client.WorkspaceGitClient)
	allowGit := func(w W) bool {
		if _, scopedCall := c.(interface{ scopedMarker() }); scopedCall {
			http.Error(w, "scope denied", 403)
			return false
		}
		if !isGit {
			http.Error(w, "not found", http.StatusNotFound)
			return false
		}
		return true
	}
	mux.HandleFunc("POST /v1/workspaces/git/status", func(w W, r R) {
		var in struct{ Workspace string }
		if allowGit(w) && read(w, r, &in) {
			reply(w)(gc.WorkspaceGitStatus(r.Context(), in.Workspace))
		}
	})
	mux.HandleFunc("POST /v1/workspaces/git/diff", func(w W, r R) {
		var in struct{ Workspace, Path string }
		if allowGit(w) && read(w, r, &in) {
			reply(w)(gc.WorkspaceGitDiff(r.Context(), in.Workspace, in.Path))
		}
	})
	mux.HandleFunc("POST /v1/workspaces/git/file", func(w W, r R) {
		var in struct{ Workspace, Path string }
		if allowGit(w) && read(w, r, &in) {
			reply(w)(gc.WorkspaceReadFile(r.Context(), in.Workspace, in.Path))
		}
	})
	mux.HandleFunc("POST /v1/workspaces/git/commit", func(w W, r R) {
		var in struct {
			Workspace string
			Message   string
			Paths     []string
		}
		if allowGit(w) && read(w, r, &in) {
			reply(w)(gc.WorkspaceGitCommit(r.Context(), in.Workspace, durable.GitCommitRequest{Message: in.Message, Paths: in.Paths}))
		}
	})
	mux.HandleFunc("GET /v1/sessions", func(w W, r R) { reply(w)(c.List(r.Context())) })
	mux.HandleFunc("POST /v1/sessions", func(w W, r R) {
		var v durable.Session
		if read(w, r, &v) {
			reply(w)(c.Create(r.Context(), v))
		}
	})
	mux.HandleFunc("GET /v1/sessions/{id}", func(w W, r R) { snap, e := c.Snapshot(r.Context(), r.PathValue("id"), 0); reply(w)(snap.Session, e) })
	sc, isSC := c.(client.SessionsClient)
	mux.HandleFunc("POST /v1/sessions/{id}/title", func(w W, r R) {
		var in struct{ Title string }
		if !isSC {
			http.NotFound(w, r)
			return
		}
		if read(w, r, &in) {
			reply(w)(true, sc.RenameSession(r.Context(), r.PathValue("id"), in.Title))
		}
	})
	mux.HandleFunc("POST /v1/sessions/{id}/delete", func(w W, r R) {
		if _, scopedCall := c.(interface{ scopedMarker() }); scopedCall {
			http.Error(w, "scope denied", 403)
			return
		}
		if !isSC {
			http.NotFound(w, r)
			return
		}
		reply(w)(true, sc.DeleteSession(r.Context(), r.PathValue("id")))
	})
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
	mux.HandleFunc("POST /v1/sessions/{id}/processes/{task}/stop", func(w W, r R) {
		processes, ok := c.(client.ProcessClient)
		if !ok {
			http.NotFound(w, r)
			return
		}
		reply(w)(true, processes.StopProcess(r.Context(), r.PathValue("id"), r.PathValue("task")))
	})
	mux.HandleFunc("POST /v1/sessions/{id}/submissions", func(w W, r R) {
		var v client.Submission
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 34<<20)).Decode(&v) != nil {
			http.Error(w, "invalid submission", 400)
			return
		}
		reply(w)(c.Schedule(r.Context(), r.PathValue("id"), v))
	})
	mux.HandleFunc("POST /v1/sessions/{id}/mode", func(w W, r R) {
		var in struct{ Mode string }
		mc, ok := c.(client.SessionModeClient)
		if !ok {
			http.NotFound(w, r)
			return
		}
		if read(w, r, &in) {
			reply(w)(true, mc.SetSessionMode(r.Context(), r.PathValue("id"), in.Mode))
		}
	})
	mux.HandleFunc("POST /v1/sessions/{id}/action", func(w W, r R) {
		actions, ok := c.(client.SessionActions)
		if _, scoped := c.(interface{ scopedMarker() }); scoped || !ok {
			http.Error(w, "unavailable", 403)
			return
		}
		var req durable.SessionActionRequest
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 48<<20)).Decode(&req) != nil {
			http.Error(w, "invalid action", 400)
			return
		}
		reply(w)(actions.SessionAction(r.Context(), r.PathValue("id"), req))
	})
	mux.HandleFunc("POST /v1/sessions/{id}/queue", func(w W, r R) {
		queue, ok := c.(client.QueueClient)
		if _, scoped := c.(interface{ scopedMarker() }); scoped || !ok {
			http.Error(w, "unavailable", 403)
			return
		}
		var req durable.QueueRequest
		if read(w, r, &req) {
			reply(w)(queue.QueuedInput(r.Context(), r.PathValue("id"), req))
		}
	})
	tc, isTC := c.(client.TreeClient)
	mux.HandleFunc("GET /v1/sessions/{id}/branches", func(w W, r R) {
		if !isTC {
			http.NotFound(w, r)
			return
		}
		reply(w)(tc.Branches(r.Context(), r.PathValue("id")))
	})
	mux.HandleFunc("POST /v1/sessions/{id}/branch", func(w W, r R) {
		var in struct{ EntryID int64 }
		if !isTC {
			http.NotFound(w, r)
			return
		}
		if read(w, r, &in) {
			reply(w)(true, tc.SwitchBranch(r.Context(), r.PathValue("id"), in.EntryID))
		}
	})
	mux.HandleFunc("GET /v1/sessions/{id}/state", func(w W, r R) {
		if !isTC {
			http.NotFound(w, r)
			return
		}
		reply(w)(tc.BranchState(r.Context(), r.PathValue("id")))
	})
	mux.HandleFunc("POST /v1/runs/{id}/cancel", func(w W, r R) { reply(w)(true, c.Abort(r.Context(), r.PathValue("id"))) })
	mux.HandleFunc("POST /v1/approvals/{id}/decision", func(w W, r R) {
		var a bool
		if read(w, r, &a) {
			reply(w)(true, c.Decide(r.Context(), r.PathValue("id"), a))
		}
	})
	qc, isQC := c.(client.QuestionsClient)
	mux.HandleFunc("POST /v1/questions/{id}/answer", func(w W, r R) {
		var in struct{ Answer string }
		if !isQC {
			http.NotFound(w, r)
			return
		}
		if read(w, r, &in) {
			reply(w)(true, qc.Answer(r.Context(), r.PathValue("id"), in.Answer))
		}
	})
	// Provider configuration requires an owner token (never observer or scoped grants).
	pc, isPC := c.(client.ProvidersClient)
	denyScoped := func(w W, r R) bool {
		if _, scopedCall := c.(interface{ scopedMarker() }); scopedCall {
			http.Error(w, "scope denied", 403)
			return false
		}
		if !isPC {
			http.NotFound(w, r)
			return false
		}
		return true
	}
	mux.HandleFunc("GET /v1/providers", func(w W, r R) {
		if denyScoped(w, r) {
			reply(w)(pc.Providers(r.Context()))
		}
	})
	mux.HandleFunc("GET /v1/providers/catalog", func(w W, r R) {
		if denyScoped(w, r) {
			reply(w)(pc.SubscriptionCatalog(r.Context()))
		}
	})
	mux.HandleFunc("POST /v1/providers", func(w W, r R) {
		var in durable.ProviderInput
		if read(w, r, &in) && denyScoped(w, r) {
			reply(w)(pc.AddProvider(r.Context(), in))
		}
	})
	mux.HandleFunc("POST /v1/providers/remove", func(w W, r R) {
		var in struct{ ID string }
		if read(w, r, &in) && denyScoped(w, r) {
			reply(w)(pc.RemoveProvider(r.Context(), in.ID))
		}
	})
	mux.HandleFunc("POST /v1/providers/models/set", func(w W, r R) {
		var in struct {
			ID     string
			Models []string
		}
		if read(w, r, &in) && denyScoped(w, r) {
			reply(w)(pc.SetProviderModels(r.Context(), in.ID, in.Models))
		}
	})
	mux.HandleFunc("POST /v1/providers/subscription/token", func(w W, r R) {
		var in struct{ Catalog, Token string }
		if read(w, r, &in) && denyScoped(w, r) {
			reply(w)(pc.AddSubscriptionToken(r.Context(), in.Catalog, in.Token))
		}
	})
	mux.HandleFunc("POST /v1/providers/subscription/import", func(w W, r R) {
		var in struct{ Catalog string }
		if read(w, r, &in) && denyScoped(w, r) {
			reply(w)(pc.ImportProviderSubscription(r.Context(), in.Catalog))
		}
	})
	mux.HandleFunc("POST /v1/providers/login/start", func(w W, r R) {
		var in struct{ Catalog string }
		if read(w, r, &in) && denyScoped(w, r) {
			reply(w)(pc.StartProviderLogin(r.Context(), in.Catalog))
		}
	})
	mux.HandleFunc("POST /v1/providers/login/status", func(w W, r R) {
		var in struct{ ID string }
		if read(w, r, &in) && denyScoped(w, r) {
			reply(w)(pc.ProviderLoginStatus(r.Context(), in.ID))
		}
	})
	mux.HandleFunc("POST /v1/providers/login/complete", func(w W, r R) {
		var in struct{ ID, Code string }
		if read(w, r, &in) && denyScoped(w, r) {
			reply(w)(pc.CompleteProviderLogin(r.Context(), in.ID, in.Code))
		}
	})
	mux.HandleFunc("POST /v1/providers/models", func(w W, r R) {
		var in struct{ BaseURL, Key string }
		if read(w, r, &in) && denyScoped(w, r) {
			reply(w)(pc.FetchProviderModels(r.Context(), in.BaseURL, in.Key))
		}
	})
	stc, isSTC := c.(client.SettingsClient)
	denyScopedSettings := func(w W, r R) bool {
		if _, scopedCall := c.(interface{ scopedMarker() }); scopedCall {
			http.Error(w, "scope denied", 403)
			return false
		}
		if !isSTC {
			http.NotFound(w, r)
			return false
		}
		return true
	}
	mux.HandleFunc("GET /v1/settings", func(w W, r R) {
		if denyScopedSettings(w, r) {
			reply(w)(stc.Settings(r.Context()))
		}
	})
	mux.HandleFunc("POST /v1/settings", func(w W, r R) {
		var in durable.RuntimeSettings
		if read(w, r, &in) && denyScopedSettings(w, r) {
			reply(w)(stc.UpdateSettings(r.Context(), in))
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
		observerCall := !matches(r, token) && matches(r, observer)
		if observerCall && (strings.HasPrefix(r.URL.Path, "/v1/providers") || strings.HasPrefix(r.URL.Path, "/v1/settings")) {
			http.Error(w, "observer", 403)
			return
		}
		if !matches(r, token) {
			if !matches(r, observer) {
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
