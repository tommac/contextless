package engine

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/tommac/contextless/internal/config"
	"github.com/tommac/contextless/internal/store"
	"github.com/tommac/contextless/internal/vault"
)

// Thought Collider (`cx collider`): a continuous, bounded, falsification-driven
// multi-timeline discovery engine built on ContextlessAI's deterministic spine:
//
//  1. Counterfactual & Adversarial Branching (`ForkWorkspace -as-of`): splits
//     unresolved conjectures into isolated Constructive (+C) and Red-Team (-C)
//     Git vaults without cross-branch context contamination.
//  2. Executable Reality Gate (`python3 -I -B` in isolated temp dir): records
//     raw command & output payloads in `events/events.jsonl` (`events_fts`) and
//     requires exit-0 verification markers before resetting patience or
//     emitting cross-branch discoveries.
//  3. Falsification Cascades (`CreateReceipt` + `CheckStaleReceipts`): when an
//     adversarial branch (-C) verifies a counterexample, reactive receipt
//     invalidation immediately marks +C and all transitive dependent branches
//     `refuted` at $0 model cost.
//  4. Parked Obstructions & Cross-Timeline Synapse Collider: branches blocked
//     on a sharp missing piece emit a `NEED` signature and hibernate (`0` steps
//     burned); when any unrelated branch emits a script-verified `YIELD`, 1-hop
//     IDF + 2-hop bipartite Personalized PageRank (`rare_bridge`) detects the
//     structural collision and wakes the parked timeline via a byte-verified
//     `splice` fork.
//  5. Strict Stopping Physics: unverified prose steps (`think_step`) never
//     reset the consecutive-miss counter; `patience` (default 5) consecutive
//     non-verifying steps deterministically prune the branch.

const (
	BranchStatusActive   = "active"
	BranchStatusParked   = "parked_obstruction"
	BranchStatusForked   = "forked"
	BranchStatusVerified = "verified"
	BranchStatusRefuted  = "refuted"
	BranchStatusPruned   = "pruned"

	BranchKindSeed         = "seed"
	BranchKindConstructive = "constructive"
	BranchKindAdversarial  = "adversarial"
	BranchKindTangent      = "tangent"
	BranchKindSplice       = "splice"

	ColliderActionThink           = "think_step"
	ColliderActionForkDilemma     = "fork_dilemma"
	ColliderActionTestClaim       = "test_claim"
	ColliderActionFalsify         = "falsify"
	ColliderActionParkObstruction = "park_obstruction"
	ColliderActionSpawnTangent    = "spawn_tangent"
)

var validColliderNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)
var nonSlugRe = regexp.MustCompile(`[^a-z0-9_]+`)
var synapseTokenRe = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9_]{2,31}`)

var synapseStopwords = map[string]bool{
	"the": true, "and": true, "for": true, "with": true, "that": true, "this": true,
	"from": true, "into": true, "when": true, "where": true, "which": true, "while": true,
	"have": true, "has": true, "had": true, "not": true, "but": true, "are": true,
	"was": true, "were": true, "can": true, "could": true, "would": true, "should": true,
	"need": true, "needs": true, "yield": true, "yields": true, "branch": true, "problem": true,
	"prove": true, "find": true, "show": true, "test": true, "check": true, "using": true,
	"without": true, "every": true, "any": true, "all": true, "some": true, "only": true,
	"such": true, "than": true, "then": true, "also": true, "over": true, "under": true,
}

const colliderSchema = `
CREATE TABLE IF NOT EXISTS collider_meta (
  name TEXT PRIMARY KEY,
  created_at TEXT NOT NULL,
  patience INTEGER NOT NULL DEFAULT 5,
  packet_budget INTEGER NOT NULL DEFAULT 1200,
  max_fork_depth INTEGER NOT NULL DEFAULT 4,
  total_steps INTEGER NOT NULL DEFAULT 0,
  total_input_tokens INTEGER NOT NULL DEFAULT 0,
  total_output_tokens INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS branches (
  id TEXT PRIMARY KEY,
  workspace TEXT NOT NULL UNIQUE,
  parent_id TEXT NOT NULL DEFAULT '',
  fork_as_of_seq INTEGER NOT NULL DEFAULT 0,
  splice_from_id TEXT NOT NULL DEFAULT '',
  depth INTEGER NOT NULL DEFAULT 0,
  kind TEXT NOT NULL,
  status TEXT NOT NULL,
  title TEXT NOT NULL,
  goal TEXT NOT NULL,
  assumption_key TEXT NOT NULL DEFAULT '',
  assumption_polarity INTEGER NOT NULL DEFAULT 0,
  depends_on_json TEXT NOT NULL DEFAULT '[]',
  receipt_id TEXT NOT NULL DEFAULT '',
  priority REAL NOT NULL DEFAULT 1.0,
  steps_run INTEGER NOT NULL DEFAULT 0,
  consecutive_miss INTEGER NOT NULL DEFAULT 0,
  verified_summary TEXT NOT NULL DEFAULT '',
  refuted_reason TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS synapses (
  id TEXT PRIMARY KEY,
  branch_id TEXT NOT NULL,
  kind TEXT NOT NULL, -- 'need' or 'yield'
  turn_id TEXT NOT NULL,
  turn_seq INTEGER NOT NULL,
  turn_sha256 TEXT NOT NULL,
  statement TEXT NOT NULL,
  structural_tags TEXT NOT NULL DEFAULT '',
  quote TEXT NOT NULL DEFAULT '',
  script_verified INTEGER NOT NULL DEFAULT 0,
  resolved_by TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);

CREATE VIRTUAL TABLE IF NOT EXISTS synapses_fts USING fts5(
  id UNINDEXED,
  branch_id UNINDEXED,
  kind UNINDEXED,
  statement,
  structural_tags,
  tokenize='porter unicode61'
);

CREATE TABLE IF NOT EXISTS synapse_tokens (
  synapse_id TEXT NOT NULL,
  token TEXT NOT NULL,
  PRIMARY KEY (synapse_id, token)
);
CREATE INDEX IF NOT EXISTS idx_synapse_tokens_tok ON synapse_tokens(token);

CREATE TABLE IF NOT EXISTS collisions (
  id TEXT PRIMARY KEY,
  need_synapse_id TEXT NOT NULL,
  need_branch_id TEXT NOT NULL,
  yield_synapse_id TEXT NOT NULL,
  yield_branch_id TEXT NOT NULL,
  splice_branch_id TEXT NOT NULL,
  score REAL NOT NULL,
  bridge_terms_json TEXT NOT NULL,
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS step_log (
  step_num INTEGER PRIMARY KEY,
  branch_id TEXT NOT NULL,
  action TEXT NOT NULL,
  thought TEXT NOT NULL,
  python_code TEXT NOT NULL DEFAULT '',
  verify_exit_code INTEGER NOT NULL DEFAULT -1,
  verify_output TEXT NOT NULL DEFAULT '',
  progress_made INTEGER NOT NULL DEFAULT 0,
  consecutive_miss_after INTEGER NOT NULL DEFAULT 0,
  spawned_json TEXT NOT NULL DEFAULT '[]',
  cascaded_json TEXT NOT NULL DEFAULT '[]',
  collisions_json TEXT NOT NULL DEFAULT '[]',
  packet_tokens INTEGER NOT NULL DEFAULT 0,
  input_tokens INTEGER NOT NULL DEFAULT 0,
  output_tokens INTEGER NOT NULL DEFAULT 0,
  wall_ms INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL
);
`

// ColliderOptions configures a Thought Collider instance.
type ColliderOptions struct {
	Patience           int           `json:"patience"`
	PacketBudget       int           `json:"packet_budget"`
	MaxForkDepth       int           `json:"max_fork_depth"`
	VerifyTimeout      time.Duration `json:"verify_timeout"`
	DisableHyperAgenda bool          `json:"disable_hyper_agenda,omitempty"`
}

// ColliderBranch represents one isolated timeline in the Thought DAG.
type ColliderBranch struct {
	ID                 string   `json:"id"`
	Workspace          string   `json:"workspace"`
	ParentID           string   `json:"parent_id,omitempty"`
	ForkAsOfSeq        int      `json:"fork_as_of_seq,omitempty"`
	SpliceFromID       string   `json:"splice_from_id,omitempty"`
	Depth              int      `json:"depth"`
	Kind               string   `json:"kind"`
	Status             string   `json:"status"`
	Title              string   `json:"title"`
	Goal               string   `json:"goal"`
	AssumptionKey      string   `json:"assumption_key,omitempty"`
	AssumptionPolarity int      `json:"assumption_polarity,omitempty"`
	DependsOnKeys      []string `json:"depends_on_keys,omitempty"`
	ReceiptID          string   `json:"receipt_id,omitempty"`
	Priority           float64  `json:"priority"`
	StepsRun           int      `json:"steps_run"`
	ConsecutiveMiss    int      `json:"consecutive_miss"`
	VerifiedSummary    string   `json:"verified_summary,omitempty"`
	RefutedReason      string   `json:"refuted_reason,omitempty"`
	CreatedAt          string   `json:"created_at"`
	UpdatedAt          string   `json:"updated_at"`
}

// ColliderSynapse is a typed cross-branch port (`need` = parked obstruction;
// `yield` = script-verified byproduct, lemma, or invariant).
type ColliderSynapse struct {
	ID             string `json:"id"`
	BranchID       string `json:"branch_id"`
	Kind           string `json:"kind"`
	TurnID         string `json:"turn_id"`
	TurnSeq        int    `json:"turn_seq"`
	TurnSHA256     string `json:"turn_sha256"`
	Statement      string `json:"statement"`
	StructuralTags string `json:"structural_tags"`
	Quote          string `json:"quote,omitempty"`
	ScriptVerified bool   `json:"script_verified"`
	ResolvedBy     string `json:"resolved_by,omitempty"`
	CreatedAt      string `json:"created_at"`
}

// ColliderCollision records a cross-timeline serendipity match that woke a
// parked obstruction via a byte-verified splice fork.
type ColliderCollision struct {
	ID             string   `json:"id"`
	NeedSynapseID  string   `json:"need_synapse_id"`
	NeedBranchID   string   `json:"need_branch_id"`
	YieldSynapseID string   `json:"yield_synapse_id"`
	YieldBranchID  string   `json:"yield_branch_id"`
	SpliceBranchID string   `json:"splice_branch_id"`
	Score          float64  `json:"score"`
	BridgeTerms    []string `json:"bridge_terms"`
	CreatedAt      string   `json:"created_at"`
}

// ColliderBrief is the compact, budget-bounded input sent to a Thinker for one step.
type ColliderBrief struct {
	StepNum        int            `json:"step_num"`
	Branch         ColliderBranch `json:"branch"`
	PacketEvidence string         `json:"packet_evidence"`
	PacketTokens   int            `json:"packet_tokens"`
	Prompt         string         `json:"prompt"`
}

// ColliderProposal is the structured step move returned by a Thinker.
type ColliderProposal struct {
	Action          string           `json:"action"` // think_step | fork_dilemma | test_claim | falsify | park_obstruction | spawn_tangent | decompose_cover | fill_horn | close_square | bridge_globe | glue_sheaf
	Thought         string           `json:"thought"`
	AssumptionKey   string           `json:"assumption_key,omitempty"`
	ConstructiveAim string           `json:"constructive_goal,omitempty"`
	AdversarialAim  string           `json:"adversarial_goal,omitempty"`
	PythonScript    string           `json:"python_script,omitempty"`
	Conclude        bool             `json:"conclude,omitempty"`
	NeedStatement   string           `json:"need_statement,omitempty"`
	YieldStatement  string           `json:"yield_statement,omitempty"`
	StructuralTags  string           `json:"structural_tags,omitempty"`
	TangentTitle    string           `json:"tangent_title,omitempty"`
	TangentGoal     string           `json:"tangent_goal,omitempty"`
	SourceObject    string           `json:"source_object,omitempty"`
	TargetObject    string           `json:"target_object,omitempty"`
	MorphismLabel   string           `json:"morphism_label,omitempty"`
	Precondition    string           `json:"precondition,omitempty"`
	Postcondition   string           `json:"postcondition,omitempty"`
	CoverTitle      string           `json:"cover_title,omitempty"`
	OverlapSpec     string           `json:"overlap_spec,omitempty"`
	Patches         []SheafPatchSpec `json:"patches,omitempty"`
}

// ColliderUsage tracks token accounting for a single thinker step.
type ColliderUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

// ColliderThinker proposes one atomic move given a compact compiled branch brief.
type ColliderThinker interface {
	Propose(ctx context.Context, brief ColliderBrief) (ColliderProposal, ColliderUsage, error)
}

// ColliderThinkerFunc adapts a plain Go function to ColliderThinker.
type ColliderThinkerFunc func(ctx context.Context, brief ColliderBrief) (ColliderProposal, ColliderUsage, error)

func (f ColliderThinkerFunc) Propose(ctx context.Context, brief ColliderBrief) (ColliderProposal, ColliderUsage, error) {
	return f(ctx, brief)
}

// ColliderStepResult reports the deterministic outcome of one executed step.
type ColliderStepResult struct {
	StepNum              int                 `json:"step_num"`
	BranchID             string              `json:"branch_id"`
	BranchStatusAfter    string              `json:"branch_status_after"`
	Action               string              `json:"action"`
	Thought              string              `json:"thought"`
	VerifyExitCode       int                 `json:"verify_exit_code"`
	VerifyOutput         string              `json:"verify_output,omitempty"`
	ProgressMade         bool                `json:"progress_made"`
	ConsecutiveMissAfter int                 `json:"consecutive_miss_after"`
	SpawnedBranches      []string            `json:"spawned_branches,omitempty"`
	CascadedRefutations  []string            `json:"cascaded_refutations,omitempty"`
	TriggeredCollisions  []ColliderCollision `json:"triggered_collisions,omitempty"`
	PacketTokens         int                 `json:"packet_tokens"`
	InputTokens          int                 `json:"input_tokens"`
	OutputTokens         int                 `json:"output_tokens"`
	WallMs               int64               `json:"wall_ms"`
}

// ColliderStatus summarizes the global state of a Thought Collider.
type ColliderStatus struct {
	Name              string              `json:"name"`
	Dir               string              `json:"dir"`
	Patience          int                 `json:"patience"`
	PacketBudget      int                 `json:"packet_budget"`
	MaxForkDepth      int                 `json:"max_fork_depth"`
	TotalSteps        int                 `json:"total_steps"`
	TotalInputTokens  int                 `json:"total_input_tokens"`
	TotalOutputTokens int                 `json:"total_output_tokens"`
	CountsByStatus    map[string]int      `json:"counts_by_status"`
	Branches          []ColliderBranch    `json:"branches"`
	Synapses          []ColliderSynapse   `json:"synapses"`
	Collisions        []ColliderCollision `json:"collisions"`
	HyperShapes       HyperShapesSummary  `json:"hyper_shapes"`
}

// ColliderRunOptions bounds a multi-step execution loop.
type ColliderRunOptions struct {
	MaxSteps       int `json:"max_steps"`
	MaxTotalTokens int `json:"max_total_tokens"`
}

// ColliderRunReport summarizes a bounded multi-step run.
type ColliderRunReport struct {
	StepsExecuted int                  `json:"steps_executed"`
	StopReason    string               `json:"stop_reason"`
	Steps         []ColliderStepResult `json:"steps"`
	Status        ColliderStatus       `json:"status"`
}

// Collider manages a DAG of isolated ContextlessAI branch vaults and a global
// SQLite + FTS5 synapse ledger.
type Collider struct {
	Cfg                config.Config
	Name               string
	Dir                string
	DB                 *sql.DB
	VerifyTimeout      time.Duration
	DisableHyperAgenda bool
	Log                func(string)

	mu sync.Mutex
}

// OpenOrCreateCollider opens an existing Thought Collider or initializes a new one.
func OpenOrCreateCollider(cfg config.Config, name string, opt ColliderOptions) (*Collider, error) {
	name = strings.TrimSpace(name)
	if !validColliderNameRe.MatchString(name) {
		return nil, fmt.Errorf("collider: invalid name %q (use letters, digits, '_' or '-')", name)
	}
	if opt.Patience <= 0 {
		opt.Patience = 5
	}
	if opt.PacketBudget <= 0 {
		opt.PacketBudget = 1200
	}
	if opt.MaxForkDepth <= 0 {
		opt.MaxForkDepth = 4
	}
	if opt.VerifyTimeout <= 0 {
		opt.VerifyTimeout = 5 * time.Second
	}

	dir := filepath.Join(cfg.Root, "colliders", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	dbPath := filepath.Join(dir, "collider.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA synchronous=NORMAL;",
		"PRAGMA busy_timeout=5000;",
	} {
		if _, err := db.Exec(pragma); err != nil {
			db.Close()
			return nil, err
		}
	}
	if _, err := db.Exec(colliderSchema); err != nil {
		db.Close()
		return nil, fmt.Errorf("collider schema: %w", err)
	}
	if _, err := db.Exec(colliderHyperSchema); err != nil {
		db.Close()
		return nil, fmt.Errorf("collider hyper schema: %w", err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err = db.Exec(
		`INSERT OR IGNORE INTO collider_meta(name, created_at, patience, packet_budget, max_fork_depth)
		 VALUES (?, ?, ?, ?, ?)`,
		name, now, opt.Patience, opt.PacketBudget, opt.MaxForkDepth,
	)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Collider{
		Cfg:                cfg,
		Name:               name,
		Dir:                dir,
		DB:                 db,
		VerifyTimeout:      opt.VerifyTimeout,
		DisableHyperAgenda: opt.DisableHyperAgenda,
	}, nil
}

// Close closes the collider SQLite database.
func (c *Collider) Close() error {
	if c == nil || c.DB == nil {
		return nil
	}
	return c.DB.Close()
}

func (c *Collider) logf(format string, args ...any) {
	if c.Log != nil {
		c.Log(fmt.Sprintf(format, args...))
	}
}

func normalizeAssumptionKey(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimPrefix(s, "assumption:")
	s = strings.TrimPrefix(s, "assumption_")
	s = strings.Trim(nonSlugRe.ReplaceAllString(s, "_"), "_")
	if s == "" {
		return ""
	}
	if len(s) > 24 {
		s = strings.Trim(s[:24], "_")
	}
	return "assumption_" + s
}

func (c *Collider) nextIDLocked(table, prefix string) (string, error) {
	var n int
	if err := c.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s`, table)).Scan(&n); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s%03d", prefix, n+1), nil
}

func (c *Collider) metaLocked() (patience, budget, maxDepth, totalSteps, totIn, totOut int, err error) {
	err = c.DB.QueryRow(
		`SELECT patience, packet_budget, max_fork_depth, total_steps, total_input_tokens, total_output_tokens
		 FROM collider_meta WHERE name = ?`, c.Name,
	).Scan(&patience, &budget, &maxDepth, &totalSteps, &totIn, &totOut)
	return
}

