"""Run identical receipt harnesses against the two historical Git trees."""
import argparse
from hashlib import sha256
import json
import os
from pathlib import Path
import shutil
import subprocess
from tempfile import TemporaryDirectory, gettempdir
from zipfile import ZipFile

HERE=Path(__file__).resolve().parent
REVS={'paper':'c6f5687810a324de3fdbb0e24d9f7cffe5293f36','current':'f875c4c75eb0cd0e94dfaf072c87bb8798bf551a'}


def main():
    ap=argparse.ArgumentParser(description=__doc__)
    ap.add_argument('--paper',required=True,type=Path)
    ap.add_argument('--current',type=Path,help='optional checkout containing the compared revision')
    ap.add_argument('--supplement',type=Path,default=HERE.parents[1]/'amendment-supplement.zip')
    ap.add_argument('--create',action='store_true')
    args=ap.parse_args()
    for name,rev in REVS.items():
        use_patch = name == 'current' and not args.current
        repo=args.paper if use_patch else getattr(args,name)
        if use_patch:
            rev=REVS['paper']
        with TemporaryDirectory(prefix='receipt-reader-revision-') as folder:
            dest=Path(folder)
            p=subprocess.Popen(['git','-C',str(repo),'archive',rev],stdout=subprocess.PIPE)
            subprocess.run(['tar','-xf','-','-C',str(dest)],stdin=p.stdout,check=True)
            p.stdout.close()
            if p.wait():
                raise ValueError('Git source archive failed')
            if use_patch:
                with ZipFile(args.supplement) as z:
                    patch=z.read('receipt-implementation.patch')
                    if sha256(patch).hexdigest()!='c31113ff79f0a36f0006d0470ac8943ad2609c566ad5cb55ed5cb3cbf3466a1c':
                        raise ValueError('receipt implementation patch digest mismatch')
                    manifest=json.loads(z.read('implementations.json'))
                subprocess.run(['git','apply','--whitespace=nowarn','-'],input=patch,cwd=dest,check=True)
                for relative,digests in manifest['files'].items():
                    if sha256((dest/relative).read_bytes()).hexdigest()!=digests['after']:
                        raise ValueError('reconstructed watcher digest mismatch')
            shutil.copyfile(HERE/'main.go',dest/'reader_routes.go')
            env=dict(os.environ,GOPROXY='off')
            env.setdefault('GOCACHE',str(Path(gettempdir())/'contextless-review-go-cache'))
            raw=subprocess.check_output(['go','run','reader_routes.go'],input=(HERE/'inputs.json').read_bytes(),cwd=dest,env=env)
            result=json.loads(raw)
        final=HERE/(name+'.json')
        if args.create:
            final.write_text(json.dumps(result,indent=2,sort_keys=True)+'\n')
        elif result!=json.loads(final.read_text()):
            raise ValueError(name+' mismatch')
        print(name,sum(result.values()),len(result))
if __name__=='__main__':
    main()
