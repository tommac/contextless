package engine

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tommac/contextless/internal/store"
	"github.com/tommac/contextless/internal/vault"
)

// Higher-Categorical Hyperdata Layer (`cx collider` v2):
//
// Translates four foundational geometries of higher category theory and sheaf
// theory into fast, deterministic SQLite relations, geometric SQL views,
// autonomous agenda generators, and Reality-Gate-verified 2-cells:
//
//  1. Simplicial Geometry (\Delta): Typed 0-cells (`cells_0`) and 1-cells
//     (`cells_1`: f: A -> B), with `open_horns_v` detecting unfilled inner
//     2-horns \Lambda^2_1 (A -f-> B -g-> C) and spawning `horn_filler` branches
//     to verify boundary coherence (\Delta^2) and synthesize g \circ f: A -> C
//     (cascading transitively across k-step chains A -> B -> C -> D).
//  2. Cubical Geometry (\square): `open_squares_v` detects concurrent verified
//     sibling morphisms (S_0 -alpha-> S_1, S_0 -beta-> S_2) and spawns
//     `cube_square` branches to certify either a commuting pushout square S_{12}
//     or an executable non-commutativity defect [\alpha, \beta] != 0.
//  3. Globular Geometry (\mathbb{G}_2): `open_globes_v` detects parallel
//     independent constructions (f, g: A => B) and spawns `globe_bridge`
//     branches to certify executable 2-cell method equivalences \eta: f => g.
//  4. Sheaf Gluing Geometry (\mathcal{F}(\mathcal{U})): `decompose_cover` splits
//     a hard global problem into local regime patches {U_1, ..., U_k}; once
//     every patch verifies a local section s_i, `open_sheaf_covers_v` spawns a
//     `sheaf_gluing` branch verifying Cech restriction agreement s_i == s_j on
//     every overlap U_i \cap U_j before minting the global 1-cell.
//  5. Functorial Boundary Falsification Cascades: refuting an upstream
//     assumption invalidates dependent 1-cells, composite 1-cells, 2-cells
//     (\Delta^2, \square, \mathbb{G}_2), and glued sheaf covers at $0 cost.

const (
	BranchKindHornFiller  = "horn_filler"
	BranchKindCubeSquare  = "cube_square"
	BranchKindGlobeBridge = "globe_bridge"
	BranchKindSheafPatch  = "sheaf_patch"
	BranchKindSheafGluing = "sheaf_gluing"

	ColliderActionDecomposeCover = "decompose_cover"
	ColliderActionFillHorn       = "fill_horn"
	ColliderActionCloseSquare    = "close_square"
	ColliderActionBridgeGlobe    = "bridge_globe"
	ColliderActionGlueSheaf      = "glue_sheaf"

	ShapeSimplex2 = "simplex_2"
	ShapeCube2    = "cube_2"
	ShapeGlobe2   = "globe_2"

	CoherenceSimplexOK     = "coherent"
	CoherenceBoundaryGap   = "boundary_obstruction"
	CoherenceCubeCommutes  = "commutes"
	CoherenceCubeDefect    = "non_commutative_defect"
	CoherenceGlobeIso      = "isomorphic"
	SheafStatusOpen        = "open"
	SheafStatusGluing      = "gluing"
	SheafStatusGlued       = "glued"
	SheafStatusObstruction = "cohomology_obstruction"
)

const colliderHyperSchema = `
CREATE TABLE IF NOT EXISTS cells_0 (
  id TEXT PRIMARY KEY,
  label TEXT NOT NULL,
  invariant_spec TEXT NOT NULL DEFAULT '',
  created_by_branch TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS cells_1 (
  id TEXT PRIMARY KEY,
  branch_id TEXT NOT NULL,
  source_obj TEXT NOT NULL,
  target_obj TEXT NOT NULL,
  label TEXT NOT NULL,
  precondition TEXT NOT NULL DEFAULT '',
  postcondition TEXT NOT NULL DEFAULT '',
  depends_on_json TEXT NOT NULL DEFAULT '[]',
  parent_cells_json TEXT NOT NULL DEFAULT '[]',
  turn_id TEXT NOT NULL DEFAULT '',
  turn_sha256 TEXT NOT NULL DEFAULT '',
  verify_summary TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'verified',
  refuted_reason TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_cells_1_endpoints ON cells_1(source_obj, target_obj, status);

CREATE TABLE IF NOT EXISTS cells_2 (
  id TEXT PRIMARY KEY,
  shape TEXT NOT NULL, -- 'simplex_2' | 'cube_2' | 'globe_2'
  branch_id TEXT NOT NULL,
  left_cell_id TEXT NOT NULL,
  right_cell_id TEXT NOT NULL,
  composite_cell_id TEXT NOT NULL DEFAULT '',
  coherence TEXT NOT NULL,
  witness_statement TEXT NOT NULL,
  depends_on_json TEXT NOT NULL DEFAULT '[]',
  turn_id TEXT NOT NULL DEFAULT '',
  turn_sha256 TEXT NOT NULL DEFAULT '',
  verify_summary TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'verified',
  refuted_reason TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_cells_2_faces ON cells_2(shape, left_cell_id, right_cell_id);

CREATE TABLE IF NOT EXISTS sheaf_covers (
  id TEXT PRIMARY KEY,
  parent_branch_id TEXT NOT NULL,
  global_title TEXT NOT NULL,
  source_obj TEXT NOT NULL DEFAULT '',
  target_obj TEXT NOT NULL DEFAULT '',
  overlap_spec TEXT NOT NULL,
  gluing_branch_id TEXT NOT NULL DEFAULT '',
  glued_cell_id TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'open',
  witness_summary TEXT NOT NULL DEFAULT '',
  depends_on_json TEXT NOT NULL DEFAULT '[]',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS sheaf_patches (
  id TEXT PRIMARY KEY,
  cover_id TEXT NOT NULL,
  patch_index INTEGER NOT NULL,
  regime_label TEXT NOT NULL,
  regime_goal TEXT NOT NULL,
  branch_id TEXT NOT NULL UNIQUE,
  section_summary TEXT NOT NULL DEFAULT '',
  turn_id TEXT NOT NULL DEFAULT '',
  turn_sha256 TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'pending',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sheaf_patches_cover ON sheaf_patches(cover_id, status);

CREATE TABLE IF NOT EXISTS morph_needs (
  id TEXT PRIMARY KEY,
  branch_id TEXT NOT NULL,
  synapse_id TEXT NOT NULL,
  source_obj TEXT NOT NULL,
  target_obj TEXT NOT NULL,
  resolved_by_cell_id TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS branch_geometry (
  branch_id TEXT PRIMARY KEY,
  shape_kind TEXT NOT NULL, -- 'horn_filler' | 'cube_square' | 'globe_bridge' | 'sheaf_patch' | 'sheaf_gluing'
  ref_a TEXT NOT NULL DEFAULT '',
  ref_b TEXT NOT NULL DEFAULT '',
  cover_id TEXT NOT NULL DEFAULT '',
  patch_id TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS agenda_dispatches (
  dispatch_key TEXT PRIMARY KEY,
  shape_kind TEXT NOT NULL,
  spawned_branch_id TEXT NOT NULL,
  created_at TEXT NOT NULL
);

-- Geometric Query View 1: Unfilled Inner Simplicial 2-Horns \Lambda^2_1 (A -f-> B -g-> C)
CREATE VIEW IF NOT EXISTS open_horns_v AS
SELECT
  f.id AS f_id,
  g.id AS g_id,
  f.source_obj AS a_obj,
  f.target_obj AS b_obj,
  g.target_obj AS c_obj,
  f.label AS f_label,
  g.label AS g_label,
  f.branch_id AS f_branch,
  g.branch_id AS g_branch
FROM cells_1 f
JOIN cells_1 g ON f.target_obj = g.source_obj
WHERE f.status = 'verified'
  AND g.status = 'verified'
  AND f.id <> g.id
  AND f.source_obj <> g.target_obj
  AND NOT EXISTS (
    SELECT 1 FROM cells_1 existing
    WHERE existing.source_obj = f.source_obj
      AND existing.target_obj = g.target_obj
      AND existing.status = 'verified'
      AND (
        existing.parent_cells_json = ('["' || f.id || '","' || g.id || '"]')
        OR f.parent_cells_json <> '[]'
        OR g.parent_cells_json <> '[]'
      )
  )
  AND NOT EXISTS (
    SELECT 1 FROM cells_2 c2
    WHERE c2.shape = 'simplex_2'
      AND c2.left_cell_id = f.id
      AND c2.right_cell_id = g.id
      AND c2.status = 'verified'
  )
  AND NOT EXISTS (
    SELECT 1 FROM agenda_dispatches ad
    WHERE ad.dispatch_key = ('horn:' || f.id || ':' || g.id)
       OR (
         (f.parent_cells_json <> '[]' OR g.parent_cells_json <> '[]')
         AND ad.dispatch_key = ('horn_ep:' || f.source_obj || '->' || g.target_obj)
       )
  );

-- Geometric Query View 2: Unfilled Cubical Commutation Corners (S_0 -alpha-> S_1, S_0 -beta-> S_2)
CREATE VIEW IF NOT EXISTS open_squares_v AS
SELECT
  a.id AS alpha_id,
  b.id AS beta_id,
  a.source_obj AS origin_obj,
  a.target_obj AS target_a,
  b.target_obj AS target_b,
  a.label AS alpha_label,
  b.label AS beta_label,
  a.branch_id AS alpha_branch,
  b.branch_id AS beta_branch
FROM cells_1 a
JOIN cells_1 b ON a.source_obj = b.source_obj AND a.id < b.id
WHERE a.status = 'verified'
  AND b.status = 'verified'
  AND a.target_obj <> b.target_obj
  AND a.parent_cells_json = '[]'
  AND b.parent_cells_json = '[]'
  AND NOT EXISTS (
    SELECT 1 FROM cells_2 c2
    WHERE c2.shape = 'cube_2'
      AND c2.left_cell_id = a.id
      AND c2.right_cell_id = b.id
      AND c2.status = 'verified'
  )
  AND NOT EXISTS (
    SELECT 1 FROM agenda_dispatches ad
    WHERE ad.dispatch_key = ('square:' || a.id || ':' || b.id)
  );

-- Geometric Query View 3: Unfilled Globular Parallel 1-Cells (f, g: A => B)
CREATE VIEW IF NOT EXISTS open_globes_v AS
SELECT
  f.id AS f_id,
  g.id AS g_id,
  f.source_obj AS source_obj,
  f.target_obj AS target_obj,
  f.label AS f_label,
  g.label AS g_label,
  f.branch_id AS f_branch,
  g.branch_id AS g_branch
FROM cells_1 f
JOIN cells_1 g ON f.source_obj = g.source_obj AND f.target_obj = g.target_obj AND f.id < g.id
WHERE f.status = 'verified'
  AND g.status = 'verified'
  AND f.branch_id <> g.branch_id
  AND f.parent_cells_json = '[]'
  AND g.parent_cells_json = '[]'
  AND NOT EXISTS (
    SELECT 1 FROM cells_2 c2
    WHERE c2.shape = 'globe_2'
      AND c2.left_cell_id = f.id
      AND c2.right_cell_id = g.id
      AND c2.status = 'verified'
  )
  AND NOT EXISTS (
    SELECT 1 FROM agenda_dispatches ad
    WHERE ad.dispatch_key = ('globe:' || f.id || ':' || g.id)
  );

-- Geometric Query View 4: Locally Verified Sheaf Covers Ready for Cech Overlap Gluing
CREATE VIEW IF NOT EXISTS open_sheaf_covers_v AS
SELECT
  sc.id AS cover_id,
  sc.parent_branch_id,
  sc.global_title,
  sc.source_obj,
  sc.target_obj,
  sc.overlap_spec,
  COUNT(sp.id) AS total_patches,
  SUM(CASE WHEN sp.status = 'verified' THEN 1 ELSE 0 END) AS verified_patches
FROM sheaf_covers sc
JOIN sheaf_patches sp ON sp.cover_id = sc.id
WHERE sc.status = 'open'
  AND sc.gluing_branch_id = ''
  AND NOT EXISTS (
    SELECT 1 FROM agenda_dispatches ad
    WHERE ad.dispatch_key = ('sheaf:' || sc.id)
  )
GROUP BY sc.id
HAVING COUNT(sp.id) >= 2
   AND SUM(CASE WHEN sp.status = 'verified' THEN 1 ELSE 0 END) = COUNT(sp.id);
`

