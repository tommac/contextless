# Fresh reader measurements and offline replay

The clean panel regenerates the original 80 full-history LoCoMo reader packets and runs fresh inference. The amendment panel asks 20 of those natural questions in three controlled update worlds and compares five evidence policies. Each arm follows its own frozen protocol. The new answer texts and judgments are included as individual, blinded batches. The published and fresh answers in the clean panel were graded in a single common-judge pool.

Read the [clean protocol](base-protocol.md), [amendment protocol](amendment-protocol.md), and the [judge substitution recorded before grading](judge-amendment.md). The old and new watcher implementations can be replayed from the public repository and the SHA-256-verified patch in the sibling amendment supplement.

## Reproduce without provider calls

Use Python 3.9 or later. Start from the public ContextlessAI checkout containing this artifact and the pinned public LoCoMo study in docs/experiments/answer_pairs. Obtain the original locomo10.json following the [upstream dataset project](https://github.com/snap-research/locomo) and the repository's earlier experiment documentation. The expected file SHA-256 is 79fa87e90f04081343b8c8debecb80a9a6842b76a7aa537dc9fdf651ea698ff4. The dataset and its original questions and labels are licensed CC BY-NC 4.0. The counterfactual claims were added by this study.

Set STUDY to this experiment directory, PUBLIC_REPO to the public checkout root, and LOCOMO to the downloaded data file. The following commands use the recorded responses and verify request digests against reconstructed inputs.

```sh
python3 -B "$STUDY/clean.py" --repo "$PUBLIC_REPO" --data "$LOCOMO"
python3 -B "$STUDY/amended.py" --repo "$PUBLIC_REPO" --data "$LOCOMO"
python3 -B "$STUDY/routing/replay.py" --paper "$PUBLIC_REPO"
```

The last command uses Go 1.26 with the project's module dependencies, Git and tar. It runs the two actual receipt implementations in temporary source trees, checks the behavior of all 60 trials for each, and compares output to the frozen route records. The release's dependency-free recount can inspect raw answer and verdict joins when the upstream dataset is unavailable. The reader and grading commands accept an explicit live flag for generating new missing batches under compatible subscriptions. The saved results represent the captured sessions.

Original question IDs, slot metadata, intervention prose, and trial-specific routing inputs are in interventions.json and routing/inputs.json. The two summary JSON files contain question-level results. Identical reader inputs share an answer, and identical grading inputs share a verdict, across policies. The 300 policy outcomes in the amendment experiment therefore represent 60 paired comparisons on 20 distinct questions and ten dialogues. Calibration usage is separate from task usage.

The study uses the existing open-source, subscription-only adapter in the public repository. Its Codex runner requests a specific model, uses temporary directories and ephemeral sessions, disables tool use, and removes metered API keys. The replacement judge is GPT-6.2 Astra. It belongs to the same provider family as the GPT-6.1 Sol reader. The original published Claude judge's outcomes are retained.
