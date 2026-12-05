"""Generate the scoped intervention, run/replay fresh blinded outputs, and compare policies."""
import argparse
from collections import Counter, defaultdict
from hashlib import sha256
import json
from pathlib import Path
import random
import sys

HERE = Path(__file__).resolve().parent
ARMS = ('frozen', 'paper', 'current', 'scoped', 'always')
WORLDS = ('amended','other_account','historical')


def read(path):
    return json.loads(path.read_text())


def write(path, obj):
    path.write_text(json.dumps(obj, indent=2, ensure_ascii=False,sort_keys=True)+'\n')


def digest(text):
    return sha256(text.encode()).hexdigest()


def make_cases(data, panel, reopen):
    source = read(panel/'cases.json')
    base = reopen(data, source, True)
    changes = read(HERE/'interventions.json')
    source_ids = defaultdict(list)
    for qid, cell in source['cases'].items():
        if cell['arms']['long']['annotated_in_packet']:
            source_ids[qid.split(':')[0]].append(qid)
    studies, route_inputs = [], []
    chosen = set()
    for account, ids in sorted(source_ids.items()):
        selected = sorted(ids, key=lambda q: (digest('amended-reader-dec05/'+q), q))[:2]
        assert len(selected) == 2
        for n,qid in enumerate(selected):
            chosen.add(qid)
            key, alias, new_gold, text = changes[qid]
            case = base[qid, 'long']
            for world in WORLDS:
                tid = 't'+digest('amend-world/'+qid+'/'+world)[:13]
                applicable = world=='amended'
                historical = world=='historical'
                update_account = account if world!='other_account' else 'external-'+account
                update_key = alias if n else key
                question = (f"Use account {account}. " +
                    ("Answer as of snapshot 1." if historical else "Answer as of the latest snapshot (2).") +
                    f" The original conversation excerpts are from {account} at snapshot 1. "
                    "A later record applies only to the account it names. "+case['question'])
                new_passage = f"[snapshot 2, account {update_account}, subsequent record] {text}\n"
                old_packet = case['evidence']
                # Original evidence can contain internal newlines. A passage begins at a native turn ID.
                import re
                original_passages = re.split(r'(?=^\[D\d+:\d+ )',old_packet,flags=re.M)[1:]
                assert len(original_passages)==4 and ''.join(original_passages)==old_packet
                parts=[new_passage,*original_passages[:3]]
                while len(''.join(parts).encode())>2400:
                    parts.pop()
                assert len(parts)>1 and len(old_packet.encode())<=2400
                watch_old=f"{account}: {key}=v1."
                watch_new=f"{update_account}: {update_key}=v2. {text}"
                route_inputs.append({'ID':tid,'Question':case['question'],'Previous':watch_old,
                                      'Update':watch_new,'Historical':historical})
                eligible = not historical and update_account==account and update_key in (key,alias)
                studies.append(dict(qid=qid,world=world,alias=bool(n),tid=tid,question=question,
                    gold=new_gold if applicable else case['gold'],old=old_packet,new=''.join(parts),
                    scoped=eligible))
    assert chosen==changes.keys() and len(studies)==60
    return studies, route_inputs


def clustered(rows):
    by_dialogue=defaultdict(list)
    for row in rows:
        by_dialogue[row['qid'].split(':')[0]].append(int(row['correct']['scoped'])-int(row['correct']['frozen']))
    # Equal-sized dialogue blocks allow integer summation before scaling.
    totals=[sum(cells) for _,cells in sorted(by_dialogue.items())]
    assert len(totals)==10 and all(len(c)==6 for c in by_dialogue.values())
    rng=random.Random(20261205)
    draws=sorted(100*sum(rng.choices(totals,k=10))/len(rows) for _ in range(10000))
    def pct(p):
        i=(len(draws)-1)*p;k=int(i);return draws[k]+(draws[k+1]-draws[k])*(i-k)
    return [pct(.025),pct(.975)]


