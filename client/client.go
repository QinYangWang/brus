package client

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/QinYangWang/brus/durable"
	"net/http"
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
func (r Remote) Decide(c context.Context, id string, a bool) error {
	return r.do(c, "approvals/"+id+"/decision", a, nil)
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
