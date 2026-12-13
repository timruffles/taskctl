package store

import (
	"encoding/json"
	"fmt"
	"time"
)

// Definition preserves the text at an edit boundary. Revisions also advance for
// ownership and other changes; these snapshots describe definition edits only.
type Definition struct {
	Revision int64  `json:"revision"`
	Title    string `json:"title"`
	Brief    string `json:"brief"`
}

// Changes reads project events or a task's edit events in ascending event order.
// The cursor is the last returned event, never an unreported event.
func (s *Store) Changes(id string, after int64, since string, limit int) (EventPage, error) {
	page := EventPage{Events: []Event{}, Cursor: after}
	if after < 0 {
		return page, failure("invalid_cursor", "event cursor must be nonnegative")
	}
	limit, err := eventLimit(limit)
	if err != nil {
		return page, err
	}
	if since != "" {
		parsed, err := time.Parse(time.RFC3339Nano, since)
		if err != nil {
			return page, failure("invalid_input", "since must be an RFC3339 timestamp")
		}
		since = timestamp(parsed)
	}
	var task int64
	if id != "" {
		task, err = taskNumber(id)
		if err != nil {
			return page, err
		}
	}
	err = s.read(func(q Queryer) error {
		var latest int64
		if err := q.QueryRow("SELECT COALESCE(MAX(id),0) FROM events").Scan(&latest); err != nil {
			return err
		}
		if after > latest {
			return failure("invalid_cursor", "event cursor is ahead of this database")
		}
		if task != 0 {
			var exists bool
			if err := q.QueryRow("SELECT EXISTS(SELECT 1 FROM tasks WHERE id=?)", task).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return failure("not_found", "task "+id+" does not exist")
			}
		}
		query := "SELECT id,task_id,kind,message,data,created_at FROM events WHERE id>?"
		args := []any{after}
		if since != "" {
			query += " AND created_at>=?"
			args = append(args, since)
		}
		if task != 0 {
			query += " AND task_id=? AND kind='edited'"
			args = append(args, task)
		}
		query += " ORDER BY id LIMIT ?"
		args = append(args, limit+1)
		rows, err := q.Query(query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		var size int
		for rows.Next() {
			var e Event
			var n int64
			var data string
			if err := rows.Scan(&e.ID, &n, &e.Kind, &e.Message, &data, &e.CreatedAt); err != nil {
				return err
			}
			// As with task watch, one large event is returned intact so pagination can progress.
			if len(page.Events) == limit || len(page.Events) > 0 && size+len(data)+len(e.Message) > int(eventPageBytes) {
				page.More = true
				break
			}
			e.TaskID = taskID(n)
			e.Kind = publicEvolutionName(e.Kind)
			e.Data = json.RawMessage(data)
			page.Events = append(page.Events, e)
			page.Cursor = e.ID
			size += len(data) + len(e.Message)
		}
		return rows.Err()
	})
	return page, err
}

// Context returns a bounded current brief. Bodies and unrelated history remain
// explicit reads; omission is visible rather than silently appearing complete.
func (s *Store) Context(id string, budget int) ([]byte, error) {
	if budget < 512 || budget > 12000 {
		return nil, failure("invalid_input", "context budget must be 512..12000 bytes")
	}
	t, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	type context struct {
		ID            string   `json:"id"`
		Status        string   `json:"status"`
		Revision      int64    `json:"revision"`
		Title         string   `json:"title"`
		Brief         string   `json:"brief"`
		Progress      string   `json:"progress"`
		Result        string   `json:"result"`
		Origin        string   `json:"origin_id"`
		Parent        string   `json:"parent_id"`
		ParentTask    string   `json:"parent_task_id,omitempty"`
		Predecessor   string   `json:"predecessor_id,omitempty"`
		Note          string   `json:"progress_note_id,omitempty"`
		Owner         string   `json:"owner,omitempty"`
		Prerequisites []string `json:"prerequisites,omitempty"`
		Related       string   `json:"related_tasks,omitempty"`
		Regression    string   `json:"regression_of,omitempty"`
		Worktree      string   `json:"worktree,omitempty"`
		Truncated     bool     `json:"truncated"`
		More          string   `json:"more"`
	}
	c := context{
		ID: t.ID, Status: t.Status, Revision: t.Revision,
		Title: t.Title, Brief: t.Brief, Progress: t.Progress, Result: t.Result,
		Origin: t.OriginID, Parent: t.ParentID, ParentTask: t.ParentTaskID, Predecessor: t.PredecessorID, Note: t.ProgressNoteID, Owner: t.Owner,
		Prerequisites: t.Prerequisites, Related: t.Metadata["related_tasks"],
		Regression: t.Metadata["regression_of"], Worktree: t.Metadata["worktree"],
		More: fmt.Sprintf("tasks show %s; notes list %s; tasks history %s; tasks revisions %s", id, id, id, id),
	}
	for {
		b, err := json.Marshal(c)
		if err != nil {
			return nil, err
		}
		if len(b)+1 <= budget {
			return b, nil
		}
		fields := []*string{&c.Brief, &c.Result, &c.Progress, &c.Title, &c.Owner, &c.Related, &c.Regression, &c.Worktree}
		largest := fields[0]
		for _, f := range fields[1:] {
			if len(*f) > len(*largest) {
				largest = f
			}
		}
		runes := []rune(*largest)
		if len(runes) == 0 && len(c.Prerequisites) > 0 {
			c.Prerequisites = c.Prerequisites[:len(c.Prerequisites)/2]
			c.Truncated = true
			continue
		}
		if len(runes) == 0 {
			return nil, failure("invalid_input", "context identifiers exceed budget")
		}
		if largest == &c.Owner || largest == &c.Related || largest == &c.Regression || largest == &c.Worktree {
			*largest = ""
		} else {
			*largest = string(runes[:len(runes)/2])
		}
		c.Truncated = true
	}
}
