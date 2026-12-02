---
type: result
status: measured
area: evaluation
needs: none
measured-by: us
---
On 54 production cache traces, running five proposals on an earlier 5,000 requests selected policies with a 28.20% held-out hit rate. Choosing from the same five by blind originality rating gave 26.03%. Trialing two standard policies alone reached 36.31%. Adding the five proposals to those two raised it to 36.48% in a supplemental comparison. Curated notes missed the prespecified threshold for an improvement over revising the same draft without notes. The outcome was a cache hit on a short traffic sample.

## Evidence
- `examples/obsidian/creativity-transfer/README.md`: "The seven-policy trial selected LRU or 2Q in 711 of 864 choices."
- `examples/obsidian/creativity-transfer/README.md`: "Labeled revisions led on 20 clusters, tied on three, and fell behind on 31."

## Relations
- supports:: [[Novelty must come from one mechanism with an isolated measurement]]
- builds-on:: [[Determinism is the instrument]]
