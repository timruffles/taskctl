package cli

import (
	"fmt"
)

func (a *app) inspectTasks(op string) error {
	if op == "context" {
		budget, err := a.o.number("max-context-bytes", 3000)
		if err != nil {
			return err
		}
		body, err := a.s.Context(a.args[0], int(budget))
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(a.out, string(body))
		return err
	}
	after, err := a.o.number("after", 0)
	if err != nil {
		return err
	}
	limit, err := a.o.number("limit", 20)
	if err != nil {
		return err
	}
	id := ""
	if op == "revisions" {
		id = a.args[0]
	}
	page, err := a.s.Changes(id, int64(after), a.o.get("since"), int(limit))
	if err != nil {
		return err
	}
	if a.o.yes("json") {
		return a.json(page)
	}
	if op == "revisions" {
		fmt.Fprintln(a.out, "Definition edit events; older events may lack preserved text. Revisions also advance for other changes.")
	}
	for _, e := range page.Events {
		fmt.Fprintf(a.out, "E%d %s %s %s %s\n", e.ID, e.TaskID, e.CreatedAt, e.Kind, clean(e.Message))
		if op == "revisions" {
			fmt.Fprintln(a.out, string(e.Data))
		}
	}
	fmt.Fprintf(a.out, "cursor=%d more=%t\n", page.Cursor, page.More)
	return nil
}
