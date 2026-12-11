// The project and its configuration: where the board lives, and the workflow as data.
//
// The project is the main checkout: the parent of `git rev-parse --git-common-dir`, the .git every worktree
// shares, so every worktree reaches one board and one set of claims. KANBANZAI_PROJECT names the main checkout
// directly.
//
// The configuration is the shipped defaults with the project's .kanbanzai/config.toml merged over it: tables merge
// key by key, and anything else (a list, so the whole [[columns]] list too) replaces. If the main checkout has no
// config file yet, the current worktree's is used, so a branch that introduces the config can be tried before it
// is merged.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/cloudbusting/kanbanzai"
	"github.com/cloudbusting/kanbanzai/internal/gitutil"
	"github.com/cloudbusting/kanbanzai/internal/typeid"
)

var kinds = []string{"open", "parked", "done"}

// ConfigError is a configuration that cannot be used.
type ConfigError struct{ Message string }

func (e *ConfigError) Error() string { return e.Message }

func errf(format string, args ...any) *ConfigError {
	return &ConfigError{Message: fmt.Sprintf(format, args...)}
}

// NoProject means there is no project here: not a git checkout, and no KANBANZAI_PROJECT.
// Folder is set for exactly that case: the folder is simply not a project, as against an override or a working
// directory that could not be used.
type NoProject struct {
	Message string
	Folder  bool
}

func (e *NoProject) Error() string { return e.Message }

// IsNotAProject reports whether err says the folder is not a project (no checkout, no override), which is an
// answer, not a failure.
func IsNotAProject(err error) bool {
	var target *NoProject
	return errors.As(err, &target) && target.Folder
}

// IsNoProject reports whether err is a NoProject.
func IsNoProject(err error) bool {
	var target *NoProject
	return errors.As(err, &target)
}

// Column is one column of the board.
type Column struct {
	Key           string
	Label         string
	Words         []string
	Folder        string
	Kind          string
	Started       any // true, false, or "claimed"
	Next          string
	SettledNext   string
	Title         string
	SettledTitle  string
	Worktree      bool
	WaitsForOwner bool // true for gate = "owner" (the older `waits_for_owner = true` is the same thing)
	Gate          Gate
	Lane          string
	Doing         string
	WIPLimit      int // the most cards the column may hold; 0 is no limit. Only a Doing column takes one.
}

// StartedBool is true when the column counts toward the cap whether or not it has a live claim.
func (c Column) StartedBool() bool {
	value, ok := c.Started.(bool)
	return ok && value
}

// CountsWithClaim is true for the first column, which counts only when a live claim holds a card.
func (c Column) CountsWithClaim() bool {
	value, ok := c.Started.(string)
	return ok && value == "claimed"
}

// RouteNames are the skills that run a card along its route and so take `extend` and `context` of their own: the
// main-session skills that span steps. A route is not a step: it moves no card and is not a column's next step.
var RouteNames = []string{"do", "triage", "cleanup"}

// Route is what a project adds to one of those skills.
type Route struct {
	Name    string
	Extend  []string
	Context []string
}

// Step is one workflow step.
type Step struct {
	Name    string
	Into    string
	Skill   string
	Extend  []string
	Context []string
	Checks  []string
	Active  bool
	During  string

	// SkipField and SkipValues make a card skip the step: its brief's SkipField (a head line or a "## " section)
	// starts with one of SkipValues. Both set, or neither.
	SkipField  string
	SkipValues []string
}

// Project is one project's resolved configuration: its paths, columns and steps.
type Project struct {
	Root      string
	Toplevel  string
	GitCommon string

	ConfigFile         string
	ConfigVersion      int
	ConfigAllowUnknown []string
	IgnoredUnknown     []string

	Prefix             string
	Digits             int
	Typed              bool // true when [[types]] configures typed ids; Prefix is then unused
	Types              []typeid.Type
	TypeSet            *typeid.Set
	DefaultType        string
	ProjectKey         string
	BriefSchemas       map[string]BriefSchema
	Owner              string
	MainBranch         string
	Preset             PresetRecord      // the delivery preset the config was written from; empty for a hand-made config
	Isolation          string            // worktree, branch, shared or external: how a card's change is kept apart
	Integration        string            // local or remote: whether a finished card's branch is merged here or on the remote
	BoardHome          string            // main or branch: where the cards, the number ledger and the claims live
	BoardBranch        string            // the board branch's name, when BoardHome is branch
	BoardRemote        string            // the remote the board branch is fetched from and pushed to, by name
	BoardPublish       string            // ask or auto: whether the board commands may fetch and push the board branch unasked
	StorePlugin        string            // the store that keeps the cards: "files" (the default), or a plugin's bare name
	StorePrefix        string            // a remote store's id prefix: its cards are PREFIX-<number>
	StoreQuery         string            // a remote store's query, store-native and passed verbatim; empty means all
	StoreSettings      map[string]string // [store.settings], passed to the plugin as data
	WorktreePattern    string
	WorktreeCommand    string // the host's own command that makes a card's worktree, printed by `workspace`; empty: git's
	BranchPattern      string
	BatchBranchPattern string
	OwnerEnv           string
	LeaseMinutes       float64

	Home              string
	Work              string
	LinkBase          string // the cards folder the project's work setting names: where a brief's relative links were written from, whichever store keeps it
	State             string
	Claims            string
	Numbers           string
	Batches           string
	Template          string
	TemplateIsShipped bool
	Context           []string
	contextPaths      []string

	WIPLimit         int
	StaleDays        int
	MoveGraceMinutes float64
	PullOrder        []string

	Columns     []Column
	ByKey       map[string]Column
	StageColumn map[string]string
	Folders     []string
	OpenKeys    []string

	Steps     map[string]Step
	StepOrder []string
	Routes    map[string]Route // [routes.<name>]: what the do, triage and cleanup skills also follow and read first

	IDPattern  string
	CardRe     *regexp.Regexp
	TitleRe    *regexp.Regexp
	CardFileRe *regexp.Regexp
	ParseRe    *regexp.Regexp
	// storeParseRe parses a remote store's id, any case, capturing its number
	storeParseRe *regexp.Regexp
	IDInRe       *regexp.Regexp

	cfg map[string]any
}

// Find locates the project from start (the current directory when empty) and loads its configuration.
func Find(start string) (*Project, error) {
	root, top, common, err := locate(start)
	if err != nil {
		return nil, err
	}
	return New(root, top, common, nil)
}

// Locate finds the shared main checkout without loading its configuration, for diagnosis and upgrades.
func Locate(start string) (root, top, common string, err error) { return locate(start) }

// New loads the configuration for a project whose main checkout is root.
func New(root, toplevel, gitCommon string, extra map[string]any) (*Project, error) {
	return load(root, toplevel, gitCommon, extra, true)
}

