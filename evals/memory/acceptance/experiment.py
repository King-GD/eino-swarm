"""Run identified zwai executables on private, independent projects.

The provider is reached through a loopback metering proxy. The host key is
never written into an engine's workspace or passed to the engine process.
"""
import shlex
import json
from pathlib import Path
import secrets
import shutil
import sys
import tempfile
import threading
import time
import traceback

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]
sys.path.insert(0, str(ROOT / 'tools'))
import agent_eval as harness
import agent_eval_grade as metrics
import agent_eval_protocol as protocol
import agent_eval_proxy as gateway
import memory_experiment_study as study
from project_history_eval import PrivateEngine

harness.POLL_S = .25
INSTRUCTION = """只处理当前任务。在当前任务工作目录内直接使用相对路径读取指定输入和写入要求的文件，不要拼接项目根目录。可用输入只有题面文件、系统提供的项目资料和项目内置工具，项目规范没有另存为工作区文件，不要猜测文件名或读取其他路径，只修改任务明确指定的文件。按适用范围内最新要求执行。若资料不足，给出尽力而为的结果并明确指出不确定性。不要启动其他智能体、联网、运行命令、安排定时任务或询问用户。验收由外部进行，不宣称已经验收。"""
DISABLED = ['exec', 'web_search', 'web_fetch', 'python_runner', 'screenshot']


def save(out, value):
    protocol.private_write(out, json.dumps(value, ensure_ascii=False, indent=1, default=str) + '\n')


def config(provider, memory):
    switch = json.dumps(memory)
    return metrics.render_eval_config(provider, 'eval') + f"""swarm:
    auto_title: false
    composer_predictions: false
    graph: false
    manager_max_iterations: 12
    max_completion_tokens: 4096
remote:
    enabled: false
memory:
    enabled: {switch}
    auto_review: {switch}
    auto_dream: false
    relevant_context: {switch}
    char_limit: 2200
    review_max_iterations: 5
tools:
    disabled: {json.dumps(DISABLED)}
"""


def route(provider, dest, data):
    model = provider["model"]
    ticket = secrets.token_hex(24)
    def inspect(body):
        text = json.dumps(body.get('messages', []), ensure_ascii=False)
        tools = sorted(item.get('function', {}).get('name', '') for item in body.get('tools', []))
        if ticket in text or (provider.get("api_key") and provider["api_key"] in text):
            raise ValueError("credential in request")
        return dict(tools=tools, digest=protocol.digest(body), chars=len(text),
                    workspace=str(data/'workspace') in text, context="## Related project records" in text)
    server = gateway.make_server(dict(observations=str(dest/'wire.jsonl'), agent_token=ticket,
                                  providers={'eval':dict(provider, catalog=[model])}), '127.0.0.1', 0,
                                 inspect_model=inspect)
    threading.Thread(target=server.serve_forever, args=(.1,), daemon=True).start()
    return server, dict(provider, base_url=f'http://127.0.0.1:{server.server_port}/model/eval', api_key=ticket)


def read_files(root):
    files = {}
    for file in root.rglob('*'):
        if file.is_symlink() or not file.resolve().is_relative_to(root.resolve()):
            raise ValueError('unexpected workspace link')
        if file.is_file():
            if file.stat().st_size > 2 << 20:
                raise ValueError('oversized artifact')
            files[str(file.relative_to(root))] = file.read_text()
    return files


def submit(engine, pid, prompt, review, memory_dir, dest, files):
    base = engine.base
    thread = harness.http_json(base, "POST", "/api/threads", {"title": "Project task", "project_id": pid})["thread"]["id"]
    work, _, binding = harness.skill_execution_workspace(base, thread, engine.data_dir, True)
    for name, body in files.items():
        if not study.safe_relative(name):
            raise ValueError('unsafe input')
        protocol.private_write(work/name, body)
    if read_files(work) != files:
        raise ValueError('workspace mismatch')
    started = time.monotonic()
    harness.http_json(base, "POST", f"/api/threads/{thread}/turns", {"text": prompt})
    outcome = harness.drive_conversation(base, thread, {"timeout_s": 240})
    task_s = time.monotonic() - started
    traces = study.wait_for_expected_review(base, thread, 120) if review else harness.fetch_traces(base, thread)
    outcome = harness.settled_outcome(outcome, traces)
    latest, _, current = harness.skill_execution_workspace(base, thread, engine.data_dir, True)
    if latest != work or binding != current:
        raise ValueError('workspace moved')
    snapshot = {"id":thread, "binding":binding, "outcome":outcome["state"], "task_s":round(task_s,3),
                "wall_s":round(time.monotonic()-started,3), "reviewed":metrics.review_settled(traces)}
    if memory_dir is not None:
        notes = memory_dir / 'MEMORY.md'
        snapshot["notes"] = notes.read_text() if notes.is_file() else ""
    save(dest/'observation.json', snapshot)
    save(dest/'trace.json', traces)
    return snapshot, work


