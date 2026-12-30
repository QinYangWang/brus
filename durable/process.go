package durable

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/tools"
)

// Keep bounded raw data in memory. Persistent events contain lifecycle metadata.
const outputCap = 2 << 20

type outputLog struct {
	mu sync.Mutex
	job
	data    bytes.Buffer
	dropped int
	cancel  context.CancelFunc
	done    chan struct{}
}

func (l *outputLog) append(p []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := min(len(p), outputCap-l.data.Len())
	l.data.Write(p[:n])
	l.dropped += len(p) - n
}

type outputCache struct {
	mu   sync.Mutex
	logs []*outputLog
}

func (c *outputCache) save(l *outputLog) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.logs) >= 32 {
		for i, old := range c.logs {
			if old.done != nil {
				select {
				case <-old.done:
				default:
					continue
				}
			}
			c.logs = append(c.logs[:i], c.logs[i+1:]...)
			break
		}
	}
	if len(c.logs) >= 32 {
		return errors.New("output capacity reached")
	}
	c.logs = append(c.logs, l)
	return nil
}

func (c *outputCache) lookup(session, id string) *outputLog {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, l := range c.logs {
		if l.Session == session && l.ID == id {
			return l
		}
	}
	return nil
}

func (c *outputCache) cancelRun(run string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, l := range c.logs {
		if l.Run == run && l.cancel != nil {
			l.cancel()
		}
	}
}

func extractFailureLines(data string, maxBytes int) string {
	var out strings.Builder
	for _, line := range strings.Split(data, "\n") {
		if strings.Contains(line, "FAIL") || strings.Contains(line, "error:") || strings.Contains(line, "panic:") || strings.HasPrefix(line, "ERROR") || strings.Contains(line, " failed,") {
			fmt.Fprintln(&out, clipText(line, 500))
			if out.Len() >= maxBytes {
				break
			}
		}
	}
	return strings.TrimRight(out.String(), "\n")
}

func outputSummary(data string) string {
	if fails := extractFailureLines(data, 3000); fails != "" {
		return fails
	}
	return clipText(data, 2000)
}

func clipText(text string, n int) string {
	if len(text) <= n {
		return text
	}
	for n > 0 && !utf8.RuneStart(text[n]) {
		n--
	}
	return text[:n] + "…"
}

func isSelfBoundedTool(name string) bool {
	switch name {
	case "process", "output", "read", "grep", "glob", "list", "code", "git_status", "git_diff", "context", "tools_search":
		return true
	}
	return false
}

func (r *Runtime) bindRuntime(ctx context.Context, s step) (context.Context, *outputLog) {
	l := &outputLog{job: s.job}
	var patch func(context.Context) (string, error)
	if s.policy == agent.Verify && s.approved == 1 {
		patch = func(ctx context.Context) (string, error) { return r.applyApproved(ctx, s) }
	}
	ctx = tools.WithRuntime(ctx, tools.RuntimeHooks{
		Patch:   patch,
		Capture: l.append,
		Start:   func(ctx context.Context, root, raw string) (string, error) { return r.startProcess(ctx, s, root, raw) },
		Query:   func(ctx context.Context, name, raw string) (string, error) { return r.queryRuntime(ctx, s, name, raw) },
	})
	return ctx, l
}

func (r *Runtime) formatToolOutput(l *outputLog, name, text string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if isSelfBoundedTool(name) {
		return text
	}
	if name == "bash" {
		if l.data.Len() == 0 || (l.data.Len() <= 8192 && !strings.Contains(text, "[truncated")) {
			return text
		}
		if err := r.outputs.save(l); err != nil {
			return text + "\n[output storage full]"
		}
		data := l.data.String()
		// Keep bash's informative head+tail window intact instead of collapsing to a 2 KB head preview,
		// and surface any failure markers that fell into the omitted middle section.
		var missingFails []string
		if fails := extractFailureLines(data, 2000); fails != "" {
			for _, fl := range strings.Split(fails, "\n") {
				if fl != "" && !strings.Contains(text, fl) {
					missingFails = append(missingFails, fl)
				}
			}
		}
		body := text
		if len(missingFails) > 0 {
			body += "\n[omitted middle failure lines]\n" + strings.Join(missingFails, "\n")
		}
		return fmt.Sprintf("%s\n[output id=%s bytes=%d dropped=%d; use output search/read/tail]", body, l.ID, len(data), l.dropped)
	}
	if l.data.Len() == 0 && len(text) > 24576 {
		l.data.WriteString(text)
	}
	if l.data.Len() == 0 || (l.data.Len() <= 8192 && len(text) <= 24576 && !strings.Contains(text, "[truncated")) {
		return text
	}
	if err := r.outputs.save(l); err != nil {
		return clipText(text, 8000) + "\n[output storage full]"
	}
	data := l.data.String()
	if l.data.Len() > 8192 || len(text) > 24576 || strings.Contains(text, "[truncated") {
		summary := outputSummary(data)
		if strings.HasPrefix(text, "error:") {
			summary = clipText(text, 250) + "\n" + summary
		}
		if i := strings.LastIndex(text, "[exit_code="); i >= 0 && len(text)-i < 100 {
			summary += "\n" + text[i:]
		}
		text = summary
	}
	return fmt.Sprintf("%s\n[output id=%s bytes=%d dropped=%d; use output read/search/tail]", text, l.ID, len(data), l.dropped)
}

