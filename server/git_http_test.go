package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/durable"
)

type stubGitBackend struct {
	client.Client
	status     durable.GitStatus
	commit     durable.GitCommitResult
	commitErr  error
	gotWS      string
	gotReq     durable.GitCommitRequest
	commitCall int
}

func (b *stubGitBackend) WorkspaceGitStatus(_ context.Context, ws string) (durable.GitStatus, error) {
	b.gotWS = ws
	return b.status, nil
}

func (b *stubGitBackend) WorkspaceGitCommit(_ context.Context, ws string, req durable.GitCommitRequest) (durable.GitCommitResult, error) {
	b.commitCall++
	b.gotWS = ws
	b.gotReq = req
	if b.commitErr != nil {
		return durable.GitCommitResult{}, b.commitErr
	}
	return b.commit, nil
}

func gitRequest(h http.Handler, token, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestWorkspaceGitHTTPRoutes(t *testing.T) {
	backend := &stubGitBackend{
		status: durable.GitStatus{IsRepo: true, Branch: "main", Files: []durable.GitFileChange{{Path: "a.go", Status: "M", Added: 2}}},
		commit: durable.GitCommitResult{CommitSHA: "abc123", Branch: "main"},
	}
	h := Handler(backend, "owner", "guest")

	rec := gitRequest(h, "owner", "/v1/workspaces/git/status", `{"workspace":"demo"}`)
	if rec.Code != 200 || backend.gotWS != "demo" {
		t.Fatalf("status: code=%d ws=%q", rec.Code, backend.gotWS)
	}
	var st durable.GitStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil || !st.IsRepo || st.Branch != "main" {
		t.Fatalf("status decode: %+v err=%v", st, err)
	}

	rec = gitRequest(h, "owner", "/v1/workspaces/git/commit", `{"workspace":"demo","message":"feat: x","paths":["a.go"]}`)
	if rec.Code != 200 || backend.gotReq.Message != "feat: x" || len(backend.gotReq.Paths) != 1 || backend.gotReq.Paths[0] != "a.go" {
		t.Fatalf("commit: code=%d req=%+v body=%s", rec.Code, backend.gotReq, rec.Body.String())
	}
	var res durable.GitCommitResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.CommitSHA != "abc123" {
		t.Fatalf("commit decode: %+v err=%v", res, err)
	}

	// Observer writes are rejected before reaching the backend; missing token gets 401.
	if rec := gitRequest(h, "guest", "/v1/workspaces/git/commit", `{"workspace":"demo","message":"x"}`); rec.Code != 403 {
		t.Fatalf("observer commit status=%d", rec.Code)
	}
	if rec := gitRequest(h, "", "/v1/workspaces/git/status", `{"workspace":"demo"}`); rec.Code != 401 {
		t.Fatalf("unauthenticated status=%d", rec.Code)
	}
	if backend.commitCall != 1 {
		t.Fatalf("backend commit called %d times, want 1", backend.commitCall)
	}

	// Scoped tokens cannot read or commit git state (403).
	sh := Handler(scoped{Client: backend}, "owner", "guest")
	if rec := gitRequest(sh, "owner", "/v1/workspaces/git/status", `{"workspace":"demo"}`); rec.Code != 403 {
		t.Fatalf("scoped status code=%d", rec.Code)
	}
	if rec := gitRequest(sh, "owner", "/v1/workspaces/git/commit", `{"workspace":"demo","message":"x"}`); rec.Code != 403 {
		t.Fatalf("scoped commit code=%d", rec.Code)
	}

	// Backends without WorkspaceGitClient return 404.
	plain := Handler(struct{ client.Client }{}, "owner", "guest")
	if rec := gitRequest(plain, "owner", "/v1/workspaces/git/status", `{"workspace":"demo"}`); rec.Code != 404 {
		t.Fatalf("non-git backend status=%d", rec.Code)
	}
	if rec := gitRequest(plain, "owner", "/v1/workspaces/git/commit", `{"workspace":"demo","message":"x"}`); rec.Code != 404 {
		t.Fatalf("non-git backend commit=%d", rec.Code)
	}

	// Rejected commit (e.g. dirty index conflict) surfaces as 409.
	backend.commitErr = errors.New("nothing to commit")
	if rec := gitRequest(h, "owner", "/v1/workspaces/git/commit", `{"workspace":"demo","message":"x"}`); rec.Code != 409 {
		t.Fatalf("rejected commit code=%d", rec.Code)
	}
}
