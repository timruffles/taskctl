package tests

import (
	"strings"
	"testing"
)

func TestLeadCanTrackIndependentSubtasksAndFinishAfterReview(t *testing.T) {
	f := newFixture(t)
	lead := f.claim(f.create("Release").ID, "lead")
	var child task
	f.read(f.must("create", "--title", "Package", "--parent", lead.ID, "--json"), &child)
	worker := f.claim(child.ID, "worker")
	leaf := f.create("Check archive", "--parent", child.ID)
	f.create("Another project goal")
	var page taskList
	f.read(f.must("list", "--roots", "--json"), &page)
	if page.Total != 2 {
		t.Fatalf("roots: %+v", page)
	}
	f.read(f.must("available", "--under", lead.ID, "--json"), &page)
	if page.Total != 1 || page.Tasks[0].ID != leaf.ID {
		t.Fatalf("available work: %+v", page)
	}
	f.requireConflict(f.run("", "complete", lead.ID, "--claim", lead.ClaimID, "--summary", "premature", "--json"))
	f.complete(f.claim(leaf.ID, "qa"))
	f.complete(worker)
	var tree struct {
		Tasks []struct {
			ID          string
			Descendants struct{ Completed int }
		}
	}
	f.read(f.must("tree", lead.ID, "--json"), &tree)
	if len(tree.Tasks) != 1 || tree.Tasks[0].ID != lead.ID || tree.Tasks[0].Descendants.Completed != 2 || f.get(lead.ID).Owner != "lead" {
		t.Fatalf("expected lead review with both descendants done: %+v", tree)
	}
	f.complete(lead)
	f.requireConflict(f.run("", "reopen", leaf.ID, "--reason", "more QA", "--json"))
	f.must("reopen", lead.ID)
	f.must("reopen", child.ID)
	f.must("reopen", leaf.ID)
}

func TestMovePreservesSubtreeAndRejectsCircularWork(t *testing.T) {
	f := newFixture(t)
	a := f.create("First")
	b := f.create("Second")
	part := f.create("Part", "--parent", a.ID)
	leaf := f.create("Detail", "--parent", part.ID)
	f.must("move", part.ID, "--parent", b.ID)
	f.requireConflict(f.run("", "move", b.ID, "--parent", leaf.ID, "--json"))
	f.requireConflict(f.run("", "depend", leaf.ID, "--prerequisite", b.ID, "--json"))
	f.requireConflict(f.run("", "create", "--parent", b.ID, "--title", "Impossible", "--prerequisite", b.ID, "--json"))
	var page taskList
	f.read(f.must("tasks", "list", "--under", b.ID, "--limit", "1", "--offset", "1", "--json"), &page)
	if page.Total != 2 || len(page.Tasks) != 1 || page.Tasks[0].ID != leaf.ID {
		t.Fatalf("moved subtree: %+v", page)
	}
	f.must("tasks", "move", part.ID, "--root")
	if strings.Contains(f.must("tree", b.ID).stdout, leaf.Title) {
		t.Fatal("detached work still appears under its old parent")
	}
}

func TestCascadeProtectsActiveClaimsAndClosedOutcomes(t *testing.T) {
	f := newFixture(t)
	root := f.create("Old plan")
	child := f.create("Draft", "--parent", root.ID)
	done := f.complete(f.claim(f.create("Study", "--parent", root.ID).ID, "reviewer"))
	active := f.claim(f.create("Implementation", "--parent", child.ID).ID, "worker")
	cancel := []string{"cancel", root.ID, "--reason", "retired", "--json"}
	f.requireConflict(f.run("", cancel...))
	cancel = append(cancel, "--cascade")
	f.requireConflict(f.run("", cancel...))
	if f.get(child.ID).Status != "pending" || f.get(active.ID).ClaimID != active.ClaimID {
		t.Fatal("failed cascade changed the subtree")
	}
	f.must("release", active.ID, "--claim", active.ClaimID)
	f.must(cancel...)
	if f.get(done.ID).Status != "completed" || f.get(child.ID).Status != "cancelled" || f.get(active.ID).Status != "cancelled" {
		t.Fatal("cascade lost history or left work open")
	}
}

func TestDirectAndLegacyCommandsShareSubscriptions(t *testing.T) {
	f := newFixture(t)
	f.subscribe(f.create("Tracked").ID, "lead")
	direct := f.must("subscriptions", "list", "--session", "lead", "--json").stdout
	if direct != f.must("tasks", "subscriptions", "--session", "lead", "--json").stdout {
		t.Fatal("subscriptions list differs from legacy command")
	}
}