func sessionProcesses(t *sql.Tx, sessionID string) ([]Process, error) {
	rows, err := t.Query(`SELECT p.task, p.status,
		CASE WHEN json_valid(t.input) THEN coalesce(json_extract(t.input,'$.arguments.command'),'') ELSE '' END
		FROM process p JOIN task t ON t.id=p.task JOIN run r ON r.id=t.run
		WHERE r.session=? ORDER BY p.rowid DESC`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var processes []Process
	for rows.Next() {
		var p Process
		if err := rows.Scan(&p.ID, &p.Status, &p.Command); err != nil {
			return nil, err
		}
		processes = append(processes, p)
	}
	return processes, rows.Err()
}

func (r *Runtime) StopProcess(ctx context.Context, sessionID, taskID string) error {
	const query = `SELECT p.status FROM process p JOIN task t ON t.id=p.task
		JOIN run r ON r.id=t.run WHERE r.session=? AND p.task=?`
	var status string
	if err := r.db.QueryRowContext(ctx, query, sessionID, taskID).Scan(&status); err != nil {
		return err
	}
	if status != "running" {
		return nil
	}
	if l := r.outputs.lookup(sessionID, taskID); l != nil && l.cancel != nil && l.done != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
		l.cancel()
		select {
		case <-l.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err := r.db.QueryRowContext(ctx, query, sessionID, taskID).Scan(&status); err != nil {
		return err
	}
	if status == "running" {
		return errors.New("process is still running")
	}
	return nil
}

func (r *Runtime) startProcess(ctx context.Context, s step, root, raw string) (string, error) {
	bg, cancel := context.WithCancel(r.ctx)
	l := &outputLog{job: s.job, cancel: cancel, done: make(chan struct{})}
	if err := r.outputs.save(l); err != nil {
		cancel()
		return "", err
	}
	err := r.tx(ctx, func(t *sql.Tx) error {
		var active int
		if e := t.QueryRow("SELECT count(*) FROM process p JOIN task t ON t.id=p.task WHERE p.status='running' AND t.run=?", s.Run).Scan(&active); e != nil {
			return e
		}
		if active >= 4 {
			return errors.New("at most 4 active jobs per run")
		}
		res, e := t.Exec("INSERT INTO process(task,status) SELECT id,'running' FROM task WHERE id=? AND state='running'", s.ID)
		if e != nil {
			return e
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return context.Canceled
		}
		return s.event(t, "process.started", s.ID)
	})
	if err != nil {
		close(l.done)
		cancel()
		return "", err
	}
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		defer close(l.done)
		defer cancel()
		code, duration, timedOut := 0, int64(0), false
		bg = tools.WithRuntime(bg, tools.RuntimeHooks{Capture: l.append, Exit: func(c int, elapsed int64, timeout bool) { code, duration, timedOut = c, elapsed, timeout }})
		bash := tools.Builtins(tools.Options{})["bash"]
		res := bash.ExecuteCall(bg, root, raw, nil)
		status := "completed"
		switch {
		case r.ctx.Err() != nil:
			return
		case bg.Err() != nil:
			status = "stopped"
		case timedOut:
			status = "timed_out"
		case res.IsError || code != 0:
			status = "failed"
		}
		result := fmt.Sprintf("%s [exit_code=%d duration_ms=%d]", status, code, duration)
		if err := r.tx(r.ctx, func(t *sql.Tx) error { return processDone(t, s.job, status, result) }); err != nil && r.ctx.Err() == nil {
			slog.Error("process completion commit failed; restart for recovery", "task", s.ID)
		}
		r.notify()
	}()
	return "started job id=" + s.ID + "; continue other work. Completion is delivered automatically.", nil
}

func processDone(t *sql.Tx, j job, status, result string) error {
	if _, err := t.Exec("UPDATE process SET status=?,result=? WHERE task=?", status, result, j.ID); err != nil {
		return err
	}
	if err := j.event(t, "process."+status, result); err != nil {
		return err
	}
	return notifyParent(t, j, "process:"+j.ID, "[Background job "+j.ID+" "+result+". Use process logs for output.]")
}

func notifyParent(t *sql.Tx, j job, key, msg string) error {
	if _, e := t.Exec("INSERT OR IGNORE INTO steering(session,key,run,prompt) SELECT session,?,id,? FROM run WHERE id=? AND finished IS NULL", key, msg, j.Run); e != nil {
		return e
	}
	if _, e := t.Exec("UPDATE task SET state='pending' WHERE run=? AND state='awaiting'", j.Run); e != nil {
		return e
	}
	return syncRunStatus(t, j.Run)
}

func recoverProcesses(t *sql.Tx) error {
	rows, err := t.Query("SELECT p.task,t.run,r.session FROM process p JOIN task t ON t.id=p.task JOIN run r ON r.id=t.run WHERE p.status='running'")
	if err != nil {
		return err
	}
	defer rows.Close()
	var jobs []job
	for rows.Next() {
		var j job
		if e := rows.Scan(&j.ID, &j.Run, &j.Session); e != nil {
			return e
		}
		jobs = append(jobs, j)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	runIDs := map[string]bool{}
	for _, j := range jobs {
		if e := processDone(t, j, "interrupted", "interrupted; inspect effects before restarting"); e != nil {
			return e
		}
		runIDs[j.Run] = true
	}
	for runID := range runIDs {
		if e := syncRunStatus(t, runID); e != nil {
			return e
		}
	}
	return nil
}

func (r *Runtime) queryRuntime(ctx context.Context, s step, name, raw string) (string, error) {
	var a struct {
		Action, ID, Pattern, Query     string
		Cursor, Offset, Limit, Timeout int
	}
	if err := json.Unmarshal([]byte(raw), &a); err != nil {
		return "", err
	}
	if name == "workspace" {
		if a.Action != "list" && (a.Action != "rollback" || s.approved != 1 || s.policy != agent.Verify) {
			return "", errors.New("rollback requires an approved checkpoint")
		}
		if a.Action == "list" {
			return r.listChanges(ctx, s)
		}
		return r.applyApproved(ctx, s)
	}
	if name == "context" {
		return r.contextQuery(ctx, s, a.Action, a.Query)
	}
	if name == "tools_search" {
		return r.loadGroup(ctx, s, a.Query)
	}
	if name == "process" && a.Action == "list" {
		rows, e := r.db.QueryContext(ctx, "SELECT p.task,p.status FROM process p JOIN task t ON p.task=t.id JOIN run r ON r.id=t.run WHERE r.session=? ORDER BY t.rowid DESC LIMIT 32", s.Session)
		if e != nil {
			return "", e
		}
		defer rows.Close()
		var b strings.Builder
		for rows.Next() {
			var id, status string
			if err := rows.Scan(&id, &status); err != nil {
				return "", err
			}
			fmt.Fprintln(&b, id, status)
		}
		return b.String(), rows.Err()
	}
	l := r.outputs.lookup(s.Session, a.ID)
	if name == "process" {
		if l != nil && l.done != nil {
			switch a.Action {
			case "stop":
				l.cancel()
				a.Timeout = 3
				fallthrough
			case "wait":
				select {
				case <-l.done:
				case <-time.After(time.Duration(max(1, min(20, a.Timeout))) * time.Second):
				case <-ctx.Done():
					return "", ctx.Err()
				}
			}
		}
		if a.Action != "logs" && a.Action != "status" && a.Action != "wait" && a.Action != "stop" {
			return "", errors.New("invalid process action")
		}
		if a.Action != "logs" {
			var status string
			e := r.db.QueryRowContext(ctx, "SELECT coalesce(nullif(result,''),p.status) FROM process p JOIN task t ON t.id=p.task JOIN run r ON r.id=t.run WHERE r.session=? AND p.task=?", s.Session, a.ID).Scan(&status)
			return status, e
		}
		if l == nil || l.done == nil {
			return "", errors.New("job logs unavailable")
		}
		a.Offset = a.Cursor
		a.Action = "read"
	}
	if l == nil {
		return "", errors.New("unknown or expired output id")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	data := l.data.String()
	if a.Limit <= 0 {
		a.Limit = 4096
	}
	a.Limit = min(a.Limit, 24576)
	start := max(0, min(a.Offset, len(data)))
	switch a.Action {
	case "info":
		return fmt.Sprintf("bytes=%d dropped=%d", len(data), l.dropped), nil
	case "summary":
		return outputSummary(data), nil
	case "search":
		if a.Pattern == "" {
			return "", errors.New("pattern required")
		}
		pos := strings.Index(data[start:], a.Pattern)
		if pos < 0 {
			return "no match in captured output", nil
		}
		start += pos
	case "tail":
		start = max(0, len(data)-a.Limit)
	case "read":
	default:
		return "", errors.New("invalid output action")
	}
	for start < len(data) && !utf8.RuneStart(data[start]) {
		start++
	}
	end := min(len(data), start+a.Limit)
	for end < len(data) && !utf8.RuneStart(data[end]) {
		end++
	}
	return fmt.Sprintf("[cursor=%d next=%d bytes=%d dropped=%d]\n%s", start, end, len(data), l.dropped, data[start:end]), nil
}