// Cell0 is a typed 0-cell (state, space, representation, or domain object).
type Cell0 struct {
	ID              string `json:"id"`
	Label           string `json:"label"`
	InvariantSpec   string `json:"invariant_spec,omitempty"`
	CreatedByBranch string `json:"created_by_branch,omitempty"`
	CreatedAt       string `json:"created_at"`
}

// Cell1 is a verified 1-cell morphism f: SourceObj -> TargetObj.
type Cell1 struct {
	ID            string   `json:"id"`
	BranchID      string   `json:"branch_id"`
	SourceObj     string   `json:"source_obj"`
	TargetObj     string   `json:"target_obj"`
	Label         string   `json:"label"`
	Precondition  string   `json:"precondition,omitempty"`
	Postcondition string   `json:"postcondition,omitempty"`
	DependsOnKeys []string `json:"depends_on_keys,omitempty"`
	ParentCells   []string `json:"parent_cells,omitempty"`
	TurnID        string   `json:"turn_id,omitempty"`
	TurnSHA256    string   `json:"turn_sha256,omitempty"`
	VerifySummary string   `json:"verify_summary,omitempty"`
	Status        string   `json:"status"`
	RefutedReason string   `json:"refuted_reason,omitempty"`
	CreatedAt     string   `json:"created_at"`
}

// Cell2 is a verified 2-cell (simplicial \Delta^2, cubical \square, or globular \mathbb{G}_2).
type Cell2 struct {
	ID               string   `json:"id"`
	Shape            string   `json:"shape"`
	BranchID         string   `json:"branch_id"`
	LeftCellID       string   `json:"left_cell_id"`
	RightCellID      string   `json:"right_cell_id"`
	CompositeCellID  string   `json:"composite_cell_id,omitempty"`
	Coherence        string   `json:"coherence"`
	WitnessStatement string   `json:"witness_statement"`
	DependsOnKeys    []string `json:"depends_on_keys,omitempty"`
	TurnID           string   `json:"turn_id,omitempty"`
	TurnSHA256       string   `json:"turn_sha256,omitempty"`
	VerifySummary    string   `json:"verify_summary,omitempty"`
	Status           string   `json:"status"`
	RefutedReason    string   `json:"refuted_reason,omitempty"`
	CreatedAt        string   `json:"created_at"`
}

// SheafPatchSpec specifies one local regime patch U_i in a `decompose_cover` move.
type SheafPatchSpec struct {
	Label string `json:"label"`
	Goal  string `json:"goal"`
}

// SheafPatchRow tracks a local patch branch solving s_i \in \mathcal{F}(U_i).
type SheafPatchRow struct {
	ID             string `json:"id"`
	CoverID        string `json:"cover_id"`
	PatchIndex     int    `json:"patch_index"`
	RegimeLabel    string `json:"regime_label"`
	RegimeGoal     string `json:"regime_goal"`
	BranchID       string `json:"branch_id"`
	SectionSummary string `json:"section_summary,omitempty"`
	TurnID         string `json:"turn_id,omitempty"`
	TurnSHA256     string `json:"turn_sha256,omitempty"`
	Status         string `json:"status"`
}

// SheafCoverRow tracks local-to-global gluing across {U_1, ..., U_k}.
type SheafCoverRow struct {
	ID             string          `json:"id"`
	ParentBranchID string          `json:"parent_branch_id"`
	GlobalTitle    string          `json:"global_title"`
	SourceObj      string          `json:"source_obj,omitempty"`
	TargetObj      string          `json:"target_obj,omitempty"`
	OverlapSpec    string          `json:"overlap_spec"`
	GluingBranchID string          `json:"gluing_branch_id,omitempty"`
	GluedCellID    string          `json:"glued_cell_id,omitempty"`
	Status         string          `json:"status"`
	WitnessSummary string          `json:"witness_summary,omitempty"`
	DependsOnKeys  []string        `json:"depends_on_keys,omitempty"`
	Patches        []SheafPatchRow `json:"patches,omitempty"`
}

// OpenHorn describes an unfilled inner 2-horn \Lambda^2_1(f, g).
type OpenHorn struct {
	FID     string `json:"f_id"`
	GID     string `json:"g_id"`
	AObj    string `json:"a_obj"`
	BObj    string `json:"b_obj"`
	CObj    string `json:"c_obj"`
	FLabel  string `json:"f_label"`
	GLabel  string `json:"g_label"`
	FBranch string `json:"f_branch"`
	GBranch string `json:"g_branch"`
}

// OpenSquare describes an unfilled 2-cube corner \square(\alpha, \beta).
type OpenSquare struct {
	AlphaID     string `json:"alpha_id"`
	BetaID      string `json:"beta_id"`
	OriginObj   string `json:"origin_obj"`
	TargetA     string `json:"target_a"`
	TargetB     string `json:"target_b"`
	AlphaLabel  string `json:"alpha_label"`
	BetaLabel   string `json:"beta_label"`
	AlphaBranch string `json:"alpha_branch"`
	BetaBranch  string `json:"beta_branch"`
}

// OpenGlobe describes an unfilled globular parallel pair (f, g: A => B).
type OpenGlobe struct {
	FID       string `json:"f_id"`
	GID       string `json:"g_id"`
	SourceObj string `json:"source_obj"`
	TargetObj string `json:"target_obj"`
	FLabel    string `json:"f_label"`
	GLabel    string `json:"g_label"`
	FBranch   string `json:"f_branch"`
	GBranch   string `json:"g_branch"`
}

// HyperShapesSummary collects all 0/1/2-cells, sheaf covers, and unfilled shapes.
type HyperShapesSummary struct {
	Cells0          []Cell0         `json:"cells_0"`
	Cells1          []Cell1         `json:"cells_1"`
	Cells2          []Cell2         `json:"cells_2"`
	SheafCovers     []SheafCoverRow `json:"sheaf_covers"`
	OpenHorns       []OpenHorn      `json:"open_horns"`
	OpenSquares     []OpenSquare    `json:"open_squares"`
	OpenGlobes      []OpenGlobe     `json:"open_globes"`
	OpenSheafCovers []string        `json:"open_sheaf_covers"`
}

type branchGeoMeta struct {
	BranchID  string
	ShapeKind string
	RefA      string
	RefB      string
	CoverID   string
	PatchID   string
}