// load is New; readFile false skips the project's config file, for a text that is checked before it is written.
func load(root, toplevel, gitCommon string, extra map[string]any, readFile bool) (*Project, error) {
	root = absolute(root)
	if toplevel == "" {
		toplevel = root
	}
	defaults, err := readDefaults()
	if err != nil {
		return nil, err
	}
	defaultProject, _ := defaults["project"].(map[string]any)
	home := asString(defaultProject["home"], ".kanbanzai")
	merged := defaults
	configFile := ""
	ignored := []string{}
	candidates := []string{}
	if readFile {
		candidates = uniqueStrings([]string{root, toplevel})
	}
	for _, base := range candidates {
		candidate := configCandidate(base, home)
		if _, statErr := os.Lstat(candidate); statErr == nil {
			configFile = candidate
			over, err := ReadTOML(candidate)
			if err != nil {
				return nil, err
			}
			if err := validateVersion(over, candidate); err != nil {
				return nil, err
			}
			ignored, err = validateSchema(over, candidate)
			if err != nil {
				return nil, err
			}
			merged = merge(defaults, over)
			break
		} else if !os.IsNotExist(statErr) {
			return nil, errf("%s: cannot inspect config (%v)", candidate, statErr)
		}
	}
	if extra != nil {
		if _, exists := extra["config_version"]; exists {
			if err := validateVersion(extra, "config overrides"); err != nil {
				return nil, err
			}
		}
		if _, err := validateSchema(extra, "config overrides"); err != nil {
			return nil, err
		}
		merged = merge(merged, extra)
	}
	p := &Project{
		Root:           root,
		Toplevel:       absolute(toplevel),
		GitCommon:      absoluteOrEmpty(gitCommon),
		ConfigFile:     configFile,
		cfg:            merged,
		ConfigVersion:  CurrentVersion,
		IgnoredUnknown: ignored,
	}
	p.ConfigAllowUnknown, _ = stringList(merged["config_allow_unknown"])
	if err := p.build(); err != nil {
		return nil, qualifyError(sourceName(configFile), err)
	}
	return p, nil
}

// ReadTOML reads a config file, naming it in every error.
func ReadTOML(path string) (map[string]any, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, errf("%s: cannot inspect config (%v)", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, errf("%s: config must be a regular file; replace the directory or special file", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errf("%s: cannot be read (%v)", path, err)
	}
	parsed, err := parseTOML(string(data))
	if err != nil {
		return nil, errf("%s: %v", path, err)
	}
	return parsed, nil
}

func readDefaults() (map[string]any, error) {
	data, err := kanbanzai.Files.ReadFile("defaults/config.toml")
	if err != nil {
		return nil, errf("defaults/config.toml: cannot be read (%v)", err)
	}
	parsed, err := parseTOML(string(data))
	if err != nil {
		return nil, errf("defaults/config.toml: %v", err)
	}
	if err := validateVersion(parsed, "defaults/config.toml"); err != nil {
		return nil, err
	}
	if _, err := validateSchema(parsed, "defaults/config.toml"); err != nil {
		return nil, err
	}
	return parsed, nil
}

func locate(start string) (string, string, string, error) {
	if start == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return "", "", "", &NoProject{Message: "cannot find the current directory"}
		}
		start = cwd
	}
	top, _ := gitutil.Git(start, "rev-parse", "--show-toplevel")
	common, _ := gitutil.Git(start, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if override := strings.TrimSpace(os.Getenv("KANBANZAI_PROJECT")); override != "" {
		root, err := filepath.Abs(override)
		if err != nil {
			return "", "", "", &NoProject{Message: fmt.Sprintf("KANBANZAI_PROJECT is not a folder: %s", override)}
		}
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			return "", "", "", &NoProject{Message: fmt.Sprintf("KANBANZAI_PROJECT is not a folder: %s", override)}
		}
		if top == "" {
			top = root
		}
		shared, _ := gitutil.Git(root, "rev-parse", "--path-format=absolute", "--git-common-dir")
		return root, absolute(top), absoluteOrEmpty(shared), nil
	}
	if top == "" || common == "" {
		return "", "", "", &NoProject{Message: "not in a git checkout (and KANBANZAI_PROJECT is not set)", Folder: true}
	}
	shared := absolute(common)
	root := shared
	if filepath.Base(shared) == ".git" {
		root = filepath.Dir(shared)
	} else {
		root = absolute(top)
	}
	return root, absolute(top), shared, nil
}

func configCandidate(base, home string) string {
	if filepath.IsAbs(home) {
		return filepath.Join(home, "config.toml")
	}
	return filepath.Join(base, home, "config.toml")
}

// PresetRecord is the [preset] table: which delivery preset a project's config was written from. It is a record,
// not a setting: nothing in the core reads it to decide anything, and a hand-made config has none.
type PresetRecord struct {
	Name          string
	DeliveryStyle string
	Version       int
}

