package flow

import (
	"strings"
	"testing"
)

// limited is the shipped flow with In QA limited to two cards, written as a flow file.
func limited(t *testing.T) *Doc {
	t.Helper()
	doc := FromProject(project(t, ""))
	for _, entry := range doc.Raw["columns"].([]any) {
		if column := entry.(map[string]any); column["key"] == "in-qa" {
			column["wip_limit"] = int64(2)
		}
	}
	text := ToTOML(doc.Raw)
	parsed, err := Parse([]byte(text), false)
	if err != nil {
		t.Fatalf("a flow file with a column wip_limit does not parse: %v\n%s", err, text)
	}
	return parsed
}

func limitOf(m *Model, key string) *int {
	for _, c := range m.Columns {
		if c.Key == key {
			return c.WIPLimit
		}
	}
	return nil
}

func TestAFlowFileCarriesAColumnWIPLimit(t *testing.T) {
	p := project(t, "")
	resolved, err := Resolve(p, limited(t), configText(t, p))
	if err != nil {
		t.Fatalf("a flow file with a column wip_limit does not resolve: %v", err)
	}
	model := Build(resolved.Project)
	if got := limitOf(model, "in-qa"); got == nil || *got != 2 {
		t.Fatalf("in-qa wip_limit = %v, want 2", got)
	}
	if got := limitOf(model, "checked"); got != nil {
		t.Fatalf("checked has a wip_limit of %d; it was never set", *got)
	}
	if text := FromProject(resolved.Project).Text; !strings.Contains(text, "wip_limit = 2") {
		t.Fatalf("the export drops the column limit, so applying it would remove the limit:\n%s", text)
	}
}

func TestAnExportWithNoColumnLimitSaysNothingOfOne(t *testing.T) {
	if text := FromProject(project(t, "")).Text; strings.Count(text, "wip_limit") != 1 { // only [flow] wip_limit
		t.Fatalf("a project with no column limit exports one:\n%s", text)
	}
	if got := limitOf(Build(project(t, "")), "in-qa"); got != nil {
		t.Fatalf("the shipped flow limits in-qa to %d", *got)
	}
}
