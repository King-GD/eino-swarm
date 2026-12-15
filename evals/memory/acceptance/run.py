"""Freeze and schedule historical transfer cases. No model is used by unit tests."""
import argparse
import concurrent.futures
from collections import Counter
import json
import random
import subprocess
import time
from pathlib import Path

import changes
import projects
import repairs
import experiment as ex


def suite():
    return [*repairs.cases(), *changes.cases(), *projects.cases(), *changes.sequences()]


def validate(cases):
    counts = Counter(c['category'] for c in cases)
    if counts != dict(repair=8, continuation=6, change=6, multi=5, neutral=5, longitudinal=3):
        raise ValueError('incomplete suite')
    if any(len({c[field] for c in cases}) != len(cases) for field in ('id','origin')):
        raise ValueError('duplicate task or origin')
    excluded = set(subprocess.check_output(['git','log','--format=%H','07dbf788','--',
                    'docs/CONTRACTS.md','docs/FEATURES.md'],cwd=ex.ROOT,text=True).splitlines())
    for c in cases:
        if c['origin'] in excluded or c['origin'][:8] in set('890e15a6 613adc28 5d34235a d0867c67 21609301 01ce620d'.split()):
            raise ValueError('prior calibration task')
        subprocess.run(['git','merge-base','--is-ancestor',c['origin'],'07dbf788'],cwd=ex.ROOT,check=True)
        if len(c.get('prelude',[])) != (4 if c['category']=='longitudinal' else 0):
            raise ValueError('incomplete transfer')


def schedule(cases):
    rng = random.Random(121407)
    out = []
    for repeat in range(1,4):
        order = list(enumerate(cases))
        rng.shuffle(order)
        for i,case in order:
            offset = (i+repeat)%3
            for arm in ('ABC'*2)[offset:offset+3]:
                out.append((case['id'], arm, repeat))
    return out


def trial_path(out, key):
    name, arm, rep = key
    return out/'runs'/name/str(rep)/arm


def source_hashes():
    files = [ex.HERE/name for name in ('experiment.py','run.py','repairs.py','changes.py','projects.py','PROTOCOL.md')]
    files.extend(Path(mod.__file__) for mod in (ex.harness,ex.gateway,ex.metrics,ex.study,ex.protocol))
    files.append(ex.ROOT/'tools/project_history_eval.py')
    return {str(f.relative_to(ex.ROOT)):ex.protocol.file_digest(f) for f in files}


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('directory',type=Path)
    parser.add_argument('--provider',required=True)
    parser.add_argument('--jobs',type=int,default=9)
    parser.add_argument('--resume',action='store_true')
    args = parser.parse_args()
    out = args.directory.resolve()
    cases = suite()
    validate(cases)
    by_id = {c['id']:c for c in cases}
    provider = ex.metrics.extract_provider(ex.harness.DEFAULT_CONFIG.read_text(),args.provider)
    binaries = {a:out.parent/('C' if a=='C' else 'A') for a in 'ABC'}
    order = schedule(cases)
    manifest = dict(schedule=order,provider=args.provider,model=provider['model'],
                    binaries={a:ex.protocol.file_digest(p) for a,p in binaries.items()},
                    source=source_hashes(),cases=ex.protocol.digest(cases))
    if args.resume:
        if json.loads((out/'manifest.json').read_text()) != json.loads(json.dumps(manifest)):
            raise ValueError('frozen experiment differs')
    else:
        out.mkdir(mode=0o700,parents=False,exist_ok=False)
        ex.save(out/'manifest.json',manifest)
        ex.save(out/'tasks.json',cases)
        for file in manifest['source']:
            ex.protocol.private_write(out/'sources'/file, (ex.ROOT/file).read_bytes())
    def execute(key):
        c,a,r = key
        path = trial_path(out,key)
        if path.exists():
            raise ValueError('incomplete attempt needs inspection')
        return ex.measure(by_id[c],a,r,binaries[a],provider,path)
    waiting = []
    for key in order:
        d = trial_path(out,key)
        if d.exists():
            prior = json.loads((d/'result.json').read_text())
            if not prior['cleanup'] or prior['error']:
                raise ValueError('prior integrity problem')
        else:
            waiting.append(key)
    print('frozen',ex.protocol.digest(manifest),'runs',len(order),'remaining',len(waiting),flush=True)
    queued = iter(waiting)
    with concurrent.futures.ThreadPoolExecutor(max_workers=args.jobs) as pool:
        active = set()
        def replenish():
            key = next(queued,None)
            if key:
                active.add(pool.submit(execute,key))
        for _ in range(args.jobs):
            replenish()
        while active:
            done, active = concurrent.futures.wait(active,return_when=concurrent.futures.FIRST_COMPLETED)
            for fut in done:
                r = fut.result()
                print(time.strftime('%H:%M:%S'), r['case'],r['arm'],r['rep'],len(r['turns']),r.get('calls'),r.get('tokens'),
                      r.get('transport_errors'),r.get('elapsed'),r['cleanup'],flush=True)
                if not r['cleanup'] or r['error']:
                    raise RuntimeError('stop for inspection of '+r['case'])
                replenish()


if __name__ == '__main__':
    main()
