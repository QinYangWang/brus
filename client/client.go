package client

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/QinYangWang/brus/durable"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Client interface {
	Schedule(context.Context, string, durable.Submission) (string, error)
	Fork(context.Context, string, string) (string, error)
	Info(context.Context) (durable.Info, error)
	List(context.Context) ([]durable.Session, error)
	Create(context.Context, durable.Session) (string, error)
	Submit(context.Context, string, string, string) (string, error)
	Snapshot(context.Context, string, int64) (durable.Snapshot, error)
	Watch(context.Context, string, int64, func(durable.Event) error) error
	Abort(context.Context, string) error
	Decide(context.Context, string, bool) error
}

type WorkspacesClient interface {
	AddWorkspace(context.Context, string, string) (durable.Info, error)
	RemoveWorkspace(context.Context, string) (durable.Info, error)
}

type WorkspaceGitClient interface {
	WorkspaceGitStatus(context.Context, string) (durable.GitStatus, error)
	WorkspaceGitDiff(context.Context, string, string) (durable.GitFileChange, error)
	WorkspaceReadFile(context.Context, string, string) (durable.WorkspaceFile, error)
	WorkspaceGitCommit(context.Context, string, durable.GitCommitRequest) (durable.GitCommitResult, error)
}

type SessionsClient interface {
	RenameSession(context.Context, string, string) error
	DeleteSession(context.Context, string) error
}

type SessionModeClient interface {
	SetSessionMode(context.Context, string, string) error
}

type ProcessClient interface {
	StopProcess(ctx context.Context, sessionID, taskID string) error
}

type QuestionsClient interface {
	Answer(context.Context, string, string) error
}

// TreeClient is an optional client extension for cache-first tree sessions
// and SQLite-backed branch state summaries.
type TreeClient interface {
	Branches(context.Context, string) ([]durable.BranchInfo, error)
	SwitchBranch(context.Context, string, int64) error
	BranchState(context.Context, string) (durable.BranchState, error)
}

// SettingsClient is an optional client extension for non-secret runtime settings
// and Beagle guard configuration (owner token required in remote mode).
type SettingsClient interface {
	Settings(context.Context) (durable.SettingsView, error)
	UpdateSettings(context.Context, durable.RuntimeSettings) (durable.SettingsView, error)
}

// ProvidersClient is an optional client extension for Brus-owned provider
// configuration. Providers never receive raw secrets from the runtime.
type ProvidersClient interface {
	Providers(context.Context) ([]durable.ProviderSpec, error)
	AddProvider(context.Context, durable.ProviderInput) ([]durable.ProviderSpec, error)
	RemoveProvider(context.Context, string) ([]durable.ProviderSpec, error)
	SetProviderModels(context.Context, string, []string) ([]durable.ProviderSpec, error)
	AddSubscriptionToken(context.Context, string, string) ([]durable.ProviderSpec, error)
	ImportProviderSubscription(context.Context, string) ([]durable.ProviderSpec, error)
	StartProviderLogin(context.Context, string) (durable.ProviderLogin, error)
	ProviderLoginStatus(context.Context, string) (durable.ProviderLogin, error)
	CompleteProviderLogin(context.Context, string, string) (durable.ProviderLogin, error)
	SubscriptionCatalog(context.Context) ([]durable.SubscriptionCatalogItem, error)
	FetchProviderModels(context.Context, string, string) ([]string, error)
}
type Remote struct {
	URL, Token string
	Status     func(string)
}
type Submission = durable.Submission