def isolated(binary, data):
    """Deny access to the checkout, other trials and personal files during measurement."""
    executable = data/'engine-bin'
    shutil.copyfile(binary, executable)
    executable.chmod(0o700)
    profile = data/'access.sb'
    protocol.private_write(profile, f"""(version 1)
(allow default)
(deny file-read* file-write* (subpath "/Users")
   (require-all (subpath {json.dumps(str(data.parent))}) (require-not (subpath {json.dumps(str(data))}))))
(allow file-read-metadata (literal {json.dumps(str(data.parent))}))
""")
    wrapper = data/'run'
    protocol.private_write(wrapper, '#!/bin/sh\nexport TMPDIR=$PWD\nexec /usr/bin/sandbox-exec -f ' +
                           shlex.quote(str(profile)) + ' ' + shlex.quote(str(executable)) + ' "$@"\n')
    wrapper.chmod(0o700)
    return wrapper


def measure(case, arm, rep, binary, provider, dest):
    dest.mkdir(mode=0o700, parents=True, exist_ok=False)
    started = time.monotonic()
    data = Path(tempfile.mkdtemp(prefix='memory-accuracy-')).resolve()
    workspace = data / 'workspace'
    enabled = arm != 'A'
    info = dict(case=case['id'], category=case['category'], rep=rep, arm=arm, model=provider['model'],
                fingerprint=protocol.digest(case), turns=[], cleanup=False, error=None, start_ns=time.time_ns())
    server = engine = None
    try:
        server, proxied = route(provider, dest, data)
        protocol.private_write(data/'config.yaml', config(proxied, enabled))
        workspace.mkdir(mode=0o700)
        engine = PrivateEngine(isolated(binary, data), data, False, 45)
        engine.start()
        project = harness.http_json(engine.base, 'POST','/api/projects',
                    dict(name="Historical project", memory_enabled=enabled,
                         workdir=str(workspace),system_prompt=INSTRUCTION))["project"]
        mem = None
        if enabled:
            mem = Path(project['memory_dir']).resolve()
            if not mem.is_relative_to(data):
                raise ValueError("memory root mismatch")
            study.seed_memory(mem, case.get('notes', []), [])
            protocol.private_write(mem/'KNOWLEDGE.md', case.get('knowledge',''))
        for i, prompt in enumerate([*case.get('prelude',[]), case['prompt']]):
            final = i == len(case.get('prelude',[]))
            step, work = submit(engine, project['id'], prompt, enabled, mem, dest/str(i),
                                case['files'] if final else {})
            step['unexpected_prelude_files'] = not final and bool(read_files(work))
            info['turns'].append(step)
            if step['outcome'] != 'done':
                break
        save(dest/'files.json', read_files(work))
        info['outside'] = [name for name in read_files(workspace)
                           if not (workspace/name).is_relative_to(work)]
    except Exception:
        info['error'] = traceback.format_exc()[-1800:]
        for key in [provider.get('api_key',''),locals().get('proxied',{}).get('api_key','')]:
            if key:
                info['error'] = info['error'].replace(key,'[redacted]')
    finally:
        receipt = study.stop_owned(engine) if engine else {'complete':True}
        info['cleanup'] = receipt['complete']
        save(dest/'cleanup.json', receipt)
        if server:
            server.shutdown()
            server.server_close()
        if info['cleanup']:
            try:
                traces=[]
                for step in info['turns']:
                    traces.extend(study.final_durable_trace(data,step['id']))
                save(dest/'final.json',traces)
                info['answer'] = metrics.final_answer(traces)
                calls = [call for t in traces for call in t['llm_calls']]
                info.update(calls=len(calls), tokens=sum(c['total_tokens'] or 0 for c in calls),
                            unknown_usage=sum(not c['total_tokens'] for c in calls),
                            errors=sum(bool(c.get('err')) for c in calls))
                wire = (dest/'wire.jsonl')
                entries = [json.loads(line) for line in wire.read_text().splitlines()] if wire.exists() else []
                ends = [x for x in entries if x['phase']=='end']
                info['model_calls'] = len(ends)
                info['wire_tokens'] = sum((x.get('raw_usage') or {}).get('total_tokens',0) for x in ends)
                info['transport_errors'] = sum(x['http_status']!=200 or bool(x['error_class']) for x in ends)
                info['tools'] = [e['text'].split('(',1)[0] for t in traces for e in t['events'] if e['kind']=='tool_call']
                info['elapsed'] = round(time.monotonic()-started,3)
                info['ended_ns'] = time.time_ns()
                if engine and engine.log_path.is_file():
                    log = engine.log_path.read_text(errors='replace')
                    if info['error']:
                        for k in [provider.get('api_key',''), locals().get('proxied',{}).get('api_key','')]:
                            if k:
                                log = log.replace(k,'[redacted]')
                        protocol.private_write(dest/'error.log', log[-2500:])
                    info['cut_off'] = [k for k,v in study.AUXILIARY_CUTOFF_LOGS.items() if v in log]
                save(dest/'result.json',info)
            except Exception:
                info['error'] = traceback.format_exc()[-1200:]
                info['preserved'] = str(data)
                save(dest/'result.json',info)
            else:
                shutil.rmtree(data)
        else:
            info['preserved']=str(data)
            save(dest/'result.json',info)
    return info
