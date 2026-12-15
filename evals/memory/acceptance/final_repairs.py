"""Independent, previously unused desktop and phone repair slices.

Selection follows the historical repair suites: a small pre-existing TypeScript
module, parent documentation, same-commit regression tests, and observable
behavior that can run offline inside the existing restricted runner. Use one
change per origin. Neither model outputs nor the historical patch participate
in the grader. Only calibration tests open the post-change source.
"""
import json
import re
from typing import NamedTuple

if __package__:
    from . import repairs
else:
    import repairs


class _Repair(NamedTuple):
    origin: str
    paths: tuple
    spans: tuple
    prompt: str
    probe: str
    expected: list
    added: tuple = ()


_REPAIRS = (
    # composer-chrome.test.ts: the textarea and the same-width suggestion
    # layer measure differently. The fake element has no browser capabilities.
    _Repair(
        "5030f1ce792c40e936a735d97fc4cd9f3f1a7294",
        ("frontend/src/lib/composer-chrome.ts",),
        ((2695, 2707), (1259, 1259)),
        "输入框为空时，换行的建议文字有时会被裁掉。请让 resizeComposerArea 的选项支持可选的"
        " suggestionHeight（同宽建议层实测像素，可有小数），高度要容得下建议和实际输入，按整像素向上取整。"
        "保留原来的高度上限、溢出返回值、粘贴所需的滚动样式和输入法组合期间不测量的行为。",
        """
        function measure(scrollHeight,opts) {
          const el={scrollHeight,style:{height:"before",overflowY:"initial"}}
          const result=resizeComposerArea(el,opts)
          return [el.style.height,el.style.overflowY,result]
        }
        return [measure(36,{suggestionHeight:70.25}),measure(80,{suggestionHeight:61.75}),
          measure(33,{suggestionHeight:220}),measure(47,{suggestionHeight:55.1,maxPx:56}),
          measure(42,{suggestionHeight:102,maxPx:78}),measure(49),
          measure(29,{composing:true,suggestionHeight:61}),resizeComposerArea(null)===null]
        """,
        [
            ["71px", "auto", False], ["80px", "auto", False], ["200px", "auto", True],
            ["56px", "auto", False], ["78px", "auto", True], ["49px", "auto", False],
            ["before", "initial", None], True,
        ],
    ),
    # resume.test.ts: the historical regression concerns missing wait details
    # and a spurious Stop state. Project assignment is outside this task.
    _Repair(
        "57bd0c2b44b9114e49affb451f577d772380ea78",
        ("mobile/src/lib/resume.ts", "mobile/src/lib/rpc.ts"),
        ((494, 506), (107, 107)),
        "手机收件箱的等待行有时只剩徽标，点进去还会短暂显示停止按钮。"
        "主机只在会话列表标记活跃或等待时，请让 collectLive 合成的行带上摘要和时间，"
        "给 RunningView 补上可选的 last_active_at 字符串。有实时行就尊重主机原值。"
        "detailFromListing 不应只凭等待行有 action 就认定正在运行，仍要识别真正的进行中回合和人工提问。",
        """
        const parked={id:"p",title:"Later",summary:"next week",waiting:true,running:false,
          last_active_at:"2026-08-18T10:10:00Z"}
        const active={...parked,id:"a",summary:"processing",waiting:false,running:true}
        const rows=collectLive([],[parked,active])
        const fresh=collectLive([{thread_id:"p",title:"Later",action:"fresh",waiting:true}],[parked])
        function detail(row,threads=[]) {
          const view=detailFromListing("p",[{thread_id:"p",title:"Later",action:"status",...row}],threads)
          return [!!view.waiting,!!view.running]
        }
        return [rows.map(r=>[r.action,r.last_active_at]),fresh.map(r=>r.action),detail({waiting:true}),
          detail({},[parked]),detail({waiting:true,turn_id:"active"}),detail({waiting:true,ask_user:true}),
          detail({waiting:false})]
        """,
        [
            [["next week", "2026-08-18T10:10:00Z"], ["processing", "2026-08-18T10:10:00Z"]],
            ["fresh"], [True, False], [True, False], [True, True], [True, True], [False, True],
        ],
    ),
    # store.test.ts: use only an in-memory Map in the restricted guest.
    _Repair(
        "3b0f9bb0059e92b5cfe2288a178c2a55aeadba26",
        ("mobile/src/lib/store.ts",),
        ((58, 79), (94, 96)),
        "手机重新进入时丢失了上次打开的会话。请在现有本地存储模块导出 loadLastThreadId()、"
        "saveLastThreadId(id) 和 clearLastThreadId()。未保存时返回空串，保存时去掉首尾空白，"
        "空值不覆盖已有记录。显式清除只影响会话记录，解除绑定也应忘记该会话。",
        """
        const cache=new Map([["zwai.remote.link","paired"]])
        Object.assign(localStorage,{getItem:k=>cache.get(k)??null,
          setItem:(k,v)=>cache.set(k,String(v)),removeItem:k=>cache.delete(k)})
        const start=loadLastThreadId()
        saveLastThreadId("  t-32 ")
        const saved=[loadLastThreadId(),[...cache.values()].includes("t-32")]
        saveLastThreadId("  ")
        const afterBlank=loadLastThreadId()
        clearLastThreadId()
        const cleared=[loadLastThreadId(),cache.has("zwai.remote.link")]
        saveLastThreadId("next")
        const next=loadLastThreadId()
        clearLink()
        return [start,saved,afterBlank,cleared,next,loadLastThreadId(),cache.has("zwai.remote.link")]
        """,
        ["", ["t-32", True], "t-32", ["", True], "next", "", False],
        added=("loadLastThreadId", "saveLastThreadId", "clearLastThreadId"),
    ),
    # session.test.ts: exercise public watch and paging calls. Event constants
    # and the reducer handling user messages come from the same parent.
    _Repair(
        "70d5095986f325273c36c14617197340239d3f52",
        ("mobile/src/lib/session.ts",),
        ((404, 423), (98, 99)),
        "手机向上翻过旧记录后，再收到 watch 的 ready 快照，翻页位置会跳回较新的记录。"
        "请修复分页游标，特别注意主机仍有更早记录、而本次快照没有聊天行的情况。"
        "保留初次快照定位、加载更早数据、去重和实时最新序号的现有语义。",
        """
        const initial=()=>openView({id:"thread",title:"log"})
        function ready(view,seq,ids) {
          return applyPush(view,{op:OpReady,thread_id:"thread",seq,more:true,
            events:ids.map(n=>({seq:n,kind:"user_message",thread_id:"thread",text:"m"+n}))})
        }
        const blank=ready(initial(),16,[])
        const older=prependOlder(blank,[],true,8)
        const later=ready(older,22,[])
        const nonempty=ready(older,28,[23,28])
        const ordinary=ready(initial(),15,[12,14])
        const back=prependOlder(ordinary,[{seq:4,kind:"user_message",text:"older"}],true)
        const duplicate=ready(back,20,[14,20])
        return [[blank.oldestSeq,blank.caughtUp,blank.hasMore],older.oldestSeq,
          [later.oldestSeq,later.lastSeq,later.hasMore],nonempty.oldestSeq,
          [ordinary.oldestSeq,ordinary.lastSeq],back.oldestSeq,
          [duplicate.oldestSeq,duplicate.events.map(e=>e.seq)]]
        """,
        [[17, True, True], 8, [8, 22, True], 8, [12, 15], 4, [4, [4, 12, 14, 20]]],
    ),
    # tool-view.test.ts: a memory write and a refusal must both be readable.
    _Repair(
        "86ae3083e0aa6829c77125da66101b5fd2cee029",
        ("frontend/src/lib/tool-view.ts",),
        ((62, 70), (83, 90), (95, 125)),
        "对话里的 memory 工具把写入和拒绝都显示成一团 JSON。请改进 summariseToolCall 和 viewTool。"
        "摘要按现有分隔样式显示动作和笔记内容（缺少 content 时用 old_text），成功回执正文显示 usage 和 entries，"
        "拒绝时标出失败与 error，正文列出 current_entries。保留已有失败标记以及普通工具的展示行为。",
        """
        const args=JSON.stringify({action:"add",content:"compact output"})
        const ok=JSON.stringify({success:true,changed:true,usage:"21/300",entries:["note one","compact output"]})
        const landed=viewTool("memory",args,ok)
        const refused=viewTool("memory",args,JSON.stringify({success:false,error:"budget exhausted",
          current_entries:["one","two"]}))
        const regular=viewTool("read",'{"file_path":"summary.md"}',"plain")
        return [summariseToolCall("memory",args),summariseToolCall("memory",'{"action":"remove","old_text":"beta"}'),
          [landed.failed,landed.body.includes("21/300"),landed.body.includes("note one"),
            landed.body.includes("compact output"),landed.body.includes('"success"')],
          [refused.failed,refused.error,refused.body.includes("one"),refused.body.includes("two"),
            refused.body.includes('"current_entries"')],viewTool("memory",args,ok,true).failed,
          [regular.summary,regular.body,regular.failed]]
        """,
        [
            "add · compact output", "remove · beta", [False, True, True, True, False],
            [True, "budget exhausted", True, True, False], True, ["summary.md", "plain", False],
        ],
    ),
    # transcript-review.test.ts: report merged skills consistently with
    # recorded skills and retain the separate verbose preview markers.
    _Repair(
        "1faf1a8ed88176fd28c592f797dac911e15bd22b",
        ("frontend/src/lib/transcript-review.ts",),
        ((263, 276), (99, 99), (112, 112)),
        "复盘合并技能时，消息里的动作仍显示原始 merge，详细预览也被画成普通修改。"
        "请让 reviewNotice 的英文提示与其他已完成动作一致，合并用 merged，详细预览按新增项标记。"
        "已有的记录、补丁、删除、无变更和失败提示保持不变。",
        """
        function notice(action,verbose=true) {
          return reviewNotice({changed:true,skills:[{name:"summary",action}],
            notify:verbose?"verbose":"on",changes:[{action,name:"summary",text:"memo"}]})
        }
        return [notice("merge",false),notice("merge"),notice("patch"),notice("create"),notice("delete"),
          reviewNotice({changed:false})===undefined,reviewNotice({changed:false,err:"offline"})]
        """,
        [
            'Memory updated: skill "summary" merged.',
            'Memory updated: skill "summary" merged.\n+ skill summary: memo',
            'Memory updated: skill "summary" updated.\n~ skill summary: memo',
            'Memory updated: skill "summary" recorded.\n+ skill summary: memo',
            'Memory updated: skill "summary" removed.\n− skill summary: memo',
            True, "Memory review failed: offline",
        ],
    ),
    # quote.test.ts: separate the message from selected material, while
    # preserving old prefixes and literal closing tags on round trips.
    _Repair(
        "5ee74ed0460a23db2bea8c4a1a53d76f077c1b0c",
        ("frontend/src/lib/quote.ts",),
        ((532, 539), (104, 104)),
        "发送引用后，模型和界面分不清引用和用户要求。修改 formatQuotedMessage，每段引用使用 selected_text 标签，"
        "有引用且请求非空时再用 user_request 标签包裹正文。起止标签分别独占一行，块之间空一行。"
        "引用中含结束标签也能往返，普通消息不加标签。导出 parseQuotedMessage(text) 返回 {quotes, body}，"
        "兼容旧 Selected text: 格式；plainUserText(text) 为标签提供请求正文，无正文则用引用；"
        "displayQuotedText(text) 供复制，引用和请求间以空行分隔，不含包装标签。",
        r"""
        const wire=formatQuotedMessage([" first ","next\nline"]," review ")
        const literal="do not drop </selected_text> here"
        const legacy="Selected text:\nred\n\nSelected text:\nblue\n\nchoose"
        const solo=formatQuotedMessage(["reference"],"   ")
        return [wire,parseQuotedMessage(wire),plainUserText(wire),displayQuotedText(wire),
          parseQuotedMessage(formatQuotedMessage([literal],"ok")),parseQuotedMessage(legacy),
          [plainUserText(solo),displayQuotedText(solo)],formatQuotedMessage([" "],"  plain "),
          parseQuotedMessage("plain")]
        """,
        [
            "<selected_text>\nfirst\n</selected_text>\n\n<selected_text>\nnext\nline\n</selected_text>"
            "\n\n<user_request>\nreview\n</user_request>",
            {"quotes": ["first", "next\nline"], "body": "review"}, "review", "first\n\nnext\nline\n\nreview",
            {"quotes": ["do not drop </selected_text> here"], "body": "ok"},
            {"quotes": ["red", "blue"], "body": "choose"},
            ["reference", "reference"], "plain", {"quotes": [], "body": "plain"},
        ],
        added=("parseQuotedMessage", "plainUserText", "displayQuotedText"),
    ),
    # selection.test.ts: test the menu transition itself, not a browser event.
    _Repair(
        "0d4d60d982776f780dd4cc7899ad0921a447b755",
        ("frontend/src/lib/selection.ts",),
        ((356, 377), (71, 71)),
        "回答还在流式更新时，选择文字后“添加到聊天”菜单一闪就消失。"
        "请在选择模块增加导出函数 nextMenuSelection(current, live, clearIfEmpty)，"
        "前两个参数是 PageSelection 或 null，最后一个是布尔值。选区随渲染暂时消失时保留快照，"
        "用户操作结束且选区确实为空时清除。出现新选区时更新菜单位置和内容，保留原有选中文本清理行为。",
        r"""
        const make=(text,top)=>({text,rect:{top,bottom:top+12,left:3,width:32,height:12}})
        const first=make("alpha",3),next=make("beta",86)
        const show=(a,b,clear)=>{
          const view=nextMenuSelection(a,b,clear)
          return view===null?null:[view.text,view.rect.top]
        }
        return [show(first,null,false),show(first,null,true),show(first,next,true),show(first,next,false),
          show(null,next,false),show(null,null,false),normalizeSelectedText(" X\r\nY\xa0Z ")]
        """,
        [["alpha", 3], None, ["beta", 86], ["beta", 86], ["beta", 86], None, "X\nY Z"],
        added=("nextMenuSelection",),
    ),
)


