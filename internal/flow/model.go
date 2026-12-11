// Package flow is the workflow command's core: the resolved flow as one model, the flow file a project proposes,
// its validation, the plan that migrates the board to it, and the apply that carries the plan out and can undo it.
//
// The flow is three tables of .kanbanzai/config.toml: [flow], [[columns]] and [steps.<name>], and, when a flow file
// carries them, the project's [routes.<name>] (what the do, triage and cleanup skills also follow). Everything else in
// the config is not the command's to read or write.
package flow

import (
	"sort"

	"github.com/cloudbusting/kanbanzai/internal/board"
	"github.com/cloudbusting/kanbanzai/internal/config"
	"github.com/cloudbusting/kanbanzai/internal/move"
	"github.com/cloudbusting/kanbanzai/internal/workspace"
)

// ModelVersion is the schema_version of `workflow show --json`. New fields are added without raising it.
const ModelVersion = 1

// ColumnInfo is one column, as the config resolved it.
type ColumnInfo struct {
	Key           string   `json:"key"`
	Label         string   `json:"label"`
	Words         []string `json:"words"`
	Folder        string   `json:"folder"`
	Kind          string   `json:"kind"`
	Started       any      `json:"started"`
	Lane          string   `json:"lane"`
	Doing         string   `json:"doing"`
	Next          string   `json:"next"`
	SettledNext   string   `json:"settled_next"`
	Title         string   `json:"title"`
	SettledTitle  string   `json:"settled_title"`
	Worktree      bool     `json:"worktree"`
	WaitsForOwner bool     `json:"waits_for_owner"`
	Gate          string   `json:"gate"`
	GateName      string   `json:"gate_name"`
	GateAfter     string   `json:"gate_after"`
	GateUntil     string   `json:"gate_until"`
	WIPLimit      *int     `json:"wip_limit"` // the most cards the column may hold; null when it has no limit
}

// StepInfo is one step.
type StepInfo struct {
	Name    string   `json:"name"`
	Into    string   `json:"into"`
	During  string   `json:"during"`
	Skill   string   `json:"skill"`
	Extend  []string `json:"extend"`
	Context []string `json:"context"`
	Checks  []string `json:"checks"`
	Active  bool     `json:"active"`

	SkipField  string   `json:"skip_field"`
	SkipValues []string `json:"skip_values"`
}

// RouteInfo is one route: what the do, triage or cleanup skill also follows and reads first.
type RouteInfo struct {
	Name    string   `json:"name"`
	Extend  []string `json:"extend"`
	Context []string `json:"context"`
}

// Transition is a move a card may make without --force: From and To are column keys, Kind says why it is legal
// (start, finish, back, pause, close, skip or conditional early-close).
type Transition struct {
	From string `json:"from"`
	To   string `json:"to"`
	Kind string `json:"kind"`
}

// Gate is a column where a card waits until a condition holds.
type Gate struct {
	Column string `json:"column"`
	Kind   string `json:"kind"` // "owner-approval" for the owner gate, else the gate type
	Step   string `json:"step"`
	Type   string `json:"type"`
	Name   string `json:"name"`
	After  string `json:"after"`
	Until  string `json:"until"`
}

// WIP is the work-in-progress rules.
type WIP struct {
	Limit            int      `json:"limit"`
	StaleDays        int      `json:"stale_days"`
	MoveGraceMinutes float64  `json:"move_grace_minutes"`
	Started          []string `json:"started"`
	Claimed          []string `json:"claimed"`
}

// Isolation is how a card's change is kept apart from the board, by the `[flow] isolation` setting (a worktree and a
// branch per card by default).
type Isolation struct {
	Mode            string   `json:"mode"`
	Setting         string   `json:"setting"`
	WhereVocabulary []string `json:"where_vocabulary"`
	WorktreeColumns []string `json:"worktree_columns"`
	WorktreePattern string   `json:"worktree_pattern"`
	BranchPattern   string   `json:"branch_pattern"`
	BatchBranch     string   `json:"batch_branch_pattern"`
	MainBranch      string   `json:"main_branch"`
	// Integration is `[flow] integration`: "local" when a finished card's branch is merged here, "remote" when the
	// host merges it (a pull request) and this checkout only sees the result.
	Integration string `json:"integration"`
}

// Board is `[board]`: where the cards, the number ledger and the claims live. Recommended is true when the board is
// still on the main branch and the project reviews its work through pull requests (the team-pr preset, or
// `integration = "remote"`): a protected main cannot take the board's own commits, and the board branch can.
type Board struct {
	Home        string `json:"home"`
	Branch      string `json:"branch"`
	Remote      string `json:"remote"`
	Publish     string `json:"publish"`
	Recommended bool   `json:"recommended"`
	Reason      string `json:"reason"`
}

// Preset is the [preset] record of the config: which delivery preset the project was set up from. Flow says whether
// the project's flow still equals that preset's flow file today: "matches", "differs", or empty when there is no
// preset or it is not one this command ships (the cli fills it in; this package cannot read presets).
type Preset struct {
	Name          string `json:"name"`
	DeliveryStyle string `json:"delivery_style"`
	Version       int    `json:"version"`
	Flow          string `json:"flow"`
}

// Model is the whole flow as one value: what `workflow show` prints.
type Model struct {
	SchemaVersion int          `json:"schema_version"`
	Columns       []ColumnInfo `json:"columns"`
	Steps         []StepInfo   `json:"steps"`
	Transitions   []Transition `json:"transitions"`
	Gates         []Gate       `json:"gates"`
	WIP           WIP          `json:"wip"`
	Isolation     Isolation    `json:"isolation"`
	Board         Board        `json:"board"`
	PullOrder     []string     `json:"pull_order"`
	Preset        Preset       `json:"preset"`
	Routes        []RouteInfo  `json:"routes"`
}

