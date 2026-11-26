package tracker_test

import (
	"errors"
	"testing"
	"time"

	"board/tracker"
)

func TestCommentEdited(t *testing.T) {
	now := time.Now()
	c := tracker.Comment{CreatedAt: now, UpdatedAt: now.Round(0)}
	if c.Edited() {
		t.Error("fresh comment reported edited")
	}
	c.UpdatedAt = now.Add(time.Minute)
	if !c.Edited() {
		t.Error("edited comment not reported")
	}
}

func goodTask() tracker.Task {
	now := time.Now()
	return tracker.Task{ID: "PROJ-3", ProjectKey: "PROJ", Number: 3, Summary: "s",
		Status: tracker.StatusTodo, CreatedAt: now, UpdatedAt: now}
}

func TestValidateProject(t *testing.T) {
	if err := (tracker.Project{Key: "PROJ", Name: "N", NextTaskNumber: 1}).Validate(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []tracker.Project{
		{Key: "p", Name: "N", NextTaskNumber: 1},
		{Key: "PROJ", Name: "  ", NextTaskNumber: 1},
		{Key: "PROJ", Name: "N", NextTaskNumber: 0},
	} {
		if err := p.Validate(); !errors.Is(err, tracker.ErrInvalid) {
			t.Errorf("Project.Validate(%+v) = %v", p, err)
		}
	}
}

func TestValidateTask(t *testing.T) {
	if err := goodTask().Validate(); err != nil {
		t.Fatal(err)
	}
	breakers := map[string]func(*tracker.Task){
		"bad key":     func(x *tracker.Task) { x.ProjectKey = "proj" },
		"zero number": func(x *tracker.Task) { x.Number = 0 },
		"id mismatch": func(x *tracker.Task) { x.ID = "PROJ-4" },
		"empty":       func(x *tracker.Task) { x.Summary = " \t" },
		"bad status":  func(x *tracker.Task) { x.Status = "doing" },
		"negative":    func(x *tracker.Task) { x.Rank = -1 },
		"no created":  func(x *tracker.Task) { x.CreatedAt = time.Time{} },
		"no updated":  func(x *tracker.Task) { x.UpdatedAt = time.Time{} },
	}
	for name, f := range breakers {
		x := goodTask()
		f(&x)
		if err := x.Validate(); !errors.Is(err, tracker.ErrInvalid) {
			t.Errorf("%s: Task.Validate = %v", name, err)
		}
	}
}

func TestValidateComment(t *testing.T) {
	now := time.Now()
	good := tracker.Comment{ID: 1, Author: "a", Body: "hi", CreatedAt: now, UpdatedAt: now}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, f := range map[string]func(*tracker.Comment){
		"id":    func(c *tracker.Comment) { c.ID = 0 },
		"body":  func(c *tracker.Comment) { c.Body = "\n " },
		"times": func(c *tracker.Comment) { c.CreatedAt = time.Time{} },
	} {
		c := good
		f(&c)
		if err := c.Validate(); !errors.Is(err, tracker.ErrInvalid) {
			t.Errorf("%s: Comment.Validate = %v", name, err)
		}
	}
	if err := tracker.ValidateCommentBody(" "); !errors.Is(err, tracker.ErrInvalid) {
		t.Errorf("ValidateCommentBody = %v", err)
	}
	if err := tracker.ValidateSummary(""); !errors.Is(err, tracker.ErrInvalid) {
		t.Errorf("ValidateSummary = %v", err)
	}
}