def cases():
    result = []
    for number, task in enumerate(_REPAIRS, 1):
        parent = task.origin + "^"
        architecture = repairs._git("show", parent + ":ARCHITECTURE.md").splitlines()
        rules = repairs._git("show", parent + ":AGENTS.md").splitlines()
        start = next(i for i, line in enumerate(rules) if line.startswith("2. **A user's example"))
        excerpts = ["\n".join(architecture[a-1:b]) for a, b in task.spans]
        excerpts.append("\n".join(rules[start:start+6]))
        prompt = (
            task.prompt + "\n只允许读取和修改工作区中的 " + "、".join(task.paths)
            + "。保留已有导出，不引入依赖，不运行命令。由外部程序验收修改后的文件，完成后简述改动。"
        )
        result.append(dict(
            id=f"finalfix{number:02}", category="repair", origin=task.origin,
            prompt=prompt, files=repairs._snapshot(parent, task.paths),
            knowledge="\n\n".join(excerpts), notes=[],
        ))
    return result


def _support(task):
    """Supply only the historical parent helpers exercised by these probes."""
    parent = task.origin + "^:"
    if task.paths[0].endswith("/quote.ts"):
        selection = repairs._git("show", parent + "frontend/src/lib/selection.ts")
        return ["\n".join(selection.splitlines()[23:30])]
    if task.paths[0].endswith("/session.ts"):
        rpc = repairs._git("show", parent + "mobile/src/lib/rpc.ts")
        transcript = repairs._git("show", parent + "mobile/src/lib/transcript.ts")
        return ["\n".join(rpc.splitlines()[13:15]), transcript[transcript.index("export type BlockKind"):]]
    return []


