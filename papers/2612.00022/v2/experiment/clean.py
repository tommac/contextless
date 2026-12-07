"""Reopen, read and blind-grade the published full-history panel."""
import argparse
from pathlib import Path
import json
import sys
import hashlib
import random
from judging import configure, JUDGE

HERE = Path(__file__).resolve().parent


def interval(old,current):
    rng=random.Random(20261205)
    ds=sorted({q.split(':')[0] for q in old})
    effects=[sum(int(current[q])-int(old[q]) for q in old if q.startswith(d+':'))/8 for d in ds]
    draws=sorted(sum(rng.choices(effects,k=10))/10*100 for _ in range(10000))
    def pct(p):
        i=(len(draws)-1)*p; k=int(i); return draws[k]+(draws[k+1]-draws[k])*(i-k)
    return [pct(.025),pct(.975)]


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument('--repo', type=Path, required=True)
    ap.add_argument('--data', type=Path, required=True)
    ap.add_argument('--records', type=Path, default=HERE / 'clean-records')
    ap.add_argument('--live', action='store_true')
    ap.add_argument('--calibrate',action='store_true')
    args = ap.parse_args()
    original = args.repo.resolve()/'docs/experiments/answer_pairs'
    sys.path.insert(0, str(original))
    import pilot
    from pilot import read, write, stage_run
    from locomo import reopen
    from pairs import compare
    configure(pilot)
    if args.calibrate:
        cal=pilot.subscription_adapter.call({'instructions':'For ID check, return the word ready.','items':{'check':{}}},JUDGE)
        if cal['answers']!={'check':'ready'}:raise ValueError('judge calibration failed')
        write(HERE/'judge-calibration.json',cal);print(cal['model'],'ready');return
    panel=original/'fresh'
    cases_all=reopen(args.data,read(panel/'cases.json'),True)
    cases={k:v for k,v in cases_all.items() if k[1]=='long'}
    args.records.mkdir(parents=True,exist_ok=True)
    answers=stage_run('reader',cases,cases,{},args.records,args.live)
    archive=read(panel/'recorded/batches.json')
    old_ans=stage_run('reader',cases_all,cases_all,{},panel/'recorded',False,archive)
    original_v={q:v['long'] for q,v in read(panel/'recorded/report.json')['selected_correctness_by_case'].items()}
    jcases={};prop={};lookup={}
    for k,c in cases.items():
        for name,a in [('recorded',old_ans[k]),('fresh',answers[k])]:
            jk=(k[0],hashlib.sha256((c['question']+'\x00'+c['gold']+'\x00'+a).encode()).hexdigest())
            jcases[jk]=c;prop[jk]=a;lookup[(k[0],name)]=jk
    folder=args.records/'common-judge';folder.mkdir(exist_ok=True)
    verdicts=stage_run('judge',jcases,jcases,prop,folder,args.live)
    old={q:verdicts[lookup[q,'recorded']] for q in original_v}
    new={q:verdicts[lookup[q,'fresh']] for q in original_v}
    assert len(new)==len(old)==80 and sum(original_v.values())==39
    summary={'paper_original_judge':sum(original_v.values()),'paper_common_judge':sum(old.values()),
             'fresh_common_judge':sum(new.values()),'total':80,'judge':JUDGE,'distinct_judge_items':len(jcases),
             'matched_common_judge':compare(old,new),'matched_grader_on_archived_answers':compare(original_v,old),
             'common_judge_paired_difference_ppt_dialogue_bootstrap_95':interval(old,new),
             'original_judge_correct':original_v,'archived_rejudged_correct':old,'fresh_correct':new,
             'fresh_answers':{q:a for (q,_),a in answers.items()},
             'protocol_digests':{f:hashlib.sha256((HERE/f).read_bytes()).hexdigest() for f in
                                  ('base-protocol.md','judge-amendment.md')}}
    summary['judge_item_id']={q:{arm:hashlib.sha256(('judge-blind28/'+'/'.join(lookup[q,arm])).encode()).hexdigest()[:14] for arm in ('recorded','fresh')} for q in original_v}
    write(args.records/'summary.json',summary)
    print(json.dumps({k:v for k,v in summary.items() if k in ('paper_original_judge','paper_common_judge','fresh_common_judge','total','distinct_judge_items')}))
if __name__=='__main__':
    main()