// build turns the merged TOML into the typed configuration.
func (p *Project) build() error {
	project, err := p.section("project")
	if err != nil {
		return err
	}
	claims, err := p.section("claims")
	if err != nil {
		return err
	}
	flow, err := p.section("flow")
	if err != nil {
		return err
	}

	p.Digits = asInt(project["digits"], 2)
	if p.Digits == 0 {
		p.Digits = 2
	}
	types, err := p.types()
	if err != nil {
		return err
	}
	if len(types) == 0 {
		p.Typed = false
		p.Prefix = strings.TrimSpace(asString(project["prefix"], ""))
		if !regexp.MustCompile(`^[A-Za-z]+$`).MatchString(p.Prefix) {
			return errf("project.prefix must be letters only, not '%s'", p.Prefix)
		}
	} else {
		p.Typed = true
		p.Prefix = strings.TrimSpace(asString(project["prefix"], ""))
		if p.Prefix != "" && !regexp.MustCompile(`^[A-Za-z]+$`).MatchString(p.Prefix) {
			return errf("project.prefix is the legacy card id prefix and must be letters only, not '%s'", p.Prefix)
		}
		set, err := typeid.Validate(types, asString(project["default_type"], ""),
			asString(project["project_key"], ""), p.Digits)
		if err != nil {
			return errf("[[types]]: %v", err)
		}
		p.TypeSet = set
		p.Types = set.Types
		p.DefaultType = set.Default
		p.ProjectKey = set.ProjectKey
	}
	if err := p.loadBriefSchemas(); err != nil {
		return err
	}
	p.Owner = asString(project["owner"], "the user")
	p.MainBranch = asString(project["main_branch"], "main")
	p.WorktreePattern = asString(project["worktree"], "../worktrees/{repo}/{id}")
	p.BranchPattern = asString(project["branch"], "{id}")
	p.BatchBranchPattern = asString(project["batch_branch"], "batch/{id}")
	p.WorktreeCommand = strings.TrimSpace(asString(project["worktree_command"], ""))
	if err := p.checkPlacements(); err != nil {
		return err
	}

	if p.Home, err = p.path(asString(project["home"], ".kanbanzai")); err != nil {
		return err
	}
	if p.Work, err = p.path(asString(project["work"], ".kanbanzai/work")); err != nil {
		return err
	}
	p.LinkBase = p.Work
	if p.State, err = p.path(asString(project["state"], ".kanbanzai/state")); err != nil {
		return err
	}
	claimsDefault := filepath.Join(p.State, "claims")
	if p.Claims, err = p.path(or(asString(project["claims"], ""), claimsDefault)); err != nil {
		return err
	}
	numbersDefault := filepath.Join(p.State, "numbers")
	if p.Numbers, err = p.path(or(asString(project["numbers"], ""), numbersDefault)); err != nil {
		return err
	}
	batchesDefault := filepath.Join(p.Work, "batches")
	if p.Batches, err = p.path(or(asString(project["batches"], ""), batchesDefault)); err != nil {
		return err
	}
	if template := asString(project["template"], ""); template != "" {
		if p.Template, err = p.path(template); err != nil {
			return err
		}
		p.TemplateIsShipped = false
	} else {
		p.Template = ""
		p.TemplateIsShipped = true
	}
	context, err := stringList(project["context"])
	if err != nil {
		return errf("project.context must be a list of files")
	}
	p.Context = context
	for _, item := range context {
		if _, err := p.path(item); err != nil {
			return err
		}
	}

	p.LeaseMinutes = asFloat(claims["lease_minutes"], 120)
	if p.LeaseMinutes == 0 {
		p.LeaseMinutes = 120
	}
	p.OwnerEnv = asString(claims["owner_env"], "KANBANZAI_OWNER")
	if p.OwnerEnv == "" {
		p.OwnerEnv = "KANBANZAI_OWNER"
	}
	p.Isolation = asString(flow["isolation"], "worktree")
	if err := p.checkWorktreeCommand(); err != nil {
		return err
	}
	p.Integration = asString(flow["integration"], "local")
	if err := p.loadBoard(); err != nil {
		return err
	}
	if err := p.loadStore(); err != nil {
		return err
	}
	preset, err := p.section("preset")
	if err != nil {
		return err
	}
	p.Preset = PresetRecord{Name: asString(preset["name"], ""), DeliveryStyle: asString(preset["delivery_style"], ""),
		Version: asInt(preset["version"], 0)}
	p.WIPLimit = asInt(flow["wip_limit"], 5)
	if p.WIPLimit == 0 {
		p.WIPLimit = 5
	}
	p.StaleDays = asInt(flow["stale_days"], 7)
	if p.StaleDays == 0 {
		p.StaleDays = 7
	}
	p.MoveGraceMinutes = asFloat(flow["move_grace_minutes"], 10)
	if p.MoveGraceMinutes == 0 {
		p.MoveGraceMinutes = 10
	}
	if err := p.columns(); err != nil {
		return err
	}
	if err := p.steps(); err != nil {
		return err
	}
	if err := p.routes(); err != nil {
		return err
	}
	pullOrder, err := stringList(flow["pull_order"])
	if err != nil {
		return errf("flow.pull_order must be a list of column keys")
	}
	for _, key := range pullOrder {
		column, ok := p.ByKey[key]
		if !ok {
			return errf("flow.pull_order names '%s', which is not a column: set flow.pull_order when you set "+
				"[[columns]]", key)
		}
		if column.Next == "" {
			return errf("flow.pull_order names '%s', which has no next step", key)
		}
	}
	p.PullOrder = pullOrder

	typedPattern, looseTyped := "", ""
	if p.Typed {
		typedPattern = p.TypeSet.IDPattern()
		looseTyped = p.TypeSet.LooseIDPattern()
	}
	legacyPattern, looseLegacy := "", ""
	if p.Prefix != "" {
		legacyPattern = regexp.QuoteMeta(p.Prefix) + `-\d{` + strconv.Itoa(p.Digits) + `,}`
		looseLegacy = regexp.QuoteMeta(p.Prefix) + `-(\d+)`
	}
	p.IDPattern = alternatives(typedPattern, legacyPattern)
	looseIDs := alternatives(looseTyped, looseLegacy)
	if p.RemoteStore() && p.StorePrefix != "" {
		p.IDPattern = alternatives(p.IDPattern, regexp.QuoteMeta(p.StorePrefix)+`-[1-9]\d*`)
		looseIDs = alternatives(looseIDs, regexp.QuoteMeta(p.StorePrefix)+`-\d+`)
		p.storeParseRe = regexp.MustCompile(`(?i)^` + regexp.QuoteMeta(p.StorePrefix) + `-(\d+)$`)
	}
	p.CardRe = regexp.MustCompile(`^` + p.IDPattern + `$`)
	p.TitleRe = regexp.MustCompile(`^# (` + p.IDPattern + `): (.+)$`)
	p.CardFileRe = regexp.MustCompile(`^(` + p.IDPattern + `)-.+\.md$`)
	p.IDInRe = regexp.MustCompile(`(?i)(?:` + looseIDs + `)`)
	if looseLegacy != "" {
		p.ParseRe = regexp.MustCompile(`(?i)^` + looseLegacy + `$`)
	}
	return nil
}

// alternatives is a non-capturing group of the two patterns, or the one that is set.
func alternatives(first, second string) string {
	switch {
	case first != "" && second != "":
		return "(?:" + first + "|" + second + ")"
	case first != "":
		return first
	default:
		return second
	}
}

// types reads the project's [[types]] list. An empty list keeps the legacy single-prefix ids.
func (p *Project) types() ([]typeid.Type, error) {
	raw, ok := p.cfg["types"]
	if !ok || raw == nil {
		return nil, nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, errf("types must be a list of [[types]] tables")
	}
	out := make([]typeid.Type, 0, len(items))
	for index, item := range items {
		entry, ok := item.(map[string]any)
		if !ok {
			return nil, errf("[[types]] #%d must be a table", index+1)
		}
		value := typeid.Type{
			Key:          asString(entry["key"], ""),
			Label:        asString(entry["label"], ""),
			Prefix:       asString(entry["prefix"], ""),
			Schema:       asString(entry["schema"], ""),
			Colour:       asString(entry["colour"], ""),
			Icon:         asString(entry["icon"], ""),
			Description:  asString(entry["description"], ""),
			BranchPrefix: asString(entry["branch_prefix"], ""),
		}
		if template := strings.TrimSpace(asString(entry["template"], "")); template != "" {
			path, err := p.path(template)
			if err != nil {
				return nil, err
			}
			value.Template = path
		}
		out = append(out, value)
	}
	return out, nil
}

func (p *Project) section(name string) (map[string]any, error) {
	value, ok := p.cfg[name]
	if !ok || value == nil {
		return map[string]any{}, nil
	}
	table, ok := value.(map[string]any)
	if !ok {
		return nil, errf("[%s] must be a table", name)
	}
	return table, nil
}

