package durable

import (
	"testing"

	"github.com/QinYangWang/brus/tools"
)

func TestSnapshotDelegateTaskMeta(t *testing.T) {
	c := config(t)
	c.Workers = 1
	c.Engine.Tools["delegate"] = tools.Delegate()
	r := start(t, c)
	defer r.Close()
	id := session(t, r)
	if _, e := r.Submit(t.Context(), id, "meta-one", "delegate read demo"); e != nil {
		t.Fatal(e)
	}
	s := wait(t, r, id, "completed")

	delegateCallID := ""
	for _, entry := range s.Entries {
		for _, call := range entry.Message.Calls {
			if call.Function.Name == "delegate" {
				delegateCallID = call.ID
			}
		}
	}
	if delegateCallID == "" {
		t.Fatalf("expected delegate call in entries: %+v", s.Entries)
	}

	var childTask *Task
	modelTasks := 0
	for i := range s.Tasks {
		task := &s.Tasks[i]
		if task.Child != "" {
			childTask = task
		}
		if task.Kind == "model" {
			modelTasks++
			if task.CallID != "" || task.Created != 0 || task.Finished != 0 {
				t.Fatalf("model task should not have derived call/run meta: %+v", *task)
			}
		}
	}
	if childTask == nil {
		t.Fatalf("expected child delegate task in snapshot: %+v", s.Tasks)
	}
	if childTask.CallID != delegateCallID {
		t.Fatalf("task CallID = %q, want delegate call ID %q", childTask.CallID, delegateCallID)
	}
	if childTask.Created <= 0 || childTask.Finished < childTask.Created {
		t.Fatalf("expected child run timestamps (created=%d finished=%d)", childTask.Created, childTask.Finished)
	}
	if modelTasks == 0 {
		t.Fatal("expected model task to exercise empty task.input SQL path")
	}

	// Pin the child run's timestamps to a sentinel value to prove the SQL subquery
	// reads the child session's latest run, never the parent's run.
	if _, e := r.db.Exec("UPDATE run SET created=4100, finished=4123 WHERE session=?", childTask.Child); e != nil {
		t.Fatal(e)
	}
	s2, e := r.Snapshot(t.Context(), id, 0)
	if e != nil {
		t.Fatal(e)
	}
	found := false
	for _, task := range s2.Tasks {
		if task.Child == childTask.Child {
			found = true
			if task.Created != 4100 || task.Finished != 4123 {
				t.Fatalf("child timestamps = (%d, %d), want child run (4100, 4123)", task.Created, task.Finished)
			}
		}
	}
	if !found {
		t.Fatal("child task missing in refreshed snapshot")
	}
}
