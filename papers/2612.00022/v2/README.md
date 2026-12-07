# ContextlessAI and the retrieval of evidence from long conversations

Tom Maciejewski · December 5, 2026 · [ORCID](https://orcid.org/0009-0004-5702-5302) · [certXiv article](https://certxiv.org/abs/certxiv:2612.00022) · [Versioned release](https://github.com/tommac/contextless/releases/tag/paper-2612.00022-v2)

Read the [manuscript](manuscript.pdf) or the [Markdown source](manuscript.md). The bibliography is available as [BibTeX](references.bib).

## Reproduce the results

From the repository root, run the offline check with Python 3.12 or later.

```sh
python3 -I -B papers/2612.00022/v2/verify_reader.py
```

The check recounts the recorded outcomes. The reader experiment contains the frozen protocols, authored interventions, model responses, blind verdicts and per-question results. The two smaller archives preserve the reproduction layout used by each earlier study.

| Material | What it covers |
|---|---|
| [Reader records and methods](experiment/) | Fresh answers on the published 80-question panel, a common-judge comparison, and controlled changes applied to 20 published conversation questions |
| [Original benchmark supplement](original-benchmark-replay.zip) | Historical LoCoMo and LongMemEval measurements, exact Go release-file predicates, case diagnostics and Atlas samples |
| [Amendment supplement](amendment-supplement.zip) | A public-base reproduction of both dated watchers and the scoped prototype, two held-out historical time-zone cohorts, input hashes, timings and upstream download instructions |

The original LoCoMo dialogue data must be obtained from its [pinned upstream release](https://github.com/snap-research/locomo/tree/3eb6f2c585f5e1699204e3c3bdf7adc5c28cb376). The study uses the original source references to rebuild packets. Running the recorded checks requires no model subscription. Live model calls require separately authenticated access to the named providers.

To rebuild the PDF with Pandoc and Typst, run the following commands in this directory.

```sh
pandoc manuscript.md -f markdown -t typst --standalone -o manuscript.typ
typst compile manuscript.typ manuscript.pdf
```

## Attribution

The manuscript is licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). LoCoMo is the work of Maharana and colleagues. The upstream LoCoMo license applies to its data and derived benchmark materials, including answers in these records. Study code follows this repository's Apache 2.0 license. The archived Go and other third-party inputs keep their own notices. The supplementary protocols disclose the use of automated readers and judges, and the paper discloses the author's editorial relationship to certXiv. [LoCoMo license](https://github.com/snap-research/locomo/blob/3eb6f2c585f5e1699204e3c3bdf7adc5c28cb376/LICENSE.txt)
