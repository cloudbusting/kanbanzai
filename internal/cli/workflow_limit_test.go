package cli

import (
	"strings"
	"testing"

	"github.com/cloudbusting/kanbanzai/internal/flow"
)

func TestWorkflowShowNamesEachColumnLimitInItsWIPBlock(t *testing.T) {
	two := 2
	model := &flow.Model{Columns: []flow.ColumnInfo{
		{Key: "checked", Label: "Checked"},
		{Key: "in-qa", Label: "In QA", Doing: "deploy-qa", WIPLimit: &two},
	}}
	text := showText(model)
	if !strings.Contains(text, "  column limits: In QA 2\n") {
		t.Fatalf("workflow show does not name the column limit in the WIP block:\n%s", text)
	}
	model.Columns[1].WIPLimit = nil
	if text := showText(model); strings.Contains(text, "column limits") {
		t.Fatalf("workflow show mentions column limits for a project with none:\n%s", text)
	}
}
