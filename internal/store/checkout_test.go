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
	if _, err = s.DB.Exec("DROP TABLE subtasks; UPDATE store_info SET value='2' WHERE key='schema_version'"); err != nil {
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

func TestSchemaThreeUpgradeKeepsExistingWorkAtRoot(t *testing.T) {
	s := newTaskTestStore(t)
	original := mustCreateTask(t, s, CreateSpec{Title: "First plan"})
	next, err := s.Evolve(original.ID, "", original.Revision, EvolveSpec{Summary: "New plan", Replacements: []CreateSpec{{Title: "Remaining work", Brief: "Finish implementation"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec("DROP TABLE subtasks; UPDATE store_info SET value='3' WHERE key='schema_version'"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if _, err = OpenCheckout(s.databasePath, s.ProjectID, false); ErrorCode(err) != "upgrade_required" {
		t.Fatalf("opened old checkout without consent: %v", err)
	}
	upgraded, err := OpenCheckout(s.databasePath, s.ProjectID, true)
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	child := mustCreateTask(t, upgraded, CreateSpec{Title: "Check result", ParentTaskID: next[0].ID})
	tree, err := upgraded.Tree("", false)
	if err != nil || len(tree) != 2 || tree[0].ID != next[0].ID || tree[0].ParentTaskID != "" || tree[1].ID != child.ID {
		t.Fatalf("unexpected hierarchy after upgrade: %+v %v", tree, err)
	}
}
