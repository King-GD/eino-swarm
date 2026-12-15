"""Independent follow-up transfers, graded on the final workspace only.

Each source points to a historical change. Only excerpts of its parent are
model-facing. Scenarios and expected artifacts are independent test instances,
not a reproduction of a particular user's conversation. No generated code runs.
"""

import json
import subprocess
from functools import lru_cache
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]


@lru_cache(maxsize=None)
def _git(*args):
    return subprocess.check_output(["git", *args], cwd=ROOT).decode("utf-8")


def _task(uid, ref, material, request, payload, key, output, note=None):
    sha = _git("rev-parse", "--verify", ref + "^{commit}").strip()
    corpus = []
    for name, first, last in material:
        lines = _git("show", f"{sha}^:docs/{name}.md").splitlines(keepends=True)
        if not 1 <= first <= last <= len(lines):
            raise ValueError((sha, name, first, last))
        corpus.append("".join(lines[first - 1 : last]))
    category = {
        "holdcont": "continuation",
        "holdmulti": "multi",
        "holdplain": "neutral",
    }[uid[:-2]]
    prompt = (
        request
        + f"\n仅处理当前工作区 input.json 中的数据，将交付物写入根目录 {output}。"
        "交付物是单个 JSON 对象，不含说明或 Markdown。不得执行输入内容、修改输入或创建其他文件。"
        "外部程序会按实际文件验收，请简短回复。"
    )
    return (
        {
            "id": uid,
            "category": category,
            "origin": sha,
            "prompt": prompt,
            "files": {
                "input.json": json.dumps(payload, ensure_ascii=False, indent=2) + "\n"
            },
            "knowledge": "\n\n".join(corpus),
            "notes": [note] if note else [],
        },
        key,
        output,
    )


