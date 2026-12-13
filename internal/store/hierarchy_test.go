package store

import "testing"

func TestRestoreKeepsHierarchyDistinctFromEvolution(t *testing.T) {
	s := newTaskTestStore(t)
	parent := mustCreateTask(t, s, CreateSpec{Title: "Project"})
	original := mustCreateTask(t, s, CreateSpec{Title: "Prototype", ParentTaskID: parent.ID})
	replacements, err := s.Evolve(original.ID, "", original.Revision, EvolveSpec{Summary: "Split work", Replacements: []CreateSpec{{Title: "Build", Brief: "Build the feature"}, {Title: "Test", Brief: "Test the feature"}}})
	if err != nil {
		t.Fatal(err)
	}
	restored := newTaskTestStore(t)
	if err := restored.Restore(backupTestPath(t, s)); err != nil {
		t.Fatal(err)
	}
	for _, r := range replacements {
		got, err := restored.Get(r.ID)
		if err != nil || got.ParentTaskID != parent.ID || got.PredecessorID != original.ID {
			t.Fatalf("lost parent or predecessor: %+v %v", got, err)
		}
	}
	view, err := restored.Tree(parent.ID, false)
	if err != nil || len(view) != 3 || view[0].Descendants.Pending != 2 {
		t.Fatalf("expected only current work: %+v %v", view, err)
	}
}
