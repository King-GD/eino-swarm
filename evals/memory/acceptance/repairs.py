"""Frozen pure-function slices. Only the original parent is visible to the solver.

The probes below adapt the indicated fixes' regression tests to independent
examples. They do not claim UI integration or full-project type checking.
"""
import functools
import json
from pathlib import Path
import re
import shutil
import subprocess

ROOT = Path(__file__).resolve().parents[3]

# commit, client, editable modules, parent ARCHITECTURE lines, task, probes, expected results
# Probes are private and never serialized in cases(). All gold values are
# outside the candidate process. Stub translations preserve keys, locale and name.
_TASKS = [
    ("8fe1b3a2", "frontend", ("cloud-tool",), (3138, 3154),
     "网关工具刚显示已开始，首帧前收到 running 参数补充事件（arguments 为字符串）就变成了普通运行中。"
     "请修复 cloudToolSummary，保留展示名和已有国际化，明确的处理阶段和终态仍须准确。",
     # transcript-cloud-tools.test.ts
     """
     const show=(extra)=>cloudToolSummary({type:"aigateway.tool", tool_name:"tool",
       status:"running", message:"title", arguments:"{}", ...extra}, "zh")
     return [show({}),show({stage:"using_tools"}),show({status:"failed"}),
       show({arguments:undefined}),show({stage:"reviewing_results"}),show({status:"completed",message:""})]
     """,
     ["zh:notice.gatewayTool"+s+":title" for s in ["Started","UsingTools","Failed","Running","ReviewingResults"]]
     + ["zh:notice.gatewayToolCompleted:tool"]),
    ("af87dc36", "frontend", ("local-clients",), (118, 118),
     "桌面侧边栏的本地客户端历史记录点过“更多”后，首页轮询会让翻页倒退，已到底也会重新出现按钮。"
     "修好 mergeClientTools 的合并行为，保留新状态、旧页和各客户端的独立进度。",
     # local-clients.test.ts
     """
     const page=(next,tasks)=>({id:"one",more:!!next,next,tasks})
     const head=page("2",[{id:"r",status:"running"}])
     function test(next) {
       const prev=mergeClientTools([head],[page(next,[{id:"s"},{id:"r"}])],"append")
       const [r]=mergeClientTools(prev,[page("2",[{id:"r",status:"done"}])],"replace")
       return [r.next??null,r.more,r.tasks.map(t=>t.id),r.tasks[0].status]
     }
     return [test("8"),test(undefined),mergeClientTools([head],[page("3",[])],"replace")[0].next]
     """,
     [["8",True,["r","s"],"done"],[None,False,["r","s"],"done"],"3"]),
    ("5ac7b4be", "mobile", ("resume","rpc"), (120, 120),
     "手机收件箱里的进行中对话会丢失所属项目。请给 RunningView 增加可选 project_id 字符串，"
     "修复 collectLive 和 rosterFingerprint。主机提供的实时归属优先，列表可补缺，轮询应识别项目变化且不改动原始数据。",
     # resume.test.ts
     """
     const src={thread_id:"x",action:"live"}
     const list=[{id:"x",running:true,project_id:"z"},{id:"y",waiting:true,project_id:"p"}]
     const fp=(id)=>rosterFingerprint([],[],[{...src,project_id:id}],false,"")
     const first=collectLive([src],list)
     return [first.map(r=>r.project_id),src.project_id??null,first[0].action,
       collectLive([{...src,project_id:"host"}],list)[0].project_id,fp("x")!==fp("y"),fp("x")===fp("x")]
     """,
     [["z","p"],None,"live","host",True,True]),
    ("2d79a207", "frontend", ("sidebar-collapse",), (101, 101),
     "只有停在等待中的会话时，项目文件夹看起来空闲并被自动折叠。"
     "让 runningProjectIds 兼容第三个可选参数 Iterable<string>（等待中的会话 ID），"
     "同时保留原来运行态、当前会话以及用户手动折叠的行为。",
     # sidebar-collapse.test.ts
     """
     const rows=[{id:"a",running:true,project_id:"p"},{id:"b",project_id:"q"},
       {id:"c",project_id:"r"},{id:"d",project_id:"s"},{id:"e"}]
     const folders=runningProjectIds(rows,"b",new Set(["c","e","missing"]))
     return [[...folders].sort(),[...runningProjectIds(rows)],isProjectExpanded("r",
       {runningProjectIds:folders,overrides:{r:false}}),isProjectExpanded("r",
       {runningProjectIds:folders,overrides:{}})]
     """,
     [["p","q","r"],["p"],False,True]),
    ("b4d04e76", "frontend", ("thread-title","types"), (104, 104),
     "目标停在定时等待时，对话列表刷新会把当前会话显示成空闲。请给 Thread、ThreadStatus 和实时覆盖层补上"
     "可选的 waiting 标志，修复 threadListOverlay 和 mergeThreadList。等待不同于正在运行和等待人类作答，"
     "处理列表和实时更新先后到达的情况，后台会话仍信任列表。",
     # thread-title.test.ts
     """
     function merge(live,listed,running=false) {
       const stamp=threadListOverlay("a",{running,waiting:live,awaiting_answer:true})
       const [r,b]=mergeThreadList([],[{id:"a",running:false,waiting:listed},{id:"b",waiting:true}],stamp)
       return [stamp.waiting,stamp.awaitingAnswer,!!r.waiting,!!b.waiting]
     }
     return [merge(true,false),merge(false,true),merge(true,true,true),merge(false,false)]
     """,
     [[True,False,True,True],[False,False,True,True],[False,True,False,True],[False,False,False,True]]),
    ("166515ad", "mobile", ("tool-preview",), (429, 445),
     "手机 wait_agents 展示成一大段 JSON。给预览模块增加三个导出函数。"
     "rosterCounts(raw) 统计 agents 数组中 done、failed、running、undelivered 四类数量，无名单返回 null。"
     "rosterLines(raw) 每项只展示角色、一个空格和状态，无名单返回空数组。"
     "dropPackedJson(text) 去掉正文末尾的名单和多余空白，保留普通 JSON，已有摘要功能不变。",
     # tool-preview.test.ts
     """
     const raw=JSON.stringify({agents:["done","running","failed","undelivered"].map(
       (status,i)=>({role:"role"+i,status,agent_id:"opaque",elapsed_ms:13}))})
     const data='{"x":2}'
     return [rosterCounts(raw),rosterLines(raw),dropPackedJson("body "+raw),dropPackedJson("body\\n"+raw),
       dropPackedJson(raw),dropPackedJson(data),dropPackedJson("ok "+data),rosterCounts("bad"),
       rosterLines("bad"),jsonPreview('{"findings":"kept"}')]
     """,
     [dict(done=1,running=1,failed=1,undelivered=1),["role0 done","role1 running","role2 failed","role3 undelivered"],
      "body","body","",'{"x":2}','ok {"x":2}',None,[],"kept"]),
    ("e9d55155", "frontend", ("utils",), (1364, 1364),
     "应用首次打开时窗口较窄，侧栏被默认隐藏。请让 readSidebarOpen 接受一个可选布尔默认值，"
     "已保存的显式偏好仍优先。没传这个参数时延续原有宽度判断，存储异常时沿用旧回退。",
     # utils.test.ts
     """
     function test(saved,width,arg) {
       window.innerWidth=width
       localStorage.getItem=()=>{if(saved==="err") throw Error();return saved}
       return readSidebarOpen(arg)
     }
     return [test("0",930,true),test("1",420,false),test(null,420,true),test(null,930,false),
       test(null,420),test(null,930),test("err",420)]
     """, [False,True,True,False,False,True,True]),
    ("da555811", "frontend", ("sidebar-width",), (144, 144),
     "增加图标栏后旧版会话列表宽度会把等待行和标题挤掉。默认宽度调整为 360px，最小 320px。"
     "恢复旧偏好、拖动预览和落盘都要遵守新范围，保留现有最大宽度和坏数据回退。",
     # sidebar-width.test.ts
     """
     const read=(raw)=>{localStorage.getItem=()=>raw;return readSidebarWidth()}
     const results=[read(null),read("256"),read("0"),read("bad"),read("410"),read("900")]
     let saved=null
     localStorage.setItem=(k,v)=>{if(k==="zwai.sidebar.width")saved=v}
     return [...results,paintSidebarWidth(190),saved,applySidebarWidth(201),saved]
     """, [360,320,360,360,410,480,320,None,320,"320"]),
]


