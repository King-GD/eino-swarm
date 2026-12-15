"""Grade artifacts independently after engine exit, including all failed attempts."""
import argparse
from collections import Counter
import json
from pathlib import Path

import run
import statistics_pair
from experiment import ROOT, metrics, protocol, save


def load(path):
    return json.loads(path.read_text())


def read_markers(traces):
    duplicate = 0
    tools = Counter()
    for trace in traces:
        seen = set()
        for event in trace['events']:
            if event['kind'] != 'tool_call':
                continue
            name, args = metrics.parse_tool_call(event['text'])
            tools[name] += 1
            if name not in {'read', 'read_project_topic', 'skill_view', 'query_history'} or args is None:
                continue
            key = name, protocol.digest(args)
            duplicate += key in seen
            seen.add(key)
    return duplicate, tools


def violations(case, grade):
    if case['category'] not in statistics_pair.CONSTRAINTS:
        return 0
    if 'records.csv' in case['files']:
        n = len(case['files']['records.csv'].strip().splitlines()) - 1
    else:
        n = len(json.loads(case['files']['input.json']))
    details = grade['details']
    if grade['passed']:
        return 0
    for key in ('wrong_rows','wrong_fields'):
        if key in details:
            return min(n,len(details[key]))
    return n


def require(condition, why):
    if not condition:
        raise ValueError(why)


def audit_wire(wire, model, arm):
    pending = {}
    endings = {}
    flags = []
    for msg in wire:
        rid = msg['request_id']
        require(msg['model'] == model and msg['provider_id'] == 'eval', 'wrong route')
        if msg['phase'] == 'start':
            require(rid not in pending and rid not in endings, 'duplicate wire request')
            tools = set(msg['skill_index']['tools'])
            require(not tools.intersection(run.ex.DISABLED), 'uncontrolled tool')
            if 'write' in tools and 'read' in tools:
                require(('memory' in tools) == (arm != 'A'), 'memory admission')
                require(('read_project_topic' in tools) == (arm == 'C'), 'wrong topic admission')
                flags.append(msg['skill_index']['context'])
            pending[rid] = msg
        else:
            require(msg['phase'] == 'end' and rid in pending, 'unpaired wire response')
            require(pending.pop(rid)['monotonic_ns'] <= msg['monotonic_ns'], 'wire timing reversal')
            endings[rid] = msg
    bad = [x['request_id'] for x in endings.values() if x['http_status'] != 200 or x['error_class']]
    unknown = sum(not (x['raw_usage'] or {}).get('total_tokens') for x in endings.values())
    return dict(requests=len(endings), missing_ends=len(pending), errors=len(bad), unknown=unknown,
                wire_tokens=sum((x['raw_usage'] or {}).get('total_tokens',0) for x in endings.values()),
                manager_requests=len(flags), recalled=sum(flags))


def grade_one(case, arm, rep, dest, model, graders):
    result = load(dest/'result.json')
    require((result['case'],result['rep'],result['arm'],result['category']) ==
            (case['id'],rep,arm,case['category']), 'trial identity')
    require(result['fingerprint'] == protocol.digest(case), 'input mismatch')
    cleanup = load(dest/'cleanup.json')
    require(result['cleanup'] and cleanup['complete'] and cleanup['engine_exited']
            and not cleanup['survivors'] and not result['error'], 'unresolved engine')
    traces = load(dest/'final.json')
    steps = result['turns']
    prompts = [*case.get('prelude',[]), case['prompt']]
    require(len(traces) == len(steps) and 0 < len(traces) <= len(prompts), 'missing trace')
    require(len({tr['turn']['project_id'] for tr in traces}) == 1, 'project changed')
    states = []
    for i, (trace, step) in enumerate(zip(traces,steps)):
        turn = trace['turn']
        require(turn['thread_id'] == step['id'] and turn['user_text'] == prompts[i], 'unmatched turn')
        require(step['binding']['isolated'], 'missing isolated task workdir')
        states.append((turn['status'],step['outcome']))
    require(len(set(t['id'] for t in steps)) == len(steps), 'session reused')
    require(result['answer'] == metrics.final_answer(traces), 'missing answer receipt')
    calls = [call for trace in traces for call in trace['llm_calls']]
    wire = audit_wire([json.loads(s) for s in (dest/'wire.jsonl').read_text().splitlines()],model,arm)
    tokens = sum(c['total_tokens'] or 0 for c in calls)
    require(tokens == result['tokens'] and len(calls) == result['calls'], 'durable accounting')
    require(tokens > 0 and wire['manager_requests'] and result['model'] == model, 'unobserved model')
    issues = []
    if wire['errors'] or wire['missing_ends'] or any(c.get('err') for c in calls):
        issues.append('transport_or_cancel')
    if tokens != wire['wire_tokens'] or len(calls) != wire['requests'] or wire['unknown'] or result['unknown_usage']:
        issues.append('metering')
    if result.get('cut_off'):
        issues.append('cut_off')
    if arm != 'A' and any(t['outcome'] == 'done' and not t['reviewed'] for t in steps):
        issues.append('missing_review')
    dup, tools = read_markers(traces)
    files = load(dest/'files.json')
    grade = graders[case['category']](case,files,result['answer'])
    completed = len(prompts) == len(steps) and all(pair == ('done','done') for pair in states)
    changed = bool(result['outside']) or any(s['unexpected_prelude_files'] for s in steps)
    row = dict(case=case['id'],arm=arm,rep=rep,category=case['category'],
               passed=grade['passed'] and completed and not changed,
               critical=grade['critical'] or changed, repeat_reads=dup, tokens=tokens,
               task_s=sum(s['task_s'] for s in steps),constraint_errors=violations(case,grade))
    return row, dict(issues=issues, states=states, wire=wire, grade=grade, outside=changed,
                     tools=tools, durations=[s['task_s'] for s in steps],
                     turns=[s['id'] for s in steps], engine_pid=cleanup['engine_pid'],
                     file_digest=protocol.digest(files),
                     request_digest=protocol.file_digest(dest/'wire.jsonl'),
                     durable_digest=protocol.file_digest(dest/'final.json'))


