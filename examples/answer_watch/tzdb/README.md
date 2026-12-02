# Discovering affected records from an unlinked announcement

**Plain BM25 found all 12 location changes. Matching old geographic names found 11 and inspected less than half as many locations.** Each method received the complete text of four consecutive IANA time-zone announcements and the same 4,096-byte allowance per announcement for referring location IDs to a verifier. The methods saw the old location inventory. Candidate lists were sealed before any old/new time conversions were compared.

| Selector | Referrals | Eligible locations verified | Changed locations found / 12 | Unnecessary verifications | Future corrections / 10 | Historical corrections / 443 |
|---|---:|---:|---:|---:|---:|---:|
| BM25 over old location notes | 121 | 120 | 12 | 108 | 10 | 443 |
| Old country and city names | 55 | 54 | 11 | 43 | 10 | 410 |
| Hash-order scan under the same allowance | 212 | 211 | 2 | 209 | 0 | 168 |
| All eligible locations, unrestricted | 1,245 | 1,245 | 12 | 1,233 | 10 | 443 |

A location counts once per transition. One obsolete zone, Asia/Choibalsan, consumed a bounded referral in 2024b and was ineligible for the common-location verifier. Old names found the same 11 locations before and after applying the byte ceiling. BM25 found all 12 both times. The scan would have found every change before the ceiling was applied. Across all four updates, BM25 sent 9,304 bytes of referrals and opened 240 old or new TZif bodies. Name matching sent 4,139 bytes and opened 108. The old/new verifier checked 61,952 local times for BM25 and 27,788 for name matching. Every selector had access to the same verification data and the same deterministic update operation.

| New release | Eligible locations | Changed locations | Changed future / historical noons | BM25 found | Old names found |
|---|---:|---:|---:|---:|---:|
| 2024b | 311 | 9 | 0 / 399 | 9 | 9 |
| 2025a | 311 | 2 | 10 / 11 | 2 | 2 |
| 2025b | 311 | 0 | 0 / 0 | 0 | 0 |
| 2025c | 312 | 1 | 0 / 33 | 1 | 0 |

**The miss is inspectable.** The 2025c announcement describes historical daylight-saving changes in Baja California. The old identifier was `America/Tijuana` and its country label was Mexico. Its earlier zone.tab commentary contains “Baja California”, so BM25 retrieved the location in third place. The frozen country/city matcher missed all 33 affected historical appointment conversions. For July 15, 1953, local noon maps to 20:00 UTC in the old database and 19:00 UTC in the new one. [IANA 2025c announcement](https://raw.githubusercontent.com/eggert/tz/2025c/NEWS)

**The forward sample is small.** All ten forward changes concern Asunción after Paraguay adopted permanent UTC−3. Both selectors found them. The common-location cohort excludes the newly created America/Coyhaique in 2025b. The quarterly historical grid can miss a short-lived correction between sample dates. There were four natural bulletin updates and three affected at least one existing location on the grid. The 453 changed dates are correlated observations. These were synthetic noon appointments, scored against real rule changes. This secondary study tests update discovery and targeting. The original Canvas review still uses its explicit saved relationships.

## Replay

Use Python 3.9 or later with FTS5-enabled SQLite, plus a C compiler and make. The runner downloads six upstream archives (about 2.5 MB total), verifies pinned SHA-256 digests, and compiles all five IANA data releases with the same zic 2025c. Reuse the cache for an offline rerun.

```sh
python3 examples/answer_watch/tzdb/replay.py --cache /tmp/cx-iana-cache --out /tmp/cx-iana-replay
python3 -m unittest discover -s examples/answer_watch/tzdb
```

The scorer compares every admissible local noon with the complete old and new zones. The referral budget applies to serialized IDs and their pointers to the shared schedule. The complete bulletins add 5,528, 3,428, 863 and 6,424 input bytes respectively. Every requested eligible zone also requires two TZif reads. This is an offline verifier with access to both compiled databases. The full scan checks 643,666 local noons and excludes eight nonexistent wall times across four transitions. Raw counts, misses, sample UTC conversions and verifier costs are available per release.

[Frozen protocol](protocol.md) · [Source digests](sources.json) · [Sealed referrals](observed/rankings.json) · [Observed results](observed/results.json) · [IANA release archives](https://data.iana.org/time-zones/releases/)

A [separately frozen replication](confirmation/README.md) covers all six later releases through 2026f. It includes five releases with future changes and tests a combined selector on previously unexamined bulletins.