// SeedProblem creates a root problem branch backed by a fresh ContextlessAI Git vault.
func (c *Collider) SeedProblem(title, goal string, priority float64) (ColliderBranch, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	title = strings.TrimSpace(title)
	goal = strings.TrimSpace(goal)
	if goal == "" {
		return ColliderBranch{}, errors.New("collider: seed goal must not be empty")
	}
	if title == "" {
		title = oneLine(goal, 60)
	}
	if priority <= 0 {
		priority = 1.0
	}
	bid, err := c.nextIDLocked("branches", "b")
	if err != nil {
		return ColliderBranch{}, err
	}
	wsName := fmt.Sprintf("%s__%s", c.Name, bid)
	engCfg := c.branchEngineConfig(1200)
	e, err := Create(engCfg, wsName, title, goal)
	if err != nil {
		return ColliderBranch{}, err
	}
	_, err = e.V.AppendTurn(
		vault.RoleUser, "collider-seed", "", "",
		fmt.Sprintf("### Problem Seed (%s): %s\n\nObjective:\n%s", bid, title, goal),
	)
	if err != nil {
		e.Close()
		return ColliderBranch{}, err
	}
	_ = e.Reindex()
	e.Close()

	now := time.Now().UTC().Format(time.RFC3339)
	b := ColliderBranch{
		ID:        bid,
		Workspace: wsName,
		Depth:     0,
		Kind:      BranchKindSeed,
		Status:    BranchStatusActive,
		Title:     title,
		Goal:      goal,
		Priority:  priority,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := c.insertBranchLocked(b); err != nil {
		return ColliderBranch{}, err
	}
	return b, nil
}

func (c *Collider) branchEngineConfig(budget int) config.Config {
	cfg := c.Cfg
	cfg.IndexPolicy = config.IndexPolicyManual
	cfg.WholeHistoryTokens = -1
	cfg.RecentTurns = 4
	cfg.RelevantTokens = budget
	cfg.SessionRoute = true
	cfg.AutoReplyWindow = true
	cfg.RareBridgeTop = 4
	cfg.KeySupersedeTokens = 360
	cfg.EventRecallTokens = 320
	cfg.EventTopK = 3
	cfg.RRFK = 100
	cfg.OmittedCatalogThreshold = 1
	return cfg
}

func (c *Collider) insertBranchLocked(b ColliderBranch) error {
	depJSON, _ := json.Marshal(b.DependsOnKeys)
	if len(b.DependsOnKeys) == 0 {
		depJSON = []byte("[]")
	}
	_, err := c.DB.Exec(
		`INSERT INTO branches(
		   id, workspace, parent_id, fork_as_of_seq, splice_from_id, depth, kind, status,
		   title, goal, assumption_key, assumption_polarity, depends_on_json, receipt_id,
		   priority, steps_run, consecutive_miss, verified_summary, refuted_reason, created_at, updated_at
		 ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b.ID, b.Workspace, b.ParentID, b.ForkAsOfSeq, b.SpliceFromID, b.Depth, b.Kind, b.Status,
		b.Title, b.Goal, b.AssumptionKey, b.AssumptionPolarity, string(depJSON), b.ReceiptID,
		b.Priority, b.StepsRun, b.ConsecutiveMiss, b.VerifiedSummary, b.RefutedReason, b.CreatedAt, b.UpdatedAt,
	)
	return err
}

func scanBranchRow(scanner interface{ Scan(...any) error }) (ColliderBranch, error) {
	var b ColliderBranch
	var depJSON string
	err := scanner.Scan(
		&b.ID, &b.Workspace, &b.ParentID, &b.ForkAsOfSeq, &b.SpliceFromID, &b.Depth, &b.Kind, &b.Status,
		&b.Title, &b.Goal, &b.AssumptionKey, &b.AssumptionPolarity, &depJSON, &b.ReceiptID,
		&b.Priority, &b.StepsRun, &b.ConsecutiveMiss, &b.VerifiedSummary, &b.RefutedReason, &b.CreatedAt, &b.UpdatedAt,
	)
	if err != nil {
		return b, err
	}
	_ = json.Unmarshal([]byte(depJSON), &b.DependsOnKeys)
	return b, nil
}

const selectBranchCols = `
  id, workspace, parent_id, fork_as_of_seq, splice_from_id, depth, kind, status,
  title, goal, assumption_key, assumption_polarity, depends_on_json, receipt_id,
  priority, steps_run, consecutive_miss, verified_summary, refuted_reason, created_at, updated_at
`

func (c *Collider) getBranchLocked(id string) (ColliderBranch, error) {
	row := c.DB.QueryRow(`SELECT `+selectBranchCols+` FROM branches WHERE id = ?`, id)
	return scanBranchRow(row)
}

func (c *Collider) pickNextActiveBranchLocked() (ColliderBranch, bool, error) {
	// Effective priority decays by 0.30 per consecutive miss so stalling branches
	// naturally yield CPU to fresh/verifying timelines before patience prunes them.
	row := c.DB.QueryRow(
		`SELECT ` + selectBranchCols + ` FROM branches
		 WHERE status = 'active'
		 ORDER BY (priority - 0.30 * consecutive_miss) DESC, steps_run ASC, id ASC LIMIT 1`,
	)
	b, err := scanBranchRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ColliderBranch{}, false, nil
	}
	if err != nil {
		return ColliderBranch{}, false, err
	}
	return b, true, nil
}

// Run executes steps until MaxSteps, MaxTotalTokens, or no active branches remain.
func (c *Collider) Run(ctx context.Context, thinker ColliderThinker, opt ColliderRunOptions) (ColliderRunReport, error) {
	if opt.MaxSteps <= 0 {
		opt.MaxSteps = 20
	}
	var rep ColliderRunReport
	for i := 0; i < opt.MaxSteps; i++ {
		if err := ctx.Err(); err != nil {
			rep.StopReason = "context_cancelled"
			break
		}
		if opt.MaxTotalTokens > 0 {
			c.mu.Lock()
			_, _, _, _, totIn, totOut, err := c.metaLocked()
			c.mu.Unlock()
			if err != nil {
				return rep, err
			}
			if totIn+totOut >= opt.MaxTotalTokens {
				rep.StopReason = "token_budget_reached"
				break
			}
		}
		stepRes, hasActive, err := c.Step(ctx, thinker)
		if err != nil {
			return rep, err
		}
		if !hasActive {
			rep.StopReason = "no_active_branches"
			break
		}
		rep.Steps = append(rep.Steps, stepRes)
		rep.StepsExecuted++
	}
	if rep.StopReason == "" {
		rep.StopReason = "max_steps_reached"
	}
	st, err := c.Status()
	if err != nil {
		return rep, err
	}
	rep.Status = st
	return rep, nil
}

// Step runs exactly one scheduled thinking + verification + collision cycle.
// Returns (result, false, nil) when no active branches remain.
func (c *Collider) Step(ctx context.Context, thinker ColliderThinker) (ColliderStepResult, bool, error) {
	if thinker == nil {
		return ColliderStepResult{}, false, errors.New("collider: nil thinker")
	}
	t0 := time.Now()

	c.mu.Lock()
	patience, budget, maxDepth, totalSteps, _, _, err := c.metaLocked()
	if err != nil {
		c.mu.Unlock()
		return ColliderStepResult{}, false, err
	}
	b, ok, err := c.pickNextActiveBranchLocked()
	if err != nil || !ok {
		c.mu.Unlock()
		return ColliderStepResult{}, ok, err
	}
	stepNum := totalSteps + 1
	c.mu.Unlock()

	// 1. Compile compact <=budget-token ContextlessAI packet from branch vault.
	brief, err := c.buildBranchBrief(stepNum, b, budget, patience)
	if err != nil {
		return ColliderStepResult{}, true, err
	}

	// 2. Ask Thinker for structured proposal (outside DB lock).
	prop, usage, err := thinker.Propose(ctx, brief)
	if err != nil {
		return ColliderStepResult{}, true, err
	}
	prop.Action = strings.ToLower(strings.TrimSpace(prop.Action))
	if prop.Action == "" {
		prop.Action = ColliderActionThink
	}
	if strings.TrimSpace(prop.Thought) == "" {
		prop.Thought = fmt.Sprintf("[%s step on %s]", prop.Action, b.ID)
	}

	// 3. Execute Reality Gate script outside DB lock if provided.
	gateExit := -1
	gateOut := ""
	if strings.TrimSpace(prop.PythonScript) != "" && isRealityGateAction(prop.Action) {
		gateExit, gateOut = c.runRealityGate(ctx, prop.PythonScript)
	}

	// 4. Commit turn, raw events, forks, falsification cascades, and synapse collisions atomically.
	c.mu.Lock()
	defer c.mu.Unlock()

	// Refresh branch state in case of concurrent inspection.
	b, err = c.getBranchLocked(b.ID)
	if err != nil {
		return ColliderStepResult{}, true, err
	}
	if b.Status != BranchStatusActive {
		return ColliderStepResult{StepNum: stepNum, BranchID: b.ID, BranchStatusAfter: b.Status}, true, nil
	}

	res, err := c.applyProposalLocked(stepNum, b, prop, usage, brief.PacketTokens, gateExit, gateOut, patience, budget, maxDepth, time.Since(t0).Milliseconds())
	return res, true, err
}

func (c *Collider) buildBranchBrief(stepNum int, b ColliderBranch, budget, patience int) (ColliderBrief, error) {
	engCfg := c.branchEngineConfig(budget)
	e, err := OpenReadOnly(engCfg, b.Workspace)
	if err != nil {
		return ColliderBrief{}, err
	}
	defer e.Close()

	query := b.Goal
	if b.AssumptionKey != "" {
		query = b.AssumptionKey + " " + b.Goal
	}
	sized, err := e.DryPacket(query)
	if err != nil {
		return ColliderBrief{}, err
	}
	evText, rToks := extractSelectedEvidence(sized)

	prompt := fmt.Sprintf(
		`You are operating inside ContextlessAI Thought Collider (step=%d, branch=%s, kind=%s, depth=%d, miss=%d/%d).
Branch Title: %s
Branch Objective: %s
Active Assumption Dependencies: %v

## Compiled Verbatim Evidence (<= %d ranked tokens)
%s

## Available Atomic Actions (respond ONLY with a single JSON object)
1. "fork_dilemma": Split an unresolved conjecture into isolated Constructive (+C) and Adversarial Red-Team (-C) branches.
   Fields: {"action":"fork_dilemma","thought":"...","assumption_key":"short_slug","constructive_goal":"...","adversarial_goal":"..."}
2. "test_claim": Run a deterministic Python 3 verification script (`+"`python3 -I -B`"+`). Must print "VERIFIED:" and exit 0 to reset patience or conclude. Optionally emit a reusable "yield_statement" + "structural_tags" for other timelines.
   Fields: {"action":"test_claim","thought":"...","python_script":"...","conclude":true|false,"yield_statement":"...","structural_tags":"tag1 tag2 ..."}
3. "falsify": Run a Python 3 counterexample search on an adversarial branch. Must print "COUNTEREXAMPLE_VERIFIED:" and exit 0 to trigger an automatic falsification cascade across dependent branches.
   Fields: {"action":"falsify","thought":"...","python_script":"..."}
4. "park_obstruction": When blocked on a crisp missing lemma/mechanism, emit a "need_statement" + "structural_tags" and hibernate at 0 cost until another branch yields a matching invariant.
   Fields: {"action":"park_obstruction","thought":"...","need_statement":"...","structural_tags":"tag1 tag2 ..."}
5. "spawn_tangent": Queue an unexpected anomaly as a separate tangent branch without derailing this branch (does not reset patience).
   Fields: {"action":"spawn_tangent","thought":"...","tangent_title":"...","tangent_goal":"..."}
6. "decompose_cover": Decompose a multi-regime problem into >=2 local sheaf patches {U_i} with an overlap obligation U_i \cap U_j; once all patches verify, a sheaf_gluing branch spawns automatically.
   Fields: {"action":"decompose_cover","thought":"...","cover_title":"...","source_object":"A","target_object":"B","overlap_spec":"...","patches":[{"label":"U1","goal":"..."},{"label":"U2","goal":"..."}]}
7. "think_step": Record an intermediate reasoning note (WARNING: unverified prose never resets patience; %d consecutive non-verifying steps prune the branch).
   Fields: {"action":"think_step","thought":"..."}
   (Tip: on "test_claim" you may also attach 1-cell endpoints "source_object","target_object","morphism_label","precondition","postcondition" so the 2D hyperdata engine automatically fills simplicial 2-horns, cubical commutation squares, and globular 2-cells; on "park_obstruction" you may attach "source_object" and "target_object" to wake when a composite morphism A->B is synthesized.)
`,
		stepNum, b.ID, b.Kind, b.Depth, b.ConsecutiveMiss, patience,
		b.Title, b.Goal, b.DependsOnKeys, budget, evText, patience,
	)

	return ColliderBrief{
		StepNum:        stepNum,
		Branch:         b,
		PacketEvidence: evText,
		PacketTokens:   rToks,
		Prompt:         prompt,
	}, nil
}

func (c *Collider) runRealityGate(ctx context.Context, script string) (int, string) {
	tmpDir, err := os.MkdirTemp("", "cx-collider-gate-*")
	if err != nil {
		return 2, fmt.Sprintf("mktemp error: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	scriptPath := filepath.Join(tmpDir, "gate.py")
	if err := os.WriteFile(scriptPath, []byte(script), 0o600); err != nil {
		return 2, fmt.Sprintf("write script error: %v", err)
	}

	tCtx, cancel := context.WithTimeout(ctx, c.VerifyTimeout)
	defer cancel()

	cmd := exec.CommandContext(tCtx, "python3", "-I", "-B", scriptPath)
	cmd.Dir = tmpDir
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"LANG=C.UTF-8",
		"LC_ALL=C.UTF-8",
		"PYTHONDONTWRITEBYTECODE=1",
		"PYTHONNOUSERSITE=1",
	}
	var outBuf bytes.Buffer
	limWriter := &limitedBuffer{buf: &outBuf, max: 16384}
	cmd.Stdout = limWriter
	cmd.Stderr = limWriter

	runErr := cmd.Run()
	outStr := strings.TrimSpace(outBuf.String())
	if errors.Is(tCtx.Err(), context.DeadlineExceeded) {
		return 124, "REALITY_GATE_TIMEOUT: script exceeded " + c.VerifyTimeout.String() + "\n" + outStr
	}
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			return exitErr.ExitCode(), outStr
		}
		return 1, fmt.Sprintf("exec error: %v\n%s", runErr, outStr)
	}
	return 0, outStr
}

type limitedBuffer struct {
	buf *bytes.Buffer
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	origLen := len(p)
	rem := l.max - l.buf.Len()
	if rem <= 0 {
		return origLen, nil
	}
	if len(p) > rem {
		p = p[:rem]
	}
	_, _ = l.buf.Write(p)
	return origLen, nil
}

func (c *Collider) applyProposalLocked(
	stepNum int,
	b ColliderBranch,
	prop ColliderProposal,
	usage ColliderUsage,
	pktTokens int,
	gateExit int,
	gateOut string,
	patience, budget, maxDepth int,
	wallMs int64,
) (ColliderStepResult, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	engCfg := c.branchEngineConfig(budget)

	// Append step turn + optional L2 Reality Gate events to branch's Git vault.
	e, err := Open(engCfg, b.Workspace)
	if err != nil {
		return ColliderStepResult{}, err
	}
	turnBody := fmt.Sprintf("### Step %d (%s)\n%s", stepNum, prop.Action, strings.TrimSpace(prop.Thought))
	if gateExit >= 0 {
		turnBody += fmt.Sprintf("\n\nReality Gate exit=%d:\n```\n%s\n```", gateExit, oneLine(gateOut, 360))
	}
	appendedTurn, err := e.V.AppendTurn(vault.RoleAssistant, "collider-thinker", "", "", turnBody)
	if err != nil {
		e.Close()
		return ColliderStepResult{}, err
	}
	if strings.TrimSpace(prop.PythonScript) != "" && gateExit >= 0 {
		evKind := "output"
		if gateExit != 0 {
			evKind = "error"
		}
		_, _ = e.V.AppendEvents([]vault.Event{
			{
				TurnSeq:   appendedTurn.Seq,
				SessionID: appendedTurn.SessionID,
				Kind:      "command",
				ToolName:  "RealityGatePython",
				Content:   prop.PythonScript,
			},
			{
				TurnSeq:   appendedTurn.Seq,
				SessionID: appendedTurn.SessionID,
				Kind:      evKind,
				ToolName:  "RealityGatePython",
				Content:   fmt.Sprintf("exit=%d\n%s", gateExit, gateOut),
			},
		})
	}
	_ = e.Reindex()
	// Close lock before any ForkWorkspace or sibling workspace opens!
	e.Close()

	b.StepsRun++
	b.UpdatedAt = now
	progress := false
	var spawned []string
	var cascaded []string
	var collisions []ColliderCollision

	switch prop.Action {
	case ColliderActionForkDilemma:
		akey := normalizeAssumptionKey(prop.AssumptionKey)
		alreadyUsed := false
		for _, k := range b.DependsOnKeys {
			if k == akey {
				alreadyUsed = true
				break
			}
		}
		if akey != "" && !alreadyUsed && b.Depth < maxDepth {
			plusB, minusB, ferr := c.forkDilemmaLocked(b, appendedTurn.Seq, akey, prop.ConstructiveAim, prop.AdversarialAim, budget, now)
			if ferr != nil {
				return ColliderStepResult{}, ferr
			}
			spawned = append(spawned, plusB.ID, minusB.ID)
			b.Status = BranchStatusForked
			b.ConsecutiveMiss = 0
			progress = true
			c.logf("collider [%s] forked %s -> +%s (%s) & -%s (%s)", c.Name, b.ID, plusB.ID, akey, minusB.ID, akey)
		} else {
			b.ConsecutiveMiss++
		}

	case ColliderActionFalsify:
		if gateExit == 0 && strings.Contains(gateOut, "COUNTEREXAMPLE_VERIFIED") {
			progress = true
			b.ConsecutiveMiss = 0
			b.Status = BranchStatusVerified
			b.VerifiedSummary = oneLine(gateOut, 280)
			targetKey := b.AssumptionKey
			if targetKey == "" {
				targetKey = normalizeAssumptionKey(prop.AssumptionKey)
			}
			if targetKey != "" {
				refutedIDs, cerr := c.cascadeFalsificationLocked(b.ID, targetKey, gateOut, budget, now)
				if cerr != nil {
					return ColliderStepResult{}, cerr
				}
				cascaded = append(cascaded, refutedIDs...)
			}
			// An adversarial counterexample can also emit a reusable YIELD invariant!
			if strings.TrimSpace(prop.YieldStatement) != "" {
				cols, yerr := c.recordYieldAndCollideLocked(b, appendedTurn, prop.YieldStatement, prop.StructuralTags, gateOut, budget, now)
				if yerr != nil {
					return ColliderStepResult{}, yerr
				}
				collisions = append(collisions, cols...)
				for _, col := range cols {
					spawned = append(spawned, col.SpliceBranchID)
				}
			}
		} else {
			b.ConsecutiveMiss++
		}

	case ColliderActionDecomposeCover:
		if !c.DisableHyperAgenda && len(prop.Patches) >= 2 && b.Depth < maxDepth {
			pSpawn, derr := c.decomposeSheafCoverLocked(b, appendedTurn.Seq, prop, budget, now)
			if derr != nil {
				return ColliderStepResult{}, derr
			}
			spawned = append(spawned, pSpawn...)
			b.Status = BranchStatusForked
			b.ConsecutiveMiss = 0
			progress = true
		} else {
			b.ConsecutiveMiss++
		}

	case ColliderActionTestClaim, ColliderActionFillHorn, ColliderActionCloseSquare, ColliderActionBridgeGlobe, ColliderActionGlueSheaf:
		if gateExit == 0 && hasValidGateMarker(gateOut) {
			progress = true
			b.ConsecutiveMiss = 0
			handled, gSpawn, gCols, herr := c.handleHigherGeometryVerificationLocked(&b, prop, appendedTurn, gateOut, budget, now)
			if herr != nil {
				return ColliderStepResult{}, herr
			}
			spawned = append(spawned, gSpawn...)
			collisions = append(collisions, gCols...)
			if strings.TrimSpace(prop.YieldStatement) != "" {
				cols, yerr := c.recordYieldAndCollideLocked(b, appendedTurn, prop.YieldStatement, prop.StructuralTags, gateOut, budget, now)
				if yerr != nil {
					return ColliderStepResult{}, yerr
				}
				collisions = append(collisions, cols...)
				for _, col := range cols {
					spawned = append(spawned, col.SpliceBranchID)
				}
			}
			if (prop.Conclude && !handled) || b.Status == BranchStatusVerified {
				b.Status = BranchStatusVerified
				if b.VerifiedSummary == "" {
					b.VerifiedSummary = oneLine(gateOut, 280)
				}
				if rcptID, rerr := c.sealBranchReceipt(b, appendedTurn, gateOut, budget); rerr == nil {
					b.ReceiptID = rcptID
				}
			}
		} else {
			b.ConsecutiveMiss++
		}

	case ColliderActionParkObstruction:
		needStmt := strings.TrimSpace(prop.NeedStatement)
		if needStmt != "" {
			needSyn, nerr := c.insertSynapseLocked(b.ID, "need", appendedTurn, needStmt, prop.StructuralTags, prop.Thought, false, now)
			if nerr != nil {
				return ColliderStepResult{}, nerr
			}
			if !c.DisableHyperAgenda && strings.TrimSpace(prop.SourceObject) != "" && strings.TrimSpace(prop.TargetObject) != "" {
				_ = c.recordMorphNeedLocked(b.ID, needSyn.ID, prop.SourceObject, prop.TargetObject, now)
			}
			b.Status = BranchStatusParked
			b.ConsecutiveMiss = 0
			progress = true
		} else {
			b.ConsecutiveMiss++
		}

	case ColliderActionSpawnTangent:
		tGoal := strings.TrimSpace(prop.TangentGoal)
		if tGoal != "" && b.Depth < maxDepth {
			tb, terr := c.forkTangentLocked(b, appendedTurn.Seq, prop.TangentTitle, tGoal, now)
			if terr != nil {
				return ColliderStepResult{}, terr
			}
			spawned = append(spawned, tb.ID)
		}
		// Spawning a tangent intentionally does NOT reset parent's consecutive_miss!
		b.ConsecutiveMiss++

	default: // ColliderActionThink or unknown action
		b.ConsecutiveMiss++
	}

	// Enforce strict 5-miss stopping lease on any still-active branch.
	if b.Status == BranchStatusActive && b.ConsecutiveMiss >= patience {
		b.Status = BranchStatusPruned
		c.logf("collider [%s] pruned %s after %d consecutive non-verifying steps", c.Name, b.ID, b.ConsecutiveMiss)
	}

	if err := c.updateBranchLocked(b); err != nil {
		return ColliderStepResult{}, err
	}
	_, err = c.DB.Exec(
		`UPDATE collider_meta
		 SET total_steps = ?, total_input_tokens = total_input_tokens + ?, total_output_tokens = total_output_tokens + ?
		 WHERE name = ?`,
		stepNum, usage.InputTokens, usage.OutputTokens, c.Name,
	)
	if err != nil {
		return ColliderStepResult{}, err
	}

	spawnJSON, _ := json.Marshal(spawned)
	cascJSON, _ := json.Marshal(cascaded)
	colIDs := make([]string, 0, len(collisions))
	for _, col := range collisions {
		colIDs = append(colIDs, col.ID)
	}
	colJSON, _ := json.Marshal(colIDs)

	_, err = c.DB.Exec(
		`INSERT INTO step_log(
		   step_num, branch_id, action, thought, python_code, verify_exit_code, verify_output,
		   progress_made, consecutive_miss_after, spawned_json, cascaded_json, collisions_json,
		   packet_tokens, input_tokens, output_tokens, wall_ms, created_at
		 ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		stepNum, b.ID, prop.Action, prop.Thought, prop.PythonScript, gateExit, gateOut,
		boolToInt(progress), b.ConsecutiveMiss, string(spawnJSON), string(cascJSON), string(colJSON),
		pktTokens, usage.InputTokens, usage.OutputTokens, wallMs, now,
	)
	if err != nil {
		return ColliderStepResult{}, err
	}

	return ColliderStepResult{
		StepNum:              stepNum,
		BranchID:             b.ID,
		BranchStatusAfter:    b.Status,
		Action:               prop.Action,
		Thought:              prop.Thought,
		VerifyExitCode:       gateExit,
		VerifyOutput:         gateOut,
		ProgressMade:         progress,
		ConsecutiveMissAfter: b.ConsecutiveMiss,
		SpawnedBranches:      spawned,
		CascadedRefutations:  cascaded,
		TriggeredCollisions:  collisions,
		PacketTokens:         pktTokens,
		InputTokens:          usage.InputTokens,
		OutputTokens:         usage.OutputTokens,
		WallMs:               wallMs,
	}, nil
}

func (c *Collider) updateBranchLocked(b ColliderBranch) error {
	depJSON, _ := json.Marshal(b.DependsOnKeys)
	if len(b.DependsOnKeys) == 0 {
		depJSON = []byte("[]")
	}
	_, err := c.DB.Exec(
		`UPDATE branches SET
		   status = ?, receipt_id = ?, priority = ?, steps_run = ?, consecutive_miss = ?,
		   depends_on_json = ?, verified_summary = ?, refuted_reason = ?, updated_at = ?
		 WHERE id = ?`,
		b.Status, b.ReceiptID, b.Priority, b.StepsRun, b.ConsecutiveMiss,
		string(depJSON), b.VerifiedSummary, b.RefutedReason, b.UpdatedAt, b.ID,
	)
	return err
}

func (c *Collider) forkDilemmaLocked(
	parent ColliderBranch,
	asOfSeq int,
	akey, plusGoal, minusGoal string,
	budget int,
	now string,
) (ColliderBranch, ColliderBranch, error) {
	if strings.TrimSpace(plusGoal) == "" {
		plusGoal = fmt.Sprintf("Derive and verify consequences assuming %s=true for: %s", akey, parent.Goal)
	}
	if strings.TrimSpace(minusGoal) == "" {
		minusGoal = fmt.Sprintf("Construct an executable Python counterexample proving %s=false.", akey)
	}
	engCfg := c.branchEngineConfig(budget)

	// 1. Constructive branch (+C) with watched receipt bound to akey=true.
	plusID, err := c.nextIDLocked("branches", "b")
	if err != nil {
		return ColliderBranch{}, ColliderBranch{}, err
	}
	plusWS := fmt.Sprintf("%s__%s", c.Name, plusID)
	if _, err := ForkWorkspace(engCfg, parent.Workspace, plusWS, ForkOptions{
		AsOfSeq: asOfSeq,
		Title:   fmt.Sprintf("%s [+C: %s=true]", parent.Title, akey),
	}); err != nil {
		return ColliderBranch{}, ColliderBranch{}, err
	}

	pe, err := Open(engCfg, plusWS)
	if err != nil {
		return ColliderBranch{}, ColliderBranch{}, err
	}
	quoteLine := fmt.Sprintf("Set %s=true on constructive branch %s.", akey, plusID)
	pt, err := pe.V.AppendTurn(vault.RoleUser, "collider-fork", "", "", quoteLine+"\nObjective: "+plusGoal)
	if err != nil {
		pe.Close()
		return ColliderBranch{}, ColliderBranch{}, err
	}
	_ = pe.Reindex()

	plusDeps := uniq(append(append([]string{}, parent.DependsOnKeys...), akey))
	var preds []store.ReceiptPredicate
	for _, dk := range plusDeps {
		preds = append(preds, store.ReceiptPredicate{Kind: receiptKeyValue, Key: dk, Value: "true"})
	}
	ev := store.ReceiptEvidence{
		Turn:    pt.ID,
		BodySHA: pt.BodySHA,
		Start:   0,
		End:     len(quoteLine),
		Seg:     vault.AtomSeg,
		Quote:   quoteLine,
	}
	rcpt, err := pe.CreateReceipt(
		fmt.Sprintf("Does constructive branch %s hold under `%s`=true?", plusID, akey),
		pt.ID, quoteLine, 0, []store.ReceiptEvidence{ev}, preds, "", "",
	)
	pe.Close()
	if err != nil {
		return ColliderBranch{}, ColliderBranch{}, err
	}

	plusBranch := ColliderBranch{
		ID:                 plusID,
		Workspace:          plusWS,
		ParentID:           parent.ID,
		ForkAsOfSeq:        asOfSeq,
		Depth:              parent.Depth + 1,
		Kind:               BranchKindConstructive,
		Status:             BranchStatusActive,
		Title:              fmt.Sprintf("+C (%s): %s", akey, oneLine(plusGoal, 48)),
		Goal:               plusGoal,
		AssumptionKey:      akey,
		AssumptionPolarity: 1,
		DependsOnKeys:      plusDeps,
		ReceiptID:          rcpt.ID,
		Priority:           parent.Priority,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := c.insertBranchLocked(plusBranch); err != nil {
		return ColliderBranch{}, ColliderBranch{}, err
	}

	// 2. Adversarial Red-Team branch (-C) prioritized slightly above +C so cheap
	// falsification kills false premises before deep constructive trees expand.
	minusID, err := c.nextIDLocked("branches", "b")
	if err != nil {
		return ColliderBranch{}, ColliderBranch{}, err
	}
	minusWS := fmt.Sprintf("%s__%s", c.Name, minusID)
	if _, err := ForkWorkspace(engCfg, parent.Workspace, minusWS, ForkOptions{
		AsOfSeq: asOfSeq,
		Title:   fmt.Sprintf("%s [-C: %s=false]", parent.Title, akey),
	}); err != nil {
		return ColliderBranch{}, ColliderBranch{}, err
	}
	me, err := Open(engCfg, minusWS)
	if err != nil {
		return ColliderBranch{}, ColliderBranch{}, err
	}
	_, err = me.V.AppendTurn(
		vault.RoleUser, "collider-fork", "", "",
		fmt.Sprintf("Adversarial red-team branch %s: set %s=false.\nObjective: %s", minusID, akey, minusGoal),
	)
	if err != nil {
		me.Close()
		return ColliderBranch{}, ColliderBranch{}, err
	}
	_ = me.Reindex()
	me.Close()

	minusBranch := ColliderBranch{
		ID:                 minusID,
		Workspace:          minusWS,
		ParentID:           parent.ID,
		ForkAsOfSeq:        asOfSeq,
		Depth:              parent.Depth + 1,
		Kind:               BranchKindAdversarial,
		Status:             BranchStatusActive,
		Title:              fmt.Sprintf("-C (%s): %s", akey, oneLine(minusGoal, 48)),
		Goal:               minusGoal,
		AssumptionKey:      akey,
		AssumptionPolarity: -1,
		DependsOnKeys:      append([]string{}, parent.DependsOnKeys...),
		Priority:           parent.Priority + 0.25,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := c.insertBranchLocked(minusBranch); err != nil {
		return ColliderBranch{}, ColliderBranch{}, err
	}

	return plusBranch, minusBranch, nil
}

func (c *Collider) forkTangentLocked(parent ColliderBranch, asOfSeq int, title, goal, now string) (ColliderBranch, error) {
	tid, err := c.nextIDLocked("branches", "b")
	if err != nil {
		return ColliderBranch{}, err
	}
	if strings.TrimSpace(title) == "" {
		title = "Tangent: " + oneLine(goal, 48)
	}
	tWS := fmt.Sprintf("%s__%s", c.Name, tid)
	engCfg := c.branchEngineConfig(1200)
	if _, err := ForkWorkspace(engCfg, parent.Workspace, tWS, ForkOptions{
		AsOfSeq: asOfSeq,
		Title:   title,
	}); err != nil {
		return ColliderBranch{}, err
	}
	te, err := Open(engCfg, tWS)
	if err != nil {
		return ColliderBranch{}, err
	}
	var rcptID string
	tt, err := te.V.AppendTurn(
		vault.RoleUser, "collider-tangent", "", "",
		fmt.Sprintf("### Tangent Exploration (%s): %s\nObjective: %s", tid, title, goal),
	)
	if err != nil {
		te.Close()
		return ColliderBranch{}, err
	}
	_ = te.Reindex()
	if len(parent.DependsOnKeys) > 0 {
		var preds []store.ReceiptPredicate
		for _, dk := range parent.DependsOnKeys {
			preds = append(preds, store.ReceiptPredicate{Kind: receiptKeyValue, Key: dk, Value: "true"})
		}
		ev := store.ReceiptEvidence{
			Turn: ptID(tt), BodySHA: tt.BodySHA, Start: 0, End: minInt(len(tt.Body), 64),
			Seg: vault.AtomSeg, Quote: tt.Body[:minInt(len(tt.Body), 64)],
		}
		if r, rerr := te.CreateReceipt("Tangent dependency watch "+tid, tt.ID, tt.Body, 0, []store.ReceiptEvidence{ev}, preds, "", ""); rerr == nil {
			rcptID = r.ID
		}
	}
	te.Close()

	tb := ColliderBranch{
		ID:            tid,
		Workspace:     tWS,
		ParentID:      parent.ID,
		ForkAsOfSeq:   asOfSeq,
		Depth:         parent.Depth + 1,
		Kind:          BranchKindTangent,
		Status:        BranchStatusActive,
		Title:         title,
		Goal:          goal,
		DependsOnKeys: append([]string{}, parent.DependsOnKeys...),
		ReceiptID:     rcptID,
		Priority:      maxFloat(0.75, parent.Priority-0.15),
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := c.insertBranchLocked(tb); err != nil {
		return ColliderBranch{}, err
	}
	return tb, nil
}

func ptID(t vault.Turn) string { return t.ID }

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func isRealityGateAction(action string) bool {
	switch action {
	case ColliderActionTestClaim, ColliderActionFalsify, ColliderActionFillHorn, ColliderActionCloseSquare, ColliderActionBridgeGlobe, ColliderActionGlueSheaf:
		return true
	default:
		return false
	}
}

func hasValidGateMarker(gateOut string) bool {
	for _, m := range []string{
		"VERIFIED",
		"COHERENT_2_SIMPLEX",
		"BOUNDARY_OBSTRUCTION",
		"COMMUTATIVE_SQUARE",
		"NON_COMMUTATIVE_DEFECT",
		"GLOBULAR_2_CELL_VERIFIED",
		"SHEAF_GLUED_GLOBAL",
		"CECH_OVERLAP_OBSTRUCTION",
	} {
		if strings.Contains(gateOut, m) {
			return true
		}
	}
	return false
}

func (c *Collider) cascadeFalsificationLocked(falsifierBranchID, targetKey, counterexample string, budget int, now string) ([]string, error) {
	rows, err := c.DB.Query(`SELECT ` + selectBranchCols + ` FROM branches WHERE status IN ('active', 'parked_obstruction', 'forked', 'verified')`)
	if err != nil {
		return nil, err
	}
	var candidates []ColliderBranch
	for rows.Next() {
		b, serr := scanBranchRow(rows)
		if serr != nil {
			rows.Close()
			return nil, serr
		}
		if b.ID == falsifierBranchID {
			continue
		}
		for _, dk := range b.DependsOnKeys {
			if dk == targetKey {
				candidates = append(candidates, b)
				break
			}
		}
	}
	rows.Close()

	engCfg := c.branchEngineConfig(budget)
	var refuted []string
	for _, depB := range candidates {
		de, oerr := Open(engCfg, depB.Workspace)
		if oerr != nil {
			return nil, oerr
		}
		bulletin := fmt.Sprintf(
			"Falsification cascade from red-team branch %s: set %s=refuted.\nVerified counterexample:\n%s",
			falsifierBranchID, targetKey, counterexample,
		)
		ft, aerr := de.V.AppendTurn(vault.RoleUser, "collider-falsifier", "", "", bulletin)
		if aerr != nil {
			de.Close()
			return nil, aerr
		}
		_ = de.Reindex()
		alerts, _ := de.CheckStaleReceipts(ft, nil, nil)
		de.Close()

		rcptNote := ""
		if len(alerts) > 0 {
			rcptNote = fmt.Sprintf(" (watched receipt %s invalidated)", alerts[0].ReceiptID)
		}
		depB.Status = BranchStatusRefuted
		depB.RefutedReason = fmt.Sprintf("Refuted via %s by %s%s: %s", targetKey, falsifierBranchID, rcptNote, oneLine(counterexample, 180))
		depB.UpdatedAt = now
		if err := c.updateBranchLocked(depB); err != nil {
			return nil, err
		}
		refuted = append(refuted, depB.ID)
	}
	_ = c.cascadeHigherCellsLocked(falsifierBranchID, targetKey, counterexample)
	return refuted, nil
}

func (c *Collider) sealBranchReceipt(b ColliderBranch, turn vault.Turn, gateOut string, budget int) (string, error) {
	engCfg := c.branchEngineConfig(budget)
	e, err := Open(engCfg, b.Workspace)
	if err != nil {
		return "", err
	}
	defer e.Close()
	quote := turn.Body
	if len(quote) > 160 {
		quote = quote[:160]
	}
	ev := store.ReceiptEvidence{
		Turn:    turn.ID,
		BodySHA: turn.BodySHA,
		Start:   0,
		End:     len(quote),
		Seg:     vault.AtomSeg,
		Quote:   quote,
	}
	var preds []store.ReceiptPredicate
	for _, dk := range b.DependsOnKeys {
		preds = append(preds, store.ReceiptPredicate{Kind: receiptKeyValue, Key: dk, Value: "true"})
	}
	rcpt, err := e.CreateReceipt(b.Goal, turn.ID, oneLine(gateOut, 240), 0, []store.ReceiptEvidence{ev}, preds, "", "")
	if err != nil {
		return "", err
	}
	return rcpt.ID, nil
}

func extractSynapseTokens(statement, tags string) []string {
	combined := strings.ToLower(statement + " " + tags)
	matches := synapseTokenRe.FindAllString(combined, -1)
	seen := map[string]bool{}
	var out []string
	for _, tok := range matches {
		// Split snake_case compound tags into both the full tag and component stems
		// so 1-hop and 2-hop bipartite PPR capture both exact compounds and sub-concepts.
		parts := append([]string{tok}, strings.Split(tok, "_")...)
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if len(p) < 3 || synapseStopwords[p] || seen[p] {
				continue
			}
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

func (c *Collider) insertSynapseLocked(
	branchID, kind string,
	turn vault.Turn,
	statement, tags, quote string,
	verified bool,
	now string,
) (ColliderSynapse, error) {
	sid, err := c.nextIDLocked("synapses", "syn")
	if err != nil {
		return ColliderSynapse{}, err
	}
	syn := ColliderSynapse{
		ID:             sid,
		BranchID:       branchID,
		Kind:           kind,
		TurnID:         turn.ID,
		TurnSeq:        turn.Seq,
		TurnSHA256:     turn.BodySHA,
		Statement:      strings.TrimSpace(statement),
		StructuralTags: strings.TrimSpace(tags),
		Quote:          oneLine(quote, 280),
		ScriptVerified: verified,
		CreatedAt:      now,
	}
	_, err = c.DB.Exec(
		`INSERT INTO synapses(id, branch_id, kind, turn_id, turn_seq, turn_sha256, statement, structural_tags, quote, script_verified, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		syn.ID, syn.BranchID, syn.Kind, syn.TurnID, syn.TurnSeq, syn.TurnSHA256,
		syn.Statement, syn.StructuralTags, syn.Quote, boolToInt(syn.ScriptVerified), syn.CreatedAt,
	)
	if err != nil {
		return ColliderSynapse{}, err
	}
	_, _ = c.DB.Exec(
		`INSERT INTO synapses_fts(id, branch_id, kind, statement, structural_tags) VALUES (?, ?, ?, ?, ?)`,
		syn.ID, syn.BranchID, syn.Kind, syn.Statement, syn.StructuralTags,
	)
	for _, tok := range extractSynapseTokens(syn.Statement, syn.StructuralTags) {
		_, _ = c.DB.Exec(`INSERT OR IGNORE INTO synapse_tokens(synapse_id, token) VALUES (?, ?)`, syn.ID, tok)
	}
	return syn, nil
}

// recordYieldAndCollideLocked records a Reality-Gate-verified YIELD and scans
// all unresolved NEED obstructions on distinct timelines using 1-hop IDF overlap
// + 2-hop bipartite Personalized PageRank over `synapse_tokens`.
func (c *Collider) recordYieldAndCollideLocked(
	donorBranch ColliderBranch,
	donorTurn vault.Turn,
	yieldStmt, tags, gateOut string,
	budget int,
	now string,
) ([]ColliderCollision, error) {
	yieldSyn, err := c.insertSynapseLocked(donorBranch.ID, "yield", donorTurn, yieldStmt, tags, gateOut, true, now)
	if err != nil {
		return nil, err
	}

	// Load bipartite token graph across all synapses for 1-hop IDF + 2-hop PPR
	// (ORDER BY ensures deterministic traversal independent of row insertion order).
	tokRows, err := c.DB.Query(`SELECT synapse_id, token FROM synapse_tokens ORDER BY synapse_id ASC, token ASC`)
	if err != nil {
		return nil, err
	}
	synToToks := map[string][]string{}
	tokToSyns := map[string][]string{}
	for tokRows.Next() {
		var sid, tok string
		if err := tokRows.Scan(&sid, &tok); err != nil {
			tokRows.Close()
			return nil, err
		}
		synToToks[sid] = append(synToToks[sid], tok)
		tokToSyns[tok] = append(tokToSyns[tok], sid)
	}
	tokRows.Close()

	totalSyns := float64(len(synToToks))
	if totalSyns < 1 {
		totalSyns = 1
	}
	// Self-discovered scale-invariant rarity cap (Mac mini 2D Sheaf U2/U3 run):
	// smoothly scales 2-hop rarity ceiling with corpus size (6 at N<=75, 24 at N=300)
	// while blocking high-df endpoint noise and wide (>14-token) chatter hubs.
	rareLimit := maxInt(6, int(math.Ceil(0.08*totalSyns)))
	idf := func(tok string) float64 {
		df := float64(len(tokToSyns[tok]))
		return math.Log(1.0 + (totalSyns+1.0)/(df+0.5))
	}

	yieldToks := synToToks[yieldSyn.ID]
	directSet := map[string]bool{}
	for _, t := range yieldToks {
		directSet[t] = true
	}

	// Inspect unresolved NEED synapses on non-refuted branches outside donorBranch itself.
	needRows, err := c.DB.Query(
		`SELECT s.id, s.branch_id, s.turn_id, s.turn_seq, s.turn_sha256, s.statement, s.structural_tags
		 FROM synapses s
		 JOIN branches b ON b.id = s.branch_id
		 WHERE s.kind = 'need' AND s.resolved_by = '' AND b.status IN ('parked_obstruction', 'active')
		 ORDER BY s.id ASC`,
	)
	if err != nil {
		return nil, err
	}
	type needCand struct {
		syn ColliderSynapse
	}
	var needs []needCand
	for needRows.Next() {
		var ns ColliderSynapse
		if err := needRows.Scan(&ns.ID, &ns.BranchID, &ns.TurnID, &ns.TurnSeq, &ns.TurnSHA256, &ns.Statement, &ns.StructuralTags); err != nil {
			needRows.Close()
			return nil, err
		}
		if ns.BranchID == donorBranch.ID {
			continue
		}
		needs = append(needs, needCand{syn: ns})
	}
	needRows.Close()

	var triggered []ColliderCollision
	engCfg := c.branchEngineConfig(budget)

	for _, nc := range needs {
		needB, berr := c.getBranchLocked(nc.syn.BranchID)
		if berr != nil {
			continue
		}
		nToks := synToToks[nc.syn.ID]
		if len(nToks) == 0 {
			continue
		}

		// Compute target-specific token mass excluding `nc.syn.ID` from acting as its
		// own 2-hop intermediary `midSyn` (prevents 1-token overlap self-laundering).
		tokMass := make(map[string]float64, len(yieldToks)+8)
		for _, t := range yieldToks {
			tokMass[t] = idf(t)
		}
		for _, t1 := range yieldToks {
			if len(tokToSyns[t1]) > rareLimit {
				continue
			}
			for _, midSyn := range tokToSyns[t1] {
				if midSyn == yieldSyn.ID || midSyn == nc.syn.ID {
					continue
				}
				midToks := synToToks[midSyn]
				if len(midToks) > 14 {
					continue // suppress wide chatter-hub intermediaries
				}
				degNorm := math.Sqrt(float64(maxInt(1, len(midToks))))
				for _, t2 := range midToks {
					if directSet[t2] || len(tokToSyns[t2]) > rareLimit {
						continue
					}
					add := 0.65 * idf(t1) * idf(t2) / degNorm
					tokMass[t2] = math.Min(idf(t2), tokMass[t2]+add)
				}
			}
		}
		var sharedScore float64
		var weights []float64
		var bridges []string
		for _, nt := range nToks {
			w := idf(nt)
			weights = append(weights, w)
			if m, ok := tokMass[nt]; ok && m > 0 {
				contrib := math.Min(w, m)
				sharedScore += contrib
				if directSet[nt] {
					bridges = append(bridges, nt)
				} else {
					bridges = append(bridges, "2hop:"+nt)
				}
			}
		}
		sort.Float64s(weights)
		var needNorm float64
		// Normalize against up to top-5 highest-IDF structural concepts of NEED
		// so explanatory prose words do not dilute sharp structural tag collisions.
		for i := len(weights) - 1; i >= 0 && i >= len(weights)-5; i-- {
			needNorm += weights[i]
		}
		if needNorm <= 0 || len(bridges) < 2 {
			continue
		}
		normScore := sharedScore / needNorm
		if normScore < 0.22 {
			continue
		}

		// COLLISION DETECTED! Fork the parked NEED timeline into a high-priority
		// `splice` branch carrying the byte-verified YIELD receipt from donorBranch.
		spliceID, err := c.nextIDLocked("branches", "b")
		if err != nil {
			return nil, err
		}
		spliceWS := fmt.Sprintf("%s__%s", c.Name, spliceID)
		if _, err := ForkWorkspace(engCfg, needB.Workspace, spliceWS, ForkOptions{
			AsOfSeq: 0, // latest turn of parked branch
			Title:   fmt.Sprintf("Splice [%s x %s]: %s", needB.ID, donorBranch.ID, oneLine(needB.Title, 38)),
		}); err != nil {
			return nil, err
		}
		se, err := Open(engCfg, spliceWS)
		if err != nil {
			return nil, err
		}
		spliceBody := fmt.Sprintf(
			"### Cross-Timeline Synapse Collision (%s <- %s)\n"+
				"Parked Obstruction (`%s` on `%s`): %s\n\n"+
				"Byte-Verified Byproduct (`%s` on `%s`, turn `%s`, sha256=`%s`):\n"+
				"- Yield: %s\n"+
				"- Bridge invariants: %s\n"+
				"- Verified Reality Gate receipt:\n```\n%s\n```\n\n"+
				"Synthesize this verified mechanism to resolve the parked objective: %s",
			needB.ID, donorBranch.ID,
			nc.syn.ID, needB.ID, nc.syn.Statement,
			yieldSyn.ID, donorBranch.ID, donorTurn.ID, donorTurn.BodySHA,
			yieldSyn.Statement, strings.Join(bridges, ", "),
			oneLine(gateOut, 340),
			needB.Goal,
		)
		stTurn, err := se.V.AppendTurn(vault.RoleUser, "collider-synapse", "", "", spliceBody)
		if err != nil {
			se.Close()
			return nil, err
		}
		_ = se.Reindex()

		mergedDeps := uniq(append(append([]string{}, needB.DependsOnKeys...), donorBranch.DependsOnKeys...))
		var rcptID string
		if len(mergedDeps) > 0 {
			var preds []store.ReceiptPredicate
			for _, dk := range mergedDeps {
				preds = append(preds, store.ReceiptPredicate{Kind: receiptKeyValue, Key: dk, Value: "true"})
			}
			ev := store.ReceiptEvidence{
				Turn: stTurn.ID, BodySHA: stTurn.BodySHA, Start: 0, End: minInt(len(stTurn.Body), 80),
				Seg: vault.AtomSeg, Quote: stTurn.Body[:minInt(len(stTurn.Body), 80)],
			}
			if r, rerr := se.CreateReceipt("Splice dependency watch "+spliceID, stTurn.ID, stTurn.Body, 0, []store.ReceiptEvidence{ev}, preds, "", ""); rerr == nil {
				rcptID = r.ID
			}
		}
		se.Close()

		spliceBranch := ColliderBranch{
			ID:            spliceID,
			Workspace:     spliceWS,
			ParentID:      needB.ID,
			ForkAsOfSeq:   nc.syn.TurnSeq,
			SpliceFromID:  donorBranch.ID,
			Depth:         needB.Depth + 1,
			Kind:          BranchKindSplice,
			Status:        BranchStatusActive,
			Title:         fmt.Sprintf("Splice (%s + %s): %s", needB.ID, donorBranch.ID, oneLine(needB.Goal, 40)),
			Goal:          needB.Goal,
			DependsOnKeys: mergedDeps,
			ReceiptID:     rcptID,
			Priority:      2.0, // high priority so woken collisions are tested immediately
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		if err := c.insertBranchLocked(spliceBranch); err != nil {
			return nil, err
		}
		_, _ = c.DB.Exec(`UPDATE synapses SET resolved_by = ? WHERE id = ?`, yieldSyn.ID, nc.syn.ID)

		colID, err := c.nextIDLocked("collisions", "col")
		if err != nil {
			return nil, err
		}
		bJSON, _ := json.Marshal(bridges)
		col := ColliderCollision{
			ID:             colID,
			NeedSynapseID:  nc.syn.ID,
			NeedBranchID:   needB.ID,
			YieldSynapseID: yieldSyn.ID,
			YieldBranchID:  donorBranch.ID,
			SpliceBranchID: spliceID,
			Score:          math.Round(normScore*10000) / 10000,
			BridgeTerms:    bridges,
			CreatedAt:      now,
		}
		_, err = c.DB.Exec(
			`INSERT INTO collisions(id, need_synapse_id, need_branch_id, yield_synapse_id, yield_branch_id, splice_branch_id, score, bridge_terms_json, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			col.ID, col.NeedSynapseID, col.NeedBranchID, col.YieldSynapseID, col.YieldBranchID,
			col.SpliceBranchID, col.Score, string(bJSON), col.CreatedAt,
		)
		if err != nil {
			return nil, err
		}
		triggered = append(triggered, col)
		c.logf("collider [%s] SYNAPSE COLLISION %s: %s (need) x %s (yield) -> woke %s (score=%.2f, bridges=%v)",
			c.Name, col.ID, needB.ID, donorBranch.ID, spliceID, col.Score, bridges)
	}
	return triggered, nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// Status returns the complete current state of all branches, synapses, and collisions.
func (c *Collider) Status() (ColliderStatus, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	patience, budget, maxDepth, totalSteps, totIn, totOut, err := c.metaLocked()
	if err != nil {
		return ColliderStatus{}, err
	}
	st := ColliderStatus{
		Name:              c.Name,
		Dir:               c.Dir,
		Patience:          patience,
		PacketBudget:      budget,
		MaxForkDepth:      maxDepth,
		TotalSteps:        totalSteps,
		TotalInputTokens:  totIn,
		TotalOutputTokens: totOut,
		CountsByStatus:    map[string]int{},
	}

	bRows, err := c.DB.Query(`SELECT ` + selectBranchCols + ` FROM branches ORDER BY id ASC`)
	if err != nil {
		return st, err
	}
	for bRows.Next() {
		b, serr := scanBranchRow(bRows)
		if serr != nil {
			bRows.Close()
			return st, serr
		}
		st.Branches = append(st.Branches, b)
		st.CountsByStatus[b.Status]++
	}
	bRows.Close()

	sRows, err := c.DB.Query(
		`SELECT id, branch_id, kind, turn_id, turn_seq, turn_sha256, statement, structural_tags, quote, script_verified, resolved_by, created_at
		 FROM synapses ORDER BY id ASC`,
	)
	if err != nil {
		return st, err
	}
	for sRows.Next() {
		var s ColliderSynapse
		var ver int
		if err := sRows.Scan(&s.ID, &s.BranchID, &s.Kind, &s.TurnID, &s.TurnSeq, &s.TurnSHA256, &s.Statement, &s.StructuralTags, &s.Quote, &ver, &s.ResolvedBy, &s.CreatedAt); err != nil {
			sRows.Close()
			return st, err
		}
		s.ScriptVerified = ver != 0
		st.Synapses = append(st.Synapses, s)
	}
	sRows.Close()

	cRows, err := c.DB.Query(
		`SELECT id, need_synapse_id, need_branch_id, yield_synapse_id, yield_branch_id, splice_branch_id, score, bridge_terms_json, created_at
		 FROM collisions ORDER BY id ASC`,
	)
	if err != nil {
		return st, err
	}
	for cRows.Next() {
		var col ColliderCollision
		var bJSON string
		if err := cRows.Scan(&col.ID, &col.NeedSynapseID, &col.NeedBranchID, &col.YieldSynapseID, &col.YieldBranchID, &col.SpliceBranchID, &col.Score, &bJSON, &col.CreatedAt); err != nil {
			cRows.Close()
			return st, err
		}
		_ = json.Unmarshal([]byte(bJSON), &col.BridgeTerms)
		st.Collisions = append(st.Collisions, col)
	}
	cRows.Close()

	if shapes, serr := c.shapesLocked(); serr == nil {
		st.HyperShapes = shapes
	}

	return st, nil
}

// ---------------------------------------------------------------------------
// Live Cheap / Local Model Thinker (Ollama, MLX, llama.cpp, OpenAI-compatible)
// ---------------------------------------------------------------------------

// OpenAICompatibleThinker speaks to any local (Ollama, MLX, llama-server on a
// Mac mini) or remote OpenAI-compatible `/v1/chat/completions` endpoint.
type OpenAICompatibleThinker struct {
	Endpoint string
	Model    string
	APIKey   string
	Client   *http.Client
}

func (t OpenAICompatibleThinker) Propose(ctx context.Context, brief ColliderBrief) (ColliderProposal, ColliderUsage, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(t.Endpoint), "/")
	if endpoint == "" {
		endpoint = "http://127.0.0.1:11434/v1"
	}
	model := strings.TrimSpace(t.Model)
	if model == "" {
		return ColliderProposal{}, ColliderUsage{}, errors.New("collider thinker: model must be specified")
	}
	// Enforce Gemini 4 Carbon project rule whenever a Gemini model is targeted.
	if strings.Contains(strings.ToLower(model), "gemini") && model != "gemini-4-carbon" {
		return ColliderProposal{}, ColliderUsage{}, fmt.Errorf("collider thinker: Gemini requires exact model ID gemini-4-carbon (got %q)", model)
	}

	reqBody, err := json.Marshal(map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "system", "content": "Output ONLY a single valid JSON object matching the requested ColliderProposal schema."},
			{"role": "user", "content": brief.Prompt},
		},
		"temperature": 0.2,
	})
	if err != nil {
		return ColliderProposal{}, ColliderUsage{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/chat/completions", bytes.NewReader(reqBody))
	if err != nil {
		return ColliderProposal{}, ColliderUsage{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	apiKey := strings.TrimSpace(t.APIKey)
	if apiKey == "" && strings.Contains(endpoint, "api.openai.com") {
		apiKey = strings.TrimSpace(os.Getenv("OPENAI_API_KEY"))
	}
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	client := t.Client
	if client == nil {
		client = &http.Client{Timeout: 90 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return ColliderProposal{}, ColliderUsage{}, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return ColliderProposal{}, ColliderUsage{}, err
	}
	if resp.StatusCode >= 300 {
		return ColliderProposal{}, ColliderUsage{}, fmt.Errorf("collider HTTP %d: %s", resp.StatusCode, oneLine(string(raw), 240))
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return ColliderProposal{}, ColliderUsage{}, fmt.Errorf("collider decode response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return ColliderProposal{}, ColliderUsage{}, errors.New("collider: empty choices from model endpoint")
	}
	prop, err := ParseColliderProposalJSON(parsed.Choices[0].Message.Content)
	if err != nil {
		return ColliderProposal{}, ColliderUsage{}, err
	}
	return prop, ColliderUsage{
		InputTokens:  parsed.Usage.PromptTokens,
		OutputTokens: parsed.Usage.CompletionTokens,
	}, nil
}

// ParseColliderProposalJSON extracts a ColliderProposal JSON object even if a
// model wraps it in Markdown code fences or emits unescaped LaTeX backslashes
// (e.g. \cap, \in, \Delta) or literal newlines inside JSON string literals.
func ParseColliderProposalJSON(raw string) (ColliderProposal, error) {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "```") {
		if nl := strings.IndexByte(s, '\n'); nl >= 0 {
			s = s[nl+1:]
		}
		s = strings.TrimSuffix(strings.TrimSpace(s), "```")
		s = strings.TrimSpace(s)
	}
	var prop ColliderProposal
	for _, candidate := range []string{s, repairLLMJSON(s)} {
		if err := json.Unmarshal([]byte(candidate), &prop); err == nil && prop.Action != "" {
			return prop, nil
		}
		start := strings.IndexByte(candidate, '{')
		end := strings.LastIndexByte(candidate, '}')
		if start >= 0 && end > start {
			if err := json.Unmarshal([]byte(candidate[start:end+1]), &prop); err == nil && prop.Action != "" {
				return prop, nil
			}
		}
	}
	return ColliderProposal{}, fmt.Errorf("collider: could not parse ColliderProposal JSON from output (%s)", oneLine(raw, 160))
}

// repairLLMJSON escapes invalid backslash sequences (e.g. LaTeX \cap, \le, \in)
// and raw control newlines/tabs inside JSON string literals without altering
// valid JSON escapes (\", \\, \/, \b, \f, \n, \r, \t, \uXXXX).
func repairLLMJSON(s string) string {
	var out strings.Builder
	out.Grow(len(s) + 32)
	inStr := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if !inStr {
			if ch == '"' {
				inStr = true
			}
			out.WriteByte(ch)
			continue
		}
		switch ch {
		case '"':
			inStr = false
			out.WriteByte(ch)
		case '\\':
			if i+1 >= len(s) {
				out.WriteString(`\\`)
				continue
			}
			nxt := s[i+1]
			switch nxt {
			case '"', '\\', '/', 'b', 'f', 'n', 'r', 't':
				out.WriteByte('\\')
				out.WriteByte(nxt)
				i++
			case 'u':
				if i+5 < len(s) && isHex4(s[i+2:i+6]) {
					out.WriteString(s[i : i+6])
					i += 5
				} else {
					out.WriteString(`\\`)
				}
			default:
				// Unescaped LaTeX/Python backslash inside JSON string (e.g. \cap, \in, \'):
				out.WriteString(`\\`)
			}
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			out.WriteString(`\r`)
		case '\t':
			out.WriteString(`\t`)
		default:
			out.WriteByte(ch)
		}
	}
	return out.String()
}

func isHex4(h string) bool {
	if len(h) != 4 {
		return false
	}
	for i := 0; i < 4; i++ {
		c := h[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}
