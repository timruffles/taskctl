package store

import "database/sql"

type Scope struct {
	Roots bool
	Under string
}

// The hierarchy is independent of replacement history. Each task appears once.
const descendants = `WITH RECURSIVE branch(id,depth) AS (
 SELECT id,0 FROM tasks WHERE id=?
 UNION ALL SELECT s.task_id,b.depth+1 FROM branch b JOIN subtasks s ON s.parent_id=b.id
)`

func (s *Store) Move(id, claim, parent string) (Task, error) {
	return s.taskWrite(id, func(tx *sql.Tx, n int64, t Task) error {
		if err := requireEditable(t, claim); err != nil {
			return err
		}
		if parent == t.ParentTaskID {
			return nil
		}
		if _, err := tx.Exec("DELETE FROM subtasks WHERE task_id=?", n); err != nil {
			return err
		}
		if parent != "" {
			if err := attachSubtask(tx, n, parent); err != nil {
				return err
			}
		}
		if err := s.bumpTask(tx, n); err != nil {
			return err
		}
		message := "Moved to root"
		if parent != "" {
			message = "Moved under " + parent
		}
		_, err := s.emit(tx, n, "moved", message, map[string]string{"previous_parent_task_id": t.ParentTaskID, "parent_task_id": parent})
		return err
	})
}

type ProgressCounts struct {
	Pending   int `json:"pending"`
	Active    int `json:"in_progress"`
	Completed int `json:"completed"`
	Cancelled int `json:"cancelled"`
}

type TreeItem struct {
	ID           string         `json:"id"`
	ParentTaskID string         `json:"parent_task_id,omitempty"`
	Title        string         `json:"title"`
	Status       string         `json:"status"`
	Owner        string         `json:"owner,omitempty"`
	Depth        int            `json:"depth"`
	Descendants  ProgressCounts `json:"descendants"`
}

// Tree returns a depth-first snapshot. Hidden closed tasks still count toward progress.
func (s *Store) Tree(root string, all bool) ([]TreeItem, error) {
	query := `SELECT t.id,COALESCE(s.parent_id,0),t.title,t.status,t.owner FROM tasks t LEFT JOIN subtasks s ON s.task_id=t.id`
	var args []any
	if root != "" {
		n, err := taskNumber(root)
		if err != nil {
			return nil, err
		}
		query = descendants + query + " JOIN branch b ON b.id=t.id"
		args = append(args, n)
	}
	rows, err := s.DB.Query(query+" ORDER BY t.id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	children := map[string][]TreeItem{}
	for rows.Next() {
		var t TreeItem
		var id, parent int64
		if err := rows.Scan(&id, &parent, &t.Title, &t.Status, &t.Owner); err != nil {
			return nil, err
		}
		t.ID, t.ParentTaskID, t.Status = taskID(id), taskID(parent), publicEvolutionName(t.Status)
		key := t.ParentTaskID
		if t.ID == root {
			key = ""
		}
		children[key] = append(children[key], t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if root != "" && len(children[""]) == 0 {
		return nil, failure("not_found", "task "+root+" does not exist")
	}
	result := []TreeItem{}
	var visit func(string, int) ProgressCounts
	visit = func(parent string, depth int) ProgressCounts {
		var total ProgressCounts
		for _, t := range children[parent] {
			i := len(result)
			visible := all || t.ID == root || t.Status == "pending" || t.Status == "in_progress"
			if visible {
				t.Depth = depth
				result = append(result, t)
			}
			sub := visit(t.ID, depth+1)
			if visible {
				result[i].Descendants = sub
			}
			total.Pending += sub.Pending
			total.Active += sub.Active
			total.Completed += sub.Completed
			total.Cancelled += sub.Cancelled
			switch t.Status {
			case "pending":
				total.Pending++
			case "in_progress":
				total.Active++
			case "completed":
				total.Completed++
			case "cancelled":
				total.Cancelled++
			}
		}
		return total
	}
	visit("", 0)
	return result, nil
}

func openParent(tx *sql.Tx, id string) (int64, error) {
	n, err := taskNumber(id)
	if err != nil {
		return 0, err
	}
	t, err := getTask(tx, n)
	if err != nil {
		return 0, err
	}
	if t.Status != "pending" && t.Status != "in_progress" {
		return 0, failure("conflict", "reopen the parent "+id+" before adding open work")
	}
	return n, nil
}

func attachSubtask(tx *sql.Tx, child int64, parent string) error {
	p, err := openParent(tx, parent)
	if err != nil {
		return err
	}
	if err := checkTaskEdge(tx, p, child); err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO subtasks(task_id,parent_id) VALUES(?,?)", child, p)
	return err
}

func requireClosedChildren(tx *sql.Tx, n int64) error {
	var open bool
	err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM subtasks s JOIN tasks t ON t.id=s.task_id WHERE s.parent_id=? AND t.status IN ('pending','in_progress'))`, n).Scan(&open)
	if err != nil {
		return err
	}
	if open {
		return failure("conflict", taskID(n)+" has open subtasks. Finish or move them first, or use cancel --cascade to cancel the subtree")
	}
	return nil
}

func (s *Store) cancelDescendants(tx *sql.Tx, n int64, reason string) error {
	rows, err := tx.Query(descendants+` SELECT t.id,t.status FROM branch b JOIN tasks t ON t.id=b.id
 WHERE b.depth>0 AND t.status IN ('pending','in_progress') ORDER BY b.depth DESC,t.id`, n)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		var status string
		if err := rows.Scan(&id, &status); err != nil {
			return err
		}
		if status == "in_progress" {
			return failure("conflict", "subtask "+taskID(id)+" has an active claim. Release or finish it first")
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.cancelOne(tx, id, "", reason); err != nil {
			return err
		}
	}
	return nil
}