func list(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// Build is the model of a loaded project.
func Build(p *config.Project) *Model {
	m := &Model{SchemaVersion: ModelVersion, PullOrder: list(p.PullOrder), Preset: Preset{Name: p.Preset.Name,
		DeliveryStyle: p.Preset.DeliveryStyle, Version: p.Preset.Version}}
	for _, c := range p.Columns {
		m.Columns = append(m.Columns, ColumnInfo{Key: c.Key, Label: c.Label, Words: list(c.Words), Folder: c.Folder,
			Kind: c.Kind, Started: c.Started, Title: c.Title, SettledTitle: c.SettledTitle, Lane: c.Lane, Doing: c.Doing, Next: c.Next, SettledNext: c.SettledNext,
			Worktree: c.Worktree, WaitsForOwner: c.WaitsForOwner, Gate: c.Gate.Type, GateName: c.Gate.Name,
			GateAfter: c.Gate.After, GateUntil: c.Gate.Until})
		if c.WIPLimit > 0 {
			limit := c.WIPLimit
			m.Columns[len(m.Columns)-1].WIPLimit = &limit
		}
	}
	m.Steps = []StepInfo{}
	for _, name := range p.StepOrder {
		s := p.Steps[name]
		m.Steps = append(m.Steps, StepInfo{Name: s.Name, Into: s.Into, During: s.During, Skill: s.Skill,
			Extend: list(s.Extend), Context: list(s.Context), Checks: list(s.Checks), Active: s.Active,
			SkipField: s.SkipField, SkipValues: list(s.SkipValues)})
	}
	m.Routes = routeInfos(p.Routes)
	m.Transitions = Transitions(p)
	m.Gates = []Gate{}
	m.WIP = WIP{Limit: p.WIPLimit, StaleDays: p.StaleDays, MoveGraceMinutes: p.MoveGraceMinutes, Started: []string{},
		Claimed: []string{}}
	m.Isolation = Isolation{Mode: workspace.ModeName(p), Setting: workspace.Of(p),
		WhereVocabulary: workspace.Vocabulary(p), WorktreeColumns: []string{}, WorktreePattern: p.WorktreePattern,
		BranchPattern: p.BranchPattern, BatchBranch: p.BatchBranchPattern, MainBranch: p.MainBranch,
		Integration: p.Integration}
	m.Board = Board{Home: p.BoardHome, Branch: p.BoardBranch, Remote: p.BoardRemote, Publish: p.BoardPublish}
	if !p.BoardOnBranch() {
		switch {
		case p.Preset.Name == "team-pr":
			m.Board.Recommended, m.Board.Reason = true, "the team-pr preset is for a team that merges through reviewed pull requests, so its main branch is usually protected and cannot take the board's own commits"
		case p.Integration == "remote":
			m.Board.Recommended, m.Board.Reason = true, "integration is remote: the host merges through reviewed pull requests, so main is usually protected and cannot take the board's own commits"
		}
	}
	for _, c := range p.Columns {
		if c.Gate.Set() {
			kind := c.Gate.Type
			if kind == "owner" {
				kind = "owner-approval"
			}
			m.Gates = append(m.Gates, Gate{Column: c.Key, Kind: kind, Step: c.Next, Type: c.Gate.Type,
				Name: c.Gate.Name, After: c.Gate.After, Until: c.Gate.Until})
		} else if c.WaitsForOwner {
			// The old note on a column a gate cannot sit on: shown as before, enforced nowhere.
			m.Gates = append(m.Gates, Gate{Column: c.Key, Kind: "owner-approval", Step: c.Next, Type: "owner"})
		}
		if c.StartedBool() {
			m.WIP.Started = append(m.WIP.Started, c.Key)
		}
		if c.CountsWithClaim() {
			m.WIP.Claimed = append(m.WIP.Claimed, c.Key)
		}
		if c.Worktree {
			m.Isolation.WorktreeColumns = append(m.Isolation.WorktreeColumns, c.Key)
		}
	}
	return m
}

// routeInfos lists a project's routes in name order, `[]` rather than null when it has none.
func routeInfos(routes map[string]config.Route) []RouteInfo {
	infos := []RouteInfo{}
	names := make([]string, 0, len(routes))
	for name := range routes {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		infos = append(infos, RouteInfo{Name: name, Extend: list(routes[name].Extend), Context: list(routes[name].Context)})
	}
	return infos
}

// Transitions is every move a card can make without --force, as the move command allows it: the union of
// move.LegalTargets over each column, for a card that is settled or not and for a card that skips every step with a skip rule or none. The
// rules live in the move package; this only asks it.
func Transitions(p *config.Project) []Transition {
	found := []Transition{}
	seen := map[Transition]bool{}
	done := ""
	for _, c := range p.Columns {
		if c.Kind == "done" {
			done = c.Key
			break
		}
	}
	for _, c := range p.Columns {
		if c.Kind == "open" && done != "" {
			found = append(found, Transition{From: c.Key, To: done, Kind: "early-close"})
		}
		for _, settled := range []bool{false, true} {
			for _, skips := range []bool{false, true} {
				card := &board.Card{}
				if settled {
					card.Next = "settled"
				}
				var skipped func(string) bool
				if skips {
					skipped = func(name string) bool { return p.Steps[name].SkipField != "" }
				}
				targets := move.LegalTargets(p, c.Key, card, skipped)
				for _, to := range p.Columns {
					why, ok := targets[to.Key]
					if !ok || why == "stay" {
						continue
					}
					t := Transition{From: c.Key, To: to.Key, Kind: why}
					if !seen[t] {
						seen[t] = true
						found = append(found, t)
					}
				}
			}
		}
	}
	return found
}
