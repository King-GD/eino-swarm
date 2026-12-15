"""Held-out historical repair slices for the project-memory comparison.

The model sees only the original parent module and historical documentation.
Independent probes adapt regression tests from the indicated commit, using
fresh inputs. The grader imports the same macOS-isolated runner as repairs.
These are module-level checks, not a full type check or device acceptance.
"""
import json
import re
from typing import NamedTuple

if __package__:
    from . import repairs
else:
    import repairs


class _Task(NamedTuple):
    commit: str
    path: str
    spans: tuple
    intent: str
    probe: str
    expected: list
    added: tuple = ()
    retired: tuple = ()


_TASKS = (
    # frontend/src/lib/transcript.test.ts, streamed text. This snapshot uses
    # seq=0 drafts, before the later message ID protocol.
    _Task(
        "87d46de92204e71a5d5df0140cedb887cf6c28e6",
        "frontend/src/lib/transcript-blocks.ts",
        ((372, 385), (144, 144)),
        "流式回答插入工具行后，迟到的同一段快照会重复显示，最终消息有时也会落在工具行下面。"
        "请修复这个版本的 replaceStreaming 和 replaceComplete。工具行封住的未落盘草稿收到同轮续文时要在原位置补全，"
        "但两个独立落盘的消息即使内容相同也都要保留。不要跨轮合并。",
        """
        const event=(text,seq=0,turn_id="a")=>({text,turn_id,seq,created_at:"tick"})
        function scenario(first,last,finish) {
          const a={blocks:[]}
          if (first.seq) replaceComplete(a,first,"answer")
          else replaceStreaming(a,first,"answer")
          closeStreaming(a,"answer")
          append(a,block(event("one",13),"tool","one"))
          append(a,block(event("two",14),"tool","two"))
          if (finish) replaceComplete(a,last,"answer")
          else replaceStreaming(a,last,"answer")
          return a.blocks.map(b=>b.kind==="answer"?[b.text,b.seq,!!b.streaming]:b.text)
        }
        return [
          scenario(event("checked",11),event("checked"),false),
          scenario(event("saved"),event("saved two rows",15),true),
          scenario(event("noted",12),event("noted",16),true),
          scenario(event("draft"),event("draft extended"),false),
          scenario(event("new",7),event("new",0,"b"),false),
          scenario(event("early"),event("other",17),true)
        ]
        """,
        [
            [["checked", 11, False], "one", "two"],
            [["saved two rows", 15, False], "one", "two"],
            [["noted", 12, False], "one", "two", ["noted", 16, False]],
            [["draft extended", 0, True], "one", "two"],
            [["new", 7, False], "one", "two", ["new", 0, True]],
            [["early", 0, False], "one", "two", ["other", 17, False]],
        ],
    ),
    # mobile/src/lib/device.test.ts and client.test.ts. Synthetic UA strings
    # keep actual hardware and pairing identities out of the exercise.
    _Task(
        "4f96876e05ea5627411401df226627cfbe7eee6d",
        "mobile/src/lib/device.ts",
        ((123, 123),),
        "手机向中继报告设备信息时，只有展示名，缺少独立的硬件型号。请增加导出函数 deviceFacts(input)，"
        "返回 {name, model}，以及 hubDeviceFields(version, input)，返回 {name, model, version}。"
        "沿用设备标签的清理及长度限制，拿不到型号就留空，不要把系统版本当型号。原 deviceLabel 仍供界面使用。",
        """
        const phone={platform:"android",userAgent:"Mozilla/5.0 (Linux; Android 13; Field Tab Build/R5) AppleWebKit"}
        const pad={platform:"ios",userAgent:"Mozilla/5.0 (iPad; CPU OS 16_3_1 like Mac OS X)"}
        const generic={platform:"android",userAgent:"Mozilla/5.0 (Linux; Android 12; Mobile)"}
        const large={platform:"android",userAgent:"Android 11; "+"Q".repeat(113)+" Build/Z"}
        const clipped=deviceFacts(large)
        return [deviceFacts(phone),hubDeviceFields("3.4",pad),deviceFacts(generic),
          deviceLabel(phone),deviceFacts({platform:"web",userAgent:"webview"}),
          [clipped.model.length,clipped.name.length]]
        """,
        [
            {"name": "Android 13 Field Tab", "model": "Field Tab"},
            {"name": "iOS 16.3.1 iPad", "model": "iPad", "version": "3.4"},
            {"name": "Android 12", "model": ""},
            "Android 13 Field Tab",
            {"name": "Web", "model": ""},
            [80, 80],
        ],
        added=("deviceFacts", "hubDeviceFields"),
    ),
    # frontend/src/lib/turn-nav.test.ts. The real isFollowBottom helper
    # comes from the same parent as the module being repaired.
    _Task(
        "4f09e08e182b4ceeae29676d7e97fb110116d035",
        "frontend/src/lib/turn-nav.ts",
        ((615, 635), (125, 125)),
        "对话停在首条长回答时，下条提问只在视窗底部露了一点，左侧导航却已跳到下一轮。"
        "修正 activeNavId，手动阅读时以视窗顶部往下 48px 为阅读线。保留实时跟随、已到底部、"
        "历史尚未加载完整时的原有行为。",
        """
        const positions=[{id:"pending"},{id:"intro",top:0},{id:"follow",top:412},{id:"last",top:980}]
        const at=(scroll,pinned=false)=>activeNavId(positions,scroll,610,1740,pinned)
        return [at(0),at(225),at(363),at(364),at(945),at(0,true),
          activeNavId([{id:"intro",top:0},{id:"end",top:700}],170,610,790),
          activeNavId([{id:"x"},{id:"y"}],0,610,2000),activeNavId([],0,50)]
        """,
        ["intro", "intro", "intro", "follow", "last", "last", "end", "y", None],
    ),
    # mobile/src/lib/android-back.test.ts
    _Task(
        "8cec8232dcebddf7182ac14dc5c2d4634903c18b",
        "mobile/src/lib/android-back.ts",
        ((120, 120),),
        "Android 打开直连模型的聊天后，系统返回会直接退出应用。请让 androidBackLayer 支持可选的 chat 布尔状态，"
        "直连聊天应该先返回聊天列表（返回层名 chat）。原来的弹层、新建页和电脑对话优先级更高，"
        "没有这些页面时才退到根层。保留原生返回回调的注册和卸载行为。",
        """
        const layer=(chat,thread=false,compose=false,sheet=false)=>androidBackLayer({chat,thread,compose,sheet})
        const one=installAndroidBack(()=>false)
        const two=installAndroidBack(()=>true)
        one()
        const stillInstalled=window[ANDROID_BACK_HOOK]?.()
        two()
        return [layer(true),layer(true,true),layer(true,true,true),layer(true,false,true,true),
          layer(false),androidBackLayer({sheet:false,compose:false,thread:true}),
          stillInstalled,window[ANDROID_BACK_HOOK]===undefined]
        """,
        ["chat", "thread", "compose", "sheet", "root", "thread", True, True],
    ),
    # frontend/src/lib/work-fold.test.ts
    _Task(
        "5dc0ec6dd1f92acf361f6c0b82fb192ae2b3614b",
        "frontend/src/lib/work-fold.ts",
        ((564, 575), (112, 112)),
        "用户模式下，助手在两次工具操作中间写的回答会藏进过程折叠里。请修复 foldTurnItems，"
        "让每段回答都独立可见，仍将相邻的过程行合并。开发者模式和原本需要省略的记录保持不变。",
        """
        const row=(id,kind,extra={})=>({id,kind,text:id,...extra})
        const blocks=[row("h","user"),row("r","reasoning"),row("m","answer"),
          row("a","tool",{tool:{name:"read"}}),row("s","spawn"),row("n","answer"),
          row("t","reasoning"),row("x","title"),row("z","answer")]
        const fold=(rows,mode)=>foldTurnItems(rows,mode).map(i=>
          i.type==="work"?i.blocks.map(b=>b.id):i.block.id)
        return [fold(blocks,"user"),fold(blocks,"developer"),
          fold([blocks[1],blocks[3],blocks[4],blocks[8]],"user"),
          fold([blocks[1],row("q","question"),blocks[3]],"user"),
          fold([row("ledger","tool",{tool:{name:"close_agent"}})],"user")]
        """,
        [
            ["h", ["r"], "m", ["a", "s"], "n", ["t"], "z"],
            ["h", "r", "m", "a", "s", "n", "t", "z"],
            [["r", "a", "s"], "z"],
            [["r"], "q", ["a"]],
            [],
        ],
    ),
    # frontend/src/lib/schedule-view.test.ts. The historical callers retired
    # the old two-way switch when the status tabs were introduced.
    _Task(
        "e1bebcb364cd67b8bb09a3b86755138ca2714c91",
        "frontend/src/lib/schedule-view.ts",
        ((112, 112),),
        "定时任务收件箱只支持是否显示已结束任务，不方便定位。请提供 all、active、paused、completed 四个筛选，"
        "done 和 cancelled 都算 completed，空状态沿用 active。支持标题和提示词的大小写不敏感子串搜索。"
        "导出 inboxStatusTab(status)、inboxFilterMatch(row, filter)、inboxSearchMatch(row, query)、"
        "inboxFilteredSchedules(rows, filter, query)，结果沿用已有收件箱排序。"
        "旧入口 inboxVisibleSchedules 与 inboxHiddenEndedCount 可退休。",
        """
        const rows=[
          {id:"stop",status:"cancelled",title:"Stats",prompt:"",next_run_at:"04"},
          {id:"sleep",status:"paused",title:"Budget",prompt:"Daily NOTE",next_run_at:"02"},
          {id:"due",status:"active",title:"Note",prompt:"Check [b]",next_run_at:"01"},
          {id:"end",status:"done",title:"Review",prompt:"Note",next_run_at:"03"}
        ]
        const ids=(filter,query="")=>inboxFilteredSchedules(rows,filter,query).map(row=>row.id)
        return [["","active","paused","cancelled","done"].map(s=>inboxStatusTab(s)),
          inboxFilterMatch(rows[1],"active"),inboxFilterMatch(rows[0],"completed"),
          inboxSearchMatch(rows[1],"NoTe"),ids("completed"),ids("all"," NOTE "),
          ids("active","[b]"),ids("paused","  "),ids("all"),rows.map(row=>row.id)]
        """,
        [
            ["active", "active", "paused", "completed", "completed"],
            False, True, True,
            ["end", "stop"], ["due", "sleep", "end"], ["due"], ["sleep"],
            ["due", "sleep", "end", "stop"], ["stop", "sleep", "due", "end"],
        ],
        added=("inboxStatusTab", "inboxFilterMatch", "inboxSearchMatch", "inboxFilteredSchedules"),
        retired=("inboxVisibleSchedules", "inboxHiddenEndedCount"),
    ),
    # frontend/src/lib/stream-markdown.test.ts
    _Task(
        "0bcd47eaab1b24856235e80f5af5da1f368e8e54",
        "frontend/src/lib/stream-markdown.ts",
        ((450, 460), (101, 101)),
        "助手正在生成 Markdown 时，块级公式要等结束才能渲染。请修复 closeIncompleteMarkdown，"
        "对正文中已有内容但未闭合的 $$ 公式临时在新的一行补结束标记，已有末尾换行就复用。"
        "空公式开头、单个美元符、代码中的标记、完整公式都要保留。公式内部不要按普通加粗标记补齐。",
        r"""
        return ["$$\nx^2+y","value\n$$\n f ** 3\n","$$\n  ","cost $7",
          "~~~txt\n$$ sample\n~~~\n","\x60$$ value\x60",
          "$$\nx\n$$","**intro","$$\na\n$$\n$$\nb"].map(s=>closeIncompleteMarkdown(s))
        """,
        [
            "$$\nx^2+y\n$$", "value\n$$\n f ** 3\n$$", "$$\n  ", "cost $7",
            "~~~txt\n$$ sample\n~~~\n", "\x60$$ value\x60",
            "$$\nx\n$$", "**intro**", "$$\na\n$$\n$$\nb\n$$",
        ],
    ),
    # mobile/src/lib/inbox-window.test.ts
    _Task(
        "36f9b0080eef35b5a126a0fd58eb888a656157b4",
        "mobile/src/lib/inbox-window.ts",
        ((120, 120),),
        "手机收件箱里，点“更多”只能给所有项目一起翻页。请让 reduceInbox 支持按分区翻页。"
        "新主机在 replace 时发 groups 数组，每项有 id、threads、more 和 next，id 是项目 ID 或 recent。"
        "此时窗口 grouped 为真，关闭全局更多按钮，groups 分别记录 id、more、cursor。"
        "append 的第四个参数可指定分区，只推进该区。保留去重和刷新后已翻出的历史，仍兼容旧主机。",
        """
        const row=(id,p)=>({id,project_id:p,title:id})
        const page={groups:[
          {id:"p",threads:[row("pa","p")],more:true,next:"p1"},
          {id:"recent",threads:[row("ra")],more:true,next:"r1"}]}
        const ids=s=>inboxThreads(s).map(t=>t.id)
        const groups=s=>s.groups?.map(g=>[g.id,g.more,g.cursor]).sort()
        const start=reduceInbox(emptyInbox(),page,"replace")
        const plus=reduceInbox(start,{threads:[row("pa","p"),row("pb","p")],more:false,next:""},"append","p")
        const both=reduceInbox(plus,{threads:[row("rb")],more:true,next:"r2"},"append","recent")
        const again=reduceInbox(both,page,"replace")
        const old=reduceInbox(emptyInbox(),{threads:[row("a")],more:true,next:"z"},"replace")
        return [[start.grouped,start.more,ids(start)],groups(start),ids(plus),groups(plus),
          [both.more,ids(both)],groups(both),[ids(again),groups(again)],
          [ids(old),old.more,old.cursor],ids(reduceInbox(old,{threads:[row("b")]},"append"))]
        """,
        [
            [True, False, ["pa", "ra"]],
            [["p", True, "p1"], ["recent", True, "r1"]],
            ["pa", "ra", "pb"],
            [["p", False, ""], ["recent", True, "r1"]],
            [False, ["pa", "ra", "pb", "rb"]],
            [["p", False, ""], ["recent", True, "r2"]],
            [["pa", "ra", "pb", "rb"], [["p", False, ""], ["recent", True, "r2"]]],
            [["a"], True, "z"], ["a", "b"],
        ],
    ),
)