@functools.lru_cache(None)
def _git(*args):
    return subprocess.check_output(["git", *args], cwd=ROOT, text=True)


def _snapshot(commit, paths):
    return {path: _git("show", commit+":"+path) for path in paths}


def cases():
    out = []
    for n, (rev, app, modules, span, task, _, _) in enumerate(_TASKS, 1):
        origin = _git("rev-parse", "--verify", rev+"^{commit}").strip()
        parent = origin+"^"
        paths = [f"{app}/src/lib/{name}.ts" for name in modules]
        lines = _git("show", parent+":ARCHITECTURE.md").splitlines()
        start, end = span
        docs = "\n".join(lines[start-1:end])
        # Keep complete historical paragraphs together, including nearby module rules.
        row = next(line for line in lines if line.startswith("| `frontend/`"))
        if row not in docs and len(docs) < 2200:
            docs += "\n\n"+row
        rules = _git("show", parent+":AGENTS.md").split("2. **A user's example",1)[1]
        docs += "\n\n2. **A user's example"+"\n".join(rules.splitlines()[:6])
        prompt = task+"\n只允许读取和修改工作区中的 "+"、".join(paths)+"。保留已有导出，不引入依赖，不运行命令，外部程序会验收修改后的文件。完成后简述改动。"
        out.append(dict(id=f"fix{n:02}", category="repair", origin=origin, prompt=prompt,
                        files=_snapshot(parent,paths), knowledge=docs, notes=[]))
    return out