func (r Remote) do(ctx context.Context, path string, in, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	b, e := json.Marshal(in)
	if e != nil {
		return e
	}
	method := "GET"
	if in != nil {
		method = "POST"
	}
	req, e := http.NewRequestWithContext(ctx, method, r.URL+"/v1/"+path, bytes.NewReader(b))
	if e != nil {
		return e
	}
	req.Header.Set("Authorization", "Bearer "+r.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, e := transport.Do(req)
	if e != nil {
		return e
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("Brus %s", resp.Status)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

var transport = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (r Remote) Info(c context.Context) (v durable.Info, e error) {
	e = r.do(c, "info", nil, &v)
	return
}
func (r Remote) List(c context.Context) (v []durable.Session, e error) {
	e = r.do(c, "sessions", nil, &v)
	return
}
func (r Remote) Create(c context.Context, s durable.Session) (v string, e error) {
	e = r.do(c, "sessions", s, &v)
	return
}
func (r Remote) Submit(c context.Context, id, k, p string) (v string, e error) {
	e = r.do(c, "sessions/"+id+"/submissions", Submission{Key: k, Prompt: p}, &v)
	return
}
func (r Remote) Snapshot(c context.Context, id string, b int64) (v durable.Snapshot, e error) {
	e = r.do(c, fmt.Sprintf("sessions/%s/snapshot?before=%d", id, b), nil, &v)
	return
}
func (r Remote) Abort(c context.Context, id string) error {
	return r.do(c, "runs/"+id+"/cancel", true, nil)
}
func (r Remote) StopProcess(ctx context.Context, sessionID, taskID string) error {
	return r.do(ctx, "sessions/"+url.PathEscape(sessionID)+"/processes/"+url.PathEscape(taskID)+"/stop", true, nil)
}
func (r Remote) Decide(c context.Context, id string, a bool) error {
	return r.do(c, "approvals/"+id+"/decision", a, nil)
}
func (r Remote) SetSessionMode(c context.Context, id, mode string) error {
	return r.do(c, "sessions/"+id+"/mode", map[string]string{"mode": mode}, nil)
}
func (r Remote) Watch(c context.Context, id string, seq int64, send func(durable.Event) error) error {
	for {
		ctx, cancel := context.WithTimeout(c, 60*time.Second)
		req, e := http.NewRequestWithContext(ctx, "GET", r.URL+"/v1/sessions/"+id+"/events", nil)
		if e != nil {
			cancel()
			return e
		}
		req.Header.Set("Authorization", "Bearer "+r.Token)
		req.Header.Set("Last-Event-ID", fmt.Sprint(seq))
		res, e := transport.Do(req)
		if e == nil {
			if res.StatusCode != 200 {
				res.Body.Close()
				cancel()
				return fmt.Errorf("Brus %s", res.Status)
			}
			if r.Status != nil {
				r.Status("Connected")
			}
			scan := bufio.NewScanner(res.Body)
			scan.Buffer(nil, 8<<20)
			for scan.Scan() {
				line, ok := strings.CutPrefix(scan.Text(), "data: ")
				if !ok {
					continue
				}
				var v durable.Event
				if e = json.Unmarshal([]byte(line), &v); e != nil {
					break
				}
				if v.Sequence <= seq {
					continue
				}
				if e = send(v); e != nil {
					break
				}
				seq = v.Sequence
			}
			res.Body.Close()
			if e != nil {
				cancel()
				return e
			}
		}
		cancel()
		if r.Status != nil && c.Err() == nil {
			r.Status("Reconnecting…")
		}
		select {
		case <-c.Done():
			return c.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (r Remote) Schedule(c context.Context, id string, in durable.Submission) (v string, e error) {
	e = r.do(c, "sessions/"+id+"/submissions", in, &v)
	return
}
func (r Remote) Fork(c context.Context, id, title string) (v string, e error) {
	e = r.do(c, "sessions/"+id+"/fork", title, &v)
	return
}

func (r Remote) Providers(c context.Context) (v []durable.ProviderSpec, e error) {
	e = r.do(c, "providers", nil, &v)
	return
}
func (r Remote) AddProvider(c context.Context, in durable.ProviderInput) (v []durable.ProviderSpec, e error) {
	e = r.do(c, "providers", in, &v)
	return
}
func (r Remote) RemoveProvider(c context.Context, id string) (v []durable.ProviderSpec, e error) {
	e = r.do(c, "providers/remove", map[string]string{"id": id}, &v)
	return
}
func (r Remote) SetProviderModels(c context.Context, id string, models []string) (v []durable.ProviderSpec, e error) {
	e = r.do(c, "providers/models/set", map[string]any{"id": id, "models": models}, &v)
	return
}
func (r Remote) AddSubscriptionToken(c context.Context, catalog, token string) (v []durable.ProviderSpec, e error) {
	e = r.do(c, "providers/subscription/token", map[string]string{"catalog": catalog, "token": token}, &v)
	return
}
func (r Remote) ImportProviderSubscription(c context.Context, catalog string) (v []durable.ProviderSpec, e error) {
	e = r.do(c, "providers/subscription/import", map[string]string{"catalog": catalog}, &v)
	return
}
func (r Remote) StartProviderLogin(c context.Context, catalog string) (v durable.ProviderLogin, e error) {
	e = r.do(c, "providers/login/start", map[string]string{"catalog": catalog}, &v)
	return
}
func (r Remote) ProviderLoginStatus(c context.Context, id string) (v durable.ProviderLogin, e error) {
	e = r.do(c, "providers/login/status", map[string]string{"id": id}, &v)
	return
}
func (r Remote) CompleteProviderLogin(c context.Context, id, code string) (v durable.ProviderLogin, e error) {
	e = r.do(c, "providers/login/complete", map[string]string{"id": id, "code": code}, &v)
	return
}
func (r Remote) SubscriptionCatalog(c context.Context) (v []durable.SubscriptionCatalogItem, e error) {
	e = r.do(c, "providers/catalog", nil, &v)
	return
}
func (r Remote) FetchProviderModels(c context.Context, base, key string) (v []string, e error) {
	e = r.do(c, "providers/models", map[string]string{"baseUrl": base, "key": key}, &v)
	return
}
func (r Remote) AddWorkspace(c context.Context, name, root string) (v durable.Info, e error) {
	e = r.do(c, "workspaces", map[string]string{"name": name, "root": root}, &v)
	return
}
func (r Remote) RemoveWorkspace(c context.Context, name string) (v durable.Info, e error) {
	e = r.do(c, "workspaces/remove", map[string]string{"name": name}, &v)
	return
}
func (r Remote) WorkspaceGitStatus(c context.Context, workspace string) (v durable.GitStatus, e error) {
	e = r.do(c, "workspaces/git/status", map[string]string{"workspace": workspace}, &v)
	return
}
func (r Remote) WorkspaceGitDiff(c context.Context, workspace, path string) (v durable.GitFileChange, e error) {
	e = r.do(c, "workspaces/git/diff", map[string]string{"workspace": workspace, "path": path}, &v)
	return
}
func (r Remote) WorkspaceReadFile(c context.Context, workspace, path string) (v durable.WorkspaceFile, e error) {
	e = r.do(c, "workspaces/git/file", map[string]string{"workspace": workspace, "path": path}, &v)
	return
}
func (r Remote) WorkspaceGitCommit(c context.Context, workspace string, in durable.GitCommitRequest) (v durable.GitCommitResult, e error) {
	e = r.do(c, "workspaces/git/commit", struct {
		Workspace string
		Message   string
		Paths     []string
	}{workspace, in.Message, in.Paths}, &v)
	return
}
func (r Remote) RenameSession(c context.Context, id, title string) error {
	return r.do(c, "sessions/"+id+"/title", map[string]string{"title": title}, nil)
}
func (r Remote) DeleteSession(c context.Context, id string) error {
	return r.do(c, "sessions/"+id+"/delete", true, nil)
}
func (r Remote) Answer(c context.Context, id, answer string) error {
	return r.do(c, "questions/"+id+"/answer", map[string]string{"answer": answer}, nil)
}
func (r Remote) Branches(c context.Context, id string) (v []durable.BranchInfo, e error) {
	e = r.do(c, "sessions/"+id+"/branches", nil, &v)
	return
}
func (r Remote) SwitchBranch(c context.Context, id string, entryID int64) error {
	return r.do(c, "sessions/"+id+"/branch", map[string]int64{"entryId": entryID}, nil)
}
func (r Remote) BranchState(c context.Context, id string) (v durable.BranchState, e error) {
	e = r.do(c, "sessions/"+id+"/state", nil, &v)
	return
}
func (r Remote) Settings(c context.Context) (v durable.SettingsView, e error) {
	e = r.do(c, "settings", nil, &v)
	return
}
func (r Remote) UpdateSettings(c context.Context, in durable.RuntimeSettings) (v durable.SettingsView, e error) {
	e = r.do(c, "settings", in, &v)
	return
}
