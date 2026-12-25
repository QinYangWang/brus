package server

import (
	"context"
	"crypto/subtle"
	"errors"
	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/durable"
	"net/http"
	"slices"
)

type Grant struct {
	Token                string
	Observer             bool
	Workspaces, Sessions []string
}
type scoped struct {
	client.Client
	Grant
}

func (s scoped) scopedMarker() {}

var denied = errors.New("scope denied")

func (s scoped) allows(v durable.Session) bool {
	return slices.Contains(s.Workspaces, v.Workspace) && (len(s.Sessions) == 0 || slices.Contains(s.Sessions, v.ID))
}
func (s scoped) Info(c context.Context) (durable.Info, error) {
	i, e := s.Client.Info(c)
	i.Workspaces = slices.DeleteFunc(i.Workspaces, func(w string) bool { return !slices.Contains(s.Workspaces, w) })
	return i, e
}
func (s scoped) List(c context.Context) ([]durable.Session, error) {
	v, e := s.Client.List(c)
	return slices.DeleteFunc(v, func(v durable.Session) bool { return !s.allows(v) }), e
}
func (s scoped) Create(c context.Context, v durable.Session) (string, error) {
	if len(s.Sessions) > 0 || !s.allows(v) || v.Mode == "write" || v.Mode == "trust" {
		return "", denied
	}
	return s.Client.Create(c, v)
}
func (s scoped) check(c context.Context, id string) error {
	all, e := s.List(c)
	if e != nil {
		return e
	}
	for _, v := range all {
		if v.ID == id {
			return nil
		}
	}
	return denied
}
func (s scoped) Snapshot(c context.Context, id string, b int64) (durable.Snapshot, error) {
	if e := s.check(c, id); e != nil {
		return durable.Snapshot{}, e
	}
	return s.Client.Snapshot(c, id, b)
}
func (s scoped) Watch(c context.Context, id string, n int64, send func(durable.Event) error) error {
	if e := s.check(c, id); e != nil {
		return e
	}
	return s.Client.Watch(c, id, n, send)
}
func (s scoped) Submit(c context.Context, id, k, p string) (string, error) {
	return s.Schedule(c, id, durable.Submission{Key: k, Prompt: p})
}
func (s scoped) Schedule(c context.Context, id string, v durable.Submission) (string, error) {
	if e := s.check(c, id); e != nil {
		return "", e
	}
	return s.Client.Schedule(c, id, v)
}
func (s scoped) Fork(c context.Context, id, title string) (string, error) {
	if len(s.Sessions) > 0 || s.check(c, id) != nil {
		return "", denied
	}
	return s.Client.Fork(c, id, title)
}
func (s scoped) RenameSession(c context.Context, id, title string) error {
	if err := s.check(c, id); err != nil {
		return err
	}
	sc, ok := s.Client.(client.SessionsClient)
	if !ok {
		return denied
	}
	return sc.RenameSession(c, id, title)
}
func (s scoped) DeleteSession(context.Context, string) error {
	return denied
}
func (s scoped) Abort(c context.Context, id string) error { return s.control(c, id, false, false) }
func (s scoped) Decide(c context.Context, id string, yes bool) error {
	return s.control(c, id, true, yes)
}
func (s scoped) SetSessionMode(c context.Context, id, mode string) error {
	if mode == "write" || mode == "trust" {
		return denied
	}
	if err := s.check(c, id); err != nil {
		return err
	}
	mc, ok := s.Client.(client.SessionModeClient)
	if !ok {
		return denied
	}
	return mc.SetSessionMode(c, id, mode)
}
func (s scoped) Answer(c context.Context, id, answer string) error {
	all, e := s.List(c)
	if e != nil {
		return e
	}
	for _, item := range all {
		v, e := s.Client.Snapshot(c, item.ID, 0)
		if e != nil {
			return e
		}
		if v.Question != nil && id != "" && v.Question.TaskID == id {
			qc, ok := s.Client.(client.QuestionsClient)
			if !ok {
				return denied
			}
			return qc.Answer(c, id, answer)
		}
	}
	return denied
}
func (s scoped) Branches(c context.Context, id string) ([]durable.BranchInfo, error) {
	if err := s.check(c, id); err != nil {
		return nil, err
	}
	tc, ok := s.Client.(client.TreeClient)
	if !ok {
		return nil, denied
	}
	return tc.Branches(c, id)
}
func (s scoped) SwitchBranch(c context.Context, id string, entryID int64) error {
	if err := s.check(c, id); err != nil {
		return err
	}
	tc, ok := s.Client.(client.TreeClient)
	if !ok {
		return denied
	}
	return tc.SwitchBranch(c, id, entryID)
}
func (s scoped) BranchState(c context.Context, id string) (durable.BranchState, error) {
	if err := s.check(c, id); err != nil {
		return durable.BranchState{}, err
	}
	tc, ok := s.Client.(client.TreeClient)
	if !ok {
		return durable.BranchState{}, denied
	}
	return tc.BranchState(c, id)
}
func (s scoped) Delivery(c context.Context, id string) (durable.DeliveryView, error) {
	if err := s.check(c, id); err != nil {
		return durable.DeliveryView{}, err
	}
	dc, ok := s.Client.(client.DeliveryClient)
	if !ok {
		return durable.DeliveryView{}, denied
	}
	return dc.Delivery(c, id)
}
func (s scoped) LandDelivery(context.Context, string) (durable.DeliveryView, error) {
	return durable.DeliveryView{}, denied
}
func (s scoped) DiscardDelivery(context.Context, string) error {
	return denied
}
func (s scoped) control(c context.Context, id string, approval, yes bool) error {
	all, e := s.List(c)
	if e != nil {
		return e
	}
	for _, item := range all {
		if !approval && item.Run == id {
			return s.Client.Abort(c, id)
		}
		v, e := s.Client.Snapshot(c, item.ID, 0)
		if e != nil {
			return e
		}
		if approval && id != "" && v.Approval == id {
			return s.Client.Decide(c, id, yes)
		}
		for _, task := range v.Tasks {
			if !approval && task.Kind == "submission" && task.ID == id {
				return s.Client.Abort(c, id)
			}
		}
	}
	return denied
}
func WithGrants(c client.Client, token, observer string, grants []Grant) http.Handler {
	base := Handler(c, token, observer)
	handlers := make([]http.Handler, len(grants))
	for i, g := range grants {
		if g.Observer {
			handlers[i] = Handler(scoped{c, g}, "", g.Token)
		} else {
			handlers[i] = Handler(scoped{c, g}, g.Token, "")
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for i, g := range grants {
			if len(g.Token) >= 16 && subtle.ConstantTimeCompare([]byte("Bearer "+g.Token), []byte(r.Header.Get("Authorization"))) == 1 {
				handlers[i].ServeHTTP(w, r)
				return
			}
		}
		base.ServeHTTP(w, r)
	})
}
