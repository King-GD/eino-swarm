#!/usr/bin/env python3
"""Opt-in task-completion evals against a real model.

Each run owns a fresh temporary data directory and its own `zwai engine`
child. The harness copies one provider from the user's config into that
directory, seeds the task's fixture and skills, sends one human message over
loopback HTTP, waits for the conversation to settle, then grades the
workspace, the final answer and the turn traces. The temporary directory
holds an API key, so it is removed after confirmed engine cleanup and initial
evidence capture. A failed stop retains the runtime; cleanup or finalization
evidence failures abort the batch. Evidence under --out is redacted first.

This is not part of `go test`, `make test` or `make check`: those never
reach a network or a real model. See docs/TESTING.md.
"""

from __future__ import annotations

import argparse
import copy
import datetime as dt
import json
import os
import shutil
import signal
import secrets as secure_random
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path
from typing import Any, Callable

import agent_eval_grade as grade
import agent_eval_protocol as protocol
import agent_eval_proxy as proxy
import agent_eval_skill as skill_eval
import agent_eval_usage as usage

REPO = Path(__file__).resolve().parent.parent
TASKS_DIR = REPO / "evals" / "tasks"
DEFAULT_CONFIG = Path.home() / ".zwai-swarm" / "config.yaml"
EVAL_PROVIDER_ID = "eval"

# The engine exits StartGrace (15s) after start when no presence is held.
# Discovery must comfortably beat that, so engine.json is polled tightly.
ENGINE_POLL_S = 0.2
POLL_S = 2.0

# Inherited variables that would seed or redirect the child engine.
_SCRUBBED_ENV_PREFIXES = ("ZWAI_", "OPENAI_")


class EvalError(Exception):
    """A harness failure, as opposed to a task that the agent failed."""


def http_json(base: str, method: str, path: str, body: Any = None, timeout: float = 30) -> Any:
    data = None
    headers = {"Accept": "application/json"}
    if body is not None:
        data = json.dumps(body).encode()
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(base + path, data=data, method=method, headers=headers)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            raw = resp.read()
    except urllib.error.HTTPError as exc:
        detail = exc.read().decode(errors="replace")[:500]
        raise EvalError(f"{method} {path}: HTTP {exc.code}: {detail}") from exc
    return json.loads(raw) if raw else None


class Presence:
    """Holds one presence SSE connection so the engine does not idle out."""

    def __init__(self, base: str):
        self.base = base
        self._resp = None
        self._thread: threading.Thread | None = None
        self._stop = threading.Event()

    def start(self) -> None:
        pid = http_json(self.base, "POST", "/api/presence", {"surface": "tui", "pid": os.getpid()})["id"]
        req = urllib.request.Request(f"{self.base}/api/presence/{pid}", headers={"Accept": "text/event-stream"})
        self._resp = urllib.request.urlopen(req, timeout=60)
        first = self._resp.readline()
        if not first.startswith(b":"):
            raise EvalError(f"presence stream did not acknowledge: {first[:80]!r}")
        self._thread = threading.Thread(target=self._drain, daemon=True)
        self._thread.start()

    def _drain(self) -> None:
        try:
            while not self._stop.is_set():
                if not self._resp.readline():
                    return
        except Exception:
            return

    def stop(self) -> None:
        self._stop.set()
        if self._resp is not None:
            try:
                self._resp.close()
            except Exception:
                pass