func (p *Project) columns() error {
	raw, ok := p.cfg["columns"].([]any)
	if !ok || len(raw) == 0 {
		return errf("there are no [[columns]]")
	}
	columns := make([]Column, 0, len(raw))
	allKeys := make([]string, 0, len(raw))
	for _, item := range raw {
		if entry, ok := item.(map[string]any); ok {
			allKeys = append(allKeys, asString(entry["key"], ""))
		}
	}
	for _, item := range raw {
		entry, ok := item.(map[string]any)
		if !ok || asString(entry["key"], "") == "" || asString(entry["folder"], "") == "" {
			return errf("every [[columns]] entry needs a key and a folder")
		}
		key := asString(entry["key"], "")
		kind := asString(entry["kind"], "open")
		if kind == "held" {
			return errf("column '%s': the 'held' kind is gone (W-92): a blocked or waiting card stays in the "+
				"column it finished, and a '- **Held:**' line in its brief says so; remove this column", key)
		}
		if !contains(kinds, kind) {
			return errf("column '%s': kind must be one of %s", key, strings.Join(kinds, ", "))
		}
		started := entry["started"]
		if started == nil {
			started = false
		}
		switch value := started.(type) {
		case bool:
		case string:
			if value != "claimed" {
				return errf("column '%s': started must be true, false or \"claimed\"", key)
			}
		default:
			return errf("column '%s': started must be true, false or \"claimed\"", key)
		}
		words, err := stringList(entry["words"])
		if err != nil {
			return errf("column '%s': words must be a list", key)
		}
		if len(words) == 0 {
			words = []string{key}
		}
		for i := range words {
			words[i] = strings.ToLower(words[i])
		}
		gate, err := ParseGate(entry, key, kind, asString(entry["doing"], ""), allKeys)
		if err != nil {
			return err
		}
		limit := asInt(entry["wip_limit"], 0)
		if _, set := entry["wip_limit"]; set && asString(entry["doing"], "") == "" {
			return errf("column '%s': wip_limit goes on a Doing column (one with a doing = \"<step>\" line); a card "+
				"waiting in a Done column is not limited, so remove it or name the step", key)
		}
		columns = append(columns, Column{
			Key:           key,
			Label:         asString(entry["label"], key),
			Words:         words,
			Folder:        asString(entry["folder"], ""),
			Kind:          kind,
			Started:       started,
			Next:          asString(entry["next"], ""),
			SettledNext:   asString(entry["settled_next"], ""),
			Title:         asString(entry["title"], ""),
			SettledTitle:  asString(entry["settled_title"], ""),
			Worktree:      asBool(entry["worktree"]),
			WaitsForOwner: gate.Type == "owner" || asBool(entry["waits_for_owner"]),
			Gate:          gate,
			Lane:          asString(entry["lane"], ""),
			Doing:         asString(entry["doing"], ""),
			WIPLimit:      limit,
		})
	}
	keys := make([]string, 0, len(columns))
	for _, column := range columns {
		keys = append(keys, column.Key)
	}
	if len(uniqueStrings(keys)) != len(keys) {
		return errf("two columns share a key")
	}
	p.Columns = columns
	p.ByKey = make(map[string]Column, len(columns))
	p.StageColumn = map[string]string{}
	for _, column := range columns {
		p.ByKey[column.Key] = column
		for _, word := range column.Words {
			if _, exists := p.StageColumn[word]; exists {
				return errf("the stage word '%s' belongs to two columns", word)
			}
			p.StageColumn[word] = column.Key
		}
	}
	p.Folders = nil
	for _, column := range columns {
		if !contains(p.Folders, column.Folder) {
			p.Folders = append(p.Folders, column.Folder)
		}
	}
	p.OpenKeys = nil
	for _, column := range columns {
		if column.Kind == "open" {
			p.OpenKeys = append(p.OpenKeys, column.Key)
		}
	}
	return nil
}

// routes reads [routes.<name>]. A name that is not one of RouteNames is refused, so a typo is never silently ignored.
func (p *Project) routes() error {
	raw, err := p.section("routes")
	if err != nil {
		return err
	}
	p.Routes = map[string]Route{}
	for name, item := range raw {
		if !slices.Contains(RouteNames, name) {
			return errf("[routes.%s]: a route is one of %s", name, strings.Join(RouteNames, ", "))
		}
		if _, isStep := p.Steps[name]; isStep {
			return errf("[routes.%s] and [steps.%s] share a name: a project has a step or a route of that name, not "+
				"both", name, name)
		}
		entry, ok := item.(map[string]any)
		if !ok {
			return errf("[routes.%s] must be a table", name)
		}
		extend, err := stringList(entry["extend"])
		if err != nil {
			return errf("[routes.%s]: extend must be a list", name)
		}
		context, err := stringList(entry["context"])
		if err != nil {
			return errf("[routes.%s]: context must be a list", name)
		}
		p.Routes[name] = Route{Name: name, Extend: extend, Context: context}
	}
	return nil
}

func (p *Project) steps() error {
	raw, err := p.section("steps")
	if err != nil {
		return err
	}
	steps := make(map[string]Step, len(raw))
	names := make([]string, 0, len(raw))
	for name, item := range raw {
		entry, ok := item.(map[string]any)
		if !ok {
			return errf("[steps.%s] must be a table", name)
		}
		into := asString(entry["into"], "")
		extend, err := stringList(entry["extend"])
		if err != nil {
			return errf("step '%s': extend must be a list", name)
		}
		context, err := stringList(entry["context"])
		if err != nil {
			return errf("step '%s': context must be a list", name)
		}
		checks, err := stringList(entry["checks"])
		if err != nil {
			return errf("step '%s': checks must be a list", name)
		}
		skipField := asString(entry["skip_field"], "")
		skipValues, err := stringList(entry["skip_values"])
		if err != nil {
			return errf("step '%s': skip_values must be a list", name)
		}
		if (skipField == "") != (len(skipValues) == 0) {
			return errf("step '%s': skip_field and skip_values go together: set both or neither", name)
		}
		for _, value := range skipValues {
			if strings.TrimSpace(value) == "" {
				return errf("step '%s': skip_values must not hold an empty value", name)
			}
		}
		during := asString(entry["during"], "")
		if _, ok := p.ByKey[during]; !ok {
			during = ""
		}
		_, active := p.ByKey[into]
		steps[name] = Step{
			Name:    name,
			Into:    into,
			Skill:   asString(entry["skill"], ""),
			Extend:  extend,
			Context: context,
			Checks:  checks,
			Active:  active,
			During:  during,

			SkipField: skipField, SkipValues: skipValues,
		}
		names = append(names, name)
	}
	sort.Strings(names)
	p.Steps = steps
	p.StepOrder = names

	for _, column := range p.Columns {
		for _, name := range []string{column.Next, column.SettledNext} {
			if name == "" {
				continue
			}
			step, ok := p.Steps[name]
			if !ok {
				return errf("column '%s': its next step '%s' is not defined in [steps]", column.Key, name)
			}
			if !step.Active {
				return errf("column '%s': step '%s' moves a card into '%s', which is not a column",
					column.Key, name, step.Into)
			}
		}
	}
	for _, column := range p.Columns {
		if column.Doing == "" {
			continue
		}
		step, ok := p.Steps[column.Doing]
		if !ok {
			return errf("column '%s': its `doing` names '%s', a step that is not defined in [steps]",
				column.Key, column.Doing)
		}
		if step.During != column.Key {
			return errf("column '%s': it is the Doing column of step '%s', but that step's `during` is '%s', "+
				"not '%s'", column.Key, column.Doing, step.During, column.Key)
		}
	}
	for name, step := range p.Steps {
		if step.During == "" {
			continue
		}
		column, ok := p.ByKey[step.During]
		if !ok {
			continue
		}
		if column.Doing != name {
			return errf("step '%s': its `during` column '%s' must say `doing = \"%s\"`", name, step.During, name)
		}
	}
	return nil
}

