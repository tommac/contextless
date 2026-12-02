# Replication on six later IANA announcements

**Old geographic names found 50 of the 61 future appointment corrections after verifying 77 locations. BM25 and the combined selector found the same 50 after verifying 226 locations each.** All three missed Vancouver and Edmonton. Neither location appeared anywhere in their complete candidate lists. Increasing the referral byte limit would have left those dates wrong.

The hybrid was fixed after examining the four earlier transitions. Its rule puts old country and city matches first, then appends distinct BM25 positive results until the same 4,096-byte cap. The six later release names and availability dates were checked before freezing the replication. Their bulletin content and verification outcomes were examined only afterward. The primary comparison was hybrid versus BM25.

| Selector | Verified locations | Changed release/locations recovered / 7 | Unnecessary checks | Future corrections recovered / 61 | Referral bytes across six updates |
|---|---:|---:|---:|---:|---:|
| BM25 | 226 | 5 | 221 | 50 | 17,341 |
| Old country/city names | 77 | 5 | 72 | 50 | 5,839 |
| Old names, then BM25 | 226 | 5 | 221 | 50 | 17,343 |
| Hash-order scan within cap | 318 | 2 | 316 | 12 | 24,432 |
| Unbounded scan | 1,872 | 7 | 1,865 | 61 | Unbounded |

Every old-name match was already a BM25 candidate in this cohort. Promoting those names changed which locations reached the verifier on only one release. In 2026e the hybrid admitted America/Dawson_Creek in place of Pacific/Kosrae. Both retained their original UTC conversions. The narrower old-name selector reached the same five changes with 149 fewer location checks, about 66% fewer.

| New release | Changed locations | Changed future noons | BM25 / names / hybrid locations recovered |
|---|---:|---:|---|
| 2026a | 0 | 0 | 0 / 0 / 0 |
| 2026b | 1 | 4 | 0 / 0 / 0 |
| 2026c | 3 | 37 | 2 / 2 / 2 |
| 2026d | 1 | 8 | 1 / 1 / 1 |
| 2026e | 1 | 8 | 1 / 1 / 1 |
| 2026f | 1 | 4 | 1 / 1 / 1 |

Four missed appointments were in Vancouver. The 2026b bulletin names “British Columbia”, and the old America/Vancouver commentary uses “BC”. Seven were in Edmonton. The 2026c bulletin names “Alberta”, and the old America/Edmonton commentary uses “AB”. On November 15, 2026, for example, local noon in Edmonton moved from 19:00 to 18:00 UTC. This diagnosis came after evaluation. The original 2026b tarball’s version file identifies it as 2026b, although its first NEWS header says 2026a. We used the complete original top entry dated April 22. [IANA releases](https://data.iana.org/time-zones/releases/)

Each release compares 312 pre-existing locations. Five of the six had at least one changed future noon on the grid. There were no detected historical corrections among the sampled quarterly noons. The 61 changed appointments are concentrated in seven release/location pairs. These results describe geographic release bulletins and synthetic appointments. All selectors use the same old/new rule verifier. This experiment evaluates unlinked change discovery outside the Canvas demo.

## Reproduce

Use the prerequisites in the [original experiment](../README.md). Run from the repository root.

```sh
python3 examples/answer_watch/tzdb/replay.py --confirmation --cache /tmp/cx-iana-cache --out /tmp/cx-iana-2026
python3 -m unittest discover -s examples/answer_watch/tzdb
```

[Frozen replication rules](protocol.md) · [Source digests](sources.json) · [Pre-verification candidate order](observed/rankings.json) · [Detailed outcomes and verifier costs](observed/results.json)