class Engine:
    """One `zwai engine` child that this harness started and alone stops."""

    def __init__(self, zwai: Path, data_dir: Path, mock: bool, boot_timeout: float):
        self.zwai = zwai
        self.data_dir = data_dir
        self.mock = mock
        self.boot_timeout = boot_timeout
        self.proc: subprocess.Popen | None = None
        self.base = ""
        self.presence: Presence | None = None
        self.log_path = data_dir / "engine-stdout.log"

    def child_env(self) -> dict[str, str]:
        env = {k: v for k, v in os.environ.items() if not k.startswith(_SCRUBBED_ENV_PREFIXES)}
        env["ZWAI_HOME"] = str(self.data_dir)
        return env

    def start(self) -> None:
        argv = [str(self.zwai), "engine", "--data-dir", str(self.data_dir), "--addr", "127.0.0.1:0"]
        if self.mock:
            argv.append("--mock")
        log = os.fdopen(os.open(self.log_path, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600), "wb")
        self.proc = subprocess.Popen(argv, stdout=log, stderr=subprocess.STDOUT, env=self.child_env(),
                                     cwd=str(self.data_dir), start_new_session=True)
        log.close()
        lease = self.data_dir / "engine.json"
        deadline = time.monotonic() + self.boot_timeout
        while time.monotonic() < deadline:
            if self.proc.poll() is not None:
                raise EvalError(f"engine exited during startup with {self.proc.returncode}")
            if lease.exists():
                try:
                    rec = json.loads(lease.read_text())
                except (OSError, json.JSONDecodeError):
                    rec = {}
                if rec.get("pid") == self.proc.pid and rec.get("url"):
                    self.base = rec["url"].rstrip("/")
                    break
            time.sleep(ENGINE_POLL_S)
        if not self.base:
            raise EvalError(f"engine did not publish engine.json within {self.boot_timeout:.0f}s")
        self.presence = Presence(self.base)
        self.presence.start()
        while time.monotonic() < deadline:
            if http_json(self.base, "GET", "/api/meta").get("startup") == "ready":
                return
            time.sleep(ENGINE_POLL_S)
        raise EvalError("engine did not become ready")

    def stop(self) -> None:
        # Stop the engine before closing presence: closing the response while
        # the drain thread is blocked in readline waits for the next ping,
        # whereas the server going away ends that read at once.
        if self.proc is not None and self.proc.poll() is None:
            self.proc.send_signal(signal.SIGTERM)
            try:
                self.proc.wait(timeout=30)
            except subprocess.TimeoutExpired:
                self.proc.kill()
                self.proc.wait(timeout=10)
        if self.presence is not None:
            self.presence.stop()


def load_tasks(selected: list[str], root: Path = TASKS_DIR) -> list[dict]:
    tasks = []
    for d in sorted(p for p in root.iterdir() if p.is_dir()):
        if selected and d.name not in selected:
            continue
        tasks.append(grade.load_task(d))
    missing = set(selected) - {t["id"] for t in tasks}
    if missing:
        raise EvalError(f"unknown task ids: {', '.join(sorted(missing))}")
    return tasks


