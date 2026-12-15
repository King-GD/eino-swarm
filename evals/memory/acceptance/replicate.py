"""Disjoint confirmation and complete-block sensitivity replay. See INTEGRITY.md."""
import argparse
from collections import Counter
from concurrent.futures import ThreadPoolExecutor, wait, FIRST_COMPLETED
from pathlib import Path
import subprocess

import audit
import experiment as ex
import reserve_changes
import reserve_projects
import reserve_repairs
import run


def reserve():
    return [*reserve_repairs.cases(), *reserve_changes.cases(), *reserve_projects.cases()]


def reserve_sources():
    files = ["reserve_changes.py","reserve_projects.py","reserve_repairs.py",
             "INTEGRITY.md","statistics_pair.py","replicate.py","audit.py"]
    return {**run.source_hashes(),**{str((ex.HERE/f).relative_to(ex.ROOT)):ex.protocol.file_digest(ex.HERE/f)
                                   for f in files}}


def freeze(out):
    cases=reserve()
    original=run.suite()
    audit.require(Counter(c['category'] for c in cases) ==
                  Counter(c['category'] for c in original if not c.get('prelude')),'unmatched strata')
    audit.require(len(set(c['origin'] for c in cases+original))==63,'reused source')
    run.validate(cases+[c for c in original if c.get('prelude')])
    for task in cases:
        subprocess.run(['git','cat-file','-e',task['origin']+'^{commit}'],cwd=ex.ROOT,check=True)
    manifest = dict(cases=ex.protocol.digest(cases),source=reserve_sources(),schedule=run.schedule(cases))
    out.mkdir(mode=0o700,exist_ok=False)
    ex.save(out/'tasks.json',cases)
    ex.save(out/'lock.json',manifest)
    for name in manifest['source']:
        ex.protocol.private_write(out/'sources'/name,(ex.ROOT/name).read_bytes())
    return manifest


def select_triplets(schedule,flags,initial):
    chosen = {(case,rep) for case,_,rep in schedule[:initial]}
    for case,arm,rep in schedule:
        if flags.get(f"{case}.{arm}.{rep}"):
            chosen.add((case,rep))
    return [row for row in schedule if (row[0],row[2]) in chosen]


def validate_source(root):
    original=audit.load(root/'manifest.json')
    for name,digest in original['source'].items():
        audit.require(ex.protocol.file_digest(ex.ROOT/name)==digest,'source changed '+name)
    cases=audit.load(root/'tasks.json')
    audit.require(ex.protocol.digest(cases)==original['cases'],'fixture changed')
    return original,cases


def plan(source,root,mode,provider,candidate):
    original,cases=validate_source(source)
    audit.require(provider['model']==original['model'],'route model changed')
    if mode=='reserve':
        locked=audit.load(root/'lock.json')
        cases=audit.load(root/'tasks.json')
        audit.require(reserve_sources()==locked['source'],'holdout harness changed')
        audit.require(ex.protocol.digest(cases)==locked['cases'],'holdout case drift')
        order=locked['schedule']
        code=locked['source']
    else:
        grades=audit.load(source/'grading.json')['summary']
        audit.require(grades['manifest']==ex.protocol.digest(original),'wrong grading record')
        initial=12 if not original.get("confirmation") else 0
        order=select_triplets(original['schedule'],grades['issues'],initial)
        code=reserve_sources()
    return dict(schedule=order,source=code,model=original['model'],provider=original['provider'],
                confirmation=mode=='reserve', sensitivity=mode=='sensitivity',
                origin=ex.protocol.digest(original),cases=ex.protocol.digest(cases),
                binaries={**original['binaries'],'C':ex.protocol.file_digest(candidate)}),cases


def execute(source,root,mode,jobs,candidate):
    original=audit.load(source/'manifest.json')
    provider=ex.metrics.extract_provider(ex.harness.DEFAULT_CONFIG.read_text(),original['provider'])
    if mode=='sensitivity':
        audit.require(ex.protocol.file_digest(candidate)==original['binaries']['C'],'sensitivity changed treatment')
    manifest,cases=plan(source,root,mode,provider,candidate)
    by_id={c['id']:c for c in cases}
    base=source.parent/'A'
    audit.require(ex.protocol.file_digest(base)==manifest['binaries']['B']==manifest['binaries']['A'],
                  'reference binary mismatch')
    if (root/'manifest.json').exists():
        audit.require(audit.load(root/'manifest.json')==manifest,'manifest mismatch')
    else:
        if mode=='sensitivity':
            root.mkdir(mode=0o700,exist_ok=False)
            ex.save(root/'tasks.json',cases)
            for name in manifest['source']:
                ex.protocol.private_write(root/'sources'/name,(ex.ROOT/name).read_bytes())
        ex.save(root/'manifest.json',manifest)
    print(mode,'scheduled',len(manifest['schedule']),ex.protocol.digest(manifest),flush=True)
    def tasks():
        for key in manifest['schedule']:
            dest=run.trial_path(root,key)
            if dest.exists():
                item=audit.load(dest/'result.json')
                audit.require(item['cleanup'] and not item['error'],'cannot skip incomplete trial')
            else:
                yield key,dest
    todo=tasks()
    with ThreadPoolExecutor(max_workers=jobs) as pool:
        active=set()
        while True:
            while len(active)<jobs:
                record=next(todo,None)
                if not record:
                    break
                (case,arm,rep),dest=record
                active.add(pool.submit(ex.measure,by_id[case],arm,rep,candidate if arm=='C' else base,provider,dest))
            if not active:
                return
            done,active=wait(active,return_when=FIRST_COMPLETED)
            for f in done:
                r=f.result()
                print(r['case'],r['arm'],r['rep'],r.get('tokens'),r.get('elapsed'),flush=True)
                audit.require(r['cleanup'] and not r['error'],'incomplete trial')


if __name__=='__main__':
    parser=argparse.ArgumentParser()
    parser.add_argument('action',choices=['freeze','reserve','sensitivity'])
    parser.add_argument('out',type=Path)
    parser.add_argument('--source',type=Path)
    parser.add_argument('--candidate',type=Path)
    parser.add_argument('--jobs',type=int,default=4)
    args=parser.parse_args()
    if args.action=='freeze':
        print('reserve locked', ex.protocol.digest(freeze(args.out.resolve())))
    else:
        execute(args.source.resolve(),args.out.resolve(),args.action,args.jobs,
                args.candidate or (args.source.parent/'C'))