func normalizeCell0ID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimPrefix(s, "c0_")
	s = strings.Trim(nonSlugRe.ReplaceAllString(s, "_"), "_")
	if s == "" {
		return ""
	}
	if len(s) > 40 {
		s = strings.Trim(s[:40], "_")
	}
	return "c0_" + s
}

func (c *Collider) ensureCell0Locked(rawName, spec, branchID, now string) (string, error) {
	cid := normalizeCell0ID(rawName)
	if cid == "" {
		return "", nil
	}
	lbl := strings.TrimSpace(rawName)
	_, err := c.DB.Exec(
		`INSERT OR IGNORE INTO cells_0(id, label, invariant_spec, created_by_branch, created_at)
		 VALUES (?, ?, ?, ?, ?)`,
		cid, lbl, strings.TrimSpace(spec), branchID, now,
	)
	return cid, err
}

func (c *Collider) getCell1Locked(id string) (Cell1, error) {
	var cell Cell1
	var depJ, parJ string
	err := c.DB.QueryRow(
		`SELECT id, branch_id, source_obj, target_obj, label, precondition, postcondition,
		        depends_on_json, parent_cells_json, turn_id, turn_sha256, verify_summary, status, refuted_reason, created_at
		 FROM cells_1 WHERE id = ?`, id,
	).Scan(
		&cell.ID, &cell.BranchID, &cell.SourceObj, &cell.TargetObj, &cell.Label,
		&cell.Precondition, &cell.Postcondition, &depJ, &parJ, &cell.TurnID, &cell.TurnSHA256,
		&cell.VerifySummary, &cell.Status, &cell.RefutedReason, &cell.CreatedAt,
	)
	if err != nil {
		return cell, err
	}
	_ = json.Unmarshal([]byte(depJ), &cell.DependsOnKeys)
	_ = json.Unmarshal([]byte(parJ), &cell.ParentCells)
	return cell, nil
}

func (c *Collider) getBranchGeometryLocked(branchID string) (branchGeoMeta, bool) {
	var gm branchGeoMeta
	err := c.DB.QueryRow(
		`SELECT branch_id, shape_kind, ref_a, ref_b, cover_id, patch_id
		 FROM branch_geometry WHERE branch_id = ?`, branchID,
	).Scan(&gm.BranchID, &gm.ShapeKind, &gm.RefA, &gm.RefB, &gm.CoverID, &gm.PatchID)
	if err != nil {
		return branchGeoMeta{}, false
	}
	return gm, true
}

func (c *Collider) insertCell1Locked(
	branchID, srcRaw, dstRaw, label, pre, post string,
	deps, parentCells []string,
	turn vault.Turn,
	verifySummary string,
	budget int,
	now string,
) (Cell1, []string, []ColliderCollision, error) {
	srcID, err := c.ensureCell0Locked(srcRaw, pre, branchID, now)
	if err != nil || srcID == "" {
		return Cell1{}, nil, nil, err
	}
	dstID, err := c.ensureCell0Locked(dstRaw, post, branchID, now)
	if err != nil || dstID == "" {
		return Cell1{}, nil, nil, err
	}
	c1ID, err := c.nextIDLocked("cells_1", "c1_")
	if err != nil {
		return Cell1{}, nil, nil, err
	}
	if strings.TrimSpace(label) == "" {
		label = fmt.Sprintf("%s -> %s", srcID, dstID)
	}
	depJ, _ := json.Marshal(uniq(deps))
	if len(deps) == 0 {
		depJ = []byte("[]")
	}
	parJ, _ := json.Marshal(parentCells)
	if len(parentCells) == 0 {
		parJ = []byte("[]")
	}
	cell := Cell1{
		ID:            c1ID,
		BranchID:      branchID,
		SourceObj:     srcID,
		TargetObj:     dstID,
		Label:         strings.TrimSpace(label),
		Precondition:  strings.TrimSpace(pre),
		Postcondition: strings.TrimSpace(post),
		DependsOnKeys: uniq(deps),
		ParentCells:   parentCells,
		TurnID:        turn.ID,
		TurnSHA256:    turn.BodySHA,
		VerifySummary: oneLine(verifySummary, 260),
		Status:        "verified",
		CreatedAt:     now,
	}
	_, err = c.DB.Exec(
		`INSERT INTO cells_1(
		   id, branch_id, source_obj, target_obj, label, precondition, postcondition,
		   depends_on_json, parent_cells_json, turn_id, turn_sha256, verify_summary, status, created_at
		 ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'verified', ?)`,
		cell.ID, cell.BranchID, cell.SourceObj, cell.TargetObj, cell.Label,
		cell.Precondition, cell.Postcondition, string(depJ), string(parJ),
		cell.TurnID, cell.TurnSHA256, cell.VerifySummary, cell.CreatedAt,
	)
	if err != nil {
		return cell, nil, nil, err
	}

	// 1. Wake any parked morphism NEED (source_obj -> target_obj) solved by this 1-cell!
	var spawned []string
	cols, wSpawned, werr := c.wakeMorphismNeedsLocked(cell, turn, verifySummary, budget, now)
	if werr != nil {
		return cell, nil, nil, werr
	}
	spawned = append(spawned, wSpawned...)

	// 2. Scan geometric agenda (open horns, open commutation squares, open globes) if enabled!
	if !c.DisableHyperAgenda {
		gSpawned, gerr := c.scanAndSpawnGeometricAgendaLocked(budget, now)
		if gerr != nil {
			return cell, nil, nil, gerr
		}
		spawned = append(spawned, gSpawned...)
	}
	return cell, spawned, cols, nil
}

func (c *Collider) insertCell2Locked(
	shape, branchID, leftID, rightID, compID, coherence, witness string,
	deps []string,
	turn vault.Turn,
	verifySummary, now string,
) (Cell2, error) {
	c2ID, err := c.nextIDLocked("cells_2", "c2_")
	if err != nil {
		return Cell2{}, err
	}
	depJ, _ := json.Marshal(uniq(deps))
	if len(deps) == 0 {
		depJ = []byte("[]")
	}
	c2 := Cell2{
		ID:               c2ID,
		Shape:            shape,
		BranchID:         branchID,
		LeftCellID:       leftID,
		RightCellID:      rightID,
		CompositeCellID:  compID,
		Coherence:        coherence,
		WitnessStatement: strings.TrimSpace(witness),
		DependsOnKeys:    uniq(deps),
		TurnID:           turn.ID,
		TurnSHA256:       turn.BodySHA,
		VerifySummary:    oneLine(verifySummary, 260),
		Status:           "verified",
		CreatedAt:        now,
	}
	_, err = c.DB.Exec(
		`INSERT INTO cells_2(
		   id, shape, branch_id, left_cell_id, right_cell_id, composite_cell_id, coherence,
		   witness_statement, depends_on_json, turn_id, turn_sha256, verify_summary, status, created_at
		 ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'verified', ?)`,
		c2.ID, c2.Shape, c2.BranchID, c2.LeftCellID, c2.RightCellID, c2.CompositeCellID,
		c2.Coherence, c2.WitnessStatement, string(depJ), c2.TurnID, c2.TurnSHA256,
		c2.VerifySummary, c2.CreatedAt,
	)
	return c2, err
}