def seed_data_dir(data_dir: Path, task: dict, provider: dict | None, max_completion_tokens: int = 0,
                  models: dict | None = None, graph: bool | None = None, *,
                  skill_index_max: int | None = None, seed_library: bool = True) -> None:
    if provider is not None or models is not None or graph is not None or skill_index_max is not None:
        # Both configurations write their optional swarm cap as a section.
        # Build that section once when setting additional swarm options.
        custom_swarm = graph is not None or skill_index_max is not None
        cap = 0 if custom_swarm else max_completion_tokens
        if models is not None:
            body = protocol.render_model_config(models, cap)
        elif provider is not None:
            body = grade.render_eval_config(provider, EVAL_PROVIDER_ID, cap)
        else:
            body = ""
        if custom_swarm:
            body += "swarm:\n"
            if max_completion_tokens:
                body += f"    max_completion_tokens: {max_completion_tokens}\n"
            if graph is not None:
                body += f"    graph: {json.dumps(graph)}\n"
            if skill_index_max is not None:
                body += "    schedule_answer_check: false\n    auto_title: false\n"
        if skill_index_max is not None:
            body += f"memory:\n    enabled: true\n    auto_review: false\n    skills_index_max: {skill_index_max}\n"
        cfg = data_dir / "config.yaml"
        fd = os.open(cfg, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(fd, "w") as fh:
            fh.write(body)
    if seed_library:
        seed_original_skills(data_dir / "library", task)


def seed_original_skills(directory: Path, task: dict) -> None:
    sources = {s["name"]: s["file"] for s in task.get("skills", [])}
    if sources:
        hashes = {name: skill_eval.file_sha(skill_eval.skill_path(task["dir"], relative)) for name, relative in sources.items()}
        skill_eval.seed(directory, task, {"files": sources, "sha256": hashes})


def project_memory_directory(project: dict, data_dir: Path) -> Path:
    root = Path(project["memory_dir"]).resolve()
    if not root.is_relative_to(data_dir.resolve()) or root == data_dir.resolve():
        raise EvalError("project memory directory escapes the private eval data directory")
    return root


def skill_execution_workspace(base: str, thread_id: str, data_dir: Path, project_mode: bool) -> tuple[Path, Path, dict]:
    reply = http_json(base, "GET", f"/api/threads/{thread_id}/files")
    directory = reply.get("workspace") if isinstance(reply, dict) else None
    if not isinstance(directory, str) or not Path(directory).is_absolute():
        raise EvalError("engine did not report an absolute task file directory")
    private_root = data_dir.resolve(strict=True)
    task_root = Path(directory).resolve(strict=True)
    if task_root == private_root or not task_root.is_relative_to(private_root) or not task_root.is_dir():
        raise EvalError("task file directory is outside the private eval data directory")
    isolated = False
    identity = None
    if "file_view" in reply:
        view = reply["file_view"]
        if not isinstance(view, dict) or type(view.get("isolated")) is not bool:
            raise EvalError("engine did not identify the task file view")
        if "has_project" in view and view["has_project"] is not project_mode:
            raise EvalError("task file view has the wrong project scope")
        isolated = view["isolated"]
        identity = view.get("root")
    workspace = task_root
    if isolated:
        workspace = task_root / "work"
        if workspace.is_symlink() or not workspace.is_dir():
            raise EvalError("isolated task did not expose its execution work directory")
    return workspace, task_root, {"isolated": isolated, "file_view_reported": "file_view" in reply,
                                  "file_root": str(task_root.relative_to(private_root)), "file_view_root": identity,
                                  "working_directory": str(workspace.relative_to(private_root))}


def verify_skill_variant(base: str, project: dict | None, directory: Path, frozen: dict) -> tuple[list[str], dict]:
    prefix = f"/api/projects/{project['id']}" if project else "/api/library"
    view = http_json(base, "GET", prefix + ("/memory" if project else ""))["memory"]
    names = [skill["name"] for skill in view.get("skills") or []]
    if (view.get("enabled") is not True or names != sorted(frozen["sha256"])
            or view.get("skill_index", {}).get("listed") != len(frozen["visible_names"])):
        raise EvalError("the engine did not expose the frozen Skill catalog")
    descriptions, content_digests = {}, {}
    for name in names:
        detail = http_json(base, "GET", prefix + f"/skills/{name}")["skill"]
        seeded = directory / "skills" / name / "SKILL.md"
        if (detail.get("name") != name or not detail.get("body") or not detail.get("description")
                or skill_eval.file_sha(seeded) != frozen["sha256"][name]):
            raise EvalError("the engine did not return a readable frozen Skill revision")
        descriptions[name] = detail["description"]
        content_digests[name] = skill_eval.content_revision(detail["description"], detail["body"])
    return [f"- {name} — {descriptions[name]}" for name in frozen["visible_names"]], content_digests


def prepare_workspace(task: dict, workspace: Path) -> None:
    """Copies the static fixture, then runs the task's deterministic generator."""
    workspace.mkdir(parents=True, exist_ok=True)
    if (task["dir"] / "fixture").is_dir():
        shutil.copytree(task["dir"] / "fixture", workspace, dirs_exist_ok=True)
    if task.get("generate"):
        subprocess.run([sys.executable, str(task["dir"] / task["generate"]), str(workspace)],
                       check=True, capture_output=True, timeout=120)


def interrupt(base: str, thread_id: str) -> None:
    try:
        http_json(base, "POST", f"/api/threads/{thread_id}/interrupt", {})
    except EvalError:
        pass


def drive_conversation(base: str, thread_id: str, task: dict, now: Callable[[], float] = time.monotonic,
                       sleep: Callable[[float], None] = time.sleep) -> dict:
    """Polls until the conversation settles. Returns the outcome record.

    A task's replay list is the human side of a recorded conversation, in
    order: a steer is sent once its offset has passed, an answer only when a
    question is open, and a turn (or a steer the run outlived) once the
    conversation settles. The offsets are the human's, not the model's: the
    replayed run may be faster or slower than the recorded one."""
    start = now()
    deadline = start + task["timeout_s"]
    wait_deadline = None
    outcome = {"state": "done", "asked": False, "iteration_cap": False, "waited": False}
    # A graph task is watched while it runs. A finished to-do is drawn in
    # progress before its one commit, so a later check can see that frame and
    # then a higher revision.
    watch_graph = any(c.get("type") == "graph_count" for c in task.get("checks") or [])
    timeline: list[dict] = []

    def note_graph() -> None:
        if not watch_graph:
            return
        try:
            view = http_json(base, "GET", f"/api/threads/{thread_id}/graph?todos=1&preview=1") or {}
        except Exception:
            return
        doing = any((t.get("status") == "doing") for t in (view.get("todos") or []))
        sample = {"t": round(now() - start, 1), "revision": view.get("revision") or 0, "doing": doing}
        if not timeline or (timeline[-1]["revision"], timeline[-1]["doing"]) != (sample["revision"], sample["doing"]):
            timeline.append(sample)
    pending = list(task.get("replay") or [])
    if pending:
        outcome["replayed"] = 0
    seen_running = False

    def send(path: str) -> None:
        http_json(base, "POST", f"/api/threads/{thread_id}/{path}", {"text": pending.pop(0)["text"]})
        outcome["replayed"] += 1

    while True:
        if now() > deadline:
            outcome["state"] = "timeout"
            interrupt(base, thread_id)
            return _with_unused(outcome, pending)
        st = (http_json(base, "GET", f"/api/threads/{thread_id}") or {}).get("status") or {}
        note_graph()
        outcome["graph_timeline"] = timeline
        if st.get("running"):
            seen_running = True
            if pending and pending[0]["kind"] == "steer" and now() - start >= pending[0].get("after_s", 0):
                send("steer")
                continue
            if st.get("awaiting_answer") and pending and pending[0]["kind"] == "answer":
                send("answers")
                sleep(0.1 if watch_graph else POLL_S)
                continue
            if st.get("awaiting_answer"):
                outcome["asked"] = True
                outcome["state"] = "asked"
                interrupt(base, thread_id)
                return _with_unused(outcome, pending)
            if st.get("awaiting_continue"):
                outcome["iteration_cap"] = True
                outcome["state"] = "iteration_cap"
                interrupt(base, thread_id)
                return _with_unused(outcome, pending)
        elif seen_running:
            if pending and pending[0]["kind"] in ("turn", "steer"):
                # A steer on an idle conversation starts a turn, which is
                # what the human's words would have done had they come later.
                send("turns" if pending[0]["kind"] == "turn" else "steer")
                seen_running = False
                continue
            if st.get("waiting") and task.get("allow_wait"):
                outcome["waited"] = True
                if wait_deadline is None:
                    wait_deadline = now() + task.get("wait_timeout_s", 300)
                if now() > wait_deadline:
                    outcome["state"] = "wait_timeout"
                    return _with_unused(outcome, pending)
            else:
                if st.get("waiting"):
                    outcome["waited"] = True
                return _with_unused(outcome, pending)
        else:
            # The 202 can precede the runtime marking the turn running; a turn
            # that already finished still lists as a stored turn.
            turns = (http_json(base, "GET", f"/api/threads/{thread_id}/turns") or {}).get("turns") or []
            if turns and all(t.get("status") != "running" for t in turns):
                seen_running = True
                continue
        sleep(0.1 if watch_graph else POLL_S)


def _with_unused(outcome: dict, pending: list[dict]) -> dict:
    """An answer the replayed run never asked for is a divergence worth seeing,
    not a harness error: the new build may simply not need that question."""
    if pending:
        outcome["replay_unused"] = [p["kind"] for p in pending]
    return outcome


def settled_outcome(outcome: dict, traces: list[dict]) -> dict:
    """A conversation that settled on a failed turn is not a finished task:
    a provider outage must not be graded as the model's wrong answer."""
    last = (traces[-1] or {}).get("turn") or {} if traces else {}
    if outcome["state"] == "done" and last.get("status") == "error":
        return {**outcome, "state": "turn_error", "error": (last.get("error") or "")[:300]}
    return outcome


def fetch_traces(base: str, thread_id: str, timeout: float | None = None) -> list[dict]:
    options = {} if timeout is None else {"timeout": timeout}
    turns = (http_json(base, "GET", f"/api/threads/{thread_id}/turns", **options) or {}).get("turns") or []
    return [http_json(base, "GET", f"/api/trace/{t['id']}", **options) for t in turns]


def wait_for_review(base: str, thread_id: str, timeout_s: float) -> list[dict]:
    """Waits a bounded time for the post-turn memory review so its cost is
    attributed. A review that never starts is not a failure."""
    deadline = time.monotonic() + timeout_s
    traces = fetch_traces(base, thread_id)
    while time.monotonic() < deadline:
        if grade.review_settled(traces):
            return traces
        time.sleep(POLL_S)
        traces = fetch_traces(base, thread_id)
    return traces


def copy_workspace(src: Path, dest: Path, limit_bytes: int = 5 << 20) -> None:
    if not src.exists():
        return
    for path in src.rglob("*"):
        if not path.is_file() or path.is_symlink():
            continue
        rel = path.relative_to(src)
        if any(part in {".git", "node_modules", "__pycache__"} for part in rel.parts):
            continue
        if path.stat().st_size > limit_bytes:
            continue
        out = dest / rel
        out.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(path, out)
        out.chmod(0o600)


def run_once(task: dict, run_idx: int, args: argparse.Namespace, provider: dict | None, out_dir: Path) -> dict:
    models = getattr(args, "models", None)
    sources = models["providers"] if models else ([provider] if provider else [])
    secrets = [p["api_key"] for p in sources if p.get("api_key")]
    evidence = out_dir / "runs" / task["id"] / f"run-{run_idx}"
    evidence.mkdir(parents=True, exist_ok=True, mode=0o700)
    data_dir = Path(tempfile.mkdtemp(prefix="zwai-eval-"))
    record: dict[str, Any] = {"task": task["id"], "run": run_idx, "harness_error": "", "cleanup_error": ""}
    record.update({"project_mode": getattr(args, "project_mode", "default"),
                   "task_sha256": protocol.task_fingerprint(task), "budget": protocol.budget(args, task),
                   "run_identity": getattr(args, "run_identity", {})})
    engine = Engine(Path(args.zwai).resolve(), data_dir, args.mock, args.boot_timeout)
    started = time.monotonic()
    phases: dict[str, float] = {}
    mark = [started]

    def phase(name: str) -> None:
        now = time.monotonic()
        phases[name] = round(now - mark[0], 1)
        mark[0] = now

    record["phase_s"] = phases
    cleanup_error: BaseException | None = None
    control: BaseException | None = None
    evidence_errors: list[str] = []
    skill_variant = getattr(args, "skill_variant", None)
    skill_scope = (skill_variant or task.get("skill_eval") or {}).get("scope")
    use_task_file_view = skill_scope in ("project", "library")
    gateway, gateway_thread = None, None
    expected_lines = None
    proxy_requests = evidence / "model-requests.jsonl"
    thread_id = ""
    submission_attempted = False
    trace_capture_attempted = False

    def inspect_request(request):
        if expected_lines is not None:
            return skill_eval.model_input(request, task["prompt"], expected_lines, skill_variant["scope"])
        return None

    def describe(error: BaseException) -> str:
        return grade.redact(f"{type(error).__name__}: {error}", secrets)

    def evidence_failure(name: str, error: BaseException) -> None:
        nonlocal control
        detail = name + ": " + describe(error)
        evidence_errors.append(detail)
        record["evidence_errors"] = evidence_errors
        record["passed"] = False
        if not record["harness_error"]:
            record["harness_error"] = detail
        if not isinstance(error, Exception) and control is None:
            control = error

    def capture_evidence(name: str, action: Callable[[], Any], *, required: bool = False) -> None:
        try:
            action()
        except BaseException as error:
            evidence_failure(name, error)
            if required:
                raise

    def write_evidence(name: str, value: Any) -> None:
        capture_evidence(name, lambda: protocol.private_write(
            evidence / name, grade.redact(json.dumps(value, indent=2, ensure_ascii=False), secrets)))

    try:
        graph = getattr(args, "graph", None)
        project_mode = skill_scope == "project" if use_task_file_view else hasattr(args, "project_mode")
        seed_models = models
        if skill_variant and models:
            token = secure_random.token_urlsafe(32)
            secrets.append(token)
            gateway = proxy.make_server({"observations": str(proxy_requests), "agent_token": token,
                                         "providers": {p["id"]: p for p in models["providers"]}}, "127.0.0.1", 0,
                                        inspect_model=inspect_request)
            gateway_thread = threading.Thread(target=gateway.serve_forever, daemon=True)
            gateway_thread.start()
            seed_models = copy.deepcopy(models)
            for p in seed_models["providers"]:
                p["base_url"] = f"http://127.0.0.1:{gateway.server_port}/model/" + urllib.parse.quote(p["id"], safe="")
                p["api_key"] = token
        seed_data_dir(data_dir, task, provider, getattr(args, "max_completion_tokens", 0), seed_models, graph,
                      skill_index_max=skill_variant["index_max"] if skill_variant else None,
                      seed_library=not project_mode and not skill_variant)
        if skill_variant and not project_mode:
            skill_eval.seed(data_dir / "library", task, skill_variant)
        engine.start()
        phase("boot")
        configured_graph = None
        if hasattr(args, "graph"):
            settings = http_json(engine.base, "GET", "/api/settings")["settings"]
            configured_graph = settings.get("swarm", {}).get("graph")
            if graph is not None and configured_graph is not graph:
                raise EvalError("settings API did not acknowledge the graph arm")
            record["graph"] = configured_graph
        # Untitled, as a human creates one, so automatic naming is measured too.
        thread_body = {}
        workspace = data_dir / "eval-workspace"
        project = None
        if project_mode:
            workspace.mkdir(parents=True, exist_ok=True)
            project_body = {
                "name": task["id"] + " eval", "workdir": str(workspace),
                "system_prompt": protocol.project_prompt(task, models, getattr(args, "project_instruction", "")),
            }
            project = http_json(engine.base, "POST", "/api/projects", project_body)["project"]
            thread_body["project_id"] = project["id"]
            if skill_variant or task.get("skills"):
                memory_dir = project_memory_directory(project, data_dir)
                if skill_variant:
                    skill_eval.seed(memory_dir, task, skill_variant)
                else:
                    seed_original_skills(memory_dir, task)
        if skill_variant:
            directory = memory_dir if project else data_dir / "library"
            expected_lines, content_digests = verify_skill_variant(engine.base, project, directory, skill_variant)
            record["skill_seed"] = {k: v for k, v in skill_variant.items() if k != "files"}
            record["skill_seed"]["input_observation"] = "unavailable_offline_mock" if args.mock else "pending"
        if models:
            thread_body["provider_id"] = models["planner"]["provider_id"]
        thread = http_json(engine.base, "POST", "/api/threads", thread_body)["thread"]
        thread_id = thread["id"]
        if not project_mode:
            workspace = data_dir / "workspaces" / thread_id
        selected = {k: models["planner"][k] for k in ("provider_id", "model")} if models else {}
        effort = getattr(args, "reasoning_effort", None)
        if effort is not None:
            selected["reasoning_effort"] = effort
        if selected:
            thread = http_json(engine.base, "PATCH", f"/api/threads/{thread_id}", selected)["thread"]
        record["reasoning_effort"] = thread.get("reasoning_effort")
        if any(thread.get(k) != v for k, v in selected.items()):
            raise EvalError("thread API did not acknowledge the selected planner or reasoning effort")
        execution_directory = workspace
        if use_task_file_view:
            execution_directory, workspace, record["workspace_binding"] = skill_execution_workspace(
                engine.base, thread_id, data_dir, project_mode)
        prepare_workspace(task, execution_directory)
        baseline_hashes = grade.hash_tree(workspace)
        record["fixture_sha256"] = protocol.digest(baseline_hashes)
        capture_evidence("initial-files.json", lambda: protocol.private_write(
            evidence / "initial-files.json", json.dumps(baseline_hashes, sort_keys=True)), required=True)
        task_started = time.monotonic()
        submission_attempted = True
        http_json(engine.base, "POST", f"/api/threads/{thread_id}/turns", {"text": task["prompt"]})
        outcome = drive_conversation(engine.base, thread_id, task)
        record["task_s"] = round(time.monotonic() - task_started, 6)
        phase("conversation")
        traces = fetch_traces(engine.base, thread_id) if skill_variant else wait_for_review(engine.base, thread_id, args.review_wait)
        if use_task_file_view:
            trace_capture_attempted = True
            capture_evidence("traces.json", lambda: protocol.private_write(
                evidence / "traces.json", grade.redact(json.dumps(traces, indent=2, ensure_ascii=False), secrets)), required=True)
            _, _, current_binding = skill_execution_workspace(engine.base, thread_id, data_dir, project_mode)
            if current_binding != record["workspace_binding"]:
                raise EvalError("task file view changed between fixture setup and artifact grading")
        record["review_settled"] = grade.review_settled(traces)
        model_input_error = False
        if skill_variant:
            record["review_expected"] = False
            expected_catalog = project["id"] if project else "library"
            record["skill_trajectory"] = skill_eval.trajectory(traces, skill_variant, content_digests.get(skill_variant["target"]),
                                                               expected_catalog)
            if gateway:
                observed = [row["skill_index"] for row in map(json.loads, proxy_requests.read_text().splitlines())
                            if row["phase"] == "start" and "skill_index" in row] if proxy_requests.is_file() else []
                model_input_error = not observed or observed[0].get("index_matches") is not True
                record["skill_seed"]["input_observation"] = (("mismatched" if observed else "missing")
                                                             if model_input_error else "verified")
        phase("review")
        outcome = settled_outcome(outcome, traces)
        answer = grade.final_answer(traces)
        final_graph = None
        if any(c["type"] == "graph_count" for c in task["checks"]):
            final_graph = http_json(engine.base, "GET", f"/api/threads/{thread_id}/graph")
        checks = grade.run_checks(grade.expand_task_dir(task["checks"], task["dir"]), workspace, answer, traces,
                                  baseline_hashes, final_graph)
        graph_is_graded = not use_task_file_view or any(c["type"] == "graph_count" for c in task["checks"])
        if record.get("graph") is True and graph_is_graded:
            samples = outcome.get("graph_timeline") or []
            # A finished to-do is drawn in progress before its commit. That
            # frame keeps the current revision; the commit is a later sample
            # with a higher one. Two committed revisions are not required.
            doing_at = None
            settled = False
            for sample in samples:
                rev = sample.get("revision") or 0
                if sample.get("doing") and doing_at is None:
                    doing_at = rev
                if doing_at is not None and rev > doing_at:
                    settled = True
            ok = settled
            checks = [*checks, {"name": "progress was visible", "type": "graph_progress", "ok": ok,
                                "detail": "" if ok else f"doing at {doing_at}, later higher revision {settled}"}]
        record.update({
            "outcome": outcome,
            "checks": checks,
            "passed": outcome["state"] in ("done",) and all(c["ok"] for c in checks),
            "metrics": grade.extract_metrics(traces),
            "expect_delegation": task.get("expect_delegation", "optional"),
            "routing": usage.routes([c for t in traces for c in t.get("llm_calls", [])],
                                    models["planner"] if models else None, models.get("executor") if models else None),
        })
        capture_evidence("answer.md", lambda: protocol.private_write(
            evidence / "answer.md", grade.redact(answer, secrets)), required=True)
        if not use_task_file_view:
            capture_evidence("traces.json", lambda: protocol.private_write(
                evidence / "traces.json", grade.redact(json.dumps(traces, indent=2, ensure_ascii=False), secrets)), required=True)
        capture_evidence("workspace", lambda: copy_workspace(workspace, evidence / "workspace"), required=True)
        if model_input_error:
            raise EvalError("could not verify the frozen index in the first task model input")
    except BaseException as exc:  # keep the first failure even when cleanup also fails
        if not isinstance(exc, Exception):
            control = exc
        if not record["harness_error"]:
            record["harness_error"] = describe(exc)
        record["passed"] = False
        if use_task_file_view and submission_attempted and thread_id and not trace_capture_attempted:
            capture_evidence("traces.json", lambda: protocol.private_write(evidence / "traces.json", grade.redact(
                json.dumps(fetch_traces(engine.base, thread_id, timeout=3), indent=2, ensure_ascii=False), secrets)))
    finally:
        # This is explicitly provisional: result.json is only written after
        # cleanup has completed or failed. Receipt I/O must never skip stop.
        write_evidence("pre-cleanup.json", {"stage": "pre_cleanup", "record": record})
        mark[0] = time.monotonic()
        try:
            engine.stop()
        except BaseException as error:
            cleanup_error = error
            record["cleanup_error"] = describe(error)
            record["passed"] = False
            if not record["harness_error"]:
                record["harness_error"] = record["cleanup_error"]
            if not isinstance(error, Exception) and control is None:
                control = error
        if gateway:
            try:
                gateway.shutdown()
                gateway.server_close()
                gateway_thread.join(timeout=2)
                if gateway_thread.is_alive():
                    raise EvalError("model observation gateway did not stop")
                if proxy_requests.is_file():
                    requests = [json.loads(line) for line in proxy_requests.read_text().splitlines()]
                    started_ids = {r["request_id"] for r in requests if r["phase"] == "start"}
                    ended = [r for r in requests if r["phase"] == "end"]
                    record["model_transport"] = {"requests": len(started_ids), "completed": len(ended),
                                                  "usage": usage.extract(ended) if started_ids == {r["request_id"] for r in ended} else None}
            except BaseException as error:
                evidence_failure("model observation gateway", error)
        phase("stop")
        record["wall_s"] = round(time.monotonic() - started, 1)
        try:
            if engine.log_path.exists():
                log = engine.log_path.read_text(errors="replace")
                protocol.private_write(evidence / "engine.log", grade.redact(log, secrets))
                # Its memory-reviewer tokens are then a lower bound, not the cost.
                record["review_cut_off"] = grade.review_cut_off(log)
        except BaseException as error:
            evidence_failure("engine.log", error)
        if cleanup_error is None and not evidence_errors:
            try:
                shutil.rmtree(data_dir)
            except BaseException as error:
                cleanup_error = error
                record["cleanup_error"] = describe(error)
                record["passed"] = False
                if not record["harness_error"]:
                    record["harness_error"] = record["cleanup_error"]
                if not isinstance(error, Exception) and control is None:
                    control = error
        retained = data_dir.exists()
        write_evidence("cleanup.json", {"complete": cleanup_error is None and not retained,
                                       "error": record["cleanup_error"], "runtime_retained": retained,
                                       "data_dir": str(data_dir)})
        write_evidence("result.json", record)
    if control is not None:
        add_note = getattr(control, "add_note", None)
        if callable(add_note):
            for detail in ([record["cleanup_error"]] if cleanup_error else []) + evidence_errors:
                add_note(detail)
        raise control
    if cleanup_error is not None or evidence_errors:
        # Do not echo an unredacted provider exception through a traceback.
        # The first failure stays in harness_error; secondary failures are notes.
        fatal = EvalError(record["harness_error"])
        add_note = getattr(fatal, "add_note", None)
        if callable(add_note):
            for detail in ([record["cleanup_error"]] if cleanup_error else []) + evidence_errors:
                add_note(detail)
        raise fatal from None
    return record


def parse_args(argv: list[str]) -> argparse.Namespace:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--provider", help="provider id in --config; required unless --mock")
    p.add_argument("--config", default=str(DEFAULT_CONFIG), help="config.yaml to read the provider from (read-only)")
    p.add_argument("--model", default="", help="another model on the same provider (default: its configured model)")
    p.add_argument("--project-mode", choices=("default",), default="default", help="project execution mode")
    p.add_argument("--planner-ref", default="", help="exact provider<TAB>model choice; takes priority over --model")
    p.add_argument("--executor-ref", default="", help="ready catalog choice recorded as the executor preference")
    p.add_argument("--runs", type=int, default=2, help="runs per task")
    p.add_argument("--max-completion-tokens", type=int, default=0,
                   help="output cap per model request (default: the engine's default, not the source config's)")
    p.add_argument("--tasks", default="", help="comma-separated task ids (default: all)")
    p.add_argument("--task-root", default=str(TASKS_DIR),
                   help="directory of task directories, e.g. replays written by tools/trace_to_eval.py")
    p.add_argument("--out", default=str(REPO / "output" / "agent-eval"), help="evidence root")
    p.add_argument("--zwai", default=str(REPO / "bin" / "zwai-eval"), help="zwai binary")
    p.add_argument("--boot-timeout", type=float, default=240, help="seconds for engine startup")
    p.add_argument("--review-wait", type=float, default=240, help="seconds to wait for the memory review")
    p.add_argument("--mock", action="store_true", help="scripted offline provider: harness smoke test, not an eval")
    args = p.parse_args(argv)
    if not args.mock and not args.provider:
        p.error("--provider is required unless --mock")
    if args.runs < 1:
        p.error("--runs must be at least 1")
    if args.max_completion_tokens < 0:
        p.error("--max-completion-tokens must not be negative")
    return args


def unwind_on_termination() -> None:
    """SIGTERM and SIGHUP unwind like Ctrl-C, so the current run's finally
    stops its own engine and deletes the data directory that holds the key."""
    def _exit(signum, _frame):
        raise SystemExit(128 + signum)
    for sig in (signal.SIGTERM, signal.SIGHUP):
        signal.signal(sig, _exit)


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    unwind_on_termination()
    provider = None
    args.models = None
    if not args.mock:
        config_text = Path(args.config).read_text()
        args.models = protocol.prepare_models(config_text, args.provider, args.model,
                                               planner_ref=args.planner_ref, executor_ref=args.executor_ref)
        provider = next(p for p in args.models["providers"] if p["id"] == args.models["planner"]["provider_id"])
    tasks = load_tasks([t for t in args.tasks.split(",") if t], Path(args.task_root))
    stamp = dt.datetime.now().strftime("%Y%m%d-%H%M%S")
    out_dir = Path(args.out) / stamp
    out_dir.mkdir(parents=True, exist_ok=True)
    secrets = [provider["api_key"]] if provider and provider.get("api_key") else []
    results = []
    for task in tasks:
        for run_idx in range(1, args.runs + 1):
            print(f"[{task['id']} run {run_idx}/{args.runs}] ...", flush=True)
            rec = run_once(task, run_idx, args, provider, out_dir)
            status = "PASS" if rec.get("passed") else ("ERROR" if rec.get("harness_error") else "FAIL")
            print(f"[{task['id']} run {run_idx}/{args.runs}] {status} in {rec['wall_s']}s", flush=True)
            results.append(rec)
    meta = {
        "started": stamp,
        "provider": grade.provider_summary(provider) if provider else {"mock": True},
        "runs_per_task": args.runs,
        "max_completion_tokens": args.max_completion_tokens or "engine default",
        "zwai": args.zwai,
        "source": grade.git_describe(REPO),
        "project_mode": args.project_mode,
        "models": protocol.model_summary(args.models) if args.models else {"mock": True},
    }
    summary = grade.summarize(results)
    report = {"meta": meta, "summary": summary, "results": results}
    protocol.private_write(out_dir / "report.json", grade.redact(json.dumps(report, indent=2, ensure_ascii=False), secrets))
    protocol.private_write(out_dir / "report.md", grade.redact(grade.render_markdown(meta, summary, results), secrets))
    print(f"report: {out_dir / 'report.md'}")
    return 0 if all(not r.get("harness_error") for r in results) else 2


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