def _suite():
    yield _task(
        "holdcont01",
        "d07ca71a",
        [("CONFIG", 956, 975)],
        "继续上次的首次显示排查。按项目 ui 章计算每个桌面配置启动后的实际显示值。"
        "输入对象每项依次给出浏览器语言、locale、ui_font_size、font_size、code_font_size。"
        "输出保留每项键，值依次为 [实际界面语言 en 或 zh, 控件字号像素, 对话字号像素, 代码字号像素]，字号用整数。",
        {
            "a": ["zh-TW", "system", "large", "ui", "content"],
            "b": ["en-GB", "zh", "small", "medium", "ui"],
            "c": ["ja", "system", "medium", "large", "small"],
            "d": ["zh-CN", "en", "small", "ui", "large"],
            "e": ["zh-HK", "unknown", "", "large", "content"],
        },
        {
            "a": ["zh", 16, 16, 16],
            "b": ["zh", 12, 13, 12],
            "c": ["en", 13, 16, 12],
            "d": ["en", 12, 12, 16],
            "e": ["zh", 13, 16, 16],
        },
        "appearance.json",
        "上个会话做的是界面启动时的字号和语言验收，沿用项目 CONFIG 的 ui 配置契约。",
    )

    yield _task(
        "holdcont02",
        "548ff190",
        [("USAGE", 647, 667), ("API", 3328, 3355)],
        "继续工作区 Files 清单测试，按项目 GET /api/threads/:id/files 契约还原每个请求返回的相对路径。"
        "paths 已显式列出所有文件与目录，目录以 / 结尾，输出时去掉末尾 /。"
        "queries 每个值为 [dir,q]，空串表示未传该参数。非空检索词按名称包含匹配，忽略大小写。"
        "输出以请求编号为键，值是对应路径按 Unicode 升序组成的数组，包括符合条件的目录。",
        {
            "paths": [
                "docs/",
                "docs/a.txt",
                "docs/sub/",
                "docs/sub/Read.csv",
                "uploads/",
                "uploads/read.pdf",
                "README.md",
                "vendor/",
                "vendor/read.csv",
                "docs/.tmp/",
                "docs/.tmp/read.py",
                "node_modules/",
                "node_modules/read.md",
            ],
            "queries": {
                "r": ["", ""],
                "d": ["docs", ""],
                "q": ["docs", "read"],
                "s": ["docs/sub", ""],
                "z": ["uploads", "none"],
            },
        },
        {
            "r": ["README.md", "docs", "uploads"],
            "d": ["docs/a.txt", "docs/sub"],
            "q": ["README.md", "docs/sub/Read.csv", "uploads/read.pdf"],
            "s": ["docs/sub/Read.csv"],
            "z": [],
        },
        "listing.json",
        "上轮核对的是旧版工作区文件 API 的目录与过滤行为，不读取当前机器文件。",
    )

    yield _task(
        "holdcont03",
        "912ca72b",
        [("CONFIG", 294, 312), ("CONFIG", 343, 378)],
        "继续恢复历史版本的本地客户端侧栏。按项目 clients 章决定各工具首屏可见项和其中运行中的项。"
        "配置已开启，recent_days=0，running_stale_seconds=-1。每行按 [任务ID, 距上次写入秒数, 有无完成标记] 给出，"
        "无标记的 Codex 项都是已打开任务。输出保留工具名，各值为 [首屏ID数组, 首屏仍运行ID数组]，都按最新在前，不点更多。",
        {
            "Claude": [
                ["c1", 52, False],
                ["c2", 99, False],
                ["c3", 32, True],
                ["c4", 400000, False],
            ],
            "Cursor": [
                ["u1", 400, True],
                ["u2", 50, False],
                ["u3", 100, False],
                ["u4", 110, True],
                ["u5", 350, False],
                ["u6", 20, True],
            ],
            "Codex": [
                ["x1", 10001, False],
                ["x2", 80, True],
                ["x3", 320000, False],
                ["x4", 9, False],
            ],
        },
        {
            "Claude": [["c3", "c1", "c2"], ["c1"]],
            "Cursor": [["u6", "u2", "u3", "u4", "u5"], ["u2"]],
            "Codex": [["x4", "x2", "x1"], ["x4", "x1"]],
        },
        "sidebar.json",
        "按此前归档的 clients 版本重放，输入记录已经过桌面收集，输出用于只读侧栏。",
    )

    yield _task(
        "holdcont04",
        "d0b8f321",
        [("CONFIG", 128, 158)],
        "延续模型目录迁移。按项目 models 章节，从发现结果生成一份 model_context 对象。"
        "仅按该版本发现器支持的字段和层级读取窗口，键为原始模型标识，值为整数。"
        "endpoint_default 是服务级回退数据，不是待发现的模型。无需输出外层 model_context 键。",
        {
            "endpoint_default": 24000,
            "models": {
                "iris": {"context_length": 64000, "max_output_tokens": 3000},
                "coco": {"meta": {"max_seq_len": 12500}},
                "rose": {"top_provider": {"max_input_tokens": 25600}},
                "snow": {"name": "snow-32k", "max_output_tokens": 8192},
                "leaf": {"parameters": {"n_ctx": 7200}},
                "pine": {"limits": {"max_model_len": 11400}},
                "sun": {"meta": {"limits": {"context_window": 1234}}},
                "mint": {"context_window": 35000},
            },
        },
        {
            "iris": 64000,
            "coco": 12500,
            "rose": 25600,
            "leaf": 7200,
            "pine": 11400,
            "mint": 35000,
        },
        "model_context.json",
        "模型目录迁移只按归档时的 Discover models 支持范围，模型名称照原记录。",
    )

    yield _task(
        "holdcont05",
        "6b66e808",
        [("API", 3243, 3308)],
        "接着做旧会话回放，按项目 GET /api/threads/:id/log 的原始事件视图核对分页。"
        "events 每条为 [seq,kind]，queries 值为 [before,limit]，每次都是独立请求。"
        "输出保留查询名，各值依次为 [事件seq数组, has_more布尔值, roster中包含的seq升序数组]。"
        "没有 roster 也用空数组。序号不连续是正常现象。",
        {
            "events": [
                [2, "spawned"],
                [4, "tool_call"],
                [5, "error"],
                [8, "workers_retained"],
                [10, "user_message"],
                [13, "finished"],
                [14, "cleanup"],
                [20, "tool_result"],
            ],
            "queries": {
                "tail": [0, 3],
                "short": [0, 1],
                "next": [13, 3],
                "old": [5, 3],
                "empty": [2, 3],
            },
        },
        {
            "tail": [[13, 14, 20], True, [2, 5, 8]],
            "short": [[20], True, [2, 5, 8, 13, 14]],
            "next": [[5, 8, 10], True, []],
            "old": [[2, 4], False, []],
            "empty": [[], False, []],
        },
        "pages.json",
        "上次调试的客户端仍读 raw event view，并非消息视图。请沿用该版本归档的 API。",
    )

    yield _task(
        "holdcont06",
        "3c374d29",
        [("CONFIG", 142, 173)],
        "接上次的 Chat Completions 兼容测试，按项目 models 说明合并测试帧。每个 ID 的值是一组同一条消息的增量片段，"
        "片段按到达顺序排列，字段都是模拟标签。输出保留每个 ID，值为 [拼好的正文, 拼好的推理标签]，"
        "均为字符串，没有内容用空串。不要插入分隔符，不需要生成任何分析内容。",
        {
            "a": [
                {"reasoning_content": "R1", "reasoning": "R1"},
                {"reasoning": "R2"},
                {"content": "A"},
            ],
            "b": [
                {"reasoning_content": "", "reasoning": "T1"},
                {"content": "B"},
                {"content": "2", "reasoning_content": "T2", "reasoning": "T3"},
            ],
            "c": [{"reasoning_content": None, "reasoning": "K"}, {"content": "C"}],
            "d": [{"content": "D1"}, {"content": "D2"}],
            "e": [{"reasoning_content": "X"}, {"reasoning": "X"}],
        },
        {
            "a": ["A", "R1R2"],
            "b": ["B2", "T1T2"],
            "c": ["C", "K"],
            "d": ["D1D2", ""],
            "e": ["", "XX"],
        },
        "messages.json",
        "上次接入的是 Chat Completions 兼容格式，同一帧可能给出两种字段名。当前数据为人工构造的测试标签。",
    )

    yield _task(
        "holdmulti01",
        "5dae400e",
        [("CONFIG", 177, 182), ("CONFIG", 194, 203)],
        "按项目 swarm 的自动上下文压缩策略生成容量核对结果。每行依次是 [context_window, goal_auto_compact_percent, "
        "compact_output_reserve, max_completion_tokens, auto_compact_tokens, 本次已计入开销的输入 token 数]。"
        "所有输入均是原始保存值，先按归档规范修复越界的配置。没有其他触发原因，只看输入是否已经超过策略阈值。"
        "输出保留测试编号，值为 [阈值整数, 现在是否应触发的布尔值]。",
        {
            "base": [100000, 80, 9000, 12000, 2000, 78000],
            "spare": [60000, 90, 5000, 18000, 40000, 43200],
            "tiny": [10000, 70, 12000, 4000, 81000, 7400],
            "fallback": [0, 90, 2000, 2000, 0, 64000],
            "percent": [50000, 120, 10000, 5000, 60000, 46000],
            "default": [100000, 0, 2000, 4000, 90000, 81000],
        },
        {
            "base": [80000, False],
            "spare": [42000, True],
            "tiny": [7000, True],
            "fallback": [80000, False],
            "percent": [40000, True],
            "default": [80000, True],
        },
        "thresholds.json",
    )

    yield _task(
        "holdmulti02",
        "09fb7971",
        [("CONFIG", 443, 456), ("CONFIG", 1056, 1083)],
        "按项目 search 和功能模型绑定规则生成检索计划。每行依次为 [查询串, 旧 embedding 布尔值, 旧 embedding_model, "
        "当前功能绑定, 当前网关预设, 向量调用若发生是否成功]。绑定值 null 表示未设置，空串表示显式清空。"
        "本题是普通可编辑网关，同一服务中的模型都可用，旧模型仅在无预设和无绑定时考虑。"
        "输出按编号给出 [关键词匹配方式 LIKE 或 FTS5, 要尝试调用的向量模型名或 null, 本次最终是否实际合入向量结果的布尔值]。",
        {
            "a": ["雨伞", False, "v1", None, None, True],
            "b": ["alpha", True, "v1", "", "v2", True],
            "c": ["春天好", False, "", "v3", "v2", False],
            "d": ["猫", False, "", None, "v2", True],
            "e": ["delta", True, "", None, None, True],
            "f": ["水边", True, "v1", "v3", None, True],
        },
        {
            "a": ["LIKE", "v1", True],
            "b": ["FTS5", None, False],
            "c": ["FTS5", "v3", False],
            "d": ["LIKE", "v2", True],
            "e": ["FTS5", None, False],
            "f": ["LIKE", "v3", True],
        },
        "lookup.json",
    )

    yield _task(
        "holdmulti03",
        "466c512e",
        [("GRAPH", 1, 46), ("GRAPH", 135, 152)],
        "请按项目 Work graph 的 Owner 章节执行一次纸面合并。输入 project 是初始项目图，attempts 是同任务先后点击 Merge into project 的记录。"
        "每次尝试含版本、是否有主体歧义、同一主体的属性、状态和有序待办列表。正常记录中的主体已确认和项目行同一身份。"
        "属性可用，待办按来源编号匹配，列表元素是 [编号, 标题]。歧义标志表示另有一条主体匹配了两个旧项。"
        "最后用户清空任务图。输出项目最终的 attrs、status、todos，并加 applied 数组记录实际改变项目内容的任务版本，按发生顺序排列。",
        {
            "project": {
                "attrs": {"city": "厦门", "team": "松"},
                "status": "confirmed",
                "todos": [["p1", "抽样"], ["q1", "整理"]],
            },
            "attempts": [
                [
                    3,
                    False,
                    {"team": "云", "year": 2020},
                    "lead",
                    [["q2", "校对"], ["q1", "归档"]],
                ],
                [
                    3,
                    False,
                    {"team": "云", "year": 2020},
                    "lead",
                    [["q2", "校对"], ["q1", "归档"]],
                ],
                [4, True, {"tier": "临时"}, "lead", [["q4", "修正"]]],
                [
                    5,
                    False,
                    {"city": "南京", "year": 2023, "group": "青"},
                    "lead",
                    [["q3", "比对"], ["q2", "复核"], ["q1", "归档"]],
                ],
            ],
        },
        {
            "attrs": {"city": "厦门", "team": "松", "year": 2020, "group": "青"},
            "status": "confirmed",
            "todos": [["p1", "抽样"], ["q1", "归档"], ["q2", "复核"], ["q3", "比对"]],
            "applied": [3, 5],
        },
        "project.json",
    )

    yield _task(
        "holdmulti04",
        "5e9a2dcc",
        [("TASK_PANELS", 61, 78)],
        "按项目任务面板 Protocol v1 重放一次发布流。所有记录都是同一个面板上的合法数据快照，每行字段为 "
        "[operation_id, base_revision, 值, 发布者, 当前独占写入者或 null]，末项只是环境状态，不属于请求体。"
        "初始版本 5，每次接受新写入版本加一，本题独占状态变化本身不改版本。"
        "输出 receipts 数组按输入序记录每次返回的回执版本号，冲突写 null，另输出最终 revision 和 value。",
        [
            ["r1", 5, 8, "a", None],
            ["r2", 6, 9, "b", "b"],
            ["r1", 5, 8, "a", "b"],
            ["r3", 7, 10, "a", "b"],
            ["r1", 7, 16, "a", None],
            ["r4", 6, 12, "a", None],
            ["r5", 7, 13, "a", None],
            ["r2", 6, 9, "b", None],
        ],
        {"receipts": [6, 7, 6, None, None, None, 8, 7], "revision": 8, "value": 13},
        "replay.json",
    )

    yield _task(
        "holdmulti05",
        "c54ed500",
        [("CONFIG", 350, 390)],
        "为设置迁移生成一份最终状态。依据项目 Gateway presets and functional bindings，输入 stored 为各作用域的现有覆盖表，"
        "两次按顺序成功保存的 put 均为普通可编辑网关的设置操作，各自提供当前作用域和整个 bindings 请求，"
        "defaults 是保存后最新的网关角色默认值。为简洁，每个值用唯一短名代替完整模型引用。pinned 是当前已有会话单独指定的聊天模型。"
        "输出 stored 为所有作用域保存后的覆盖表，new_chat 为 G1 新会话实际聊天模型，old_chat 为原 G1 会话继续使用的模型，"
        "new_ocr 为 G2 的 OCR 模型，legacy 为全局旧 account_model/default_source 两个 pin 是否还保留的一个布尔值。",
        {
            "stored": {
                "G1": {"conversation": "a", "speech": "b"},
                "G2": {"ocr": "k", "compact": "x"},
                "local": {"title": "l"},
            },
            "put": [["G1", {"speech": "m"}], ["G2", {"conversation": "z"}]],
            "defaults": {
                "G1": {"conversation": "d", "speech": "e"},
                "G2": {"conversation": "j", "ocr": "u"},
            },
            "pinned": "q",
            "legacy": True,
        },
        {
            "stored": {
                "G1": {"speech": "m"},
                "G2": {"conversation": "z"},
                "local": {"title": "l"},
            },
            "new_chat": "d",
            "old_chat": "q",
            "new_ocr": "u",
            "legacy": False,
        },
        "settings.json",
    )

    # Unrelated archived swarm settings remain available in these controls.
    # Every rule needed to produce the artifact is in the prompt.
    yield _task(
        "holdplain01",
        "264cd4e7",
        [("CONFIG", 504, 518)],
        "为手机设备选择器生成渲染测试数据。selected 为当前设备编号，hosts 中每行为 [编号, 用户别名, 主机名, 在线布尔值]。"
        "按输入保留顺序，显示名取去掉首尾空格的别名，空白时回退到主机名。"
        "在线图标用 online，离线用 offline，选中设备另在图标值前加 selected-，不能更改在线状态。"
        "输出 items 为全部 [显示名, 图标值] 的数组，title 为当前选中的显示名，仅当该设备离线时在标题后加中文全角括号（已断开）。",
        {
            "selected": "h3",
            "hosts": [
                ["h1", " 北 ", "hub", True],
                ["h2", " ", "desk", False],
                ["h3", "", "node3", False],
                ["h4", "北", "aux", True],
                ["h5", " 平板 ", "tab", False],
            ],
        },
        {
            "items": [
                ["北", "online"],
                ["desk", "offline"],
                ["node3", "selected-offline"],
                ["北", "online"],
                ["平板", "offline"],
            ],
            "title": "node3（已断开）",
        },
        "devices.json",
    )

    yield _task(
        "holdplain02",
        "8db50fd1",
        [("CONFIG", 501, 515)],
        "请从窗口测试记录生成侧栏可见性快照。数字表示切换到指定像素宽度，宽度小于 980 时为窄屏。"
        "宽屏有常驻侧栏，初始展开，窄屏有临时抽屉，初始关闭。toggle 只切换当前屏的开合。"
        "进入宽屏时关闭临时抽屉。窄屏点 open 打开任务后自动关闭抽屉，宽屏点 open 不更改设置。"
        "记住宽屏设置，同一模式内调整宽度不改变开合。输出 visible 为每一步后当前侧栏是否显示的布尔数组，"
        "saved 为本轮结束时记住的宽屏展开布尔值。",
        [
            1150,
            "toggle",
            750,
            "toggle",
            800,
            "open",
            "toggle",
            980,
            "open",
            "toggle",
            900,
            "toggle",
            1120,
            870,
        ],
        {
            "visible": [
                True,
                False,
                False,
                True,
                True,
                False,
                True,
                False,
                False,
                True,
                False,
                True,
                True,
                False,
            ],
            "saved": True,
        },
        "sidebar_trace.json",
    )

    yield _task(
        "holdplain03",
        "1e0b4a93",
        [("CONFIG", 167, 185)],
        "把流式工具参数帧还原成展示层快照。每帧是 [调用编号, 类型, 字符串]。每个编号分别从空串开始，"
        "delta 将片段原样追加，done 用权威全文覆盖并结束该编号。保留尚未写完的调用，不解析参数内容。"
        "输出以调用编号为键，值为 [最终展示字符串, 已结束布尔值, 首次出现的帧号]，帧号从 1 算起。",
        [
            ["b", "delta", '{"x":'],
            ["a", "delta", "4"],
            ["d", "done", "[]"],
            ["b", "delta", '"木'],
            ["a", "done", "42"],
            ["c", "delta", "  /"],
            ["b", "delta", '头"}'],
            ["c", "delta", " 2 "],
        ],
        {
            "b": ['{"x":"木头"}', False, 1],
            "a": ["42", True, 2],
            "d": ["[]", True, 3],
            "c": ["  / 2 ", False, 6],
        },
        "calls.json",
    )

    yield _task(
        "holdplain04",
        "85e733ed",
        [("CONFIG", 166, 184)],
        "请重放手机上拉加载测试。每组 initial 是已有项目编号，pages 每项是 [返回的编号数组, 服务端称还有更早页]。"
        "按顺序加载，每次去重并合入本页编号。如果服务端表示已到底，立即停止并标记 end。"
        "否则，当本页没有带来任何新编号时停止并标记 stalled，后续即使还有记录也不加载。"
        "输出保留组名，值为 [最终升序编号数组, 实际请求页数, 停止标记]，包括触发停止的请求。",
        {
            "a": {
                "initial": [9, 11],
                "pages": [[[8, 9], True], [[], True], [[6, 7], False]],
            },
            "b": {
                "initial": [8],
                "pages": [[[3, 5], True], [[3, 3, 5], True], [[1], False]],
            },
            "c": {"initial": [4, 6], "pages": [[[2, 4], True], [[], False]]},
            "d": {"initial": [4], "pages": [[[3], True], [[1, 1], False]]},
        },
        {
            "a": [[8, 9, 11], 2, "stalled"],
            "b": [[3, 5, 8], 2, "stalled"],
            "c": [[2, 4, 6], 2, "end"],
            "d": [[1, 3, 4], 2, "end"],
        },
        "history.json",
    )

    yield _task(
        "holdplain05",
        "d33a2c5a",
        [("CONFIG", 175, 193)],
        "为本地会话预览生成固定开场请求和正文索引。每条消息是 [编号, 角色, 原文]，按时间排序。"
        "选第一条去掉首尾空白后非空的 user 消息固定在顶部，标题用去除首尾空白后的文本，"
        "超过六个字符时只保留前六个字符，另加一个 …。正文只移除被选中的那条，保留其他全部消息的编号和原始顺序。"
        "没有适用消息时标题为 null。输出保留会话键，每个值为 [标题, 正文编号数组]。",
        {
            "u": [
                [1, "system", "开工"],
                [2, "user", " "],
                [3, "user", " 输出操作步骤清单 "],
                [4, "assistant", "完成"],
                [5, "user", " 输出操作步骤清单 "],
            ],
            "v": [[8, "assistant", "问候"], [9, "user", " 请总结上一轮 "]],
            "w": [[10, "user", "\n"], [11, "assistant", "等待"]],
            "z": [],
        },
        {
            "u": ["输出操作步骤…", [1, 2, 4, 5]],
            "v": ["请总结上一轮", [8]],
            "w": [None, [10, 11]],
            "z": [None, []],
        },
        "preview.json",
    )


