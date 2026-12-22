// Package desktop renders the same client in embedded and remote modes.
package desktop

import (
	"context"
	"crypto/rand"
	"fmt"
	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"strings"
)

type app struct {
	c                   client.Client
	win                 *mygo.Window
	ctx                 context.Context
	cancel              context.CancelFunc
	info                durable.Info
	sessions            []durable.Session
	snap                durable.Snapshot
	list                ui.ListState
	sidebar             ui.ListState
	input, notice, host string
	workspace, model    int
	busy, inspect       bool
	epoch               int
}

func Run(c client.Client, host string) error {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	a := &app{ctx: ctx, c: c, host: host, inspect: true}
	mygo.App.WhenReady(func() {
		a.win = mygo.NewWindow(mygo.WindowOptions{Title: "Brus", Width: 1150, Height: 780, Content: ui.View(a.view)})
		a.load("", "", nil)
	})
	return mygo.App.Run()
}

// Each selection owns exactly one watch. Ignore callbacks queued for an older selection.
func (a *app) load(id, prompt string, action func(context.Context) error) {
	if a.busy {
		return
	}
	a.busy = true
	a.notice = ""
	a.epoch++
	epoch := a.epoch
	if a.cancel != nil {
		a.cancel()
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.cancel = cancel
	var spec durable.Session
	if prompt != "" && id == "" {
		spec = durable.Session{Workspace: a.info.Workspaces[a.workspace], Model: a.info.Models[a.model], Title: string([]rune(prompt)[:min(25, len([]rune(prompt)))])}
	}
	go func() {
		update := func(fn func()) {
			if ctx.Err() == nil {
				a.win.Update(func() {
					if epoch == a.epoch {
						fn()
					}
				})
			}
		}
		fail := func(e error) { update(func() { a.notice = e.Error(); a.busy = false }) }
		if action != nil {
			if e := action(ctx); e != nil {
				fail(e)
				return
			}
		}
		if prompt != "" {
			var e error
			if id == "" {
				id, e = a.c.Create(ctx, spec)
				if e != nil {
					fail(e)
					return
				}
			}
			if _, e = a.c.Submit(ctx, id, rand.Text(), prompt); e != nil {
				fail(e)
				return
			}
			update(func() { a.input = "" })
		}
		info, e := a.c.Info(ctx)
		if e != nil {
			fail(e)
			return
		}
		refresh := func() (int64, error) {
			sessions, e := a.c.List(ctx)
			if e != nil {
				return 0, e
			}
			var snap durable.Snapshot
			if id != "" {
				snap, e = a.c.Snapshot(ctx, id, 0)
				if e != nil {
					return 0, e
				}
			}
			seq := snap.Sequence
			update(func() {
				if a.snap.Session.ID != id {
					a.list = ui.ListState{}
				}
				a.info = info
				a.sessions = sessions
				a.snap = snap
				a.busy = false
				if a.workspace >= len(info.Workspaces) {
					a.workspace = 0
				}
				if a.model >= len(info.Models) {
					a.model = 0
				}
			})
			return seq, nil
		}
		seq, e := refresh()
		if e != nil {
			fail(e)
			return
		}
		if id == "" {
			return
		}
		e = a.c.Watch(ctx, id, seq, func(v durable.Event) error {
			if v.Sequence <= seq {
				return nil
			}
			switch v.Type {
			case "message.delta":
				update(func() { a.snap.Partial += v.Data })
			case "message.started", "message.completed", "run.started", "run.completed", "run.cancelled", "run.failed", "tool.completed", "tool.failed", "approval.requested", "tool.unknown", "approval.resolved":
				var err error
				seq, err = refresh()
				if err != nil {
					return err
				}
			}
			if v.Type == "run.failed" {
				update(func() { a.notice = v.Data })
			}
			return nil
		})
		if e != nil {
			fail(e)
		}
	}()
}
func (a *app) view(c *ui.Context) {
	t := c.Theme()
	s := a.snap.Session
	active := s.Status == "running" || a.snap.Approval != ""
	a.list.FollowEnd = true
	ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
		ui.Column(c).Width(228).HeightPercent(100).Padding(16).Background(t.Surface).Gap(13).Children(func() {
			ui.Text(c, "Brus").Bold().FontSize(25)
			ui.Text(c, a.host).TextColor(t.TextMuted)
			if ui.PrimaryButton(c, "＋  New session").Disabled(a.busy).Clicked() {
				a.input = ""
				a.load("", "", nil)
			}
			ui.Text(c, "SESSIONS").FontSize(11).TextColor(t.TextMuted)
			ui.List(c, &a.sidebar, len(a.sessions), func(i int) {
				item := a.sessions[i]
				ui.Column(c).Gap(4).Children(func() {
					if ui.Button(c.Key(item.ID), item.Title).Disabled(a.busy).Clicked() {
						a.input = ""
						a.load(item.ID, "", nil)
					}
					ui.Text(c, item.Workspace+"   ·   "+item.Status).FontSize(12).TextColor(t.TextMuted)
				})
			}).Grow(1).Gap(14)
			if ui.Button(c, "Refresh").Disabled(a.busy).Clicked() {
				a.load(s.ID, "", nil)
			}
		})
		ui.Column(c).Grow(1).HeightPercent(100).MinWidth(0).Gap(14).Padding(20).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				title := s.Title
				if title == "" {
					title = "New session"
				}
				ui.Text(c, title).Bold().FontSize(18).Grow(1)
				if len(a.snap.Entries) >= 100 && !active && ui.Button(c, "Earlier").Disabled(a.busy).Clicked() {
					a.earlier()
				}
				if ui.Button(c, "Details").Clicked() {
					a.inspect = !a.inspect
				}
			})
			count := len(a.snap.Entries)
			if a.snap.Partial != "" {
				count++
			}
			if count == 0 {
				ui.Text(c, "What would you like to work on?").FontSize(24).Bold().Margin(ui.Auto)
			}
			ui.List(c, &a.list, count, func(i int) {
				if i == len(a.snap.Entries) {
					markdown.Stream(c, a.snap.Partial, nil)
					return
				}
				m := a.snap.Entries[i].Message
				ui.Column(c).Gap(7).Children(func() {
					ui.Text(c, strings.ToUpper(m.Role)).TextColor(t.TextMuted).FontSize(11).Bold()
					for _, call := range m.Calls {
						ui.Text(c, call.Function.Name+"  "+call.Function.Arguments).Selectable().Background(t.Surface).Padding(10).Radius(8)
					}
					if m.Role == "assistant" {
						markdown.View(c, m.Content, nil)
					} else {
						ui.Text(c, m.Content).Selectable()
					}
				})
			}).Grow(1).Gap(22)
			if a.notice != "" {
				ui.Text(c, a.notice).Selectable()
			}
			if task := a.snap.Approval; task != "" {
				label := "Approve once"
				if s.Status == "unknown" {
					label = "I verified the effect"
				}
				ui.Scroll(c).MaxHeight(148).Children(func() { ui.Text(c, a.snap.Arguments).Selectable() })
				ui.Row(c).Gap(8).Children(func() {
					for _, yes := range []bool{true, false} {
						if !yes {
							label = "Reject"
						}
						if ui.Button(c, label).Disabled(a.busy).Clicked() {
							a.load(s.ID, "", func(ctx context.Context) error { return a.c.Decide(ctx, task, yes) })
						}
					}
				})
			}
			ready := len(a.info.Models) > 0 && len(a.info.Workspaces) > 0
			if s.ID == "" && ready {
				ui.Row(c).Gap(10).Children(func() {
					ui.Segmented(c, &a.workspace, a.info.Workspaces...).Label("Workspace")
					ui.Segmented(c, &a.model, a.info.Models...).Label("Model")
				})
			}
			ui.TextArea(c, &a.input).Height(94).Placeholder("Ask Brus…   Offline demo: read README.md")
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "⌘ / Ctrl + Enter").TextColor(t.TextMuted)
				ui.Spacer(c)
				if active {
					if ui.Button(c, "Stop").Disabled(a.busy).Clicked() {
						a.load(s.ID, "", func(ctx context.Context) error { return a.c.Abort(ctx, s.Run) })
					}
				} else {
					enabled := ready && !a.busy && strings.TrimSpace(a.input) != ""
					if (ui.PrimaryButton(c, "Send").Disabled(!enabled).Clicked() || c.Shortcut(ui.Cmd, ui.KeyEnter)) && enabled {
						a.load(s.ID, a.input, nil)
					}
				}
			})
		})
		if a.inspect && s.ID != "" {
			ui.Column(c).Width(218).HeightPercent(100).Padding(18).Gap(14).Background(t.Surface).Children(func() {
				ui.Text(c, "Run details").Bold()
				for _, v := range []string{s.Workspace, s.Model, s.Status, s.Run, fmt.Sprintf("Event  %d", a.snap.Sequence)} {
					ui.Text(c, v).Selectable()
				}
				total := 0
				for _, v := range a.snap.Entries {
					total += v.Tokens
				}
				ui.Textf(c, "%d tokens · page", total)
			})
		}
	})
}

// Fetch older entries only on demand. Discard a page if a new run arrived.
func (a *app) earlier() {
	id, seq, before := a.snap.Session.ID, a.snap.Sequence, a.snap.Entries[0].ID
	epoch := a.epoch
	a.busy = true
	go func() {
		page, err := a.c.Snapshot(a.ctx, id, before)
		a.win.Update(func() {
			if epoch != a.epoch {
				return
			}
			a.busy = false
			if err != nil {
				a.notice = err.Error()
				return
			}
			if seq != a.snap.Sequence {
				return
			}
			if len(page.Entries) == 0 {
				a.notice = "Start of session"
				return
			}
			a.snap.Entries = append(page.Entries, a.snap.Entries...)
			a.list.ScrollTo(0, ui.Start)
		})
	}()
}
