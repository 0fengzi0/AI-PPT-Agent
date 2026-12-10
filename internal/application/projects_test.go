package application

import (
	"ai-ppt-agent/internal/domain"
	"ai-ppt-agent/internal/harness"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProjectTasksAndDeletionBridge(t *testing.T) {
	s, e := New(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	p, e := s.Store.Create("", domain.Blank("待删除项目"))
	if e != nil {
		t.Fatal(e)
	}
	other, e := s.Store.Create("", domain.Blank("另一项目"))
	if e != nil {
		t.Fatal(e)
	}
	s.Runs.Register("project-delete-test", func(ctx context.Context, _ *harness.Execution) (any, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	task, e := s.Runs.Start(p.ID, "project-delete-test", map[string]any{}, harness.Limits{Requests: 1})
	if e != nil {
		t.Fatal(e)
	}
	otherTask, e := s.Runs.Start(other.ID, "project-delete-test", map[string]any{}, harness.Limits{Requests: 1})
	if e != nil {
		t.Fatal(e)
	}
	call := func(method string, input any) Response {
		b, _ := json.Marshal(input)
		return s.Invoke(method, string(b))
	}
	if got := call("Run.List", map[string]any{}); got.Error == nil || got.Error.Code != "PROJECT_REQUIRED" {
		t.Fatalf("global task list should require project: %+v", got)
	}
	listed := call("Run.List", map[string]any{"projectId": p.ID})
	if listed.Error != nil {
		t.Fatal(listed.Error)
	}
	tasks := listed.Result.([]harness.Task)
	if len(tasks) != 1 || tasks[0].ID != task.ID {
		t.Fatalf("project tasks mixed: %+v", tasks)
	}
	for _, files := range []bool{true, false} {
		got := call("Project.Delete", map[string]any{"projectId": p.ID, "deleteFiles": files})
		if got.Error == nil || got.Error.Code != "PROJECT_BUSY" {
			t.Fatalf("active project was deletable: %+v", got)
		}
	}
	if e = s.Runs.Cancel(task.ID); e != nil {
		t.Fatal(e)
	}
	// Wait for the actual worker cleanup, not merely its saved terminal status.
	deadline := time.Now().Add(5 * time.Second)
	for {
		e = s.Runs.WithProjectIdle(p.ID, func() error { return nil })
		if e == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("cancelled worker did not stop", e)
		}
		time.Sleep(time.Millisecond)
	}
	s.uploads["pending"] = &Upload{Project: p.ID, Created: time.Now()}
	if got := call("Project.Delete", map[string]any{"projectId": p.ID, "deleteFiles": true}); got.Error == nil || got.Error.Code != "PROJECT_BUSY" {
		t.Fatalf("export did not block deletion: %+v", got)
	}
	delete(s.uploads, "pending")
	// Removing the recent entry keeps task records for reopening.
	if got := call("Project.Delete", map[string]any{"projectId": p.ID}); got.Error != nil {
		t.Fatal(got.Error)
	}
	if _, e = s.Runs.Get(task.ID); e != nil {
		t.Fatal("record-only removal lost task", e)
	}
	if got := call("Run.Resume", map[string]any{"id": task.ID}); got.Error == nil {
		t.Fatal("removed project could resume without reopening")
	}
	if got := call("Project.Open", map[string]any{"directory": p.Directory}); got.Error != nil {
		t.Fatal(got.Error)
	}
	if got := call("Project.Delete", map[string]any{"projectId": p.ID, "deleteFiles": true}); got.Error != nil {
		t.Fatal(got.Error)
	}
	if _, e = os.Stat(filepath.Join(p.Directory, "project.db")); !os.IsNotExist(e) {
		t.Fatal("project database remains", e)
	}
	if _, e = s.Runs.Get(task.ID); e == nil {
		t.Fatal("deleted project's task remains")
	}
	var events int
	if e = s.Store.Catalog.QueryRow("SELECT count(*) FROM harness_events WHERE task_id=?", task.ID).Scan(&events); e != nil || events != 0 {
		t.Fatalf("deleted task audit remains: %d %v", events, e)
	}
	if got := call("Run.Resume", map[string]any{"id": task.ID}); got.Error == nil || !strings.Contains(got.Error.Message, "RUN_NOT_FOUND") {
		t.Fatalf("deleted task could resume: %+v", got)
	}
	if _, e = s.Runs.Get(otherTask.ID); e != nil {
		t.Fatal("other project's task was removed", e)
	}
	if _, e = s.Store.Snapshot(other.ID, 0); e != nil {
		t.Fatal("other project affected", e)
	}
}
