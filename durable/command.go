package durable

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/QinYangWang/brus/ai"
)

func (r *Runtime) beginCommand(t *sql.Tx, j job, v Submission) error {
	name := "bash"
	if _, ok := r.cfg.Engine.Tools[name]; !ok {
		name = "shell"
	}
	tool, ok := r.cfg.Engine.Tools[name]
	if !ok {
		return errors.New("shell tool unavailable")
	}
	if v.Skill != "" || len(v.Images) > 0 || v.Steer || v.Wake != 0 || (v.Command != "include" && v.Command != "exclude") {
		return errors.New("invalid shell request")
	}
	if _, err := t.Exec("INSERT INTO run(id,session,key,prompt,status) VALUES(?,?,?,?,'running')", j.Run, j.Session, v.Key, v.Prompt); err != nil {
		return err
	}
	if _, err := t.Exec("INSERT INTO workspace_command(run,include_output) VALUES(?,?)", j.Run, v.Command == "include"); err != nil {
		return err
	}
	args, _ := json.Marshal(map[string]string{"command": v.Prompt})
	call := ai.Call{ID: "command:" + j.Run, Type: "function", Function: ai.Function{Name: name, Arguments: string(args)}}
	b, _ := json.Marshal(call)
	if err := j.event(t, "run.started", ""); err != nil {
		return err
	}
	if err := j.event(t, "tool.requested", string(b)); err != nil {
		return err
	}
	return j.queue(t, "tool", string(b), tool.PolicyFor(string(args)))
}

func (j job) finishCommand(t *sql.Tx, out string) error {
	var include bool
	var prompt string
	if err := t.QueryRow("SELECT c.include_output,r.prompt FROM workspace_command c JOIN run r ON r.id=c.run WHERE c.run=?", j.Run).Scan(&include, &prompt); err != nil {
		return err
	}
	if _, err := t.Exec("UPDATE workspace_command SET output=? WHERE run=?", out, j.Run); err != nil {
		return err
	}
	if include {
		label := "[Workspace shell, untrusted output]"
		if shellCommandNotExecuted(out) {
			label = "[Workspace shell, command not executed]"
		}
		msg := ai.Message{Role: "user", Content: label + "\n$ " + prompt + "\n" + out}
		if _, err := j.entryKind(t, "command", msg, 0, ""); err != nil {
			return err
		}
	}
	return j.finish(t, "completed", "")
}

func shellCommandNotExecuted(out string) bool {
	s := strings.TrimSpace(out)
	return strings.HasPrefix(s, "error: permission denied") ||
		strings.HasPrefix(s, "error: blocked: ")
}
