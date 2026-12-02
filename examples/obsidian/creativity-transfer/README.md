# Do ideas that sound original perform better on real traffic?

We took all 80 cache policies from the earlier blind creativity study and replayed them unchanged on 54 production Twitter cache traces. Deliberately selected, labeled notes yielded **26.11%** held-out hits. Revising the same draft without notes yielded **26.22%**. The paired difference was **−0.11 percentage points**, with a 95% interval of **−1.26 to +0.89**. This missed the prespecified threshold for making curation the default. Labeled revisions led on 20 clusters, tied on three, and fell behind on 31. [Frozen protocol](protocol.md) · [Original working-prototype study](../creativity-study5/results.md)

## How to choose a design

For each of 16 starting drafts on each cluster, two selectors saw the same five proposals. One picked the proposal with the highest originality rating from the prior blind review. The other ran all five policies on an earlier 5,000-request sample, kept their state warm, and picked the one with the most hits. The next 20,000 requests per cluster were held out. All policies were frozen before acquisition, and the trace hashes were verified before scoring. [Trace source and transformation](TWITTER-DATA.md)

| Policy selection | Held-out hits, 64 slots (primary) | Held-out hits, 8 slots |
|---|---:|---:|
| Highest blinded originality rating | 26.03% | 16.44% |
| 5,000-request trial of the same five proposals | **28.20%** | **18.64%** |
| Average of the five proposals | 26.05% | 16.64% |
| Best of five chosen with hindsight, upper bound | 28.23% | 18.69% |
| Fixed LRU | 34.17% | 20.81% |
| Fixed 2Q | 34.21% | 20.28% |
| Trial of LRU and 2Q alone (supplemental) | 36.31% | 22.00% |
| Trial of the five proposals plus LRU and 2Q | **36.48%** | **22.35%** |

Choosing among five proposals by trial gained **2.17 points** over choosing by originality (95% interval **+0.97 to +3.59**). The average was positive on all 54 clusters. Across 864 individual choices, the trial improved 439, tied 388, and hurt 37. On cluster 44, for example, a trial winner led by 22 hits during selection and then lost by 231 hits on the held-out requests. Originality ratings tied for best in 13 of the 16 draft pools. Each pool's ratings were reused across all 54 clusters. The trial had an additional source of information in each cluster's recent traffic.

The seven-policy trial selected LRU or 2Q in 711 of 864 choices. After seeing the primary results we added a control that could select just those two policies on the same early sample. Giving that selector five additional generated policies added **0.17 points** at 64 slots (exploratory interval **+0.04 to +0.37**). It gained on 11 clusters, tied on 42 and lost on one. That amounts to **34 extra hits per 20,000 held-out requests** on average. Running five additional independent cache states through the 5,000 warmup and 5,000 selection requests costs 50,000 extra policy updates per choice before sharing any duplicate work. The study leaves the production CPU and memory cost of those updates unpriced.

## What transferred

| Source of revision | Held-out hits, 64 slots | Held-out hits, 8 slots |
|---|---:|---:|
| Original draft, revised without notes | 26.22% | 16.96% |
| Three ordinary search results | 26.29% | 16.62% |
| Three random cross-domain notes | 26.18% | 16.82% |
| Three selected notes with neutral labels | 25.43% | 16.03% |
| The same notes with meaningful labels | 26.11% | 16.76% |

All 54 released sample10 streams supplied 30,000 accesses each. The primary estimate weights clusters and the eight original cache briefs equally and pairs revisions of the same starting draft. The 95% intervals use 10,000 crossed bootstrap resamples of whole briefs and whole clusters. There were 61 distinct submitted policy objects and 36 distinct vectors of held-out hit counts at each capacity. Different code or weights can produce identical measured outcomes. [Full estimates, clustered differences and selection counts](results.json) · [Per-policy hits](hits.json.gz)

The 1,620,000 observed accesses include 1,080,000 held-out accesses. They cover the first 15 seconds to 22.5 minutes of each sampled stream. The replay gives all objects equal size and value, and exposes only object identity and prior accesses. It measures short-term object hits on this service. The generator originally optimized weighted synthetic tasks. Its recency and frequency features saturate at eight, and it permits admission metadata for up to three times the resident capacity. LRU and 2Q have different metadata costs. These results leave open whether note selection helps less constrained creative work or improves an agent's final answer.

## Reproduce

From the repository root, with Python 3 and the Go toolchain and project dependencies available locally:

```sh
python3 examples/obsidian/creativity-transfer/replay.py
```

This verifies the archived input, reopens the original policies and ratings, runs every design and reference policy, and recomputes the paired intervals. The stored object streams are distributed under CC BY 4.0. [Attribution and independent refetch](TWITTER-DATA.md)