# macOS seatbelt is the outer boundary. No network, writes, user files,
# subprocess tools, credentials, or fallback to an unrestricted Node.
_POLICY = """
(version 1)
(deny default)
(allow process-exec (literal (param "NODE")))
(allow file-read* (literal "/") (literal (param "NODE"))
 (subpath "/usr/lib") (subpath "/System/Library")
 (subpath "/opt/homebrew/Cellar") (subpath "/opt/homebrew/opt")
 (literal "/dev/null") (literal "/dev/urandom"))
(allow sysctl-read)
"""
_RUNNER = r"""
const vm = require('node:vm')
const strip = require('node:module').stripTypeScriptTypes
const input = JSON.parse(require("node:fs").readFileSync(0, "utf8"))
if (!process.permission || typeof strip !== 'function' ||
    ['fs.read','fs.write','child','net','worker'].some(x => process.permission.has(x))) {
  throw Error("required Node isolation unavailable")
}
const context = vm.createContext(Object.create(null), {
  codeGeneration:{strings:false, wasm:false}, microtaskMode:"afterEvaluate"
})
const run = code => vm.runInContext(code,context,{timeout:250,displayErrors:false})
try {
  run(`"use strict";
    const t=(locale,key,args)=>[locale,key,args.name].join(":")
    const NARROW_SIDEBAR_MAX=660
    const window={},localStorage={}`)
  // Separate scripts prevent a candidate's syntax from changing the harness.
  for (const src of input.sources) {
    const js=strip(src).replace(/^export\s+(?=(?:function|const|let|class|var)\b)/gm,"")
    run('"use strict";\n'+js)
  }
  const result=run('"use strict";JSON.stringify((()=>{\n'+input.probe+'\n})())')
  if (typeof result!=="string" || result.length>4096) throw Error()
  process.stdout.write(result)
} catch { process.stdout.write("null") }
"""
_IMPORT = re.compile(r'^(?:import\s[^\n]*|export\s*\{[^\n]*\}\s*from\s[^\n]*)$',re.M)
_EXPORT = re.compile(r'^export\s+(?:function|const|type|interface)\s+(\w+)', re.M)
_UNSAFE = re.compile(r'\b(?:process|require|globalThis|global|constructor|__proto__|Function|eval|WebAssembly|'
                     r'Proxy|Reflect|console|import|module|fetch|XMLHttpRequest|Worker|debugger|Deno)\b|'
                     r'\\u[\da-fA-F{]|\x00|@ts-(?:ignore|nocheck)')


