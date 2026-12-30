package client

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/QinYangWang/brus/durable"
)

var (
	_ WorkspaceGitClient = (*durable.Runtime)(nil)
	_ WorkspaceGitClient = Remote{}
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRemoteWorkspaceGit(t *testing.T) {
	oldTransport := transport
	t.Cleanup(func() { transport = oldTransport })

	var gotPaths []string
	failNext := false
	transport = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		gotPaths = append(gotPaths, req.Method+" "+req.URL.Path)
		if req.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("missing auth header: %q", req.Header.Get("Authorization"))
		}
		if failNext {
			return &http.Response{StatusCode: 409, Status: "409 Conflict", Body: io.NopCloser(bytes.NewReader([]byte("request rejected")))}, nil
		}
		body, _ := io.ReadAll(req.Body)
		var out any
		switch req.URL.Path {
		case "/v1/workspaces/git/status":
			var in map[string]string
			if err := json.Unmarshal(body, &in); err != nil || in["workspace"] != "demo" {
				t.Errorf("status body: %s err=%v", body, err)
			}
			out = durable.GitStatus{IsRepo: true, Branch: "main"}
		case "/v1/workspaces/git/diff":
			var in map[string]string
			if err := json.Unmarshal(body, &in); err != nil || in["workspace"] != "demo" || in["path"] != "src/a.go" {
				t.Errorf("diff body: %s err=%v", body, err)
			}
			out = durable.GitFileChange{Path: "src/a.go", Status: "M", Added: 2, Deleted: 1, Original: "old\n", Proposed: "new1\nnew2\n"}
		case "/v1/workspaces/git/file":
			var in map[string]string
			if err := json.Unmarshal(body, &in); err != nil || in["workspace"] != "demo" || in["path"] != "src/a.go" {
				t.Errorf("file body: %s err=%v", body, err)
			}
			out = durable.WorkspaceFile{Path: "src/a.go", Content: "package src\n", Size: 12}
		case "/v1/workspaces/git/commit":
			var in struct {
				Workspace string
				Message   string
				Paths     []string
			}
			if err := json.Unmarshal(body, &in); err != nil || in.Workspace != "demo" || in.Message != "msg" || len(in.Paths) != 1 {
				t.Errorf("commit body: %s err=%v", body, err)
			}
			out = durable.GitCommitResult{CommitSHA: "deadbeef", Branch: "main"}
		default:
			t.Errorf("unexpected path %s", req.URL.Path)
			return &http.Response{StatusCode: 404, Status: "404 Not Found", Body: io.NopCloser(bytes.NewReader(nil))}, nil
		}
		b, _ := json.Marshal(out)
		return &http.Response{StatusCode: 200, Status: "200 OK", Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(bytes.NewReader(b))}, nil
	})}

	r := Remote{URL: "http://brus.invalid", Token: "secret"}
	ctx := context.Background()
	st, err := r.WorkspaceGitStatus(ctx, "demo")
	if err != nil || !st.IsRepo || st.Branch != "main" {
		t.Fatalf("status: %+v err=%v", st, err)
	}
	diff, err := r.WorkspaceGitDiff(ctx, "demo", "src/a.go")
	if err != nil || diff.Path != "src/a.go" || diff.Status != "M" || diff.Original != "old\n" || diff.Proposed != "new1\nnew2\n" {
		t.Fatalf("diff: %+v err=%v", diff, err)
	}
	wf, err := r.WorkspaceReadFile(ctx, "demo", "src/a.go")
	if err != nil || wf.Path != "src/a.go" || wf.Content != "package src\n" || wf.Size != 12 {
		t.Fatalf("file: %+v err=%v", wf, err)
	}
	res, err := r.WorkspaceGitCommit(ctx, "demo", durable.GitCommitRequest{Message: "msg", Paths: []string{"a.go"}})
	if err != nil || res.CommitSHA != "deadbeef" {
		t.Fatalf("commit: %+v err=%v", res, err)
	}

	failNext = true
	if _, err := r.WorkspaceGitDiff(ctx, "demo", "../escape"); err == nil {
		t.Fatal("expected error on 409 diff response")
	}
	if _, err := r.WorkspaceReadFile(ctx, "demo", "../escape"); err == nil {
		t.Fatal("expected error on 409 file response")
	}

	wantPaths := []string{
		"POST /v1/workspaces/git/status",
		"POST /v1/workspaces/git/diff",
		"POST /v1/workspaces/git/file",
		"POST /v1/workspaces/git/commit",
		"POST /v1/workspaces/git/diff",
		"POST /v1/workspaces/git/file",
	}
	if len(gotPaths) != len(wantPaths) {
		t.Fatalf("requests=%v, want %v", gotPaths, wantPaths)
	}
	for i, w := range wantPaths {
		if gotPaths[i] != w {
			t.Fatalf("request[%d]=%q, want %q", i, gotPaths[i], w)
		}
	}
}
