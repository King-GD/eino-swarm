"""Frozen skill variants and exact task-read observations for paired evals."""

from __future__ import annotations

import hashlib
import json
import os
import re
from pathlib import Path


VARIANTS = ("original", "removed", "candidate")
DEFAULT_INDEX_MAX = 50
INDEX_INTROS = (
    "Procedures recorded in this project. Only the summaries are here:",
    "Procedures recorded in the shared skill library. Only the summaries are here:",
)
MANAGER_INTRO = "You are the manager of a team of AI agents, working alongside a human."
# Equivalent to Go's unicode.IsSpace, used by strings.Fields and TrimSpace.
GO_SPACE = "\t\n\v\f\r \x85\xa0\u1680\u2000\u2001\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200a\u2028\u2029\u202f\u205f\u3000"
GO_WORD = re.compile(f"[^{re.escape(GO_SPACE)}]+")


def validate_spec(value, names: list[str], checks: list[dict], root: Path) -> dict:
    if not isinstance(value, dict) or set(value) - {"target", "scope", "applicable", "candidate_file", "index_max"}:
        raise ValueError("invalid skill_eval fields")
    if value.get("target") not in names or len(set(names)) != len(names):
        raise ValueError("skill_eval target needs one uniquely named seed")
    if value.get("scope") not in ("project", "library") or type(value.get("applicable")) is not bool:
        raise ValueError("skill_eval requires project/library scope and boolean applicability")
    cap = value.get("index_max", DEFAULT_INDEX_MAX)
    if type(cap) is not int or cap < 2:
        raise ValueError("skill_eval index_max must be at least 2")
    if "candidate_file" in value:
        skill_path(root, value["candidate_file"])

    def has_skill_check(check):
        return (check.get("type") == "tool_count" and check.get("tool") == "skill_view"
                or any(has_skill_check(c) for c in check.get("checks", [])))

    if any(has_skill_check(c) for c in checks):
        raise ValueError("skill_view belongs in trajectory metrics, not outcome checks")
    return {**value, "index_max": cap}


def skill_path(root: Path, value) -> Path:
    if not isinstance(value, str) or not value:
        raise ValueError("skill file needs a task-relative path")
    path = root / value
    if Path(value).is_absolute() or not path.resolve().is_relative_to(root.resolve()) or not path.is_file():
        raise ValueError("skill file must be a regular file in the task directory")
    return path


def frozen_variant(task: dict, variant: str) -> dict:
    spec = task["skill_eval"]
    target, cap = spec["target"], spec["index_max"]
    source = {entry["name"]: entry["file"] for entry in task["skills"]}
    original_prefix = sorted(source)[:cap]
    if variant == "removed":
        del source[target]
        if target in original_prefix and len(source) >= cap:
            cap -= 1
    elif variant == "candidate":
        candidate = spec.get("candidate_file")
        if not candidate or file_sha(skill_path(task["dir"], candidate)) == file_sha(skill_path(task["dir"], source[target])):
            raise ValueError(f"{task['id']}: candidate arm requires a different skill document")
        source[target] = candidate
    elif variant != "original":
        raise ValueError("unknown skill variant")
    hashes = {name: file_sha(skill_path(task["dir"], path)) for name, path in sorted(source.items())}
    return {"variant": variant, "target": target, "scope": spec["scope"], "applicable": spec["applicable"],
            "files": source, "sha256": hashes, "index_max": cap, "visible_names": sorted(source)[:cap]}