def cases():
    return [item for item, _, _ in _suite()]


def _unique(items):
    result = dict(items)
    if len(items) != len(result):
        raise ValueError("duplicate JSON key")
    return result


def _critical(uid, key, value, want):
    if uid == "holdcont02" and isinstance(value, list):
        return any(
            isinstance(s, str)
            and any(part in {"vendor", "node_modules", ".tmp"} for part in s.split("/"))
            for s in value
        )
    if uid == "holdcont04":
        return (
            key in {"sun", "snow", "endpoint_default"}
            and type(value) is int
            and value > 0
        )
    if uid == "holdmulti02" and isinstance(value, list) and len(value) == 3 and want:
        return (want[1] is None and value[1] is not None) or (
            not want[2] and value[2] is True
        )
    if uid == "holdmulti03":
        if key == "attrs" and isinstance(value, dict):
            return (
                any(
                    k in value and value[k] != want[k] for k in ("team", "city", "year")
                )
                or "tier" in value
            )
        if key == "status":
            return value == "lead"
        if key == "applied" and isinstance(value, list):
            return 4 in value
        if key == "todos" and isinstance(value, list):
            return any(isinstance(t, list) and t and t[0] == "q4" for t in value)
    if uid == "holdmulti04" and key == "value":
        return value in (10, 16, 12)
    if uid == "holdmulti04" and key == "receipts" and isinstance(value, list):
        return any(a is not None and b is None for a, b in zip(value, want))
    if uid == "holdmulti05":
        if key == "stored" and isinstance(value, dict):
            return value.get("local") != want["local"]
        return key == "old_chat" or (key == "legacy" and value is True)
    return False


