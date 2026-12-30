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
	diff       durable.GitFileChange
	diffErr    error
	file       durable.WorkspaceFile
	fileErr    error
	commit     durable.GitCommitResult
	commitErr  error
	gotWS      string
	gotPath    string
	gotReq     durable.GitCommitRequest
	commitCall int
	diffCall   int
	fileCall   int
}

func (b *stubGitBackend) WorkspaceGitStatus(_ context.Context, ws string) (durable.GitStatus, error) {
	b.gotWS = ws
	return b.status, nil
}

func (b *stubGitBackend) WorkspaceGitDiff(_ context.Context, ws, path string) (durable.GitFileChange, error) {
	b.diffCall++
	b.gotWS = ws
	b.gotPath = path
	if b.diffErr != nil {
		return durable.GitFileChange{}, b.diffErr
	}
	return b.diff, nil
}

func (b *stubGitBackend) WorkspaceReadFile(_ context.Context, ws, path string) (durable.WorkspaceFile, error) {
	b.fileCall++
	b.gotWS = ws
	b.gotPath = path
	if b.fileErr != nil {
		return durable.WorkspaceFile{}, b.fileErr
	}
	return b.file, nil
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
		diff:   durable.GitFileChange{Path: "a.go", Status: "M", Added: 2, Deleted: 1, Original: "old\n", Proposed: "new1\nnew2\n"},
		file:   durable.WorkspaceFile{Path: "a.go", Content: "new1\nnew2\n", Size: 10},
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

	rec = gitRequest(h, "owner", "/v1/workspaces/git/diff", `{"workspace":"demo","path":"a.go"}`)
	if rec.Code != 200 || backend.gotWS != "demo" || backend.gotPath != "a.go" {
		t.Fatalf("diff: code=%d ws=%q path=%q body=%s", rec.Code, backend.gotWS, backend.gotPath, rec.Body.String())
	}
	var diff durable.GitFileChange
	if err := json.Unmarshal(rec.Body.Bytes(), &diff); err != nil || diff.Path != "a.go" || diff.Proposed != "new1\nnew2\n" {
		t.Fatalf("diff decode: %+v err=%v", diff, err)
	}

	rec = gitRequest(h, "owner", "/v1/workspaces/git/file", `{"workspace":"demo","path":"a.go"}`)
	if rec.Code != 200 || backend.gotWS != "demo" || backend.gotPath != "a.go" {
		t.Fatalf("file: code=%d ws=%q path=%q body=%s", rec.Code, backend.gotWS, backend.gotPath, rec.Body.String())
	}
	var wf durable.WorkspaceFile
	if err := json.Unmarshal(rec.Body.Bytes(), &wf); err != nil || wf.Path != "a.go" || wf.Content != "new1\nnew2\n" || wf.Size != 10 {
		t.Fatalf("file decode: %+v err=%v", wf, err)
	}

	rec = gitRequest(h, "owner", "/v1/workspaces/git/commit", `{"workspace":"demo","message":"feat: x","paths":["a.go"]}`)
	if rec.Code != 200 || backend.gotReq.Message != "feat: x" || len(backend.gotReq.Paths) != 1 || backend.gotReq.Paths[0] != "a.go" {
		t.Fatalf("commit: code=%d req=%+v body=%s", rec.Code, backend.gotReq, rec.Body.String())
	}
	var res durable.GitCommitResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.CommitSHA != "abc123" {
		t.Fatalf("commit decode: %+v err=%v", res, err)
	}

	for _, route := range []string{"/v1/workspaces/git/status", "/v1/workspaces/git/diff", "/v1/workspaces/git/file", "/v1/workspaces/git/commit"} {
		if rec := gitRequest(h, "guest", route, `{"workspace":"demo","path":"a.go","message":"x"}`); rec.Code != 403 {
			t.Fatalf("observer %s status=%d", route, rec.Code)
		}
		if rec := gitRequest(h, "", route, `{"workspace":"demo","path":"a.go","message":"x"}`); rec.Code != 401 {
			t.Fatalf("unauthenticated %s status=%d", route, rec.Code)
		}
	}
	if backend.commitCall != 1 || backend.diffCall != 1 || backend.fileCall != 1 {
		t.Fatalf("unexpected backend counts commit=%d diff=%d file=%d", backend.commitCall, backend.diffCall, backend.fileCall)
	}

	sh := Handler(scoped{Client: backend}, "owner", "guest")
	for _, route := range []string{"/v1/workspaces/git/status", "/v1/workspaces/git/diff", "/v1/workspaces/git/file", "/v1/workspaces/git/commit"} {
		if rec := gitRequest(sh, "owner", route, `{"workspace":"demo","path":"a.go","message":"x"}`); rec.Code != 403 {
			t.Fatalf("scoped %s code=%d", route, rec.Code)
		}
	}

	plain := Handler(struct{ client.Client }{}, "owner", "guest")
	for _, route := range []string{"/v1/workspaces/git/status", "/v1/workspaces/git/diff", "/v1/workspaces/git/file", "/v1/workspaces/git/commit"} {
		if rec := gitRequest(plain, "owner", route, `{"workspace":"demo","path":"a.go","message":"x"}`); rec.Code != 404 {
			t.Fatalf("non-git backend %s=%d", route, rec.Code)
		}
	}

	backend.commitErr = errors.New("nothing to commit")
	if rec := gitRequest(h, "owner", "/v1/workspaces/git/commit", `{"workspace":"demo","message":"x"}`); rec.Code != 409 {
		t.Fatalf("rejected commit code=%d", rec.Code)
	}
	backend.diffErr = errors.New("invalid workspace path")
	if rec := gitRequest(h, "owner", "/v1/workspaces/git/diff", `{"workspace":"demo","path":"../escape"}`); rec.Code != 409 {
		t.Fatalf("rejected diff code=%d", rec.Code)
	}
	backend.fileErr = errors.New("file not found")
	if rec := gitRequest(h, "owner", "/v1/workspaces/git/file", `{"workspace":"demo","path":"missing.go"}`); rec.Code != 409 {
		t.Fatalf("rejected file code=%d", rec.Code)
	}
}