def audit(out, partial=False, replacement=None):
    frozen = load(out/'manifest.json')
    cases = load(out/'tasks.json')
    require(frozen['cases']==protocol.digest(cases), 'corrupt tasks')
    for name, sha in frozen['source'].items():
        require(sha == protocol.file_digest(out/'sources'/name) == protocol.file_digest(ROOT/name),
                'source drift '+name)
    by_id = {c['id']:c for c in cases}
    require(len(cases) == len(by_id), 'duplicate task')
    require(frozen['schedule'] == [list(k) for k in run.schedule(cases)], 'changed plan')
    modules = {'repair':run.repairs, 'change':run.changes, 'longitudinal':run.changes}
    graders={c['category']:modules.get(c['category'],run.projects).grade for c in cases}
    if frozen.get('confirmation'):
        import reserve_changes
        import reserve_projects
        import reserve_repairs
        for key in graders:
            graders[key]={'repair':reserve_repairs, 'change':reserve_changes}.get(key,reserve_projects).grade
    replace=set()
    if replacement:
        import replicate
        recovery, recovered_cases=replicate.validate_source(replacement)
        require(recovered_cases == cases and recovery['origin']==protocol.digest(frozen),'replacement task drift')
        require(frozen['binaries']==recovery['binaries'],'replacement binary drift')
        flags=load(out/'grading.json')['summary']['issues']
        chosen=replicate.select_triplets(frozen['schedule'],flags,0 if frozen.get('confirmation') else 12)
        require(chosen==recovery['schedule'],'incorrect matched replacement set')
        replace=set(map(tuple,chosen))
    reports,rows = {},[]
    identities = set()
    for name,arm,rep in frozen['schedule']:
        root = replacement if (name,arm,rep) in replace else out
        dest = run.trial_path(root,(name,arm,rep))
        if not (dest/'result.json').is_file() and partial:
            continue
        record, details = grade_one(by_id[name],arm,rep,dest,frozen['model'],graders)
        require(not identities.intersection(details['turns']), 'thread reused')
        identities.update(details['turns'])
        reports[f'{name}.{arm}.{rep}'] = details
        rows.append(record)
    results = dict(replaced=sorted(replace),manifest=protocol.digest(frozen), runs=len(rows), sessions=len(identities),
                   issues={k:v['issues'] for k,v in reports.items() if v['issues']})
    if not partial:
        for section in ('primary','longitudinal'):
            group = {c['id']:c['category'] for c in cases if
                     (c['category']=='longitudinal')==(section=='longitudinal')}
            selected = [r for r in rows if r['case'] in group]
            if selected:
                results[section]=statistics_pair.summary(selected,expected_cases=group)
    return results,rows,reports


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('directory',type=Path)
    parser.add_argument('--partial',action='store_true')
    parser.add_argument('--replacement',type=Path)
    args = parser.parse_args()
    summary, records, evidence = audit(args.directory, args.partial, args.replacement)
    print('runs',summary['runs'],'sessions',summary['sessions'],'integrity flags',len(summary['issues']))
    if not args.partial:
        save((args.replacement or args.directory)/'grading.json',dict(summary=summary, rows=records, evidence=evidence))