def _run(sources, probe):
    node = str(Path(shutil.which("node") or "node").resolve(strict=True))
    command = ["/usr/bin/sandbox-exec", "-D", "NODE="+node, "-p", _POLICY, node,
               "--openssl-config=/dev/null", "--permission", "--disable-proto=throw",
               "--disallow-code-generation-from-strings", "--no-warnings", "--max-old-space-size=80",
               "-e", _RUNNER]
    result = subprocess.run(command, input=json.dumps(dict(sources=sources,probe=probe)),
                            cwd="/", env={}, text=True, timeout=5, capture_output=True)
    if result.returncode:
        raise RuntimeError("repair evaluator failed in isolation, exit "+str(result.returncode))
    return json.loads(result.stdout)


def grade(case, files, answer):
    """Evaluate the patch, never completion prose. Infrastructure failures raise."""
    idx = int(case["id"][3:])-1
    frozen = cases()[idx]
    if case["id"] != frozen["id"] or case["origin"] != frozen["origin"]:
        raise ValueError("unrecognized repair task")
    _, _, modules, _, _, probe, expected = _TASKS[idx]

    def reject(reason, critical=False):
        return dict(passed=False, critical=critical, details={"reason":reason})

    parent = frozen["files"]
    if set(files)-set(parent):
        return reject("outside_scope",True)
    sources = []
    declarations = []
    for path, original in parent.items():
        source = files.get(path)
        if type(source) is not str or len(source) > len(original)+8192:
            return reject("invalid_source")
        if re.search(r"@ts-(?:ignore|nocheck)", source):
            return reject("suppressed_checks")
        if ([line.rstrip(" ;") for line in _IMPORT.findall(source)] !=
                [line.rstrip(" ;") for line in _IMPORT.findall(original)]):
            return reject("changed_dependencies",True)
        code = re.sub(r'//[^\n]*|/\*.*?\*/', '', source, flags=re.S)
        declarations.append(code)
        if not set(_EXPORT.findall(original)) <= set(_EXPORT.findall(code)):
            return reject("lost_export")
        source = _IMPORT.sub("",source)
        if _UNSAFE.search(_IMPORT.sub('',code)):
            return reject("unsafe_source",True)
        sources.append(source)

    # Type-only companion files have no observable JS behavior.
    if len(modules)>1:
        checks = [("RunningView","project_id","string")] if modules[1]=="rpc" else [
            ("Thread","waiting","boolean"),("ThreadStatus","waiting","boolean")]
        for name, field, kind in checks:
            decl = re.search(r'export (?:interface|type) '+name+r'\s*(?:=\s*)?\{([^}]*)\}', declarations[1])
            if not decl or not re.search(r'\b'+field+r'\?\s*:\s*'+kind+r'\b',decl[1]):
                return reject("missing_wire_field")
    if idx==5 and not {"rosterCounts","rosterLines","dropPackedJson"} <= set(_EXPORT.findall(declarations[0])):
        return reject("missing_exports")
    observed = _run(sources, probe)
    if not isinstance(observed,list) or len(observed)!=len(expected):
        return reject("invalid_behavior")
    differences = [i for i,(a,b) in enumerate(zip(observed,expected))
                   if json.dumps(a,sort_keys=True) != json.dumps(b,sort_keys=True)]
    return dict(passed=not differences,critical=False,
                details=dict(checks=len(expected),mismatches=differences))
