package wip

import (
	"bytes"
	"strings"
	"testing"
)

const limitedPull = `[project]
owner = "Sam"
[flow]
isolation = "shared"
pull_order = ["todo"]
[[columns]]
key = "todo"
label = "Todo"
folder = "1-open"
kind = "open"
next = "build"
[[columns]]
key = "building"
label = "Building"
folder = "1-open"
kind = "open"
started = true
doing = "build"
wip_limit = 2
[[columns]]
key = "built"
label = "Built"
folder = "1-open"
kind = "open"
started = true
[[columns]]
key = "paused"
label = "Paused"
folder = "x-paused"
kind = "parked"
[[columns]]
key = "done"
label = "Done"
folder = "10-done"
kind = "done"
[steps.build]
into = "built"
during = "building"
skill = "kanbanzai:build"
`

func pullReport(t *testing.T, texts []cardSpec) string {
	t.Helper()
	project := testProject(t, limitedPull)
	for _, spec := range texts {
		putCard(t, project, spec)
	}
	var out, errOut bytes.Buffer
	if code := Report(project, Options{Next: true}, &out, &errOut); code != 0 {
		t.Fatalf("wip --next = %d (%q)", code, errOut.String())
	}
	return out.String()
}

func TestNextDoesNotOfferACardWhoseDoingColumnIsFull(t *testing.T) {
	text := pullReport(t, []cardSpec{
		{ID: "W-01", Title: "one", Stage: "building"}, {ID: "W-02", Title: "two", Stage: "building"},
		{ID: "W-03", Title: "three", Stage: "todo"},
	})
	if strings.Contains(text, "  W-03   ") {
		t.Fatalf("a card whose Building column is full is offered:\n%s", text)
	}
	for _, want := range []string{"Building is at its limit of 2", "W-01, W-02", "W-03"} {
		if !strings.Contains(text, want) {
			t.Fatalf("wip --next does not say %q:\n%s", want, text)
		}
	}
	for _, id := range []string{"W-01", "W-02"} {
		if !strings.Contains(text, id+" ") || !strings.Contains(text, "interrupted") {
			t.Fatalf("an interrupted card in the full column must still be offered (%s):\n%s", id, text)
		}
	}
}

func TestNextOffersACardWhenItsDoingColumnHasASlot(t *testing.T) {
	text := pullReport(t, []cardSpec{
		{ID: "W-01", Title: "one", Stage: "building"}, {ID: "W-03", Title: "three", Stage: "todo"},
	})
	if !strings.Contains(text, "Todo: ") || strings.Contains(text, "limit of") {
		t.Fatalf("a column with a free slot holds a card back:\n%s", text)
	}
}