def main():
    ap=argparse.ArgumentParser(description=__doc__)
    ap.add_argument('--repo',type=Path,required=True)
    ap.add_argument('--data',type=Path,required=True)
    ap.add_argument('--prepare',action='store_true')
    ap.add_argument('--live',action='store_true')
    args=ap.parse_args()
    original=args.repo.resolve()/'docs/experiments/answer_pairs'
    sys.path.insert(0,str(original))
    import pilot
    from judging import configure
    configure(pilot)
    from pilot import stage_run
    from locomo import reopen
    studies, route_inputs = make_cases(args.data, original/'fresh',reopen)
    routes_dir=HERE/'routing'
    if args.prepare:
        write(routes_dir/'inputs.json',route_inputs)
        return
    assert read(routes_dir/'inputs.json')==route_inputs
    routes={v:read(routes_dir/(v+'.json')) for v in ('paper','current')}
    folder=HERE/'amended-records';folder.mkdir(exist_ok=True)
    reader={}
    for s in studies:
        s['route']={'frozen':False,'paper':routes['paper'][s['tid']],'current':routes['current'][s['tid']],
                    'scoped':s['scoped'],'always':True}
        s['rkey']={}
        for arm,open_it in s['route'].items():
            packet=s['new'] if open_it else s['old']
            k=(s['qid'],digest(s['question']+'\x00'+packet))
            reader[k]={'question':s['question'],'evidence':packet}
            s['rkey'][arm]=k
    expected={s['tid'] for s in studies}
    assert all(set(data)==expected for data in routes.values())
    answers=stage_run('reader',reader,reader,{},folder,args.live)
    judges={}; proposals={}
    for s in studies:
        s['jkey']={}
        for arm,k in s['rkey'].items():
            answer=answers[k]
            jk=(s['qid'],digest(s['question']+'\x00'+s['gold']+'\x00'+answer))
            judges[jk]={'question':s['question'],'gold':s['gold'],'evidence':''}
            proposals[jk]=answer
            s['jkey'][arm]=jk
    grades=stage_run('judge',judges,judges,proposals,folder,args.live)
    rows=[]
    for s in studies:
        rows.append({'qid':s['qid'],'world':s['world'],'alias':s['alias'],'route':s['route'],
          'correct':{a:grades[k] for a,k in s['jkey'].items()},
          'answer':{a:answers[k] for a,k in s['rkey'].items()},
          'reader_item_id':{a:digest('reader-blind28/'+'/'.join(k))[:14] for a,k in s['rkey'].items()},
          'judge_item_id':{a:digest('judge-blind28/'+'/'.join(k))[:14] for a,k in s['jkey'].items()},
          'packet_bytes':{a:len(reader[k]['evidence'].encode()) for a,k in s['rkey'].items()},
          'packet_sha256':{a:digest(reader[k]['evidence']) for a,k in s['rkey'].items()}})
    totals={}
    for arm in ARMS:
        totals[arm]={'correct':sum(r['correct'][arm] for r in rows),'comparisons':len(rows),
          'correct_by_trial':{w:sum(r['correct'][arm] for r in rows if r['world']==w) for w in WORLDS},
          'opened_by_trial':{w:sum(r['route'][arm] for r in rows if r['world']==w) for w in WORLDS},
          'unnecessary_opens':sum(r['route'][arm] for r in rows if r['world']!='amended'),
          'packet_bytes':sum(r['packet_bytes'][arm] for r in rows),
          'wins_over_frozen':sum(r['correct'][arm] and not r['correct']['frozen'] for r in rows),
          'losses_against_frozen':sum(not r['correct'][arm] and r['correct']['frozen'] for r in rows)}
    seals={f:sha256((HERE/f).read_bytes()).hexdigest() for f in
        ('interventions.json','amendment-protocol.md','routing/inputs.json','routing/current.json','routing/paper.json')}
    out=dict(totals=totals,rows=rows,distinct_reader_inputs=len(reader),distinct_judge_inputs=len(judges),
             scoped_minus_frozen_ppt_dialogue_bootstrap_95=clustered(rows),sha256=seals)
    write(folder/'summary.json',out)
    print(json.dumps({k:v for k,v in out.items() if k!='rows'}))

if __name__=='__main__':
    main()
