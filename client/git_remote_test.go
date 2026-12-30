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

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRemoteWorkspaceGit(t *testing.T) {
	oldTransport := transport
	t.Cleanup(func() { transport = oldTransport })

	var gotPaths []string
	transport = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		gotPaths = append(gotPaths, req.Method+" "+req.URL.Path)
		if req.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("missing auth header: %q", req.Header.Get("Authorization"))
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
	st, err := r.WorkspaceGitStatus(context.Background(), "demo")
	if err != nil || !st.IsRepo || st.Branch != "main" {
		t.Fatalf("status: %+v err=%v", st, err)
	}
	res, err := r.WorkspaceGitCommit(context.Background(), "demo", durable.GitCommitRequest{Message: "msg", Paths: []string{"a.go"}})
	if err != nil || res.CommitSHA != "deadbeef" {
		t.Fatalf("commit: %+v err=%v", res, err)
	}
	if len(gotPaths) != 2 || gotPaths[0] != "POST /v1/workspaces/git/status" || gotPaths[1] != "POST /v1/workspaces/git/commit" {
		t.Fatalf("requests: %v", gotPaths)
	}
}