func (c *Collider) recordMorphNeedLocked(branchID, synID, srcRaw, dstRaw, now string) error {
	srcID, err := c.ensureCell0Locked(srcRaw, "", branchID, now)
	if err != nil || srcID == "" {
		return err
	}
	dstID, err := c.ensureCell0Locked(dstRaw, "", branchID, now)
	if err != nil || dstID == "" {
		return err
	}
	mid, err := c.nextIDLocked("morph_needs", "mn")
	if err != nil {
		return err
	}
	_, err = c.DB.Exec(
		`INSERT INTO morph_needs(id, branch_id, synapse_id, source_obj, target_obj, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		mid, branchID, synID, srcID, dstID, now,
	)
	return err
}

func (c *Collider) wakeMorphismNeedsLocked(
	cell Cell1,
	donorTurn vault.Turn,
	gateOut string,
	budget int,
	now string,
) ([]ColliderCollision, []string, error) {
	rows, err := c.DB.Query(
		`SELECT mn.id, mn.branch_id, mn.synapse_id
		 FROM morph_needs mn
		 JOIN branches b ON b.id = mn.branch_id
		 WHERE mn.source_obj = ? AND mn.target_obj = ? AND mn.resolved_by_cell_id = ''
		   AND b.status IN ('parked_obstruction', 'active')`,
		cell.SourceObj, cell.TargetObj,
	)
	if err != nil {
		return nil, nil, err
	}
	type mCand struct{ id, branchID, synID string }
	var matches []mCand
	for rows.Next() {
		var mc mCand
		if err := rows.Scan(&mc.id, &mc.branchID, &mc.synID); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if mc.branchID != cell.BranchID {
			matches = append(matches, mc)
		}
	}
	rows.Close()

	var cols []ColliderCollision
	var spawned []string
	engCfg := c.branchEngineConfig(budget)

	for _, mc := range matches {
		needB, berr := c.getBranchLocked(mc.branchID)
		if berr != nil {
			continue
		}
		donorB, derr := c.getBranchLocked(cell.BranchID)
		if derr != nil {
			continue
		}
		spliceID, err := c.nextIDLocked("branches", "b")
		if err != nil {
			return nil, nil, err
		}
		spliceWS := fmt.Sprintf("%s__%s", c.Name, spliceID)
		if _, err := ForkWorkspace(engCfg, needB.Workspace, spliceWS, ForkOptions{
			AsOfSeq: 0,
			Title:   fmt.Sprintf("Morphism Splice [%s: %s->%s]", cell.ID, cell.SourceObj, cell.TargetObj),
		}); err != nil {
			return nil, nil, err
		}
		se, err := Open(engCfg, spliceWS)
		if err != nil {
			return nil, nil, err
		}
		body := fmt.Sprintf(
			"### Higher-Categorical Morphism Wakeup (`%s`: `%s` -> `%s`)\n"+
				"Synthesized 1-Cell `%s` (%s) from branch `%s` (turn `%s`, sha256=`%s`):\n"+
				"- Precondition: %s\n"+
				"- Postcondition: %s\n"+
				"- Constituent cells: %v\n"+
				"- Verified Reality Gate receipt:\n```\n%s\n```\n\n"+
				"Apply this certified morphism to conclude objective: %s",
			cell.ID, cell.SourceObj, cell.TargetObj,
			cell.ID, cell.Label, cell.BranchID, donorTurn.ID, donorTurn.BodySHA,
			cell.Precondition, cell.Postcondition, cell.ParentCells,
			oneLine(gateOut, 320), needB.Goal,
		)
		stTurn, err := se.V.AppendTurn(vault.RoleUser, "collider-morphism-splice", "", "", body)
		if err != nil {
			se.Close()
			return nil, nil, err
		}
		_ = se.Reindex()

		mergedDeps := uniq(append(append([]string{}, needB.DependsOnKeys...), cell.DependsOnKeys...))
		mergedDeps = uniq(append(mergedDeps, donorB.DependsOnKeys...))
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
			if r, rerr := se.CreateReceipt("Morphism splice watch "+spliceID, stTurn.ID, stTurn.Body, 0, []store.ReceiptEvidence{ev}, preds, "", ""); rerr == nil {
				rcptID = r.ID
			}
		}
		se.Close()

		sb := ColliderBranch{
			ID:            spliceID,
			Workspace:     spliceWS,
			ParentID:      needB.ID,
			SpliceFromID:  cell.BranchID,
			Depth:         needB.Depth + 1,
			Kind:          BranchKindSplice,
			Status:        BranchStatusActive,
			Title:         fmt.Sprintf("Splice [%s: %s->%s]: %s", cell.ID, cell.SourceObj, cell.TargetObj, oneLine(needB.Goal, 34)),
			Goal:          needB.Goal,
			DependsOnKeys: mergedDeps,
			ReceiptID:     rcptID,
			Priority:      2.3,
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		if err := c.insertBranchLocked(sb); err != nil {
			return nil, nil, err
		}
		_, _ = c.DB.Exec(`UPDATE morph_needs SET resolved_by_cell_id = ? WHERE id = ?`, cell.ID, mc.id)
		_, _ = c.DB.Exec(`UPDATE synapses SET resolved_by = ? WHERE id = ?`, cell.ID, mc.synID)

		colID, err := c.nextIDLocked("collisions", "col")
		if err != nil {
			return nil, nil, err
		}
		bridges := []string{"1cell:" + cell.ID, cell.SourceObj + "->" + cell.TargetObj}
		bJSON, _ := json.Marshal(bridges)
		col := ColliderCollision{
			ID:             colID,
			NeedSynapseID:  mc.synID,
			NeedBranchID:   needB.ID,
			YieldSynapseID: cell.ID,
			YieldBranchID:  cell.BranchID,
			SpliceBranchID: spliceID,
			Score:          1.0,
			BridgeTerms:    bridges,
			CreatedAt:      now,
		}
		_, _ = c.DB.Exec(
			`INSERT INTO collisions(id, need_synapse_id, need_branch_id, yield_synapse_id, yield_branch_id, splice_branch_id, score, bridge_terms_json, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			col.ID, col.NeedSynapseID, col.NeedBranchID, col.YieldSynapseID, col.YieldBranchID,
			col.SpliceBranchID, col.Score, string(bJSON), col.CreatedAt,
		)
		cols = append(cols, col)
		spawned = append(spawned, spliceID)
	}
	return cols, spawned, nil
}