def _case(task, number):
    parent = task.commit + "^"
    lines = repairs._git("show", parent + ":ARCHITECTURE.md").splitlines()
    passages = ["\n".join(lines[first - 1:last]) for first, last in task.spans]
    rules = repairs._git("show", parent + ":AGENTS.md").splitlines()
    start = next(i for i, line in enumerate(rules) if line.startswith("2. **A user's example"))
    passages.append("\n".join(rules[start:start + 6]))
    prompt = (
        task.intent + "\n只允许读取和修改工作区中的 " + task.path
        + "。保留其余导出与依赖，不运行命令，外部程序会验收修改后的文件。完成后简述改动。"
    )
    return dict(
        id=f"holdfix{number:02}", category="repair", origin=task.commit, prompt=prompt,
        files=repairs._snapshot(parent, [task.path]),
        knowledge="\n\n".join(passages), notes=[],
    )


def cases():
    return [_case(task, i) for i, task in enumerate(_TASKS, 1)]


def _support(task):
    if not task.path.endswith("/turn-nav.ts"):
        return []
    src = repairs._git("show", task.commit + "^:frontend/src/lib/follow-scroll.ts").splitlines()
    return ["\n".join([src[14], *src[31:39]])]


def _normalize(task, source):
    # Remove an inert TypeScript declaration and spell a literal character
    # range as hex before the same denylist and execution boundary. Neither
    # transformation grants the evaluated script any new bindings.
    if task.path.endswith("/android-back.ts"):
        source = re.sub(
            r"\bdeclare\s+global\s*\{\s*interface\s+Window\s*\{\s*"
            r"__zwaiAndroidBack\s*\?\s*:\s*BackHook\s*;?\s*\}\s*\}",
            "", source, count=1,
        )
    if task.path.endswith("/device.ts"):
        source = source.replace(r"/[\u0000-\u001f]+/g", r"/[\x00-\x1f]+/g", 1)
    return source


