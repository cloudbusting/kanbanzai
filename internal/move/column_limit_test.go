package move

import (
	"strings"
	"testing"

	"github.com/cloudbusting/kanbanzai/internal/claim"
	"github.com/cloudbusting/kanbanzai/internal/config"
)

// limitedConfig is a flow whose Building column holds at most two cards.
const limitedConfig = `[project]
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

// fullBuilding is a project with two cards already in the limited Building column, one claimed by another session
// and one with no claim (an interrupted card still holds its slot), and a third in Todo that this session claimed.
func fullBuilding(t *testing.T) *config.Project {
	t.Helper()
	project := testProject(t, limitedConfig)
	putCard(t, project, "W-01", "one", "building", cardOptions{})
	putCard(t, project, "W-02", "two", "building", cardOptions{})
	putCard(t, project, "W-03", "three", "todo", cardOptions{})
	claimCard(t, project, "W-01", "other:session")
	claimCard(t, project, "W-03", "tester:me")
	return project
}

func TestAFullColumnRefusesAThirdCard(t *testing.T) {
	project := fullBuilding(t)
	code, _, errOut := runMove(t, project, "W-03", "start", nil)
	if code != RefusedCode {
		t.Fatalf("a move into a full column = %d, want %d (%q)", code, RefusedCode, errOut)
	}
	for _, want := range []string{"Building", "limit of 2", "W-01", "W-02"} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("the refusal does not say %q: %q", want, errOut)
		}
	}
	if got := columnOf(t, project, "W-03"); got != "todo" {
		t.Fatalf("a refused move left the card in %q", got)
	}
	if code, _, _ := runMove(t, project, "W-03", "building", nil); code != RefusedCode {
		t.Fatalf("naming the column does not get past the limit: %d", code)
	}
}

func TestAColumnUnderItsLimitTakesACard(t *testing.T) {
	project := testProject(t, limitedConfig)
	putCard(t, project, "W-01", "one", "building", cardOptions{})
	putCard(t, project, "W-03", "three", "todo", cardOptions{})
	claimCard(t, project, "W-03", "tester:me")
	if code, _, errOut := runMove(t, project, "W-03", "start", nil); code != OK {
		t.Fatalf("a move into a column with a free slot = %d (%q)", code, errOut)
	}
	if got := columnOf(t, project, "W-03"); got != "building" {
		t.Fatalf("the card is in %q", got)
	}
}

func TestForceWithAReasonPassesAFullColumn(t *testing.T) {
	project := fullBuilding(t)
	if code, _, _ := runMove(t, project, "W-03", "start", func(o *Options) { o.Force = true }); code != RefusedCode {
		t.Fatalf("force without a reason = %d", code)
	}
	code, _, errOut := runMove(t, project, "W-03", "start", func(o *Options) {
		o.Force = true
		o.Reason = str("the owner wants it now")
	})
	if code != OK {
		t.Fatalf("force with a reason = %d (%q)", code, errOut)
	}
	if got := columnOf(t, project, "W-03"); got != "building" {
		t.Fatalf("the forced card is in %q", got)
	}
}

func TestTheLimitNeverHoldsACardBackFromLeaving(t *testing.T) {
	project := fullBuilding(t)
	claimCard(t, project, "W-02", "tester:me")
	if code, _, errOut := runMove(t, project, "W-02", "finish", nil); code != OK {
		t.Fatalf("finishing a card in a full column = %d (%q)", code, errOut)
	}
	// Building holds one card now, so the third card can start; and a card leaving a column over its limit is free.
	if code, _, errOut := runMove(t, project, "W-03", "start", nil); code != OK {
		t.Fatalf("a freed slot did not take the third card: %d (%q)", code, errOut)
	}
	project = fullBuilding(t)
	claimCard(t, project, "W-02", "tester:me")
	if code, _, errOut := runMove(t, project, "W-02", "paused", nil); code != OK {
		t.Fatalf("pausing a card in a full column = %d (%q)", code, errOut)
	}
}

func TestAMoveWithinTheColumnIsNotCounted(t *testing.T) {
	project := fullBuilding(t)
	claimCard(t, project, "W-02", "tester:me")
	if code, _, errOut := runMove(t, project, "W-02", "building", func(o *Options) { o.Next = str("again") }); code != OK {
		t.Fatalf("a card already in the full column = %d (%q)", code, errOut)
	}
}

func TestAClaimOnACardWhoseColumnIsFullLeavesItAlone(t *testing.T) {
	project := fullBuilding(t)
	store, err := claim.NewStore(project)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Remove("W-03"); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := claimWithStart(t, project, "W-03", claim.ClaimOptions{})
	if code != 0 {
		t.Fatalf("claim: %d %q", code, errOut)
	}
	if !strings.Contains(out, "not moved:") || !strings.Contains(out, "limit of 2") {
		t.Fatalf("the claim does not say why the card stayed: %q", out)
	}
	if got := columnOf(t, project, "W-03"); got != "todo" {
		t.Fatalf("a claim moved a card into a full column: %q", got)
	}
}

func TestNoLimitMeansNoRefusal(t *testing.T) {
	project := testProject(t, strings.Replace(limitedConfig, "wip_limit = 2\n", "", 1))
	for _, id := range []string{"W-01", "W-02", "W-04", "W-05"} {
		putCard(t, project, id, "n", "building", cardOptions{})
	}
	putCard(t, project, "W-03", "three", "todo", cardOptions{})
	claimCard(t, project, "W-03", "tester:me")
	if code, _, errOut := runMove(t, project, "W-03", "start", nil); code != OK {
		t.Fatalf("a column with no limit refused a card: %d (%q)", code, errOut)
	}
}