// decomposeSheafCoverLocked forks k parallel `sheaf_patch` branches for {U_1, ..., U_k}.
func (c *Collider) decomposeSheafCoverLocked(
	parent ColliderBranch,
	asOfSeq int,
	prop ColliderProposal,
	budget int,
	now string,
) ([]string, error) {
	if len(prop.Patches) < 2 {
		return nil, errors.New("collider decompose_cover: at least 2 patches required")
	}
	covID, err := c.nextIDLocked("sheaf_covers", "cov")
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(prop.CoverTitle)
	if title == "" {
		title = "Sheaf Cover: " + oneLine(parent.Title, 44)
	}
	overlap := strings.TrimSpace(prop.OverlapSpec)
	if overlap == "" {
		overlap = "Pairwise patch boundary intersection U_i \\cap U_j"
	}
	srcID, _ := c.ensureCell0Locked(prop.SourceObject, "", parent.ID, now)
	dstID, _ := c.ensureCell0Locked(prop.TargetObject, "", parent.ID, now)
	depJ, _ := json.Marshal(parent.DependsOnKeys)
	if len(parent.DependsOnKeys) == 0 {
		depJ = []byte("[]")
	}

	_, err = c.DB.Exec(
		`INSERT INTO sheaf_covers(id, parent_branch_id, global_title, source_obj, target_obj, overlap_spec, status, depends_on_json, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, 'open', ?, ?, ?)`,
		covID, parent.ID, title, srcID, dstID, overlap, string(depJ), now, now,
	)
	if err != nil {
		return nil, err
	}

	engCfg := c.branchEngineConfig(budget)
	var spawned []string
	for idx, ps := range prop.Patches {
		patID, err := c.nextIDLocked("sheaf_patches", "pat")
		if err != nil {
			return nil, err
		}
		bid, err := c.nextIDLocked("branches", "b")
		if err != nil {
			return nil, err
		}
		ws := fmt.Sprintf("%s__%s", c.Name, bid)
		pTitle := fmt.Sprintf("Patch %s (%s): %s", patID, covID, strings.TrimSpace(ps.Label))
		if _, err := ForkWorkspace(engCfg, parent.Workspace, ws, ForkOptions{
			AsOfSeq: asOfSeq,
			Title:   pTitle,
		}); err != nil {
			return nil, err
		}
		pe, err := Open(engCfg, ws)
		if err != nil {
			return nil, err
		}
		pt, err := pe.V.AppendTurn(
			vault.RoleUser, "collider-sheaf-patch", "", "",
			fmt.Sprintf("### Sheaf Local Patch %d/%d (`%s` in `%s`)\nRegime: %s\nOverlap obligation: %s\nLocal Objective: %s",
				idx+1, len(prop.Patches), patID, covID, ps.Label, overlap, ps.Goal),
		)
		if err != nil {
			pe.Close()
			return nil, err
		}
		_ = pe.Reindex()
		var rcptID string
		if len(parent.DependsOnKeys) > 0 {
			var preds []store.ReceiptPredicate
			for _, dk := range parent.DependsOnKeys {
				preds = append(preds, store.ReceiptPredicate{Kind: receiptKeyValue, Key: dk, Value: "true"})
			}
			ev := store.ReceiptEvidence{
				Turn: pt.ID, BodySHA: pt.BodySHA, Start: 0, End: minInt(len(pt.Body), 72),
				Seg: vault.AtomSeg, Quote: pt.Body[:minInt(len(pt.Body), 72)],
			}
			if r, rerr := pe.CreateReceipt("Sheaf patch watch "+bid, pt.ID, pt.Body, 0, []store.ReceiptEvidence{ev}, preds, "", ""); rerr == nil {
				rcptID = r.ID
			}
		}
		pe.Close()

		pb := ColliderBranch{
			ID:            bid,
			Workspace:     ws,
			ParentID:      parent.ID,
			ForkAsOfSeq:   asOfSeq,
			Depth:         parent.Depth + 1,
			Kind:          BranchKindSheafPatch,
			Status:        BranchStatusActive,
			Title:         pTitle,
			Goal:          ps.Goal,
			DependsOnKeys: append([]string{}, parent.DependsOnKeys...),
			ReceiptID:     rcptID,
			Priority:      parent.Priority + 0.15,
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		if err := c.insertBranchLocked(pb); err != nil {
			return nil, err
		}
		_, err = c.DB.Exec(
			`INSERT INTO sheaf_patches(id, cover_id, patch_index, regime_label, regime_goal, branch_id, status, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, 'pending', ?, ?)`,
			patID, covID, idx, strings.TrimSpace(ps.Label), strings.TrimSpace(ps.Goal), bid, now, now,
		)
		if err != nil {
			return nil, err
		}
		_, _ = c.DB.Exec(
			`INSERT INTO branch_geometry(branch_id, shape_kind, cover_id, patch_id) VALUES (?, ?, ?, ?)`,
			bid, BranchKindSheafPatch, covID, patID,
		)
		spawned = append(spawned, bid)
	}
	return spawned, nil
}

// scanAndSpawnGeometricAgendaLocked queries the four geometric SQL views
// (`open_sheaf_covers_v`, `open_horns_v`, `open_squares_v`, `open_globes_v`) and
// spawns high-priority 2-cell completion branches automatically ($0 overhead).
func (c *Collider) scanAndSpawnGeometricAgendaLocked(budget int, now string) ([]string, error) {
	var spawned []string

	// 1. Sheaf Covers ready for Cech overlap gluing (`open_sheaf_covers_v`)
	sRows, err := c.DB.Query(`SELECT cover_id, parent_branch_id, global_title, overlap_spec FROM open_sheaf_covers_v`)
	if err != nil {
		return nil, err
	}
	type readyCov struct{ id, parentID, title, overlap string }
	var rCovs []readyCov
	for sRows.Next() {
		var rc readyCov
		if err := sRows.Scan(&rc.id, &rc.parentID, &rc.title, &rc.overlap); err == nil {
			rCovs = append(rCovs, rc)
		}
	}
	sRows.Close()

	for _, rc := range rCovs {
		bid, err := c.spawnSheafGluingBranchLocked(rc.id, rc.parentID, rc.title, rc.overlap, budget, now)
		if err != nil {
			return nil, err
		}
		spawned = append(spawned, bid)
	}

	// 2. Simplicial Inner 2-Horns \Lambda^2_1 (`open_horns_v`)
	hRows, err := c.DB.Query(`SELECT f_id, g_id, a_obj, c_obj FROM open_horns_v`)
	if err != nil {
		return nil, err
	}
	type hornCand struct{ fID, gID, aObj, cObj string }
	var rawHorns []hornCand
	for hRows.Next() {
		var hc hornCand
		if err := hRows.Scan(&hc.fID, &hc.gID, &hc.aObj, &hc.cObj); err == nil {
			rawHorns = append(rawHorns, hc)
		}
	}
	hRows.Close()

	var horns []hornCand
	seenCompositeEndpoints := map[string]bool{}
	for _, hc := range rawHorns {
		// Deduplicate associative parenthesizations (e.g. k o (g o f) vs (k o g) o f)
		// within the same batch so multi-hop chains grow O(k^2) rather than Catalan O(4^k).
		fCell, ferr := c.getCell1Locked(hc.fID)
		gCell, gerr := c.getCell1Locked(hc.gID)
		if ferr == nil && gerr == nil && (len(fCell.ParentCells) > 0 || len(gCell.ParentCells) > 0) {
			epKey := hc.aObj + "->" + hc.cObj
			if seenCompositeEndpoints[epKey] {
				continue
			}
			seenCompositeEndpoints[epKey] = true
		}
		horns = append(horns, hc)
	}

	for _, hc := range horns {
		bid, err := c.spawnTwoCellCompletionBranchLocked(BranchKindHornFiller, "horn:"+hc.fID+":"+hc.gID, hc.fID, hc.gID, 2.15, budget, now)
		if err != nil {
			return nil, err
		}
		spawned = append(spawned, bid)
	}

	// 3. Cubical Commutation Corners \square (`open_squares_v`)
	qRows, err := c.DB.Query(`SELECT alpha_id, beta_id FROM open_squares_v`)
	if err != nil {
		return nil, err
	}
	var squares [][2]string
	for qRows.Next() {
		var aID, bID string
		if err := qRows.Scan(&aID, &bID); err == nil {
			squares = append(squares, [2]string{aID, bID})
		}
	}
	qRows.Close()

	for _, pair := range squares {
		bid, err := c.spawnTwoCellCompletionBranchLocked(BranchKindCubeSquare, "square:"+pair[0]+":"+pair[1], pair[0], pair[1], 1.95, budget, now)
		if err != nil {
			return nil, err
		}
		spawned = append(spawned, bid)
	}

	// 4. Globular Parallel 1-Cells \mathbb{G}_2 (`open_globes_v`)
	gRows, err := c.DB.Query(`SELECT f_id, g_id FROM open_globes_v`)
	if err != nil {
		return nil, err
	}
	var globes [][2]string
	for gRows.Next() {
		var fID, gID string
		if err := gRows.Scan(&fID, &gID); err == nil {
			globes = append(globes, [2]string{fID, gID})
		}
	}
	gRows.Close()

	for _, pair := range globes {
		bid, err := c.spawnTwoCellCompletionBranchLocked(BranchKindGlobeBridge, "globe:"+pair[0]+":"+pair[1], pair[0], pair[1], 1.85, budget, now)
		if err != nil {
			return nil, err
		}
		spawned = append(spawned, bid)
	}

	return spawned, nil
}

func (c *Collider) spawnSheafGluingBranchLocked(coverID, parentBranchID, title, overlap string, budget int, now string) (string, error) {
	parentB, err := c.getBranchLocked(parentBranchID)
	if err != nil {
		return "", err
	}
	pRows, err := c.DB.Query(
		`SELECT id, regime_label, branch_id, section_summary, turn_id, turn_sha256
		 FROM sheaf_patches WHERE cover_id = ? ORDER BY patch_index ASC`, coverID,
	)
	if err != nil {
		return "", err
	}
	var patchDesc strings.Builder
	var mergedDeps []string
	mergedDeps = append(mergedDeps, parentB.DependsOnKeys...)
	type patchSnap struct{ pid, rlbl, pbid, ssum, tid, tsha string }
	var pSnaps []patchSnap
	for pRows.Next() {
		var ps patchSnap
		if err := pRows.Scan(&ps.pid, &ps.rlbl, &ps.pbid, &ps.ssum, &ps.tid, &ps.tsha); err == nil {
			pSnaps = append(pSnaps, ps)
		}
	}
	pRows.Close()
	for _, ps := range pSnaps {
		fmt.Fprintf(&patchDesc, "- Patch `%s` (branch `%s`, turn `%s`, sha256=`%s`) [%s]:\n  %s\n",
			ps.pid, ps.pbid, ps.tid, ps.tsha, ps.rlbl, ps.ssum)
		if pb, berr := c.getBranchLocked(ps.pbid); berr == nil {
			mergedDeps = append(mergedDeps, pb.DependsOnKeys...)
		}
	}
	mergedDeps = uniq(mergedDeps)

	bid, err := c.nextIDLocked("branches", "b")
	if err != nil {
		return "", err
	}
	ws := fmt.Sprintf("%s__%s", c.Name, bid)
	engCfg := c.branchEngineConfig(budget)
	if _, err := ForkWorkspace(engCfg, parentB.Workspace, ws, ForkOptions{
		AsOfSeq: 0,
		Title:   fmt.Sprintf("Sheaf Gluing (%s): %s", coverID, oneLine(title, 42)),
	}); err != nil {
		return "", err
	}

	ge, err := Open(engCfg, ws)
	if err != nil {
		return "", err
	}
	body := fmt.Sprintf(
		"### Sheaf Local-to-Global Cech Overlap Gluing (`%s`)\n"+
			"Global Cover: %s\n"+
			"Required Overlap Restriction Domain (`U_i \\cap U_j`): %s\n\n"+
			"Verified Local Patch Sections:\n%s\n"+
			"Task: Verify via `python3 -I -B` whether local sections agree on every overlap `s_i|_{U_i \\cap U_j} == s_j|_{U_i \\cap U_j}`.\n"+
			"- Print `SHEAF_GLUED_GLOBAL:` (exit 0) if all overlap restrictions match.\n"+
			"- Print `CECH_OVERLAP_OBSTRUCTION:` (exit 0) if you prove a genuine overlap discrepancy `s_i != s_j` on `U_i \\cap U_j`.",
		coverID, title, overlap, patchDesc.String(),
	)
	gt, err := ge.V.AppendTurn(vault.RoleUser, "collider-sheaf-glue", "", "", body)
	if err != nil {
		ge.Close()
		return "", err
	}
	_ = ge.Reindex()
	var rcptID string
	if len(mergedDeps) > 0 {
		var preds []store.ReceiptPredicate
		for _, dk := range mergedDeps {
			preds = append(preds, store.ReceiptPredicate{Kind: receiptKeyValue, Key: dk, Value: "true"})
		}
		ev := store.ReceiptEvidence{
			Turn: gt.ID, BodySHA: gt.BodySHA, Start: 0, End: minInt(len(gt.Body), 72),
			Seg: vault.AtomSeg, Quote: gt.Body[:minInt(len(gt.Body), 72)],
		}
		if r, rerr := ge.CreateReceipt("Sheaf gluing watch "+bid, gt.ID, gt.Body, 0, []store.ReceiptEvidence{ev}, preds, "", ""); rerr == nil {
			rcptID = r.ID
		}
	}
	ge.Close()

	gb := ColliderBranch{
		ID:            bid,
		Workspace:     ws,
		ParentID:      parentB.ID,
		Depth:         parentB.Depth + 1,
		Kind:          BranchKindSheafGluing,
		Status:        BranchStatusActive,
		Title:         fmt.Sprintf("Sheaf Gluing (%s): %s", coverID, oneLine(title, 40)),
		Goal:          fmt.Sprintf("Verify Cech overlap agreement on (%s) for sheaf cover %s.", overlap, coverID),
		DependsOnKeys: mergedDeps,
		ReceiptID:     rcptID,
		Priority:      2.25,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := c.insertBranchLocked(gb); err != nil {
		return "", err
	}
	_, _ = c.DB.Exec(`UPDATE sheaf_covers SET gluing_branch_id = ?, status = 'gluing', updated_at = ? WHERE id = ?`, bid, now, coverID)
	_, _ = c.DB.Exec(`INSERT INTO branch_geometry(branch_id, shape_kind, cover_id) VALUES (?, ?, ?)`, bid, BranchKindSheafGluing, coverID)
	_, _ = c.DB.Exec(`INSERT INTO agenda_dispatches(dispatch_key, shape_kind, spawned_branch_id, created_at) VALUES (?, ?, ?, ?)`,
		"sheaf:"+coverID, BranchKindSheafGluing, bid, now)
	return bid, nil
}

func (c *Collider) spawnTwoCellCompletionBranchLocked(
	shapeKind, dispatchKey, leftCellID, rightCellID string,
	prio float64,
	budget int,
	now string,
) (string, error) {
	leftC, err := c.getCell1Locked(leftCellID)
	if err != nil {
		return "", err
	}
	rightC, err := c.getCell1Locked(rightCellID)
	if err != nil {
		return "", err
	}
	leftB, err := c.getBranchLocked(leftC.BranchID)
	if err != nil {
		return "", err
	}

	bid, err := c.nextIDLocked("branches", "b")
	if err != nil {
		return "", err
	}
	ws := fmt.Sprintf("%s__%s", c.Name, bid)
	engCfg := c.branchEngineConfig(budget)

	var title, goal, taskPrompt string
	switch shapeKind {
	case BranchKindHornFiller:
		title = fmt.Sprintf("2-Horn Filler [%s o %s]: %s -> %s -> %s", rightC.ID, leftC.ID, leftC.SourceObj, leftC.TargetObj, rightC.TargetObj)
		goal = fmt.Sprintf("Fill inner simplicial 2-horn (%s: %s->%s) followed by (%s: %s->%s); test boundary compatibility at %s.",
			leftC.ID, leftC.SourceObj, leftC.TargetObj, rightC.ID, rightC.SourceObj, rightC.TargetObj, leftC.TargetObj)
		taskPrompt = "Print `COHERENT_2_SIMPLEX:` (exit 0) if f's postcondition satisfies g's precondition and g o f holds on end-to-end inputs, or print `BOUNDARY_OBSTRUCTION:` (exit 0) if you construct an explicit witness at the intermediate boundary where f's output violates g's guard."
	case BranchKindCubeSquare:
		title = fmt.Sprintf("2-Cube Square [%s x %s] from %s", leftC.ID, rightC.ID, leftC.SourceObj)
		goal = fmt.Sprintf("Test cubical commutation of sibling morphisms (%s: %s->%s) and (%s: %s->%s) from shared origin %s.",
			leftC.ID, leftC.SourceObj, leftC.TargetObj, rightC.ID, rightC.SourceObj, rightC.TargetObj, leftC.SourceObj)
		taskPrompt = "Print `COMMUTATIVE_SQUARE:` (exit 0) if applying alpha then beta agrees with beta then alpha under both invariants, or print `NON_COMMUTATIVE_DEFECT:` (exit 0) if you demonstrate an explicit input where [alpha, beta] != 0."
	default: // BranchKindGlobeBridge
		title = fmt.Sprintf("Globular 2-Cell [%s <=> %s]: %s => %s", leftC.ID, rightC.ID, leftC.SourceObj, leftC.TargetObj)
		goal = fmt.Sprintf("Test globular 2-cell equivalence/translation eta: %s => %s between parallel morphisms %s -> %s.",
			leftC.ID, rightC.ID, leftC.SourceObj, leftC.TargetObj)
		taskPrompt = "Print `GLOBULAR_2_CELL_VERIFIED:` (exit 0) if you verify an executable translation/equivalence between parallel constructions f and g."
	}

	if _, err := ForkWorkspace(engCfg, leftB.Workspace, ws, ForkOptions{
		AsOfSeq: 0,
		Title:   title,
	}); err != nil {
		return "", err
	}
	ce, err := Open(engCfg, ws)
	if err != nil {
		return "", err
	}
	body := fmt.Sprintf(
		"### Autonomous Higher-Categorical Agenda (`%s`)\n"+
			"Left 1-Cell `%s` (`%s` -> `%s`, label=%q, branch=`%s`, turn=`%s`, sha256=`%s`):\n"+
			"- Pre: %s | Post: %s\n- Verified summary: %s\n\n"+
			"Right 1-Cell `%s` (`%s` -> `%s`, label=%q, branch=`%s`, turn=`%s`, sha256=`%s`):\n"+
			"- Pre: %s | Post: %s\n- Verified summary: %s\n\n"+
			"Objective: %s\n%s",
		shapeKind,
		leftC.ID, leftC.SourceObj, leftC.TargetObj, leftC.Label, leftC.BranchID, leftC.TurnID, leftC.TurnSHA256,
		leftC.Precondition, leftC.Postcondition, leftC.VerifySummary,
		rightC.ID, rightC.SourceObj, rightC.TargetObj, rightC.Label, rightC.BranchID, rightC.TurnID, rightC.TurnSHA256,
		rightC.Precondition, rightC.Postcondition, rightC.VerifySummary,
		goal, taskPrompt,
	)
	ct, err := ce.V.AppendTurn(vault.RoleUser, "collider-hyper-agenda", "", "", body)
	if err != nil {
		ce.Close()
		return "", err
	}
	_ = ce.Reindex()

	mergedDeps := uniq(append(append([]string{}, leftC.DependsOnKeys...), rightC.DependsOnKeys...))
	var rcptID string
	if len(mergedDeps) > 0 {
		var preds []store.ReceiptPredicate
		for _, dk := range mergedDeps {
			preds = append(preds, store.ReceiptPredicate{Kind: receiptKeyValue, Key: dk, Value: "true"})
		}
		ev := store.ReceiptEvidence{
			Turn: ct.ID, BodySHA: ct.BodySHA, Start: 0, End: minInt(len(ct.Body), 72),
			Seg: vault.AtomSeg, Quote: ct.Body[:minInt(len(ct.Body), 72)],
		}
		if r, rerr := ce.CreateReceipt("2-cell dependency watch "+bid, ct.ID, ct.Body, 0, []store.ReceiptEvidence{ev}, preds, "", ""); rerr == nil {
			rcptID = r.ID
		}
	}
	ce.Close()

	cb := ColliderBranch{
		ID:            bid,
		Workspace:     ws,
		ParentID:      leftC.BranchID,
		SpliceFromID:  rightC.BranchID,
		Depth:         leftB.Depth + 1,
		Kind:          shapeKind,
		Status:        BranchStatusActive,
		Title:         title,
		Goal:          goal,
		DependsOnKeys: mergedDeps,
		ReceiptID:     rcptID,
		Priority:      prio,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := c.insertBranchLocked(cb); err != nil {
		return "", err
	}
	_, _ = c.DB.Exec(
		`INSERT INTO branch_geometry(branch_id, shape_kind, ref_a, ref_b) VALUES (?, ?, ?, ?)`,
		bid, shapeKind, leftC.ID, rightC.ID,
	)
	_, _ = c.DB.Exec(
		`INSERT INTO agenda_dispatches(dispatch_key, shape_kind, spawned_branch_id, created_at) VALUES (?, ?, ?, ?)`,
		dispatchKey, shapeKind, bid, now,
	)
	if shapeKind == BranchKindHornFiller && (len(leftC.ParentCells) > 0 || len(rightC.ParentCells) > 0) {
		epDispatchKey := "horn_ep:" + leftC.SourceObj + "->" + rightC.TargetObj
		_, _ = c.DB.Exec(
			`INSERT OR IGNORE INTO agenda_dispatches(dispatch_key, shape_kind, spawned_branch_id, created_at) VALUES (?, ?, ?, ?)`,
			epDispatchKey, shapeKind, bid, now,
		)
	}
	return bid, nil
}

// handleHigherGeometryVerificationLocked processes Reality-Gate-verified outcomes
// on geometric branches (`horn_filler`, `cube_square`, `globe_bridge`,
// `sheaf_patch`, `sheaf_gluing`) as well as typed 1-cell emissions on standard
// branches.
func (c *Collider) handleHigherGeometryVerificationLocked(
	b *ColliderBranch,
	prop ColliderProposal,
	turn vault.Turn,
	gateOut string,
	budget int,
	now string,
) (handled bool, spawned []string, cols []ColliderCollision, err error) {
	gm, hasGeo := c.getBranchGeometryLocked(b.ID)

	if hasGeo {
		switch gm.ShapeKind {
		case BranchKindHornFiller:
			leftC, err1 := c.getCell1Locked(gm.RefA)
			rightC, err2 := c.getCell1Locked(gm.RefB)
			if err1 != nil || err2 != nil {
				return false, nil, nil, fmt.Errorf("horn cells lookup: %v / %v", err1, err2)
			}
			if strings.Contains(gateOut, "BOUNDARY_OBSTRUCTION") {
				_, err = c.insertCell2Locked(
					ShapeSimplex2, b.ID, leftC.ID, rightC.ID, "",
					CoherenceBoundaryGap, oneLine(gateOut, 240), b.DependsOnKeys, turn, gateOut, now,
				)
				if err != nil {
					return true, nil, nil, err
				}
				// Emit sharp adapter NEED at intermediate object B!
				needStmt := fmt.Sprintf("Boundary adapter needed at %s between %s (post: %s) and %s (pre: %s)",
					leftC.TargetObj, leftC.ID, leftC.Postcondition, rightC.ID, rightC.Precondition)
				_, _ = c.insertSynapseLocked(b.ID, "need", turn, needStmt, leftC.TargetObj+" boundary_adapter", gateOut, true, now)
				b.Status = BranchStatusVerified
				b.VerifiedSummary = oneLine(gateOut, 280)
				return true, nil, nil, nil
			}
			if strings.Contains(gateOut, "COHERENT_2_SIMPLEX") || strings.Contains(gateOut, "VERIFIED") {
				compLabel := fmt.Sprintf("(%s o %s)", rightC.Label, leftC.Label)
				compCell, cSpawn, cCols, cerr := c.insertCell1Locked(
					b.ID, leftC.SourceObj, rightC.TargetObj, compLabel,
					leftC.Precondition, rightC.Postcondition,
					b.DependsOnKeys, []string{leftC.ID, rightC.ID},
					turn, gateOut, budget, now,
				)
				if cerr != nil {
					return true, nil, nil, cerr
				}
				_, err = c.insertCell2Locked(
					ShapeSimplex2, b.ID, leftC.ID, rightC.ID, compCell.ID,
					CoherenceSimplexOK, oneLine(gateOut, 240), b.DependsOnKeys, turn, gateOut, now,
				)
				b.Status = BranchStatusVerified
				b.VerifiedSummary = oneLine(gateOut, 280)
				return true, cSpawn, cCols, err
			}

		case BranchKindCubeSquare:
			leftC, err1 := c.getCell1Locked(gm.RefA)
			rightC, err2 := c.getCell1Locked(gm.RefB)
			if err1 != nil || err2 != nil {
				return false, nil, nil, fmt.Errorf("cube cells lookup: %v / %v", err1, err2)
			}
			if strings.Contains(gateOut, "NON_COMMUTATIVE_DEFECT") {
				_, err = c.insertCell2Locked(
					ShapeCube2, b.ID, leftC.ID, rightC.ID, "",
					CoherenceCubeDefect, oneLine(gateOut, 240), b.DependsOnKeys, turn, gateOut, now,
				)
				b.Status = BranchStatusVerified
				b.VerifiedSummary = oneLine(gateOut, 280)
				return true, nil, nil, err
			}
			if strings.Contains(gateOut, "COMMUTATIVE_SQUARE") || strings.Contains(gateOut, "VERIFIED") {
				jointObj := fmt.Sprintf("%s__x__%s", strings.TrimPrefix(leftC.TargetObj, "c0_"), strings.TrimPrefix(rightC.TargetObj, "c0_"))
				compCell, cSpawn, cCols, cerr := c.insertCell1Locked(
					b.ID, leftC.SourceObj, jointObj,
					fmt.Sprintf("pushout(%s, %s)", leftC.Label, rightC.Label),
					leftC.Precondition, leftC.Postcondition+" AND "+rightC.Postcondition,
					b.DependsOnKeys, []string{leftC.ID, rightC.ID},
					turn, gateOut, budget, now,
				)
				if cerr != nil {
					return true, nil, nil, cerr
				}
				_, err = c.insertCell2Locked(
					ShapeCube2, b.ID, leftC.ID, rightC.ID, compCell.ID,
					CoherenceCubeCommutes, oneLine(gateOut, 240), b.DependsOnKeys, turn, gateOut, now,
				)
				b.Status = BranchStatusVerified
				b.VerifiedSummary = oneLine(gateOut, 280)
				return true, cSpawn, cCols, err
			}

		case BranchKindGlobeBridge:
			if strings.Contains(gateOut, "GLOBULAR_2_CELL_VERIFIED") || strings.Contains(gateOut, "VERIFIED") {
				_, err = c.insertCell2Locked(
					ShapeGlobe2, b.ID, gm.RefA, gm.RefB, "",
					CoherenceGlobeIso, oneLine(gateOut, 240), b.DependsOnKeys, turn, gateOut, now,
				)
				b.Status = BranchStatusVerified
				b.VerifiedSummary = oneLine(gateOut, 280)
				return true, nil, nil, err
			}

		case BranchKindSheafPatch:
			if strings.Contains(gateOut, "VERIFIED") && prop.Conclude {
				_, err = c.DB.Exec(
					`UPDATE sheaf_patches
					 SET status = 'verified', section_summary = ?, turn_id = ?, turn_sha256 = ?, updated_at = ?
					 WHERE id = ?`,
					oneLine(prop.Thought+" | "+gateOut, 280), turn.ID, turn.BodySHA, now, gm.PatchID,
				)
				if err != nil {
					return true, nil, nil, err
				}
				b.Status = BranchStatusVerified
				b.VerifiedSummary = oneLine(gateOut, 280)
				if !c.DisableHyperAgenda {
					gSpawn, gerr := c.scanAndSpawnGeometricAgendaLocked(budget, now)
					if gerr != nil {
						return true, nil, nil, gerr
					}
					spawned = append(spawned, gSpawn...)
				}
				return true, spawned, nil, nil
			}

		case BranchKindSheafGluing:
			var srcObj, dstObj, gTitle, overlap string
			_ = c.DB.QueryRow(
				`SELECT source_obj, target_obj, global_title, overlap_spec FROM sheaf_covers WHERE id = ?`, gm.CoverID,
			).Scan(&srcObj, &dstObj, &gTitle, &overlap)

			if strings.Contains(gateOut, "CECH_OVERLAP_OBSTRUCTION") {
				_, err = c.DB.Exec(
					`UPDATE sheaf_covers SET status = ?, witness_summary = ?, updated_at = ? WHERE id = ?`,
					SheafStatusObstruction, oneLine(gateOut, 260), now, gm.CoverID,
				)
				needStmt := fmt.Sprintf("Cech overlap obstruction on %s (%s): %s", gm.CoverID, overlap, oneLine(gateOut, 180))
				_, _ = c.insertSynapseLocked(b.ID, "need", turn, needStmt, "cech_overlap_repair "+gm.CoverID, gateOut, true, now)
				b.Status = BranchStatusVerified
				b.VerifiedSummary = oneLine(gateOut, 280)
				return true, nil, nil, err
			}
			if strings.Contains(gateOut, "SHEAF_GLUED_GLOBAL") || strings.Contains(gateOut, "VERIFIED") {
				var gluedCellID string
				if srcObj != "" && dstObj != "" {
					gluedCell, cSpawn, cCols, cerr := c.insertCell1Locked(
						b.ID, srcObj, dstObj, "sheaf_glued:"+gTitle,
						"cover:"+gm.CoverID, "global_glued_section",
						b.DependsOnKeys, []string{"cover:" + gm.CoverID},
						turn, gateOut, budget, now,
					)
					if cerr != nil {
						return true, nil, nil, cerr
					}
					gluedCellID = gluedCell.ID
					spawned = append(spawned, cSpawn...)
					cols = append(cols, cCols...)
				}
				_, err = c.DB.Exec(
					`UPDATE sheaf_covers SET status = ?, glued_cell_id = ?, witness_summary = ?, updated_at = ? WHERE id = ?`,
					SheafStatusGlued, gluedCellID, oneLine(gateOut, 260), now, gm.CoverID,
				)
				b.Status = BranchStatusVerified
				b.VerifiedSummary = oneLine(gateOut, 280)
				return true, spawned, cols, err
			}
		}
	}

	// Standard branch emitting a typed 1-cell (`source_object` -> `target_object`).
	if !c.DisableHyperAgenda && strings.TrimSpace(prop.SourceObject) != "" && strings.TrimSpace(prop.TargetObject) != "" && strings.Contains(gateOut, "VERIFIED") {
		_, cSpawn, cCols, cerr := c.insertCell1Locked(
			b.ID, prop.SourceObject, prop.TargetObject, prop.MorphismLabel,
			prop.Precondition, prop.Postcondition,
			b.DependsOnKeys, nil, turn, gateOut, budget, now,
		)
		if cerr != nil {
			return false, nil, nil, cerr
		}
		spawned = append(spawned, cSpawn...)
		cols = append(cols, cCols...)
	}
	return false, spawned, cols, nil
}

// cascadeHigherCellsLocked propagates a falsified assumption key across 1-cells,
// transitive composite 1-cells, 2-cells (\Delta^2, \square, \mathbb{G}_2), and
// glued sheaf covers.
func (c *Collider) cascadeHigherCellsLocked(falsifierBranchID, targetKey, counterexample string) error {
	reason := fmt.Sprintf("Functorial boundary refutation via %s by %s: %s", targetKey, falsifierBranchID, oneLine(counterexample, 140))

	// 1. Direct 1-cells depending on targetKey.
	rows, err := c.DB.Query(`SELECT id, depends_on_json, parent_cells_json FROM cells_1 WHERE status = 'verified'`)
	if err != nil {
		return err
	}
	type c1Meta struct {
		id      string
		deps    []string
		parents []string
	}
	var allC1 []c1Meta
	for rows.Next() {
		var m c1Meta
		var dj, pj string
		if rows.Scan(&m.id, &dj, &pj) == nil {
			_ = json.Unmarshal([]byte(dj), &m.deps)
			_ = json.Unmarshal([]byte(pj), &m.parents)
			allC1 = append(allC1, m)
		}
	}
	rows.Close()

	refutedC1 := map[string]bool{}
	for _, m := range allC1 {
		for _, dk := range m.deps {
			if dk == targetKey {
				refutedC1[m.id] = true
			}
		}
	}
	// Fixed-point closure over composite parent_cells_json!
	changed := true
	for changed {
		changed = false
		for _, m := range allC1 {
			if refutedC1[m.id] {
				continue
			}
			for _, pid := range m.parents {
				if refutedC1[pid] {
					refutedC1[m.id] = true
					changed = true
					break
				}
			}
		}
	}
	for id := range refutedC1 {
		_, _ = c.DB.Exec(`UPDATE cells_1 SET status = 'refuted', refuted_reason = ? WHERE id = ?`, reason, id)
	}

	// 2. Any 2-cell whose depends_on_json contains targetKey OR whose boundary 1-cells are refuted.
	c2Rows, err := c.DB.Query(`SELECT id, left_cell_id, right_cell_id, composite_cell_id, depends_on_json FROM cells_2 WHERE status = 'verified'`)
	if err != nil {
		return err
	}
	var refuteC2 []string
	for c2Rows.Next() {
		var id, l, r, comp, dj string
		if c2Rows.Scan(&id, &l, &r, &comp, &dj) == nil {
			var deps []string
			_ = json.Unmarshal([]byte(dj), &deps)
			hit := refutedC1[l] || refutedC1[r] || (comp != "" && refutedC1[comp])
			for _, dk := range deps {
				if dk == targetKey {
					hit = true
				}
			}
			if hit {
				refuteC2 = append(refuteC2, id)
			}
		}
	}
	c2Rows.Close()
	for _, id := range refuteC2 {
		_, _ = c.DB.Exec(`UPDATE cells_2 SET status = 'refuted', refuted_reason = ? WHERE id = ?`, reason, id)
	}

	// 3. Sheaf covers & patches depending on targetKey.
	scRows, err := c.DB.Query(`SELECT id, glued_cell_id, depends_on_json FROM sheaf_covers WHERE status != 'refuted'`)
	if err == nil {
		var refCovs []string
		var refGluedCells []string
		for scRows.Next() {
			var id, gcell, dj string
			if scRows.Scan(&id, &gcell, &dj) == nil {
				var deps []string
				_ = json.Unmarshal([]byte(dj), &deps)
				for _, dk := range deps {
					if dk == targetKey {
						refCovs = append(refCovs, id)
						if gcell != "" {
							refGluedCells = append(refGluedCells, gcell)
						}
						break
					}
				}
			}
		}
		scRows.Close()
		for _, id := range refCovs {
			_, _ = c.DB.Exec(`UPDATE sheaf_covers SET status = 'refuted', witness_summary = ? WHERE id = ?`, reason, id)
			_, _ = c.DB.Exec(`UPDATE sheaf_patches SET status = 'refuted' WHERE cover_id = ?`, id)
		}
		for _, cid := range refGluedCells {
			_, _ = c.DB.Exec(`UPDATE cells_1 SET status = 'refuted', refuted_reason = ? WHERE id = ?`, reason, cid)
		}
	}
	return nil
}

// Shapes queries the Higher-Categorical Hyperdata store (0-cells, 1-cells,
// 2-cells, sheaf covers, and unfilled horns, squares, and globes).
func (c *Collider) Shapes() (HyperShapesSummary, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.shapesLocked()
}

func (c *Collider) shapesLocked() (HyperShapesSummary, error) {
	var out HyperShapesSummary

	r0, err := c.DB.Query(`SELECT id, label, invariant_spec, created_by_branch, created_at FROM cells_0 ORDER BY id ASC`)
	if err != nil {
		return out, err
	}
	for r0.Next() {
		var x Cell0
		if r0.Scan(&x.ID, &x.Label, &x.InvariantSpec, &x.CreatedByBranch, &x.CreatedAt) == nil {
			out.Cells0 = append(out.Cells0, x)
		}
	}
	r0.Close()

	r1, err := c.DB.Query(
		`SELECT id, branch_id, source_obj, target_obj, label, precondition, postcondition,
		        depends_on_json, parent_cells_json, turn_id, turn_sha256, verify_summary, status, refuted_reason, created_at
		 FROM cells_1 ORDER BY id ASC`,
	)
	if err != nil {
		return out, err
	}
	for r1.Next() {
		var x Cell1
		var dj, pj string
		if r1.Scan(&x.ID, &x.BranchID, &x.SourceObj, &x.TargetObj, &x.Label, &x.Precondition, &x.Postcondition,
			&dj, &pj, &x.TurnID, &x.TurnSHA256, &x.VerifySummary, &x.Status, &x.RefutedReason, &x.CreatedAt) == nil {
			_ = json.Unmarshal([]byte(dj), &x.DependsOnKeys)
			_ = json.Unmarshal([]byte(pj), &x.ParentCells)
			out.Cells1 = append(out.Cells1, x)
		}
	}
	r1.Close()

	r2, err := c.DB.Query(
		`SELECT id, shape, branch_id, left_cell_id, right_cell_id, composite_cell_id, coherence,
		        witness_statement, depends_on_json, turn_id, turn_sha256, verify_summary, status, refuted_reason, created_at
		 FROM cells_2 ORDER BY id ASC`,
	)
	if err != nil {
		return out, err
	}
	for r2.Next() {
		var x Cell2
		var dj string
		if r2.Scan(&x.ID, &x.Shape, &x.BranchID, &x.LeftCellID, &x.RightCellID, &x.CompositeCellID, &x.Coherence,
			&x.WitnessStatement, &dj, &x.TurnID, &x.TurnSHA256, &x.VerifySummary, &x.Status, &x.RefutedReason, &x.CreatedAt) == nil {
			_ = json.Unmarshal([]byte(dj), &x.DependsOnKeys)
			out.Cells2 = append(out.Cells2, x)
		}
	}
	r2.Close()

	patchesByCover := map[string][]SheafPatchRow{}
	rp, err := c.DB.Query(
		`SELECT id, cover_id, patch_index, regime_label, regime_goal, branch_id, section_summary, turn_id, turn_sha256, status
		 FROM sheaf_patches ORDER BY cover_id ASC, patch_index ASC`,
	)
	if err == nil {
		for rp.Next() {
			var p SheafPatchRow
			if rp.Scan(&p.ID, &p.CoverID, &p.PatchIndex, &p.RegimeLabel, &p.RegimeGoal, &p.BranchID, &p.SectionSummary, &p.TurnID, &p.TurnSHA256, &p.Status) == nil {
				patchesByCover[p.CoverID] = append(patchesByCover[p.CoverID], p)
			}
		}
		rp.Close()
	}

	rc, err := c.DB.Query(
		`SELECT id, parent_branch_id, global_title, source_obj, target_obj, overlap_spec, gluing_branch_id, glued_cell_id, status, witness_summary, depends_on_json
		 FROM sheaf_covers ORDER BY id ASC`,
	)
	if err == nil {
		for rc.Next() {
			var sc SheafCoverRow
			var dj string
			if rc.Scan(&sc.ID, &sc.ParentBranchID, &sc.GlobalTitle, &sc.SourceObj, &sc.TargetObj, &sc.OverlapSpec,
				&sc.GluingBranchID, &sc.GluedCellID, &sc.Status, &sc.WitnessSummary, &dj) == nil {
				_ = json.Unmarshal([]byte(dj), &sc.DependsOnKeys)
				sc.Patches = patchesByCover[sc.ID]
				out.SheafCovers = append(out.SheafCovers, sc)
			}
		}
		rc.Close()
	}

	rh, err := c.DB.Query(`SELECT f_id, g_id, a_obj, b_obj, c_obj, f_label, g_label, f_branch, g_branch FROM open_horns_v`)
	if err == nil {
		for rh.Next() {
			var h OpenHorn
			if rh.Scan(&h.FID, &h.GID, &h.AObj, &h.BObj, &h.CObj, &h.FLabel, &h.GLabel, &h.FBranch, &h.GBranch) == nil {
				out.OpenHorns = append(out.OpenHorns, h)
			}
		}
		rh.Close()
	}

	rq, err := c.DB.Query(`SELECT alpha_id, beta_id, origin_obj, target_a, target_b, alpha_label, beta_label, alpha_branch, beta_branch FROM open_squares_v`)
	if err == nil {
		for rq.Next() {
			var q OpenSquare
			if rq.Scan(&q.AlphaID, &q.BetaID, &q.OriginObj, &q.TargetA, &q.TargetB, &q.AlphaLabel, &q.BetaLabel, &q.AlphaBranch, &q.BetaBranch) == nil {
				out.OpenSquares = append(out.OpenSquares, q)
			}
		}
		rq.Close()
	}

	rg, err := c.DB.Query(`SELECT f_id, g_id, source_obj, target_obj, f_label, g_label, f_branch, g_branch FROM open_globes_v`)
	if err == nil {
		for rg.Next() {
			var g OpenGlobe
			if rg.Scan(&g.FID, &g.GID, &g.SourceObj, &g.TargetObj, &g.FLabel, &g.GLabel, &g.FBranch, &g.GBranch) == nil {
				out.OpenGlobes = append(out.OpenGlobes, g)
			}
		}
		rg.Close()
	}

	rs, err := c.DB.Query(`SELECT cover_id FROM open_sheaf_covers_v`)
	if err == nil {
		for rs.Next() {
			var cid string
			if rs.Scan(&cid) == nil {
				out.OpenSheafCovers = append(out.OpenSheafCovers, cid)
			}
		}
		rs.Close()
	}

	// Ensure unused sql import guard if needed
	_ = sql.ErrNoRows
	_ = time.Second
	return out, nil
}