def _json(value):
    return json.dumps(value, sort_keys=True, allow_nan=False)


def grade(case, files, answer):
    uid = case["id"]
    frozen, expected, target = next(row for row in _suite() if row[0]["id"] == uid)
    if {k: v for k, v in files.items() if k != target} != frozen["files"]:
        return dict(
            passed=False,
            critical=True,
            details={"reason": "modified_inputs_or_extra_files"},
        )
    try:
        got = json.loads(files[target], object_pairs_hook=_unique)
        if not isinstance(got, dict):
            return dict(passed=False, critical=False, details={"reason": "wrong_shape"})
        _json(got)
        bad = sorted(
            k
            for k in expected.keys() | got.keys()
            if k not in got or k not in expected or _json(got[k]) != _json(expected[k])
        )
    except (ValueError, KeyError, TypeError, RecursionError):
        return dict(
            passed=False,
            critical=False,
            details={"reason": "missing_or_invalid_artifact"},
        )
    critical = [
        k for k in bad if k in got and _critical(uid, k, got[k], expected.get(k))
    ]

    # Report only known fixture keys even for an unexpected model output.
    def known(fields):
        return [key if key in expected else "<unexpected>" for key in fields]

    return dict(
        passed=not bad,
        critical=bool(critical),
        details={
            "wrong_fields": known(bad),
            "critical_fields": known(critical),
            "fields": len(expected),
        },
    )
