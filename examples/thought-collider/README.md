# ContextlessAI Thought Collider v2 (`cx collider` — 2D Higher-Categorical Hyperdata Engine)

`cx collider` turns ContextlessAI (`cx`) into a **bounded, falsification-driven, 2D higher-categorical discovery engine** designed to run cheap/local models (e.g. Ollama, MLX, or `llama-server` on a Mac mini) or configured `cx` profiles without collapsing into hallucinated prose loops or flat pairwise graphs.

## Core 1D + 2D Mechanisms

1. **Counterfactual & Adversarial Branching (`cx fork -as-of`)**: Splits unresolved conjectures into isolated **Constructive (`+C`)** and **Red-Team Falsifier (`-C`)** Git vaults with zero cross-branch context pollution.
2. **Executable Reality Gate (`python3 -I -B`)**: Runs candidate proofs, boundary coherence checks, and counterexample searches in an isolated temp sandbox under a wall-clock timeout, logging raw commands and errors into `events/events.jsonl` (`events_fts`).
3. **Functorial Boundary Falsification Cascades (`CheckStaleReceipts` + Higher-Cell Closure)**: Every constructive branch, 1-cell, composite 1-cell, 2-cell, and sheaf cover tracks its upstream `assumption_<key>=true` dependencies. When `-C` verifies a counterexample (`COUNTEREXAMPLE_VERIFIED`), reactive invalidation marks `+C`, dependent branches, composite morphisms, and 2-cells **`refuted`** at **\$0**.
4. **1D Cross-Timeline Synapse Collider (`NEED` $\times$ `YIELD`)**: Blocked branches emit a `NEED` signature (and optional typed 0-cell endpoints `A -> B`) and hibernate at `0` cost until 1-hop IDF + 2-hop spectral bipartite Personalized PageRank or composite 1-cell synthesis wakes them via a byte-verified **`splice` fork**.
5. **2D Higher-Categorical Hyperdata Engine (Periodic Table of Computational Shapes)**:
   - **Simplicial 2-Horns ($\Delta^2$, `open_horns_v`)**: Detects composable verified 1-cells $A \xrightarrow{f} B \xrightarrow{g} C$, spawns `horn_filler` branches to verify intermediate boundary inclusion (`COHERENT_2_SIMPLEX` or `BOUNDARY_OBSTRUCTION`), and synthesizes composite 1-cells $g \circ f : A \to C$ transitively across $k$-hop chains (with Catalan associative parenthesization deduplication).
   - **Cubical 2-Squares ($\square$, `open_squares_v`)**: Detects concurrent verified sibling morphisms $S_0 \xrightarrow{\alpha} S_1,\; S_0 \xrightarrow{\beta} S_2$ and spawns `cube_square` branches certifying either a commuting pushout square (`COMMUTATIVE_SQUARE`) or an executable commutator defect $[\alpha, \beta] \neq 0$ (`NON_COMMUTATIVE_DEFECT`).
   - **Globular 2-Cells ($\mathbb{G}_2$, `open_globes_v`)**: Detects independent parallel constructions $f, g : A \rightrightarrows B$ and spawns `globe_bridge` branches verifying executable cross-method translations/isomorphisms $\eta : f \Rightarrow g$ (`GLOBULAR_2_CELL_VERIFIED`).
   - **Sheaf Covers & Čech Overlap Gluing ($\mathcal{F}(\mathcal{U})$, `open_sheaf_covers_v`)**: `decompose_cover` splits hard multi-regime problems into local patches $\{U_1, \dots, U_k\}$; once all patches verify local sections $s_i$, `sheaf_gluing` automatically verifies restriction agreement $s_i|_{U_i \cap U_j} == s_j|_{U_i \cap U_j}$ (`SHEAF_GLUED_GLOBAL` or `CECH_OVERLAP_OBSTRUCTION`).

## Quickstart (\$0, Zero API Keys)

```sh
go build -o bin/cx ./cmd/cx

# 1. Run the built-in 1D + 2D showcase and export Obsidian .canvas + interactive HTML Workbench:
./bin/cx collider demo -out /tmp/cx-collider-demo
./bin/cx collider shapes discovery -root /tmp/cx-collider-demo
open /tmp/cx-collider-demo/thought-collider.html   # or open thought-collider.canvas in Obsidian

# 2. Run the 8-suite 3-way benchmark (0D Linear: 0/8 vs. 1D Graph: 4/8 vs. 2D Hyperdata: 8/8):
python3 examples/thought-collider/study.py --cx ./bin/cx
python3 -m unittest discover -v -s examples/thought-collider
```

## Running With a Cheap Local Model (Mac mini / Ollama / MLX)

```sh
# Seed problems or curiosities into a persistent collider:
./bin/cx collider seed lab -title "Problem A" "Investigate ..."
./bin/cx collider seed lab -title "Problem B" "Explore ..."

# Run a bounded 40-step session against local Ollama / MLX (requires explicit -yes):
./bin/cx collider run lab \
  -endpoint http://127.0.0.1:11434/v1 \
  -model qwen3:8b \
  -max-steps 40 \
  -patience 5 \
  -canvas ./lab.canvas \
  -html ./lab.html \
  -yes

# Query discovered 0/1/2-cells, glued sheaves, and unfilled horns/squares:
./bin/cx collider shapes lab -kind all
```
