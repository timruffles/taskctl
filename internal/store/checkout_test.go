package store

import (
	"strings"
	"testing"
)

func TestCheckoutUpgradeRequiresConsentAndPreservesClaimAndNote(t *testing.T) {
	s := newTaskTestStore(t)
	task := mustClaimTask(t, s, mustCreateTask(t, s, CreateSpec{Title: "Work in progress"}).ID, "worker")
	note, err := s.AddNote(task.ID, task.ClaimID, "checkpoint", strings.NewReader("resume here"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec("UPDATE store_info SET value='2' WHERE key='schema_version'"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	open := func(allow bool) (*Store, error) { return OpenCheckout(s.databasePath, s.ProjectID, allow) }
	for range 2 {
		if _, err = open(false); ErrorCode(err) != "upgrade_required" {
			t.Fatalf("an ordinary open must leave the old store intact: %v", err)
		}
	}
	upgraded, err := open(true)
	if err != nil {
		t.Fatal(err)
	}
	upgraded.Close()
	current, err := open(false)
	if err != nil {
		t.Fatal(err)
	}
	defer current.Close()
	got, err := current.Get(task.ID)
	if err != nil || got.ClaimID != task.ClaimID {
		t.Fatalf("lost active claim: %+v %v", got, err)
	}
	var body strings.Builder
	if err = current.WriteNoteBody(note.ID, &body); err != nil || body.String() != "resume here" {
		t.Fatalf("lost note: %q %v", body.String(), err)
	}
}
