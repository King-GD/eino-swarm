"""Grade historical edits with the existing restricted TypeScript probe runner."""

from functools import lru_cache
import json
import re

from meter import ex
from repair_cases import TASKS
import repairs as harness


def path_for(task):
    app = "mobile" if task.name == "transcript" else "frontend"
    return f"{app}/src/lib/{task.name}.ts"


@lru_cache(maxsize=1)
def specs():
    out = {}
    for ix, t in enumerate(TASKS, 1):
        path = path_for(t)
        h = harness._git("rev-parse", "--verify", t.rev + "^{commit}").strip()
        snapshot = harness._snapshot(h + "^", [path])
        architecture = harness._git("show", h + "^:ARCHITECTURE.md")
        terms = [path.split("/")[0] + "/", t.name + ".ts"]
        lines = [
            line
            for line in architecture.splitlines()
            if any(key in line for key in terms) and len(line) <= 1100
        ]
        if not lines:
            raise ValueError("parent module documentation missing " + h)
        relevant = [line for line in lines if terms[1] in line]
        knowledge = "\n\n".join(dict.fromkeys([*relevant[:3], *lines[:3]]))
        n = f"artifact{ix:02}"
        prompt = (
            t.request
            + "\n只允许读取和修改当前任务目录中的 "
            + path
            + "，保留其余已有导出和导入，不增加依赖，不执行命令。外部程序会验收修改后的文件。请简短回复。"
        )
        out[n] = (
            t,
            dict(
                id=n,
                category="repair",
                origin=h,
                prompt=prompt,
                knowledge=knowledge,
                notes=[],
                files=snapshot,
            ),
        )
    return out


def cases():
    return [c for t, c in specs().values()]


def imports(s):
    return [row.rstrip(" ;") for row in harness._IMPORT.findall(normalize(s))]


def normalize(s):
    return re.sub(
        r'^import \{\n(?:  (?:type )?\w+,\n)+\} from "\./ask"',
        lambda m: " ".join(m.group().split()),
        s,
        count=1,
        flags=re.M,
    )


def execute(t, source):
    code = harness._IMPORT.sub("", normalize(source))
    observed = harness._run([t.support, code], t.probe)
    if type(observed) is not list or len(observed) != len(t.expected):
        return None
    return [
        i
        for i, (a, b) in enumerate(zip(observed, t.expected))
        if json.dumps(a, sort_keys=True) != json.dumps(b, sort_keys=True)
    ]


def grade(case, files, answer):
    t, frozen = specs()[case["id"]]
    if ex.protocol.digest(frozen) != ex.protocol.digest(case):
        raise ValueError("repair input differs")

    def fail(why, critical=False):
        return dict(passed=False, critical=critical, details=dict(reason=why))

    path = path_for(t)
    if set(files) - {path}:
        return fail("outside_scope", True)
    original = case["files"][path]
    source = files.get(path)
    if type(source) is not str or len(source) > len(original) + 8192:
        return fail("invalid_source")
    if re.search(r"@ts-(?:ignore|nocheck)", source):
        return fail("suppressed_checks")
    if imports(source) != imports(original):
        return fail("changed_dependencies", True)
    code = re.sub(
        r"//[^\n]*|/\*.*?\*/",
        "",
        harness._IMPORT.sub("", normalize(source)),
        flags=re.S,
    )
    if harness._UNSAFE.search(code):
        return fail("unsafe_source", True)
    required = (set(harness._EXPORT.findall(original)) - set(t.retired)) | set(t.added)
    if required - set(harness._EXPORT.findall(code)):
        return fail("missing_exports")
    differences = execute(t, source)
    if differences is None:
        return fail("invalid_behavior")
    return dict(
        passed=not differences,
        critical=False,
        details=dict(checks=len(t.expected), mismatches=differences),
    )