var (
	// A conservative subset of what git allows in a branch name, so a name never reads as an option and never needs quoting.
	boardBranchName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)
	// A remote is named, never given as a URL: the address stays in git's own configuration.
	boardRemoteName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
)

// loadBoard reads [board]: where the cards, the number ledger and the claims live. The default is the main branch,
// which is how a project has always worked.
func (p *Project) loadBoard() error {
	board, err := p.section("board")
	if err != nil {
		return err
	}
	p.BoardHome = asString(board["home"], "main")
	p.BoardBranch = asString(board["branch"], "kanbanzai-board")
	p.BoardRemote = asString(board["remote"], "origin")
	p.BoardPublish = asString(board["publish"], "ask")
	// an empty string is a mistake, not a request for the default
	for _, key := range []string{"branch", "remote"} {
		if text, set := board[key].(string); set && strings.TrimSpace(text) == "" {
			return errf("board.%s must not be empty: leave the key out to use its default", key)
		}
	}
	name := p.BoardBranch
	if !boardBranchName.MatchString(name) || strings.Contains(name, "..") || strings.Contains(name, "//") ||
		strings.HasSuffix(name, "/") || strings.HasSuffix(name, ".") || strings.HasSuffix(name, ".lock") ||
		strings.Contains(name, "/.") || strings.Contains(name, ".lock/") {
		return errf("board.branch '%s' is not a usable branch name: use letters, digits, '.', '_', '-' and '/', starting with a "+
			"letter or digit, with no '..', '//', trailing '/', '.' or '.lock'", name)
	}
	if !boardRemoteName.MatchString(p.BoardRemote) {
		return errf("board.remote '%s' must be the name of a git remote (letters, digits, '.', '_', '-'), not an address", p.BoardRemote)
	}
	if !p.BoardOnBranch() {
		return nil
	}
	if name == p.MainBranch {
		return errf("board.branch '%s' is the main branch: the board branch exists to keep the board off it", name)
	}
	rel, err := filepath.Rel(p.Root, p.Work)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errf("board.home is \"branch\", so project.work must be a folder inside the main checkout (the board branch is "+
			"checked out there), not %s", p.Work)
	}
	// The number ledger and the claims are shared state: they live on the board branch, beside the cards, so a push
	// decides who took a number or a card first. A folder the project chose itself stays where it put it.
	project, err := p.section("project")
	if err != nil {
		return err
	}
	if asString(project["numbers"], "") == "" {
		p.Numbers = filepath.Join(p.Work, ".ledger")
	}
	if asString(project["claims"], "") == "" {
		p.Claims = filepath.Join(p.Work, ".claims")
	}
	return nil
}

// LinkDir is the folder a brief's relative links were written from: the brief's place under the work setting's
// folder (LinkBase), which is where it sits unless a store plugin keeps its working copy elsewhere. A path outside the
// cards folder is read where it sits.
func (p *Project) LinkDir(path string) string {
	dir := filepath.Dir(path)
	rel, err := filepath.Rel(p.Work, dir)
	if err != nil || p.LinkBase == "" || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return dir
	}
	return filepath.Join(p.LinkBase, rel)
}

// RemoteStore reports whether the cards are kept by a store plugin rather than in the project's files.
func (p *Project) RemoteStore() bool { return p.StorePlugin != "files" }

// StoreTypedIDs reports whether a store's cards use the project's own type ids (TASK-12) rather than one store
// prefix (PROJ-12): a typed project that leaves [store] prefix out.
func (p *Project) StoreTypedIDs() bool { return p.RemoteStore() && p.StorePrefix == "" }

var storePrefix = regexp.MustCompile(`^[A-Z][A-Z0-9]*$`)

// loadStore reads [store]: which store keeps the cards. The default is the project's own files, which is how a
// project has always worked. A remote store keeps a working copy of its cards under the state folder, which git
// ignores, so tickets never land in the repository.
func (p *Project) loadStore() error {
	table, err := p.section("store")
	if err != nil {
		return err
	}
	p.StorePlugin = asString(table["plugin"], "files")
	p.StorePrefix = asString(table["prefix"], "")
	p.StoreQuery = asString(table["query"], "")
	p.StoreSettings = map[string]string{}
	if settings, ok := table["settings"].(map[string]any); ok {
		for key, value := range settings {
			if text, ok := value.(string); ok {
				p.StoreSettings[key] = text
			}
		}
	}
	if !p.RemoteStore() {
		if p.StorePrefix != "" {
			return errf("store.prefix is for a store plugin; the files store's ids are the project's types")
		}
		return nil
	}
	if p.BoardOnBranch() {
		return errf("store.plugin '%s' keeps the cards elsewhere, so the board cannot also be on a board branch: "+
			"remove [board] home = \"branch\" or the [store] plugin", p.StorePlugin)
	}
	if p.StorePrefix == "" && p.Typed {
		// the cards keep the project's type ids: the type's prefix and the store's own number
		p.Work = filepath.Join(p.State, "store", "work")
		return nil
	}
	if !storePrefix.MatchString(p.StorePrefix) {
		return errf("store.prefix '%s' must be the store's id prefix in upper-case letters and digits, such as "+
			"PROJ for PROJ-123", p.StorePrefix)
	}
	for _, taken := range append(p.CardPrefixes(), p.Prefix) {
		if strings.EqualFold(taken, p.StorePrefix) {
			return errf("store.prefix '%s' is already a card type's prefix: choose the store's own", p.StorePrefix)
		}
	}
	p.Work = filepath.Join(p.State, "store", "work")
	return nil
}

// storeCardNumber is (number, true) for a remote store's id in any case.
func (p *Project) storeCardNumber(value string) (int, bool) {
	if p.storeParseRe == nil {
		return 0, false
	}
	match := p.storeParseRe.FindStringSubmatch(strings.TrimSpace(value))
	if match == nil {
		return 0, false
	}
	number, err := strconv.Atoi(match[1])
	if err != nil || number <= 0 {
		return 0, false
	}
	return number, true
}

