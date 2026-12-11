package config

import (
	"fmt"
	"testing"

	"github.com/cloudbusting/kanbanzai/internal/testutil"
)

const doingWith = "doing = \"build\"\n%s"
const duringDoing = `during = "doing"`

func TestAColumnWIPLimitLoadsOnADoingColumn(t *testing.T) {
	project := loadProject(t, testutil.Repo(t, fmt.Sprintf(bareConfig, fmt.Sprintf(doingWith, "wip_limit = 2"), duringDoing)))
	if got := project.ByKey["doing"].WIPLimit; got != 2 {
		t.Fatalf("the doing column's wip_limit = %d, want 2", got)
	}
	if got := project.ByKey["done"].WIPLimit; got != 0 {
		t.Fatalf("a column with no wip_limit has %d, want 0 (none)", got)
	}
}

func TestNoColumnWIPLimitLoadsAsBefore(t *testing.T) {
	project := loadProject(t, testutil.Repo(t, fmt.Sprintf(bareConfig, fmt.Sprintf(doingWith, ""), duringDoing)))
	for _, column := range project.Columns {
		if column.WIPLimit != 0 {
			t.Fatalf("column %s has wip_limit %d with none configured", column.Key, column.WIPLimit)
		}
	}
}

func TestAColumnWIPLimitIsRefusedWhenItCannotBeUsed(t *testing.T) {
	cases := []struct {
		name, doing, want string
	}{
		{"zero", fmt.Sprintf(doingWith, "wip_limit = 0"), "an integer greater than zero"},
		{"negative", fmt.Sprintf(doingWith, "wip_limit = -1"), "an integer greater than zero"},
		{"not a number", fmt.Sprintf(doingWith, `wip_limit = "two"`), "an integer greater than zero"},
		{"a fraction", fmt.Sprintf(doingWith, "wip_limit = 1.5"), "an integer greater than zero"},
		{"not a Doing column", "wip_limit = 2", "column 'doing': wip_limit goes on a Doing column"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := loadError(t, testutil.Repo(t, fmt.Sprintf(bareConfig, tc.doing, "")))
			if err == nil {
				t.Fatal("the config loaded without an error")
			}
			requireContains(t, err.Error(), tc.want)
		})
	}
}

func TestAColumnWIPLimitIsInTheConfigJSON(t *testing.T) {
	project := loadProject(t, testutil.Repo(t, fmt.Sprintf(bareConfig, fmt.Sprintf(doingWith, "wip_limit = 3"), duringDoing)))
	for _, entry := range project.AsDict()["columns"].([]any) {
		column := entry.(map[string]any)
		want := any(nil)
		if column["key"] == "doing" {
			want = 3
		}
		if column["wip_limit"] != want {
			t.Fatalf("column %v wip_limit = %v, want %v", column["key"], column["wip_limit"], want)
		}
	}
}