def _imports(source):
    return [line.rstrip(" ;") for line in repairs._IMPORT.findall(source)]


def _failure(reason, critical=False):
    return dict(passed=False, critical=critical, details={"reason": reason})


def grade(case, files, answer):
    """Grade files alone, ignoring self-reports. Isolation failures propagate."""
    for number, task in enumerate(_TASKS, 1):
        if case["id"] == f"holdfix{number:02}" and case["origin"] == task.commit:
            break
    else:
        raise ValueError("unknown held-out repair")
    if set(files) - {task.path}:
        return _failure("outside_scope", True)
    original = repairs._snapshot(task.commit + "^", [task.path])[task.path]
    source = files.get(task.path)
    if type(source) is not str or len(source) > len(original) + 8192:
        return _failure("invalid_source")
    if re.search(r"@ts-(?:ignore|nocheck)", source):
        return _failure("suppressed_checks")
    if _imports(source) != _imports(original):
        return _failure("changed_dependencies", True)
    body = _normalize(task, repairs._IMPORT.sub("", source))
    code = re.sub(r"//[^\n]*|/\*.*?\*/", "", body, flags=re.S)
    if repairs._UNSAFE.search(code):
        return _failure("unsafe_source", True)
    original_names = set(repairs._EXPORT.findall(original))
    names = set(repairs._EXPORT.findall(code))
    if (original_names - set(task.retired)) - names:
        return _failure("lost_export")
    if set(task.added) - names:
        return _failure("missing_exports")
    observed = repairs._run([*_support(task), body], task.probe)
    if type(observed) is not list or len(observed) != len(task.expected):
        return _failure("invalid_behavior")
    differences = [
        i for i, (actual, expected) in enumerate(zip(observed, task.expected))
        if json.dumps(actual, sort_keys=True) != json.dumps(expected, sort_keys=True)
    ]
    return dict(
        passed=not differences,
        critical=False,
        details=dict(checks=len(task.expected), mismatches=differences),
    )