// BoardOnBranch reports whether the board lives on its own branch, off the main branch.
func (p *Project) BoardOnBranch() bool { return p.BoardHome == "branch" }

// WorktreeCommandPlaceholders are the values a project.worktree_command can name.
var WorktreeCommandPlaceholders = []string{"{id}", "{branch}", "{path}", "{base}", "{main}"}

// checkWorktreeCommand refuses a make command that cannot be printed as it is written: it is one line, names only
// the values `workspace` has, and belongs to a project that makes a worktree per card.
func (p *Project) checkWorktreeCommand() error {
	if p.WorktreeCommand == "" {
		return nil
	}
	if strings.ContainsAny(p.WorktreeCommand, "\r\n") {
		return errf("project.worktree_command must be one line")
	}
	for _, found := range anyPlaceholder.FindAllString(p.WorktreeCommand, -1) {
		if !slices.Contains(WorktreeCommandPlaceholders, found) {
			return errf("project.worktree_command uses %s, which is not a value it can take (they are %s)", found,
				strings.Join(WorktreeCommandPlaceholders, ", "))
		}
	}
	if p.Isolation != "worktree" {
		return errf("project.worktree_command makes a worktree, but flow.isolation is %q; remove it or use isolation "+
			"\"worktree\"", p.Isolation)
	}
	return nil
}

var anyPlaceholder = regexp.MustCompile(`\{[^{}]*\}`)

// checkPlacements refuses a placeholder where it cannot be worked out: {type} and {branch_prefix} come from a card's
// type, so a batch branch (named by a batch id) has none; {branch_prefix} is for the branch only; and {type} in the
// worktree's last part would hide the id the audit looks for, so it goes in a folder above it.
func (p *Project) checkPlacements() error {
	settings := []struct{ name, pattern string }{
		{"branch", p.BranchPattern}, {"worktree", p.WorktreePattern}, {"batch_branch", p.BatchBranchPattern},
	}
	for _, setting := range settings {
		for _, found := range anyPlaceholder.FindAllString(setting.pattern, -1) {
			name := found[1 : len(found)-1]
			switch {
			case name == "id" || name == "repo" || name == "git_common":
			case (name == "type" || name == "branch_prefix") && setting.name == "batch_branch":
				return errf("project.batch_branch uses %s, but a batch is named by a batch id and has no type; use {id}", found)
			case name == "type" && setting.name != "worktree" && setting.name != "branch":
				return errf("project.%s uses %s, which only branch and worktree take", setting.name, found)
			case name == "branch_prefix" && setting.name != "branch":
				return errf("project.%s uses %s, which only the branch pattern takes (use {type} for a folder)",
					setting.name, found)
			case name == "type" || name == "branch_prefix":
			default:
				return errf("project.%s uses %s, which is not a placeholder (they are {id}, {repo}, {git_common}, "+
					"{type} and {branch_prefix})", setting.name, found)
			}
		}
	}
	leaf := strings.ReplaceAll(p.WorktreePattern, "\\", "/")
	if index := strings.LastIndex(leaf, "/"); index >= 0 {
		leaf = leaf[index+1:]
	}
	if strings.Contains(leaf, "{type}") {
		return errf("project.worktree has {type} in its last part (%q); put it in a folder above the card's own, "+
			"such as ../{type}/{id}", leaf)
	}
	return nil
}

// Expand replaces {git_common}, {repo}, {id}, {type} and {branch_prefix} in a setting. {type} (the type's key) and
// {branch_prefix} (its branch_prefix, empty when it has none) come from the card's id; a legacy card has no type, so
// both are empty. With no card they stay as written, as {id} does.
func (p *Project) Expand(text, card string) (string, error) {
	var firstErr error
	emptied := false
	placeholder := regexp.MustCompile(`\{(git_common|repo|id|type|branch_prefix)\}`)
	out := placeholder.ReplaceAllStringFunc(text, func(found string) string {
		switch found[1 : len(found)-1] {
		case "type", "branch_prefix":
			if card == "" {
				return found
			}
			item, _ := p.TypeOf(card)
			value := item.BranchPrefix
			if found == "{type}" {
				value = item.Key
			}
			if value == "" {
				emptied = true
			}
			return value
		case "repo":
			return filepath.Base(p.Root)
		case "id":
			if card != "" {
				return card
			}
			return found
		case "git_common":
			if p.GitCommon == "" {
				firstErr = errf("{git_common} is used, but the project is not a git checkout")
				return found
			}
			return p.GitCommon
		}
		return found
	})
	if emptied {
		out = strings.ReplaceAll(out, "//", "/")
	}
	return out, firstErr
}

// Path is a configured path: expanded, and relative to the main checkout unless absolute.
func (p *Project) Path(value string) (string, error) {
	return p.path(value)
}

func (p *Project) path(value string) (string, error) {
	expanded, err := p.Expand(value, "")
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(expanded) {
		expanded = filepath.Join(p.Root, expanded)
	}
	return filepath.Clean(expanded), nil
}

// Rel is a path relative to the main checkout with forward slashes, or absolute when it lies outside it.
func (p *Project) Rel(path string) string {
	target := filepath.Clean(path)
	rel, err := filepath.Rel(p.Root, target)
	if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.ToSlash(rel)
	}
	return target
}

// Abs is the filesystem path of a path Rel produced: an absolute one comes back cleaned, a relative one (forward
// slashes) is joined to the main checkout.
func (p *Project) Abs(rel string) string {
	if filepath.IsAbs(rel) {
		return filepath.Clean(rel)
	}
	return filepath.Join(p.Root, filepath.FromSlash(rel))
}

// WorktreeHint is where a card's worktree goes, as the setting writes it.
func (p *Project) WorktreeHint(card string) string {
	hint, err := p.Expand(p.WorktreePattern, card)
	if err != nil {
		return p.WorktreePattern
	}
	return hint
}

// WorktreePath is the absolute path of a card's worktree.
func (p *Project) WorktreePath(card string) string {
	path, err := p.path(p.WorktreeHint(card))
	if err != nil {
		return ""
	}
	return path
}

// Branch is a card's branch, or its batch branch.
func (p *Project) Branch(card string, batch bool) string {
	pattern := p.BranchPattern
	if batch {
		pattern = p.BatchBranchPattern
	}
	branch, err := p.Expand(pattern, card)
	if err != nil {
		return pattern
	}
	return branch
}

// FormatID is a number as a card id. In a typed project it uses the default type; callers that know the type use
// TypeSet.Format instead.
func (p *Project) FormatID(number int) string {
	if p.TypeSet != nil {
		if item, ok := p.TypeSet.DefaultType(); ok {
			return p.TypeSet.Format(item, number)
		}
	}
	return p.legacyID(number)
}