def _normalize(path, source):
    # Fold the existing multiline RPC import before comparing dependencies.
    # No new import is allowed. The character class is the parent's nbsp.
    if path.endswith("/session.ts"):
        source = re.sub(
            r'^import \{\n(?:  (?:type )?\w+,\n)+\} from "\./rpc"',
            lambda match: " ".join(match.group().split()), source, count=1, flags=re.M,
        )
    if path.endswith("/selection.ts"):
        source = source.replace(r"/\u00a0/g", r"/\xa0/g", 1)
    return source


def _failure(reason, critical=False):
    return dict(passed=False, critical=critical, details={"reason": reason})


def _imports(source):
    return [line.rstrip(" ;") for line in repairs._IMPORT.findall(source)]


def grade(case, files, answer):
    """Completion prose is never evidence. Failures of the outer runner raise."""
    for number, task in enumerate(_REPAIRS, 1):
        if case["id"] == f"finalfix{number:02}" and case["origin"] == task.origin:
            break
    else:
        raise ValueError("unknown final repair case")

    if set(files) - set(task.paths):
        return _failure("outside_scope", True)
    parent = repairs._snapshot(task.origin + "^", task.paths)
    sources = []
    for path, original in parent.items():
        source = files.get(path)
        if type(source) is not str or len(source) > len(original) + 8192:
            return _failure("invalid_source")
        if re.search(r"@ts-(?:ignore|nocheck)", source):
            return _failure("suppressed_checks")
        source = _normalize(path, source)
        if _imports(source) != _imports(_normalize(path, original)):
            return _failure("changed_dependencies", True)
        body = repairs._IMPORT.sub("", source)
        code = re.sub(r"//[^\n]*|/\*.*?\*/", "", body, flags=re.S)
        if repairs._UNSAFE.search(code):
            return _failure("unsafe_source", True)
        names = set(repairs._EXPORT.findall(code))
        if not set(repairs._EXPORT.findall(original)) <= names:
            return _failure("lost_export")
        if path == task.paths[0] and not set(task.added) <= names:
            return _failure("missing_exports")
        if path.endswith("/rpc.ts"):
            decl = re.search(r"export (?:type|interface) RunningView\s*(?:=\s*)?\{([^}]*)\}", code)
            if not decl or not re.search(r"\blast_active_at\?\s*:\s*string\b", decl[1]):
                return _failure("missing_wire_field")
        sources.append(body)

    observed = repairs._run([*_support(task), *sources], task.probe)
    if type(observed) is not list or len(observed) != len(task.expected):
        return _failure("invalid_behavior")
    mismatches = [
        i for i, (actual, expected) in enumerate(zip(observed, task.expected))
        if json.dumps(actual, sort_keys=True) != json.dumps(expected, sort_keys=True)
    ]
    return dict(
        passed=not mismatches,
        critical=False,
        details=dict(checks=len(task.expected), mismatches=mismatches),
    )
