# ContextlessAI Thought Collider (`cx collider`)

`cx collider` turns ContextlessAI (`cx`) into a **bounded, falsification-driven, multi-timeline discovery engine** designed to run cheap/local models (e.g. Ollama, MLX, or `llama-server` on a Mac mini) or configured `cx` profiles without collapsing into hallucinated prose loops.

## Core Mechanisms

1. **Counterfactual & Adversarial Branching (`cx fork -as-of`)**: Splits unresolved conjectures into isolated **Constructive (`+C`)** and **Red-Team Falsifier (`-C`)** Git vaults with zero cross-branch context pollution.
2. **Executable Reality Gate (`python3 -I -B`)**: Runs candidate proofs, simulations, and counterexample searches in an isolated temp sandbox under a wall-clock timeout, logging raw commands and errors into `events/events.jsonl` (`events_fts`).
3. **Transitive Falsification Cascades (`CheckStaleReceipts`)**: Every constructive branch binds a SHA-256 watched receipt to its upstream `assumption_<key>=true` dependencies. When `-C` verifies a counterexample (`COUNTEREXAMPLE_VERIFIED`), reactive receipt invalidation marks `+C` and all transitive descendants **`refuted`** at **\$0** before they waste steps.
4. **Parked Obstructions & Cross-Timeline Synapse Collider (`NEED` $\times$ `YIELD`)**: Blocked branches emit a structured `NEED` signature and hibernate (`0` steps burned). Whenever an unrelated branch passes a Reality Gate check and emits a script-verified `YIELD`, 1-hop IDF + 2-hop bipartite Personalized PageRank (`rare_bridge`) detects the collision and wakes the parked branch via a byte-verified **`splice` fork**.
5. **Strict Stopping Physics**: Unverified prose steps (`think_step`) never reset the patience counter; `patience` consecutive non-verifying steps deterministically prune the branch.

## Quickstart (\$0, Zero API Keys)

```sh
go build -o bin/cx ./cmd/cx

# 1. Run the built-in showcase and export Obsidian .canvas + interactive HTML Workbench:
./bin/cx collider demo -out /tmp/cx-collider-demo
open /tmp/cx-collider-demo/thought-collider.html   # or open thought-collider.canvas in Obsidian

# 2. Run the 4-suite Math & Systems head-to-head benchmark (Linear vs. cx collider):
python3 examples/thought-collider/study.py --cx ./bin/cx
python3 -m unittest discover -v -s examples/thought-collider
```

## Running With a Cheap Local Model (Mac mini / Ollama / MLX)

```sh
# Seed two or more problems or curiosities into a persistent collider:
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
```
