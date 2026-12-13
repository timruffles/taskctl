package store

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDefinitionEditsRetainTextThroughBackupAndRejectStaleEdit(t *testing.T) {
	s := newTaskTestStore(t)
	task := mustCreateTask(t, s, CreateSpec{Title: "Original", Brief: "Old acceptance criteria"})
	title, brief := "Revised", "New acceptance criteria"
	edited, err := s.Edit(task.ID, "", task.Revision, &title, &brief)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Edit(task.ID, "", task.Revision, &title, nil); err == nil {
		t.Fatal("stale edit accepted")
	}
	backup := filepath.Join(t.TempDir(), "backup")
	if err = s.BackupDirectory(backup); err != nil {
		t.Fatal(err)
	}
	restored := newTaskTestStore(t)
	if err = restored.RestoreDirectory(backup); err != nil {
		t.Fatal(err)
	}
	page, err := restored.Changes(task.ID, 0, "", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Events) != 1 {
		t.Fatalf("expected only successful edit: %+v", page)
	}
	var data struct {
		Before Definition `json:"before"`
		After  Definition `json:"after"`
	}
	if err = json.Unmarshal(page.Events[0].Data, &data); err != nil {
		t.Fatal(err)
	}
	if data.Before.Title != task.Title || data.Before.Brief != task.Brief || data.After.Title != edited.Title || data.After.Brief != edited.Brief {
		t.Fatalf("lost definition text: %+v", data)
	}
}

func TestChangesCursorAndSinceRetainAllMatchingEvents(t *testing.T) {
	s := newTaskTestStore(t)
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	mustCreateTask(t, s, CreateSpec{Title: "Before"})
	now = now.Add(time.Hour)
	since := now.Format(time.RFC3339Nano)
	a := mustCreateTask(t, s, CreateSpec{Title: "After"})
	mustClaimTask(t, s, a.ID, "worker")
	expected, err := s.Changes("", 0, since, 100)
	if err != nil {
		t.Fatal(err)
	}
	var seen []Event
	var cursor int64
	for {
		page, err := s.Changes("", cursor, since, 1)
		if err != nil {
			t.Fatal(err)
		}
		seen = append(seen, page.Events...)
		cursor = page.Cursor
		if !page.More {
			break
		}
	}
	if len(seen) != len(expected.Events) || len(seen) < 2 {
		t.Fatalf("lost page events: %+v versus %+v", seen, expected)
	}
	for i, e := range seen {
		if e.ID != expected.Events[i].ID || e.CreatedAt < timestamp(now) {
			t.Fatalf("wrong event %v", e)
		}
	}
	if _, err = s.Changes("", cursor+999, "", 20); err == nil {
		t.Fatal("future cursor accepted")
	}
	if _, err = s.Changes("", 0, "yesterday", 20); err == nil {
		t.Fatal("bad timestamp accepted")
	}
}

func TestContextRetainsRecoveryPointersAndChangesIgnoreHeartbeats(t *testing.T) {
	s := newTaskTestStore(t)
	prerequisite := mustCreateTask(t, s, CreateSpec{Title: "Prepare verification"})
	task := mustCreateTask(t, s, CreateSpec{Title: "Verify outcome", Prerequisites: []string{prerequisite.ID}, Metadata: map[string]string{"related_tasks": "T10,T11", "regression_of": "T9", "worktree": "/tmp/verify"}})
	mustCompleteTask(t, s, mustClaimTask(t, s, prerequisite.ID, "preparer"))
	claimed := mustClaimTask(t, s, task.ID, "reviewer")
	before, err := s.Changes("", 0, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Heartbeat(task.ID, claimed.ClaimID); err != nil {
		t.Fatal(err)
	}
	after, err := s.Changes("", before.Cursor, "", 100)
	if err != nil || len(after.Events) != 0 {
		t.Fatalf("heartbeat created noise: %+v %v", after, err)
	}
	body, err := s.Context(task.ID, 3000)
	if err != nil {
		t.Fatal(err)
	}
	var context struct {
		Owner         string
		Prerequisites []string
		Related       string `json:"related_tasks"`
		Regression    string `json:"regression_of"`
		Worktree      string
		More          string
	}
	if err = json.Unmarshal(body, &context); err != nil {
		t.Fatal(err)
	}
	if context.Owner != "reviewer" || len(context.Prerequisites) != 1 || context.Prerequisites[0] != prerequisite.ID || context.Related != "T10,T11" || context.Regression != "T9" || context.Worktree != "/tmp/verify" || !strings.Contains(context.More, "tasks revisions") {
		t.Fatalf("missing recovery context: %s", body)
	}
}

func TestContextBoundsEscapedUnicodeWithoutChangingStoredBrief(t *testing.T) {
	s := newTaskTestStore(t)
	brief := strings.Repeat("雪\n\"\\", 4000)
	task := mustCreateTask(t, s, CreateSpec{Title: "Read this task", Brief: brief})
	body, err := s.Context(task.ID, 512)
	if err != nil {
		t.Fatal(err)
	}
	if len(body)+1 > 512 || !json.Valid(body) {
		t.Fatalf("invalid bounded context (%d bytes)", len(body))
	}
	var context struct {
		ID        string
		Truncated bool
		More      string
	}
	if err = json.Unmarshal(body, &context); err != nil {
		t.Fatal(err)
	}
	if context.ID != task.ID || !context.Truncated || !strings.Contains(context.More, "tasks show") {
		t.Fatalf("missing continuation: %s", body)
	}
	actual, err := s.Get(task.ID)
	if err != nil || actual.Brief != brief {
		t.Fatal("context changed task")
	}
}
