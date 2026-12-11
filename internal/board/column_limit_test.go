package board

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

const limitedBoard = `[project]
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
key = "done"
label = "Done"
folder = "10-done"
kind = "done"
[steps.build]
into = "done"
during = "building"
skill = "kanbanzai:build"
`

func TestInColumnListsEveryCardInIt(t *testing.T) {
	project := testProject(t, limitedBoard)
	putCard(t, project, "W-01", "one", "building", cardOptions{})
	putCard(t, project, "W-02", "two", "building", cardOptions{})
	putCard(t, project, "W-03", "three", "todo", cardOptions{})
	result := Load(project, map[string]string{"W-01": "a:b"}, nil)
	if got := InColumn(result, "building"); !reflect.DeepEqual(got, []string{"W-01", "W-02"}) {
		t.Fatalf("building holds %v; a card with no claim still holds its place", got)
	}
	if got := InColumn(result, "nowhere"); len(got) != 0 {
		t.Fatalf("an unknown column holds %v", got)
	}
}

func TestTheBoardShowsACountAgainstAColumnLimit(t *testing.T) {
	project := testProject(t, limitedBoard)
	putCard(t, project, "W-01", "one", "building", cardOptions{})
	putCard(t, project, "W-03", "three", "todo", cardOptions{})
	result := Load(project, map[string]string{}, nil)
	text := AsText(result, "Sam")
	if !strings.Contains(text, "Building     1/2  W-01") {
		t.Fatalf("the board does not show the count against the limit:\n%s", text)
	}
	if strings.Contains(text, "Todo         1/") || strings.Contains(text, "Done          0/") {
		t.Fatalf("a column with no limit shows one:\n%s", text)
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var shape struct {
		Columns []map[string]any `json:"columns"`
	}
	if err := json.Unmarshal(data, &shape); err != nil {
		t.Fatal(err)
	}
	for _, column := range shape.Columns {
		value, present := column["wip_limit"]
		want := any(nil)
		if column["key"] == "building" {
			want = float64(2)
		}
		if !present || value != want {
			t.Fatalf("board --json column %v: wip_limit = %v (present %v), want %v", column["key"], value, present, want)
		}
	}
}
