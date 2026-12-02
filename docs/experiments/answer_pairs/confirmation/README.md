# Four new questions per LoCoMo dialogue

The longer archive produced 18 correct answers in 40 cases. The short archive produced 12. Twelve answers were correct on both lengths, 22 were wrong on both, and six passed only with the longer history. No case passed only with the short archive. The six gains came from three dialogues (two, three and one). Resampling the ten complete dialogues yielded a 95% bootstrap interval of **0 to +32.5 percentage points** around the observed +15-point difference. The reversal rate was 15% with a 95% interval of 0–32.5%.

This panel used four cases per dialogue selected by a new hash of the question ID, frozen before any of its reader answers. The first experiment had already reserved 23 of the original 160 eligible cases, including every one of the five whose annotated turn was retrieved only from the shorter archive. Sampling from the remaining 137 can therefore underrepresent shorter-archive wins. The two panels answer different questions. They cannot establish a typical archive-length gain or flip rate on LoCoMo.

In three blind evidence reviews, the shorter packet was insufficient and the reader declined to answer. The longer packet supported the reference in all three. For example, a short packet about a healthier diet omitted the detail that Sam took a cooking class. The longer packet recovered that specific source. Two other recoveries established the month of an event and the location of a first meeting. These are sampled diagnoses from fresh sessions of the judge model family.

Both arms ran the same Go ranker and four-excerpt budget. The models answered 80 cells in 20 batches, graded them in 20 fresh batches, and inspected evidence in two additional batches. Accepted telemetry (input/output tokens) totaled 139,091/1,938 for answering, 21,417/2,230 for grading and 4,178/990 for audit. Source attribution and non-commercial terms are in the [main report](../README.md).

## Replay

Use the pinned LoCoMo file and the setup in the [first experiment](../README.md). From the repository root:

```sh
study=docs/experiments/answer_pairs
python3 "$study/pilot.py" "$work/locomo10.json" "$study/confirmation/recorded" --confirmation
python3 "$study/locomo.py" "$work/locomo10.json" "$work/confirmation-cases.json" --confirmation
cmp "$work/confirmation-cases.json" "$study/confirmation/cases.json"
```

[Prospective rules](protocol.md) · [Stored case selection and evidence digests](cases.json) · [Every answer reversal, audit finding and dialogue-level count](recorded/report.json)