def file_sha(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def seed(directory: Path, task: dict, frozen: dict) -> None:
    for name, relative in frozen["files"].items():
        content = skill_path(task["dir"], relative).read_bytes()
        if hashlib.sha256(content).hexdigest() != frozen["sha256"][name]:
            raise ValueError("skill seed changed after protocol freeze")
        path = directory / "skills" / name / "SKILL.md"
        path.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
        fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(fd, "wb") as out:
            out.write(content)


def content_text(value) -> str:
    if isinstance(value, str):
        return value
    if isinstance(value, list):
        return "\n".join(part["text"] for part in value if isinstance(part, dict) and isinstance(part.get("text"), str))
    return ""


def content_revision(description: str, body: str) -> str:
    description = " ".join(GO_WORD.findall(description))
    body = body.replace("\r\n", "\n").strip(GO_SPACE)
    return hashlib.sha256((description + "\n" + body).encode()).hexdigest()


def model_input(request: dict, prompt: str, expected_lines: list[str], scope: str) -> dict | None:
    """Observe only task model requests; preserve neither messages nor matching text."""
    items = request.get("messages", request.get("input", []))
    tools = request.get("tools", [])
    if not isinstance(items, list) or not isinstance(tools, list):
        return None
    has_tool = any(isinstance(t, dict) and (t.get("name") == "skill_view" or
                   (isinstance(t.get("function"), dict) and t["function"].get("name") == "skill_view")) for t in tools)
    user = [content_text(m.get("content")).strip() for m in items if isinstance(m, dict) and m.get("role") == "user"]
    if not user or user[0] != prompt.strip():
        return None
    system = [content_text(request.get("instructions"))]
    system.extend(content_text(m.get("content")) for m in items if isinstance(m, dict) and m.get("role") in ("system", "developer"))
    if not any(text.startswith(MANAGER_INTRO + "\n") for text in system):
        return None
    expected_intro = INDEX_INTROS[0 if scope == "project" else 1] if expected_lines else ""
    indexes = []
    for text in system:
        lines = text.split("\n")
        for offset, line in enumerate(lines):
            if line != "## Skills":
                continue
            heading_spacing = lines[offset + 1:offset + 2]
            if heading_spacing != [""] or len(lines) <= offset + 2:
                indexes.append(None)
                continue
            intro = lines[offset + 2]
            if intro in INDEX_INTROS and lines[offset + 3:offset + 4] == [""]:
                entries = []
                for entry in lines[offset + 4:]:
                    if not re.match(r"^- [a-z0-9-]+ — ", entry):
                        break
                    entries.append(entry)
                indexes.append((intro, entries))
            elif intro.startswith("No skills recorded yet. skill_view opens only names from this index,"):
                indexes.append(("", []))
            else:
                indexes.append(None)
    return {"index_matches": has_tool and indexes == [(expected_intro, expected_lines)], "matched_task": True}


def trajectory(traces: list[dict], frozen: dict, expected_revision: str | None, expected_catalog: str) -> dict:
    target = frozen["target"]
    attempts, reads, incomplete, different = [], [], [], []
    for trace in traces:
        calls, results = {}, {}
        turn = trace.get("turn") or {}
        for event in trace.get("events", []) or []:
            if event.get("source_thread_id") or event.get("source_turn_id") or not event.get("tool_call_id"):
                continue
            if event.get("agent_id") in ("memory-reviewer", "project-distiller"):
                continue
            if (not event.get("thread_id") or not event.get("turn_id") or not event.get("agent_id")
                    or type(event.get("seq")) is not int or event["seq"] <= 0):
                continue
            if (turn.get("id") and turn["id"] != event["turn_id"]
                    or turn.get("thread_id") and turn["thread_id"] != event["thread_id"]):
                continue
            key = (event.get("thread_id"), event.get("turn_id"), event.get("agent_id"),
                   event.get("generation"), event["tool_call_id"])
            if event.get("kind") == "tool_call":
                calls.setdefault(key, []).append(event)
            elif event.get("kind") == "tool_result":
                results.setdefault(key, []).append(event)
        for key, events in calls.items():
            matches = []
            for call in events:
                text = call.get("text") or ""
                if not (text.startswith("skill_view(") and text.endswith(")")):
                    continue
                try:
                    args = json.loads(text[len("skill_view("):-1])
                except ValueError:
                    continue
                if isinstance(args, dict) and isinstance(args.get("name"), str) and args["name"].strip() == target:
                    matches.append(call)
            if not matches:
                continue
            attempts.extend(e.get("seq") for e in matches)
            found = results.get(key, [])
            if len(events) != 1 or len(found) != 1 or found[0].get("seq", 0) <= matches[0].get("seq", 0):
                incomplete.extend(e.get("seq") for e in matches)
                continue
            result = found[0]
            if result.get("err"):
                continue
            revision, provenance = None, "legacy_result"
            if "skill_read" in result:
                receipt = result["skill_read"]
                if (not isinstance(receipt, dict) or receipt.get("catalog") != expected_catalog
                        or receipt.get("name") != target or not isinstance(receipt.get("revision"), str)
                        or not re.fullmatch(r"[a-f0-9]{64}", receipt["revision"])):
                    incomplete.append(matches[0]["seq"])
                    continue
                revision, provenance = receipt["revision"], "durable_skill_read"
            else:
                try:
                    body = json.loads(result.get("text") or "")
                except ValueError:
                    incomplete.append(matches[0]["seq"])
                    continue
                if (isinstance(body, dict) and body.get("success") is True and body.get("name") == target
                        and isinstance(body.get("body"), str) and isinstance(body.get("description"), str)):
                    revision = content_revision(body["description"], body["body"])
            if revision is None:
                continue
            if revision != expected_revision:
                different.append(result["seq"])
                continue
            reads.append({"thread_id": key[0], "turn_id": key[1], "actor": key[2], "generation": key[3],
                          "call_seq": matches[0]["seq"], "result_seq": result["seq"], "revision": revision,
                          "catalog": expected_catalog, "provenance": provenance})
    return {"applicable": frozen["applicable"], "attempts": len(attempts), "successful_reads": len(reads),
            "incomplete_attempts": len(incomplete), "different_revision_reads": len(different), "reads": reads,
            "expected_discovery": bool(frozen["applicable"] and target in frozen["sha256"]),
            "observed_unnecessary_attempt": not frozen["applicable"] and bool(attempts)}