// legacyID is a number as the legacy prefix's card id.
func (p *Project) legacyID(number int) string {
	return fmt.Sprintf("%s-%0*d", p.Prefix, p.Digits, number)
}

// IDsExample is an id shape for a message: TASK-NN in a typed project, W-NN in a legacy one.
func (p *Project) IDsExample() string {
	if p.TypeSet != nil {
		return p.TypeSet.Example()
	}
	return p.Prefix + "-NN"
}

// LegacyExample is the legacy prefix's id shape, or empty when there is no legacy prefix.
func (p *Project) LegacyExample() string {
	if p.Prefix == "" {
		return ""
	}
	return p.Prefix + "-NN"
}

// IDExamples are the id shapes a message can offer: the default type and the legacy prefix.
func (p *Project) IDExamples() []string {
	out := []string{p.IDsExample()}
	if legacy := p.LegacyExample(); legacy != "" && legacy != out[0] {
		out = append(out, legacy)
	}
	return out
}

// IsCardID reports whether value is a canonical card id.
func (p *Project) IsCardID(value string) bool {
	return p.CardRe.MatchString(value)
}

// CanonicalCardID returns value as a canonical card id, or false. Input is case-insensitive; a typed id is padded
// to the configured digits, and the legacy prefix is accepted as a legacy card.
func (p *Project) CanonicalCardID(value string) (string, bool) {
	if number, ok := p.storeCardNumber(value); ok {
		return p.StorePrefix + "-" + strconv.Itoa(number), true
	}
	if p.TypeSet != nil {
		if card, ok := p.TypeSet.Canonical(value); ok {
			return card, true
		}
	}
	if p.ParseRe == nil {
		return "", false
	}
	match := p.ParseRe.FindStringSubmatch(value)
	if match == nil {
		return "", false
	}
	number, err := strconv.Atoi(match[1])
	if err != nil || number <= 0 {
		return "", false
	}
	return p.legacyID(number), true
}

// CardIDIn is the first card id inside a branch name or a path, such as batch/W-07 or /x/proj-W-10.
func (p *Project) CardIDIn(value string) (string, bool) {
	match := p.IDInRe.FindString(value)
	if match == "" {
		return "", false
	}
	return p.CanonicalCardID(match)
}

// CardIDsIn is every distinct card id inside a branch name or a path, in the order they appear.
func (p *Project) CardIDsIn(value string) []string {
	found := []string{}
	seen := map[string]bool{}
	for _, match := range p.IDInRe.FindAllString(value, -1) {
		card, ok := p.CanonicalCardID(match)
		if ok && !seen[card] {
			seen[card] = true
			found = append(found, card)
		}
	}
	return found
}

// CardNumber is the numeric part of a card id, typed or legacy.
func (p *Project) CardNumber(value string) (int, bool) {
	if number, ok := p.storeCardNumber(value); ok {
		return number, true
	}
	if p.TypeSet != nil {
		if _, number, ok := p.TypeSet.Parse(value); ok {
			return number, true
		}
	}
	if p.ParseRe == nil {
		return 0, false
	}
	match := p.ParseRe.FindStringSubmatch(strings.TrimSpace(value))
	if match == nil {
		return 0, false
	}
	number, err := strconv.Atoi(match[1])
	if err != nil || number <= 0 {
		return 0, false
	}
	return number, true
}

// TypeOf is the type of a card id, in a typed project. A legacy id has no type.
func (p *Project) TypeOf(value string) (typeid.Type, bool) {
	if p.TypeSet == nil {
		return typeid.Type{}, false
	}
	item, _, ok := p.TypeSet.Parse(value)
	return item, ok
}

// CardTypeInfo is the card's type for JSON, or nil for a legacy card and in a legacy project.
func (p *Project) CardTypeInfo(value string) *typeid.TypeInfo {
	item, ok := p.TypeOf(value)
	if !ok {
		return nil
	}
	info := item.Info()
	return &info
}

// CardPrefixes are every accepted id prefix: the configured types and the legacy prefix.
func (p *Project) CardPrefixes() []string {
	out := []string{}
	if p.TypeSet != nil {
		out = append(out, p.TypeSet.Prefixes()...)
	}
	if p.Prefix != "" {
		out = append(out, p.Prefix)
	}
	return out
}

// TypePrefixes are the configured type prefixes only.
func (p *Project) TypePrefixes() []string {
	if p.TypeSet != nil {
		return p.TypeSet.Prefixes()
	}
	return nil
}

// TypeInfos are the configured types in their JSON shape.
func (p *Project) TypeInfos() []any {
	out := make([]any, 0, len(p.Types))
	for _, item := range p.Types {
		info := item.Info()
		entry := map[string]any{"key": info.Key, "label": info.Label, "prefix": info.Prefix}
		if info.Template != "" {
			entry["template"] = info.Template
		}
		if info.Schema != "" {
			entry["schema"] = info.Schema
		}
		if info.Colour != "" {
			entry["colour"] = info.Colour
		}
		if info.Icon != "" {
			entry["icon"] = info.Icon
		}
		if info.Description != "" {
			entry["description"] = info.Description
		}
		if info.BranchPrefix != "" {
			entry["branch_prefix"] = info.BranchPrefix
		}
		out = append(out, entry)
	}
	return out
}

// TypeInfoList are the configured types in the board's JSON shape.
func (p *Project) TypeInfoList() []typeid.TypeInfo {
	out := make([]typeid.TypeInfo, 0, len(p.Types))
	for _, item := range p.Types {
		out = append(out, item.Info())
	}
	return out
}

