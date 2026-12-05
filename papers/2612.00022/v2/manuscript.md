---
title: ContextlessAI and the retrieval of evidence from long conversations
author: Tom Maciejewski
date: December 5, 2026
lang: en-US
papersize: us-letter
fontfamily: Libertinus Serif
fontsize: 11pt
margin:
  x: 0.82in
  y: 0.72in
---

Independent researcher · [ORCID 0009-0004-5702-5302](https://orcid.org/0009-0004-5702-5302)

Revision 2 of [certxiv:2612.00022](https://certxiv.org/abs/certxiv:2612.00022)

## Abstract

A saved answer can quote a source accurately after its evidence has changed. We measure evidence selection, amendment detection, and the answers a reader gives. In the published LoCoMo comparison, extending search from the recent half to the full conversation raised judged correctness from 30 to 39 of 80 questions under a four-excerpt allowance. We repeated inference on the same 80 full-search packets. A common blind judge rated the archived and fresh answers correct on the same 38 questions. A separate controlled study added explicit amendments to 20 LoCoMo questions and tested matched unrelated-account and historical controls. A frozen packet yielded 31/60 correct answers. The published and December 5 watchers each yielded 52/60. A scoped prototype yielded 51/60 and avoided all 20 unrelated opens made by both watchers. All three recovered all 20 authored corrections. In a different eight-update service fixture, these methods detected zero, four, and six of six changed receipts, respectively. Across 37 held-out IANA time-zone transitions, comparing source rules found 144/144 changed release/location pairs with two unnecessary eligible-location reviews. BM25 over bulletins found 131 with 1,598 unnecessary reviews. The results establish a reader benefit from making informative corrections available in the constructed worlds. The fresh natural-question panel showed no improvement in judged correctness.

**Keywords** — conversational memory, evidence retrieval, temporal question answering, query maintenance, source provenance

## 1. Questions and system

Two questions illustrate different ways an answer can fail. Which day did someone say they started a new job? A reader can see the right message and still miss the date if the excerpt stops too soon. What pool size does the canary service use now? An exact quotation can establish the old value and still be out of date. For retrieval we score the representation of annotated sources and the retention of answer-bearing words. For maintenance we score missed corrections and reviews of unchanged answers. For a reader we score the answer it actually produces.

ContextlessAI stores each retained conversation turn in a Git-backed archive. An index points to a turn ID and a half-open range of UTF-8 bytes. The packet builder counts headers, separators and evidence text against its byte allowance. A source-linked note, called an Atlas note, adds a title and a verified quotation that can guide a later read. A saved answer can also carry a receipt with its source ranges, a predicate describing the evidence it depends on, and a historical cutoff. A cutoff preserves what was known at that point even when the live answer changes.

The archived text is normalized. Role/content import trims outer whitespace and omits empty and system turns. Agent-session import selects conversational text and filters tool events, harness metadata and excluded sidechains. LoCoMo input consists of released dialogue text, speaker and date metadata. The ranking experiments omit images and captions. Throughout this paper, “full archive” describes what the selector may search. The reader receives only the bounded packet. [Historical implementation](https://github.com/tommac/contextless/tree/c6f5687810a324de3fdbb0e24d9f7cffe5293f36)

MemGPT uses memory tiers [1], while MemWalker and ReadAgent use summaries or gists to return to original passages [2, 3]. Evidence position can affect a reader even when all the text fits [4]. LongMemEval distinguishes retrieval from reading [5], and LoCoMo compares turns, summaries and observations derived from dialogue [6]. LiveCtx selects conversation sessions at query time [8]. Standing queries, incremental view maintenance and database provenance supply the basis for keeping saved answers current [9–12]. Research on obsolete facts in agent memory separately scores recovery of a correction and use of the corrected evidence [13]. We apply these distinctions to fixed-budget retrieval and to versioned source material with independently checkable answers.

## 2. Source coverage and literal retention

The original experiments used the cleaned LongMemEval-S release and LoCoMo's ten public dialogues. The atom ranker supplied up to 24 paragraph addresses. Session routing interleaved whole messages from three lexically retrieved sessions into a candidate pool of the same maximum size. Whole-item packing admitted full items that fit. Two excerpt policies first visited distinct messages, then expanded contiguous spans from the message opening or the strongest query-term match. The packet cap was 8,000 bytes. Gold source annotations and reference answers were restricted to scoring.

All-source coverage counts a question when a packet contains some original bytes from every annotated source. Literal retention requires an excerpt from an annotated source to contain the full reference answer after case and whitespace normalization, respecting word boundaries. Only 170 of the 470 answerable LongMemEval-S questions had a literal answer in an annotated source. In 157 the question itself omitted that answer. Thirty abstention questions had no positive source set.

| Candidate pool and packing | All sources / 470 | Literal / 170 | Literal absent from question / 157 |
|:--|--:|--:|--:|
| Atoms, whole items | 343 | 145 | 137 |
| Atoms, grow from opening | 362 | 142 | 132 |
| Atoms, grow near query | 362 | 145 | 135 |
| Routed, whole items | 338 | 142 | 134 |
| Routed, grow from opening | 380 | 145 | 134 |
| Routed, grow near query | 380 | 151 | 139 |

Table 1. LongMemEval-S retrieval under a common evidence cap. Routing plus query-centered packing gained 37 all-source cases and lost none relative to the original whole-item method. The literal slice of 157 gained six cases and lost four.

Of 1,986 LoCoMo questions, 446 were adversarial, four had no evidence, and three had an unresolved annotation, leaving 1,533. Six included identifiers needed mechanical spelling normalization. Every candidate pool fit within the cap, so all three packing policies agreed within each pool. Routing improved all-source coverage from 890 to 958 (84 gains, 16 losses) and literal retention from 330 to 361 of 478 eligible cases. The net source gain was positive in all ten dialogues and remained 68 after excluding the six normalized IDs. Routing also changed access to indexed speaker and date metadata. An archived standalone rerun reproduced all included and excluded case records from pinned upstream dialogue data.

## 3. Answers under the original reading budget

The published LoCoMo reader experiment fixed the ranker, model, four-excerpt limit and 2,400-byte evidence allowance. It varied whether the selector could search all sessions or only the most recent half, rounded up. The panel used eight category-2 or category-4 questions with a single strict evidence annotation from each dialogue, selected by a fixed hash after excluding 160 screened questions and eight development items. The conversations had appeared in earlier retrieval experiments. Median packet sizes were 662 bytes for full search and 676 bytes for recent-half search. GPT-6.1 Sol answered in tool-free batches. Fresh Claude Opus 5.5 sessions graded answers against the reference without arm names or passages.

| Availability of annotated turn | Both correct | Recent only | Full only | Both wrong |
|:--|--:|--:|--:|--:|
| Both search domains (44 questions) | 28 | 1 | 0 | 15 |
| Full domain only (36 questions) | 1 | 0 | 10 | 25 |
| All 80 questions | 29 | 1 | 10 | 40 |

Table 2. Paired published judgments. All ten full-search gains recovered the annotated turn from before the recent-half cutoff. In the 44 questions with the turn available to both selectors, older matches displaced useful evidence in one case.

Recent-half search yielded 30/80 correct answers, full search 39/80. The paired difference was +11.25 percentage points (95% percentile interval +2.5 to +20.0, 10,000 samples of ten whole dialogues with replacement). Omitting one dialogue at a time gave differences between +8.33 and +13.89 points. A separately blinded packet review examined three full-search gains and the one loss. The winning packets supported the answers in all four. Two earlier diagnostic panels gave 13 versus 13 correct on 23 questions and 12 versus 18 on 40. The 23-case panel was selected using retrieval outcomes and consumed all five known cases with evidence only in the shorter packet. The 40-case panel therefore inherited a potentially favorable remaining pool. The final panel excluded all screened questions before ranking. [Published panel and protocol](https://github.com/tommac/contextless/tree/c6f5687810a324de3fdbb0e24d9f7cffe5293f36/docs/experiments/answer_pairs/fresh)

The original private Atlas study used questions requiring dispersed evidence from two conversations. On 120 follow-up questions, notes plus paragraph retrieval raised the reported mean passage score from 0.672 to 0.762 against a large search packet, with gains of 0.119 and 0.047 in the two conversations. An earlier 30-question primary comparison of a heuristic turn index against search gave −0.001. In a separate 119-pair live-engine comparison, enabling the note map raised mean passage score from 0.706 to 0.882 while approximately doubling mean input tokens (28,984 to 58,517). The private judgment rows and exact partial-credit aggregation were unavailable for reanalysis. These are exploratory passage scores for those conversations. [Private study protocol and aggregate record](https://github.com/tommac/contextless/blob/c6f5687810a324de3fdbb0e24d9f7cffe5293f36/docs/CONTEXT-COMPILER.md#2f-the-confirming-test-of-2026-11-25-the-map-in-live-packets)

## 4. Which saved answers need review?

### 4.1 Original note and ledger experiments

An Atlas study gave a model eight pairs of otherwise identical notes and addresses. Each address led to a source that confirmed the note in one world and corrected it in the other. A single opening decision applied to both worlds in each of two repeats. A supported answer had to choose the correct option and quote a source substring containing the frozen support anchor, within 16 words. Voluntary reopening produced one supported corrected answer in 16 corrected-world observations. Mandatory reopening produced 16/16 and also supported all 16 confirming-world answers. The unit of independent content was eight paired notes. In a separate regression, an indexer supplied with scripted supersession links reopened all eight newly amended paragraphs and preserved eight pre-amendment and eight neighboring controls. That regression assumes correct links. [Original note study](https://github.com/tommac/contextless/tree/c6f5687810a324de3fdbb0e24d9f7cffe5293f36/examples/atlas-reopen)

The original structured test appended 180 rows from Go 1.26 to 334 change-file rows from Go 1.24 and 1.25 [7]. The 1,128 saved queries evaluated exact entry presence or per-package unique-entry counts, either current or through Go 1.25. Saving predicates found all 204 changed answers with zero unnecessary reopens. Reopening every current question for an affected package found all 204 and reopened 198 unchanged answers. Watching existing citation bytes found zero because the old rows were immutable. An independently written parser reproduced the identities and before/after values for all 180 changed occurrence queries and 24 counts. The retrospective workload included every eligible key. It measures lookup in specified change files and supplies no measure of free-text predicate extraction.

### 4.2 Dated engine comparison on controlled service updates

The new fixture registered questions about three settings in each of two environments (canary and staging). Each question had a live receipt and a receipt pinned to the initial snapshot. Eight predeclared update texts crossed these 12 receipts to give 96 observations: six changed live answers, 42 unchanged live answers, and 48 historical controls. Updates included two environments using the same key, a declared setting alias, a newly present setting that changed an absence claim, a restatement, hypothetical and negated language, and simultaneous changes. Gold live changes were specified before running the later watcher and prototype. A subsequent retrospective comparison ran the identical alert harness against the paper's public revision `c6f5687` and the December 5 engine revision `f875c4c`.

| Selection method | Changed found / 6 | Unnecessary reviews | Review bytes |
|:--|--:|--:|--:|
| Paper engine revision | 0 | 0 | 0 |
| December 5 engine revision | 4 | 5 | 487 |
| BM25 over live receipts | 6 | 28 | 1,798 |
| Prototype, explicit scope | 5 | 0 | 275 |
| Prototype, explicit scope and declared alias | 6 | 0 | 324 |
| Review every live receipt | 6 | 42 | 2,502 |

Table 3. The review-byte model reads each flagged old excerpt and the complete new turn, without sharing reads between receipts. It excludes index preparation and model computation. All listed selection methods preserved all historical controls.

The December 5 watcher matched a changed value to a cited assertion, but alerted five times across environment boundaries. Its two misses involved an alias and a newly present setting. The prototype uses the production key parser followed by explicit namespace matching, absence handling and a declared alias. For example, the old passage “Canary: pool_size=20.” remains available at bytes [0, 21) of the original turn, and “Canary: pool_size=64.” is independently verifiable at [0, 21) of the new turn. The live canary receipt can be reopened while the earlier snapshot and the staging receipt remain current for their respective questions. Reliable scope metadata and the alias are supplied inputs. Six controlled positives provide limited information about the frequency and diversity of operational changes.

## 5. Transfer to real time-zone releases

The IANA time-zone database records civil-time changes that can alter what a previously scheduled local appointment means in UTC [14, 15]. For each consecutive release pair, we considered canonical locations present in both inventories. The registered times were quarterly historical noons on the fifteenth from 1900 through the year before release, and 18 monthly noons on the fifteenth after the release month. Let $f_v(z,t)$ be the UTC instant for local time $t$ in zone $z$ under release $v$, with fold zero for ambiguous times. A saved appointment changes when the time is valid under both snapshots and $f_{v+1}(z,t) \ne f_v(z,t)$. A release/location pair is positive when at least one registered appointment changes. These are synthetic appointment schedules over real source amendments.

The development cohort comprised 34 already-scored transitions. Each selector could emit at most 4,096 serialized referral bytes per release. BM25 searched the new bulletin using the old inventory. The rule selector parsed both versions of the source programs governing each zone and compared their behavior near the calendar of registered noons. A third method consumed both compiled TZif snapshots. It divided the local time axis at offset transitions and intersected intervals of changed UTC conversion with the registered times. Direct enumeration of valid conversions supplied the reference. The reference and the interval computation share the same compiled inputs and CPython time-zone semantics.

The first confirmation used all 21 consecutive transitions within the 2016–18 release sequence. After that test, its labels joined development data for one new bulletin selector. The second confirmation used all 16 consecutive transitions within the 2014–15 sequence. Rankings were sealed before compiling each confirmation's labels. The source selector remained frozen across both. Testing earlier releases measures transfer across editorial and rule-writing conventions. Location labels and appointment times sharing a rule are correlated.

| Confirmation | Method | Found | Missed | Unnecessary reviews | Outside inventory |
|:--|:--|--:|--:|--:|--:|
| 2016–18 | Bulletin BM25 | 62 | 11 | 881 | 1 |
| 2016–18 | Source rules | 73 | 0 | 2 | 0 |
| 2014–15 | Bulletin BM25 | 69 | 2 | 717 | 50 |
| 2014–15 | Source rules | 71 | 0 | 0 | 50 |

Table 4. The outside-inventory referrals consumed referral bytes but had no outcome under the definition of a positive pair. An unnecessary review refers to an eligible location whose UTC values stayed constant throughout the registered schedule.

Across 37 transitions the source method found 144/144 changed pairs, versus 131/144 for BM25, and reduced unnecessary eligible-location reviews from 1,598 to two. The two concerned Azores and Madeira in 2017a. Removing any one release from the first cohort preserved a net improvement over BM25 of 4–11 changed locations, and removing any one from the second preserved a gain of 1–2. The rule selector processed 14.81 MB and 10.46 MB of distinct uncompressed rule text in the two cohorts. The new bulletin sections totaled 56,948 and 39,702 bytes respectively.

The original bulletin-only winner recovered 96/96 changed locations on development and only 23/73 on the first confirmation. It missed historical section wording such as “time stamps.” The revised bulletin selector used historical heading variants and per-paragraph score drops. It reached 165/169 across the 55 previously scored transitions, versus 155/169 for BM25. On the second untouched cohort it recovered 65/71 versus 69/71 and made 287 versus 717 unnecessary reviews. A 2024 geographic glossary gave it retrospective place-name information. Each of the original text, rule-source, and revised text searches ended after at least five successive candidate variants failed to improve the development objective of maximizing changed pairs, then minimizing unnecessary reviews, then maximizing future dates recovered.

### 5.1 Verification cost

The compiled interval comparison recovered all 4,677 affected release/location/time observations among 6,205,674 registered observations, with 806 future changes and 3,871 historical changes. Checking file-byte inequality alone left 214,336 dates to inspect. For example, release 2014b moved an April 15 noon in Simferopol from 09:00 UTC to 08:00 UTC. Direct conversions exposed a one-second boundary error in the first interval implementation at the end of an explicit 1991 Ashgabat transition. After repair, interval verification agreed with enumeration on both cohorts. A separate eight-zone test covered 14,112 instants around discontinuities and elsewhere, including 1,225 gaps and 402 ambiguous instants. Newly created and retired locations, conversions invalid in either release, and dates between scheduled noons were outside the main outcome.

In the 2016–18 cohort, a direct verifier cached decoded files, skipped pairs with equal offsets, and checked both round trips for validity when offsets differed. BM25 plus the verifier took a median 0.197 s in fresh processes, read 1,886 compiled files, and found 62/73 changed pairs. Rule selection plus the same verifier took 0.555 s, read 150 compiled files and found all 73. A full local scan took 0.363 s, read 14,434 compiled files and found all 73. These are medians of three fresh processes after common inventory preparation and compilation, with an uncontrolled operating-system cache. The rule result illustrates a trade-off between source analysis time and downstream file reads.

A separate comparison reused the same 337 byte-unequal pairs across 27 disjoint noon schedules. For one schedule, direct conversion took 0.015 s including decoder setup, against 0.249 s to build and query the interval index. For 27 schedules, the totals were 0.306 and 0.258 s, with agreement on all 38,755 affected appointment identities. The median cumulative timing curves crossed at schedule 23. Common preparation took an additional 1.31 s. The crossover depends on hardware, data, and how often different saved queries use the same source changes.

## 6. Fresh reader tests

### 6.1 Repeated inference on the published natural questions

Regenerating the 80 questions against the later implementation reproduced all 160 recent-half and full-search packet records from the publication. We ran a fresh, tool-free GPT-6.1 Sol reader on each of the 80 full-search inputs with the original instruction. Each batch contained up to four questions, drawn from different dialogues. No source changed in this experiment. The published Claude Opus 5.5 judge reached its subscription limit before returning any new verdict. Before grading, we recorded a substitution, calibrated the JSON output format on a nonstudy item, and chose GPT-6.2 Astra at high reasoning effort. The same judge scored the archived and fresh answers in shuffled batches, given the question, reference and proposed answer without the source, model or arm label. Identical triples received the same verdict. This is same-provider grading by a different model.

Of the 80 fresh answer strings, 55 exactly matched the archived strings. The original judge marked 39 archived answers correct. The common judge marked 38 of those answers correct and agreed with the original judge on 79/80 archived verdicts. Applying that common judge to the fresh outputs also gave 38/80, with the same 38 cases correct and the same 42 cases incorrect. The observed paired difference was zero. The 10,000-draw whole-dialogue bootstrap therefore returned zero at both percentile bounds. This is a repeat on fixed questions with one saved generation per input. It gives no estimate of disagreement on new questions or across independent generations. [Original answer panel](https://github.com/tommac/contextless/tree/c6f5687810a324de3fdbb0e24d9f7cffe5293f36/docs/experiments/answer_pairs/fresh) · [New study, protocols and case records](https://github.com/tommac/contextless/releases/tag/paper-2612.00022-v2)

### 6.2 Counterfactual updates to natural questions

We selected two questions per dialogue by a fixed hash from panel items whose full packet contained the originally annotated turn. For each of the 20 questions we authored a later record explicitly stating a different value. Each question had three matched worlds. A same-account update changed the current reference answer. A same-slot update in an unrelated account left the original answer correct. A same-account update after a historical cutoff also left the original answer correct. Ten questions used a predeclared alias. For example, one new record gave Hozier as Melanie’s preferred musician. This was an intervention on a question from LoCoMo. The released dialogue retained its original text.

The five policies were a frozen old packet, the published watcher, the December 5 watcher, a prototype matching account, slot or alias and cutoff, and always opening the new record. The actual watchers received the original question, a cited assertion with a slot and version, and the authored update with its metadata. All readers saw the question's account and time scope. Opening brought the labeled new note to the front and retained up to three of the four old excerpts within the same 2,400-byte cap. Thus opening also changed the mix of original evidence. The slot metadata and informative correction text were supplied by construction. The watched inputs and routing decisions were frozen before reader inference for this panel.

Across 20 questions, three worlds and five policies, 300 policy outcomes reduced to 100 distinct question/packet inputs. Each received one fresh GPT-6.1 Sol answer. Identical input pairs shared that answer. The same blind GPT-6.2 Astra rubric graded 102 distinct question/reference/answer triples, reusing the verdict for identical triples. These paired outcomes arise from 20 question stems in ten dialogues.

| Policy | Updated / 20 | Other account / 20 | Historical / 20 | Total / 60 | Unnecessary opens |
|:--|--:|--:|--:|--:|--:|
| Frozen old packet | 0 | 15 | 16 | 31 | 0 |
| Published watcher | 20 | 16 | 16 | 52 | 20 |
| December 5 watcher | 20 | 16 | 16 | 52 | 20 |
| Scoped slot and alias | 20 | 15 | 16 | 51 | 0 |
| Always open | 20 | 16 | 16 | 52 | 40 |

Table 5. Counts of correct final answers under counterfactual amendments. Unnecessary opens refer to the 40 control worlds in which the reference answer stayed the same. A control may still be answered differently when a new passage displaces old evidence.

Access to the scoped correction increased accuracy from 31/60 to 51/60, a paired gain of 20 answers or 33.3 percentage points. All 20 gains occurred in the changed worlds. Every dialogue contributed the same net gain of two among six trials, so whole-dialogue resampling returned 33.3 points at both percentile bounds. This reflects the balanced construction. The dated watchers took identical routes and received identical answers and verdicts on all 60 trials. Both opened all 20 unrelated updates and respected all 20 historical cutoffs. The scoped policy avoided every unrelated open. Relative to the December 5 watcher on the unrelated-account controls it gained one correct answer and lost two, for a net difference of one fewer. Always opening and the two dated watchers tied in aggregate, although always opening changed two historical verdicts, one in each direction.

Total delivered evidence, summed across the 60 trials of each policy and before deduplication, was 45,006 bytes for frozen packets, 43,848 for each dated watcher, 44,337 for scoped routing and 43,179 for always opening. An open could reduce bytes by replacing a longer excerpt. Fewer opens therefore need not reduce total packet length. Reader and judge outputs, policy decisions and packet hashes are included with the revision. The supplied schema, informative authored records and selection for originally retrievable evidence limit transfer to spontaneous corrections in conversational prose.

## 7. Interpretation and reproducibility

A change in retrieval coverage, a review notification, and a corrected answer describe three different outcomes. The original LoCoMo comparison isolates access to older conversation evidence at a fixed reading ceiling. The dated watcher comparison identifies a change in alerting on the same service fixture. Both implementations used the informative amendments equally well on the constructed LoCoMo worlds. The extra scope information saved unrelated opens and yielded one fewer correct answer than either watcher over 60 trials. Repeated inference on the original unamended questions yielded zero paired score changes under a common judge. IANA supplies real versions and a mechanical check of every registered conversion. Its strongest selector reads upstream rule text that a bulletin-only method does not receive. None of the synthetic fixtures estimates the rate of silent corrections in ordinary conversation. Population claims about general assistants require more conversations, natural changes and additional independent readers.

The [revision artifacts](https://github.com/tommac/contextless/releases/tag/paper-2612.00022-v2) accompany the article. The historical checks recount all six LongMemEval arms from case records, replay the original blind LoCoMo verdicts, and rederive the exact Go ledger results. A standalone LoCoMo rerank reproduced all 1,533 included cases and 453 exclusions, and the reader packet replay regenerated all 160 original packets. Fresh compilations reproduced both sets of IANA candidate rankings byte for byte and all deterministic confirmation metrics. Hardware timings are descriptive. The original certXiv TCB-2 job ran the two synthetic Atlas panels at `c6f5687`. The job's scope was that historical replay. [Original certXiv job](https://certxiv.org/api/v1/jobs/job-c7684410855d)

The earlier exploratory design-synthesis study yielded 26.11% held-out cache hits for revisions with labeled notes and 26.22% for free revisions on the same 54 traces (paired difference −0.11 points, 95% interval −1.26 to +0.89). This measures executable cache policy behavior. It offers no basis for inferring that proposing or reopening a design improves conversational answers. [Trace study](https://github.com/tommac/contextless/tree/c6f5687810a324de3fdbb0e24d9f7cffe5293f36/examples/obsidian/creativity-transfer)

**Data and code.** The manuscript is licensed under CC BY 4.0. LoCoMo dialogue and derived outcome material are subject to the upstream CC BY-NC 4.0 license. The historical supplement records the limits of the private Atlas aggregates. The corpus, source licenses and public code have independent terms. [Public ContextlessAI source](https://github.com/tommac/contextless) · [LoCoMo license](https://github.com/snap-research/locomo/blob/3eb6f2c585f5e1699204e3c3bdf7adc5c28cb376/LICENSE.txt)

**AI and editorial disclosures.** OpenAI Codex assisted in preparing the manuscript, experiments, and replays. GPT-6.1 Sol, Claude Opus 5.5 and Claude Sonnet 5.5 supplied recorded answers or judgments in the earlier studies. Tom Maciejewski is responsible for this manuscript and is the founding editor of certXiv. The original scorecard used the journal's automated review. For the fresh experiments, GPT-6.1 Sol generated answers and GPT-6.2 Astra graded them in separate blinded sessions. The author remains responsible for the counterfactual records, analysis and interpretation. Independent human editorial handling has not been established. [Journal policy](https://certxiv.org/terms)

## References

1. Packer, C., Wooders, S., Lin, K., Fang, V., Patil, S. G., Stoica, I., and Gonzalez, J. E. *MemGPT: Towards LLMs as Operating Systems.* 2023. [arXiv:2310.08560](https://arxiv.org/abs/2310.08560).
2. Chen, H., Pasunuru, R., Weston, J., and Celikyilmaz, A. *Walking Down the Memory Maze: Beyond Context Limit through Interactive Reading.* 2024. [arXiv:2310.05029](https://arxiv.org/abs/2310.05029).
3. Lee, K.-H., Chen, X., Furuta, H., Canny, J., and Fischer, I. *A Human-Inspired Reading Agent with Gist Memory of Very Long Contexts.* 2024. [arXiv:2402.09727](https://arxiv.org/abs/2402.09727).
4. Liu, N. F., Lin, K., Hewitt, J., Paranjape, A., Bevilacqua, M., Petroni, F., and Liang, P. *Lost in the Middle: How Language Models Use Long Contexts.* TACL 12, 157–173, 2024. [doi:10.1162/tacl_a_00638](https://doi.org/10.1162/tacl_a_00638).
5. Wu, D., Wang, H., Yu, W., Zhang, Y., Chang, K.-W., and Yu, D. *LongMemEval: Benchmarking Chat Assistants on Long-Term Interactive Memory.* ICLR, 2025. [arXiv:2410.10813](https://arxiv.org/abs/2410.10813).
6. Maharana, A., Lee, D.-H., Tulyakov, S., Bansal, M., Barbieri, F., and Fang, Y. *Evaluating Very Long-Term Conversational Memory of LLM Agents.* ACL, 2024. [doi:10.18653/v1/2024.acl-long.747](https://doi.org/10.18653/v1/2024.acl-long.747).
7. The Go Authors. *Go 1.26.0 API change files and format.* 2026. [Frozen API directory](https://github.com/golang/go/tree/go1.26.0/api).
8. Liu, Y., and Wang, C. *LiveCtx context selection at query time for long conversational histories.* Discover Computing, 2026. [doi:10.1007/s10791-026-10807-5](https://doi.org/10.1007/s10791-026-10807-5).
9. Chen, J., DeWitt, D. J., Tian, F., and Wang, Y. *NiagaraCQ: A Scalable Continuous Query System for Internet Databases.* SIGMOD, 379–390, 2000. [doi:10.1145/342009.335432](https://doi.org/10.1145/342009.335432).
10. Gupta, A., Mumick, I. S., and Subrahmanian, V. S. *Maintaining Views Incrementally.* SIGMOD, 157–166, 1993. [doi:10.1145/170036.170066](https://doi.org/10.1145/170036.170066).
11. Buneman, P., Khanna, S., and Tan, W.-C. *Why and Where: A Characterization of Data Provenance.* ICDT, 2001. [doi:10.1007/3-540-44503-X_20](https://doi.org/10.1007/3-540-44503-X_20).
12. Budiu, M., Ryzhyk, L., Zellweger, G., Pfaff, B., Suresh, L., Kassing, S., Gyawali, A., Budiu, M., Chajed, T., McSherry, F., and Tannen, V. *DBSP: Automatic Incremental View Maintenance for Rich Query Languages.* The VLDB Journal, 2025. [doi:10.1007/s00778-025-00922-y](https://doi.org/10.1007/s00778-025-00922-y).
13. Poikarayil, O. B., Babu, T. B., Nahhas, A., Mehta, H. D., Baktash, J. A., De Luca, E. W., and Turowski, K. *When Retrieval Is Not Enough: Obsolete Facts in Agent Memory.* 2026. [arXiv:2610.36308](https://arxiv.org/abs/2610.36308).
14. Internet Assigned Numbers Authority. *Time Zone Database release archives.* [IANA releases](https://data.iana.org/time-zones/releases/).
15. Internet Engineering Task Force. *The Time Zone Information Format (TZif).* RFC 9636, 2024. [RFC 9636](https://www.rfc-editor.org/rfc/rfc9636.html).
