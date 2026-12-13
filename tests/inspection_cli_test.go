package tests

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

func TestInspectionCommandsExposeEditsAndBoundCurrentContext(t *testing.T) {
	f := newFixture(t)
	original := f.create("Find this task")
	f.must("tasks", "edit", original.ID, "--revision", strconv.FormatInt(original.Revision, 10), "--brief", strings.Repeat("New behavior 雪\n", 1000))
	var revisions struct {
		Events []struct {
			Data struct {
				Before struct{ Brief string }
				After  struct{ Brief string }
			}
		}
		Cursor int64
		More   bool
	}
	f.read(f.must("tasks", "revisions", original.ID, "--limit", "1", "--json"), &revisions)
	if len(revisions.Events) != 1 || revisions.Events[0].Data.Before.Brief != original.Brief || !strings.Contains(revisions.Events[0].Data.After.Brief, "New behavior") {
		t.Fatalf("missing preserved edit text: %+v", revisions)
	}
	context := f.must("tasks", "context", original.ID, "--max-context-bytes", "512", "--json").stdout
	if len(context) > 512 || !json.Valid([]byte(context)) || !strings.Contains(context, `"truncated":true`) {
		t.Fatalf("context not bounded: %s", context)
	}
	var changes struct {
		Events []event
		Cursor int64
		More   bool
	}
	f.read(f.must("tasks", "changes", "--after", strconv.FormatInt(revisions.Cursor, 10), "--json"), &changes)
	if len(changes.Events) != 0 || changes.More {
		t.Fatalf("cursor replayed already-read edit: %+v", changes)
	}
}