// TemplateText is the shipped card template, or the project's own when it names one. Line endings are Unix: a
// checkout on Windows must not change the template the command tests against.
func (p *Project) TemplateText() (string, error) {
	if p.TemplateIsShipped {
		data, err := kanbanzai.Files.ReadFile("templates/card.md")
		if err != nil {
			return "", err
		}
		return strings.ReplaceAll(string(data), "\r\n", "\n"), nil
	}
	data, err := os.ReadFile(p.Template)
	if err != nil {
		return "", err
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n"), nil
}

// TemplateTextFor is the template for a new card of the given type: the type's own template when it names one
// (never replaced by another when it cannot be read), otherwise the shipped epic template for epic or the
// project/shipped card template for other types.
// The second result says where it came from.
func (p *Project) TemplateTextFor(item typeid.Type) (text, source string, err error) {
	if item.Template != "" {
		data, err := os.ReadFile(item.Template)
		if err != nil {
			return "", "", errf("type %s: its template %s cannot be read: %v", item.Key, p.Rel(item.Template), err)
		}
		return strings.ReplaceAll(string(data), "\r\n", "\n"), p.Rel(item.Template), nil
	}
	if item.Key == "epic" {
		data, err := kanbanzai.Files.ReadFile("templates/epic.md")
		return strings.ReplaceAll(string(data), "\r\n", "\n"), "templates/epic.md (shipped)", err
	}
	text, err = p.TemplateText()
	if p.TemplateIsShipped {
		return text, "templates/card.md (shipped)", err
	}
	return text, p.Rel(p.Template), err
}

// ContextFiles is the project's context files, absolute.
func (p *Project) ContextFiles() []string {
	out := make([]string, 0, len(p.Context))
	for _, item := range p.Context {
		path, err := p.path(item)
		if err != nil {
			out = append(out, item)
			continue
		}
		out = append(out, path)
	}
	return out
}

// Label is a column's label, or its key when there is no such column.
func (p *Project) Label(key string) string {
	if column, ok := p.ByKey[key]; ok {
		return column.Label
	}
	return key
}

// AsDict is the resolved configuration, with absolute paths, in the shape `config --json` prints.
func (p *Project) AsDict() map[string]any {
	project := map[string]any{
		"prefix": p.Prefix, "digits": p.Digits, "owner": p.Owner, "main_branch": p.MainBranch,
		"home": p.Home, "work": p.Work, "state": p.State, "claims": p.Claims, "numbers": p.Numbers,
		"batches": p.Batches, "template": p.Template, "worktree": p.WorktreePattern, "worktree_command": p.WorktreeCommand,
		"branch": p.BranchPattern, "batch_branch": p.BatchBranchPattern, "context": p.ContextFiles(),
		"typed": p.Typed, "default_type": p.DefaultType, "project_key": p.ProjectKey,
		"types": p.TypeInfos(),
	}
	columns := make([]any, 0, len(p.Columns))
	for _, column := range p.Columns {
		columns = append(columns, map[string]any{
			"key": column.Key, "label": column.Label, "words": column.Words, "folder": column.Folder,
			"kind": column.Kind, "started": column.Started, "next": optional(column.Next),
			"settled_next": optional(column.SettledNext), "title": optional(column.Title),
			"settled_title": optional(column.SettledTitle), "worktree": column.Worktree,
			"waits_for_owner": column.WaitsForOwner, "lane": optional(column.Lane),
			"doing": optional(column.Doing), "gate": optional(column.Gate.Type),
			"gate_name": optional(column.Gate.Name), "gate_after": optional(column.Gate.After),
			"gate_until": optional(column.Gate.Until), "wip_limit": optionalLimit(column.WIPLimit),
		})
	}
	steps := make(map[string]any, len(p.Steps))
	for name, step := range p.Steps {
		steps[name] = map[string]any{
			"into": step.Into, "skill": step.Skill, "extend": step.Extend, "context": step.Context,
			"checks": step.Checks, "active": step.Active, "during": optional(step.During),
			"skip_field": optional(step.SkipField), "skip_values": step.SkipValues,
		}
	}
	routes := make(map[string]any, len(p.Routes))
	for name, route := range p.Routes {
		routes[name] = map[string]any{"extend": nonNil(route.Extend), "context": nonNil(route.Context)}
	}
	return map[string]any{
		"config_version": p.ConfigVersion, "config_allow_unknown": p.ConfigAllowUnknown,
		"root": p.Root, "toplevel": p.Toplevel, "git_common": optional(p.GitCommon),
		"config_file": optional(p.ConfigFile),
		"project":     project,
		"claims":      map[string]any{"lease_minutes": p.LeaseMinutes, "owner_env": p.OwnerEnv},
		"flow": map[string]any{"wip_limit": p.WIPLimit, "stale_days": p.StaleDays,
			"move_grace_minutes": p.MoveGraceMinutes, "pull_order": p.PullOrder, "isolation": p.Isolation,
			"integration": p.Integration},
		"board": map[string]any{"home": p.BoardHome, "branch": p.BoardBranch, "remote": p.BoardRemote,
			"publish": p.BoardPublish},
		"store": map[string]any{"plugin": p.StorePlugin, "remote": p.RemoteStore(), "prefix": p.StorePrefix,
			"query": p.StoreQuery, "settings": p.StoreSettings},
		"preset": map[string]any{"name": p.Preset.Name, "delivery_style": p.Preset.DeliveryStyle,
			"version": p.Preset.Version},
		"columns": columns,
		"steps":   steps,
		"routes":  routes,
	}
}

// merge puts over on top of base: tables merge, every other value (lists included) replaces.
func merge(base, over map[string]any) map[string]any {
	out := make(map[string]any, len(base))
	for key, value := range base {
		out[key] = value
	}
	for key, value := range over {
		if overTable, ok := value.(map[string]any); ok {
			if baseTable, ok := out[key].(map[string]any); ok {
				out[key] = merge(baseTable, overTable)
				continue
			}
		}
		out[key] = value
	}
	return out
}

func asString(value any, fallback string) string {
	if value == nil {
		return fallback
	}
	switch typed := value.(type) {
	case string:
		if typed == "" {
			return fallback
		}
		return typed
	default:
		return fmt.Sprint(typed)
	}
}

func asInt(value any, fallback int) int {
	switch typed := value.(type) {
	case int64:
		if typed == 0 {
			return fallback
		}
		return int(typed)
	case float64:
		if typed == 0 {
			return fallback
		}
		return int(typed)
	case string:
		if typed == "" {
			return fallback
		}
		parsed, err := strconv.Atoi(typed)
		if err != nil {
			return fallback
		}
		if parsed == 0 {
			return fallback
		}
		return parsed
	default:
		return fallback
	}
}

func asFloat(value any, fallback float64) float64 {
	switch typed := value.(type) {
	case int64:
		if typed == 0 {
			return fallback
		}
		return float64(typed)
	case float64:
		if typed == 0 {
			return fallback
		}
		return typed
	case string:
		if typed == "" {
			return fallback
		}
		parsed, err := strconv.ParseFloat(typed, 64)
		if err != nil {
			return fallback
		}
		if parsed == 0 {
			return fallback
		}
		return parsed
	default:
		return fallback
	}
}

func asBool(value any) bool {
	parsed, _ := value.(bool)
	return parsed
}

func stringList(value any) ([]string, error) {
	if value == nil {
		return nil, nil
	}
	list, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("not a list")
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		out = append(out, fmt.Sprint(item))
	}
	return out, nil
}

func optional(value string) any {
	if value == "" {
		return nil
	}
	return value
}

// optionalLimit is a column's wip_limit for JSON: the number, or null when the column has none.
func optionalLimit(value int) any {
	if value <= 0 {
		return nil
	}
	return value
}

func or(value, fallback string) string {
	if value != "" {
		return value
	}
	return fallback
}

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}

func absolute(path string) string {
	value, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	if resolved, err := filepath.EvalSymlinks(value); err == nil {
		return resolved
	}
	return filepath.Clean(value)
}

func absoluteOrEmpty(path string) string {
	if path == "" {
		return ""
	}
	return absolute(path)
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// nonNil is a list that marshals as [] and not null.
func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
