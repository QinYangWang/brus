package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/durable"
	"github.com/QinYangWang/brus/internal/config"
	"os"
	"os/signal"
	"strings"
	"time"
)

func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
func run() error {
	a := os.Args[1:]
	usage := errors.New("brus fork SESSION | schedule SESSION DURATION PROMPT | steer SESSION PROMPT | info | config | list | new TITLE | chat PROMPT | ship [--autonomy autopilot|pr|local] [--verify CMD] [--no-worktree] [--no-verifier] GOAL | land SESSION | discard SESSION | send SESSION PROMPT | show SESSION | events SESSION | approve TASK | deny TASK | cancel RUN")
	if len(a) == 0 {
		return usage
	}
	c, close, e := config.Open()
	if e != nil {
		return e
	}
	defer close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	printJSON := func(v any, e error) error {
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(v)
	}
	switch a[0] {
	case "list":
		return printJSON(c.List(ctx))
	case "info":
		return printJSON(c.Info(ctx))
	case "config":
		sc, ok := c.(client.SettingsClient)
		if !ok {
			return errors.New("settings not supported by this client")
		}
		v, err := sc.Settings(ctx)
		if err != nil {
			return err
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(v)
	}
	if len(a) < 2 {
		return usage
	}
	id := a[1]
	switch a[0] {
	case "fork":
		return printJSON(c.Fork(ctx, id, "Fork · "+id))
	case "schedule", "steer":
		if len(a) < 3 {
			return usage
		}
		v := durable.Submission{Key: rand.Text(), Steer: a[0] == "steer"}
		if !v.Steer {
			if len(a) < 4 {
				return usage
			}
			d, e := time.ParseDuration(a[2])
			if e != nil {
				return e
			}
			v.Wake = time.Now().Add(d).Unix()
			a = a[1:]
		}
		v.Prompt = strings.Join(a[2:], " ")
		return printJSON(c.Schedule(ctx, id, v))
	case "show":
		return printJSON(c.Snapshot(ctx, id, 0))
	case "approve", "deny":
		sessions, err := c.List(ctx)
		if err != nil {
			return err
		}
		for _, s := range sessions {
			if s.Status != "waiting" && s.Status != "unknown" {
				continue
			}
			snap, err := c.Snapshot(ctx, s.ID, 0)
			if err != nil {
				return err
			}
			if snap.Approval != id {
				continue
			}
			if e := c.Decide(ctx, id, a[0] == "approve"); e != nil {
				return e
			}
			return follow(ctx, c, s.ID, s.Run, snap.Sequence)
		}
		return errors.New("no pending approval for this task")
	case "cancel":
		return c.Abort(ctx, id)
	case "land":
		dc, ok := c.(client.DeliveryClient)
		if !ok {
			return errors.New("delivery not supported by this client")
		}
		return printJSON(dc.LandDelivery(ctx, id))
	case "discard":
		dc, ok := c.(client.DeliveryClient)
		if !ok {
			return errors.New("delivery not supported by this client")
		}
		return dc.DiscardDelivery(ctx, id)
	case "ship":
		autonomy := "autopilot"
		verifyCmd := ""
		worktree := true
		requireVerifier := true
		rest := a[1:]
		for len(rest) > 0 && strings.HasPrefix(rest[0], "--") {
			switch rest[0] {
			case "--autonomy":
				if len(rest) < 2 {
					return usage
				}
				autonomy = rest[1]
				rest = rest[2:]
			case "--verify":
				if len(rest) < 2 {
					return usage
				}
				verifyCmd = rest[1]
				rest = rest[2:]
			case "--no-worktree":
				worktree = false
				rest = rest[1:]
			case "--no-verifier":
				requireVerifier = false
				rest = rest[1:]
			default:
				return usage
			}
		}
		goal := strings.TrimSpace(strings.Join(rest, " "))
		if goal == "" {
			return usage
		}
		w, m := os.Getenv("BRUS_WORKSPACE"), os.Getenv("BRUS_MODEL")
		if w == "" || m == "" {
			info, err := c.Info(ctx)
			if err != nil {
				return err
			}
			if w == "" {
				if len(info.Workspaces) == 0 {
					return errors.New("no workspace configured: set BRUS_ROOTS or add a project in brus-desktop")
				}
				w = info.Workspaces[0]
			}
			if m == "" {
				if len(info.Models) == 0 {
					return errors.New("no model configured: set MAGPIE_API_KEY or BRUS_MODEL")
				}
				m = info.Models[0]
			}
		}
		mode := os.Getenv("BRUS_MODE")
		if mode == "" {
			mode = "trust"
		}
		effort := os.Getenv("BRUS_EFFORT")
		if effort == "" {
			if sc, ok := c.(client.SettingsClient); ok {
				if sv, err := sc.Settings(ctx); err == nil {
					effort = sv.Settings.DefaultEffort
				}
			}
		}
		sid, err := c.Create(ctx, durable.Session{Mode: mode, Effort: effort, Title: string([]rune(goal)[:min(40, len([]rune(goal)))]), Workspace: w, Model: m})
		if err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "session", sid)
		snap, err := c.Snapshot(ctx, sid, 0)
		if err != nil {
			return err
		}
		key := os.Getenv("BRUS_KEY")
		if key == "" {
			key = rand.Text()
		}
		runID, err := c.Schedule(ctx, sid, durable.Submission{
			Key:    key,
			Prompt: goal,
			Delivery: &durable.DeliverySpec{
				Autonomy:        autonomy,
				VerifyCmd:       verifyCmd,
				RequireVerifier: requireVerifier,
				Worktree:        worktree,
			},
		})
		if err != nil {
			return err
		}
		if err := follow(ctx, c, sid, runID, snap.Sequence); err != nil {
			return err
		}
		if dc, ok := c.(client.DeliveryClient); ok {
			if dv, err := dc.Delivery(ctx, sid); err == nil {
				return printJSON(dv, nil)
			}
		}
		return nil
	case "events":
		return c.Watch(ctx, id, 0, func(v durable.Event) error { return printJSON(v, nil) })
	case "new", "chat":
		w, m := os.Getenv("BRUS_WORKSPACE"), os.Getenv("BRUS_MODEL")
		if w == "" || m == "" {
			info, err := c.Info(ctx)
			if err != nil {
				return err
			}
			if w == "" {
				if len(info.Workspaces) == 0 {
					return errors.New("no workspace configured: set BRUS_ROOTS or add a project in brus-desktop")
				}
				w = info.Workspaces[0]
			}
			if m == "" {
				if len(info.Models) == 0 {
					return errors.New("no model configured: set MAGPIE_API_KEY or BRUS_MODEL")
				}
				m = info.Models[0]
			}
		}
		mode, effort := os.Getenv("BRUS_MODE"), os.Getenv("BRUS_EFFORT")
		if mode == "" || effort == "" {
			if sc, ok := c.(client.SettingsClient); ok {
				if sv, err := sc.Settings(ctx); err == nil {
					if mode == "" {
						mode = sv.Settings.DefaultMode
					}
					if effort == "" {
						effort = sv.Settings.DefaultEffort
					}
				}
			}
		}
		id, e = c.Create(ctx, durable.Session{Mode: mode, Effort: effort, Title: string([]rune(id)[:min(40, len([]rune(id)))]), Workspace: w, Model: m})
		if e != nil {
			return e
		}
		fmt.Fprintln(os.Stderr, "session", id)
		if a[0] == "new" {
			fmt.Println(id)
			return nil
		}
	case "send":
		if len(a) < 3 {
			return usage
		}
		a = a[1:]
	default:
		return usage
	}
	snap, e := c.Snapshot(ctx, id, 0)
	if e != nil {
		return e
	}
	key := os.Getenv("BRUS_KEY")
	if key == "" {
		key = rand.Text()
	}
	if os.Getenv("BRUS_KEY") != "" {
		snap.Sequence = 0
	}
	run, e := c.Submit(ctx, id, key, strings.Join(a[1:], " "))
	if e != nil {
		return e
	}
	return follow(ctx, c, id, run, snap.Sequence)
}
func follow(ctx context.Context, c client.Client, id, run string, seq int64) error {
	done := errors.New("done")
	e := c.Watch(ctx, id, seq, func(v durable.Event) error {
		if v.Run != run {
			return nil
		}
		switch v.Type {
		case "tool.output", "thinking.delta", "message.delta":
			fmt.Print(v.Data)
		case "plan.updated", "verify.verdict", "worktree.created", "worktree.cleaned", "delivery.ready", "delivery.shipped":
			fmt.Fprintf(os.Stderr, "\n[%s] %s\n", v.Type, v.Data)
		case "run.completed":
			fmt.Println()
			return done
		case "run.failed", "run.cancelled":
			return errors.New(v.Type + " " + v.Data)
		case "approval.requested", "tool.unknown":
			fmt.Println(v.Type, v.Task, v.Data)
			return done
		}
		return nil
	})
	if e == done {
		return nil
	}
	return e
}
