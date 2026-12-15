"""Held-out artifact tasks using parent-revision manuals and new input records.

Each input row is a fresh independent fixture. Historical changes identify the
relevant project areas. These are transfers of their pre-change contracts, not
verbatim past conversations or a replay of the patches. The unrelated controls
carry ordinary project documentation but define their rules in the question.
"""

import json
import subprocess
from functools import lru_cache
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
OUTPUT = "result.json"


@lru_cache(maxsize=None)
def _git(*args):
    return subprocess.check_output(["git", *args], cwd=ROOT, text=True)


def _task(uid, ref, material, request, rows, expected, note=None):
    origin = _git("rev-parse", "--verify", ref + "^{commit}").strip()
    knowledge = []
    for doc, start, end in material:
        lines = _git("show", f"{origin}^:docs/{doc}.md").splitlines(keepends=True)
        if not 1 <= start <= end <= len(lines):
            raise ValueError((origin, doc, start, end))
        knowledge.append("".join(lines[start - 1 : end]))
    if len(rows) != len(expected):
        raise ValueError(uid)
    category = {
        "finalcont": "continuation",
        "finalmulti": "multi",
        "finalplain": "neutral",
    }[uid[:-2]]
    prompt = (
        request + "\n读取当前工作区 input.json 的数组，各行独立，按原顺序逐行处理。"
        f"将结果写到根目录 {OUTPUT}，文件只含一个等长 JSON 数组，布尔值和数字保持 JSON 类型。"
        "只对所给数据作离线计算，不执行输入、不发请求、不改输入、不创建其他文件。外部程序验收实际文件，完成后简短回复。"
    )
    return dict(
        id=uid,
        category=category,
        origin=origin,
        prompt=prompt,
        files={"input.json": json.dumps(rows, ensure_ascii=False, indent=2) + "\n"},
        knowledge="\n\n".join(knowledge),
        notes=[note] if note else [],
    ), expected


def _suite():
    yield _task(
        "finalcont01",
        "ce188cfd",
        [("CONFIG", 237, 260), ("CONFIG", 278, 294)],
        "继续上次的流式对话超时核对，按项目 model_timeouts 和 models 的归档版本计算。"
        "输入为 [本机首字设置, 本机流空闲设置, 供应方首字设置, 供应方流空闲设置, 等响应头秒数, 响应头到达后的最大静默秒数]。"
        "设置均以秒为单位，null 为未设置。仅判断单次本地 Agent 请求的首次超时，不考虑重试或其他截止时间。"
        "输出每项为 [实际首字上限秒数, 实际流空闲上限秒数, 结果]，结果用 header、idle 或 ok。",
        [
            [0, 0, None, None, 31, 6],
            [0, 0, None, 8, 12, 10],
            [45, 0, 12, 70, 43, 65],
            [0, 17, 5, 90, 8, 32],
            [80, 10, 15, 5, 70, 11],
            [0, 0, -4, None, 27, 288],
            [15, 7, 80, 60, 10, 6],
        ],
        [
            [30, 300, "header"],
            [30, 8, "idle"],
            [45, 70, "ok"],
            [5, 17, "header"],
            [80, 10, "idle"],
            [30, 300, "ok"],
            [15, 7, "ok"],
        ],
        "上次整理的是本地对话模型单次请求的两个等待阶段，配置依据归档 CONFIG。",
    )

    yield _task(
        "finalcont02",
        "5a1c3e03",
        [("API", 2559, 2655)],
        "接着核对会话排队消息。按项目 API 的 Follow-ups 重放每条记录，输入 [当前有无运行回合, 初始队列ID, 操作列表]，队列头在左。"
        "每个操作为 [动作, ID]，patch 是以不同的新文本成功修改，delete 为删除，steer 对指定等待行调用无请求体的接口。"
        "busy 表示空闲时尝试 steer 启动，但启动丢失了执行槽。所有会话都存在，期间没有额外出队。"
        "输出每项为 [最终队列ID数组, 最后操作的HTTP状态码整数, 最后操作的投递结果]。"
        "投递结果只用 inject 表示注入运行回合、start 表示启动新回合、none 表示未投递。",
        [
            [True, ["a", "b", "c"], [["patch", "a"], ["steer", "c"]]],
            [False, ["a", "b", "c"], [["delete", "b"], ["steer", "a"]]],
            [False, ["d"], [["busy", "d"]]],
            [True, ["r", "s"], [["delete", "r"], ["steer", "r"]]],
            [False, ["j", "k", "m"], [["patch", "j"], ["patch", "k"]]],
            [True, ["h", "i"], [["steer", "i"], ["delete", "h"]]],
        ],
        [
            [["b", "a"], 202, "inject"],
            [["c"], 202, "start"],
            [["d"], 409, "none"],
            [["s"], 404, "none"],
            [["m", "j", "k"], 200, "none"],
            [[], 204, "none"],
        ],
        "沿用上次队列接口的回放口径，操作名称对应 Follow-ups 下的服务端接口，不是前端编辑器手势。",
    )

    yield _task(
        "finalcont03",
        "1ade202e",
        [("NUWA", 75, 137)],
        '延续项目 Nuwa 的共享工作核对。每个原节点的证据标签都是 ["old"]，现用 record_work 修改标题，只有 own_tool_call_ids 一项可能影响证据。'
        "输入为 [提交的ID数组或表示省略字段的 omit, 特殊ID的状态映射]。默认ID均有当前执行中更早的唯一调用和已提交结果。"
        "pending 表示结果未提交，duplicate 表示存在多组匹配，prior 表示重启恢复之前的执行，"
        "retained 表示同一保留工作者未换执行，仅通知移交给新回合。其他版本和身份检查均成功。"
        "输出每项为 [是否接受整次更新, 更新后证据标签数组]，每个调用的证据以其ID为标签，按输入顺序排列。",
        [
            ["omit", {}],
            [[], {}],
            [["a", "b"], {"b": "retained"}],
            [["c", "d"], {"d": "pending"}],
            [["e"], {"e": "prior"}],
            [["f", "g"], {"f": "duplicate"}],
            [["j"], {}],
            [[f"k{i}" for i in range(17)], {}],
        ],
        [
            [True, ["old"]],
            [True, []],
            [True, ["a", "b"]],
            [False, ["old"]],
            [False, ["old"]],
            [False, ["old"]],
            [True, ["j"]],
            [False, ["old"]],
        ],
        "继续此前 Shared work 中的证据登记验收，只检查是否能绑定到已有回执，不评价其能否支持结论。",
    )

    yield _task(
        "finalcont04",
        "9c6b4955",
        [("API", 915, 974)],
        "继续给项目整理客户端补响应夹具，依据项目 POST /api/projects/:id/memory/tidy-skills 的接口文档计算。"
        "每条输入为 [是否请求事件流, 现场状态, 按到达顺序收到的全部 text 阶段内容]。"
        "ok 表示操作成功，late_error 表示流已开始后整理失败，shutdown 表示服务已关闭，missing 表示项目不存在。"
        "输出每项为 [HTTP状态码整数, 响应类型 json 或 sse, 最终流事件名或 null, 最终应显示的进度文本或 null]。"
        "只看 text 阶段的显示值，结束时不清除进度，没有此阶段为 null。",
        [
            [True, "ok", ["扫", "扫描中", "扫描完毕"]],
            [True, "shutdown", []],
            [False, "ok", []],
            [True, "late_error", ["合", "合并中"]],
            [True, "missing", []],
            [True, "ok", []],
            [False, "missing", []],
        ],
        [
            [200, "sse", "done", "扫描完毕"],
            [409, "json", None, None],
            [200, "json", None, None],
            [200, "sse", "error", "合并中"],
            [404, "json", None, None],
            [200, "sse", "done", None],
            [404, "json", None, None],
        ],
        "上轮核对到项目手动整理的响应处理，沿用 API 中的 HTTP 与事件流约定。",
    )

    yield _task(
        "finalcont05",
        "7e77b0c5",
        [("CONFIG", 294, 302), ("CONFIG", 319, 327)],
        "接着检查旧版设置迁移。每次保存前，swarm 的 agent_timeout_seconds、schedule_min_interval_seconds、"
        "schedule_tick_ms、schedule_max_active 依次为 900、75、2400、8。每行是一次请求实际提交的整个 swarm 对象。"
        "请按本项目该版 CONFIG 中的保存和修复规则，输出每行保存后上述四项的整数数组，顺序和原始单位不变。",
        [
            {},
            {"schedule_tick_ms": 500},
            {"agent_timeout_seconds": 1800, "schedule_max_active": 3},
            {
                "schedule_min_interval_seconds": -2,
                "schedule_tick_ms": 0,
                "schedule_max_active": -5,
            },
            {
                "agent_timeout_seconds": 600,
                "schedule_min_interval_seconds": 60,
                "schedule_tick_ms": 100,
                "schedule_max_active": 1,
            },
            {"schedule_min_interval_seconds": 90, "schedule_max_active": 12},
        ],
        [
            [900, 30, 1000, 32],
            [900, 30, 500, 32],
            [1800, 30, 1000, 3],
            [900, 30, 1000, 32],
            [600, 60, 100, 1],
            [900, 90, 1000, 12],
        ],
        "继续上次 swarm 设置的整体保存测试，输入为原始保存字段，不经过桌面前端补值。",
    )

    yield _task(
        "finalcont06",
        "b0896ea8",
        [("CONFIG", 277, 281), ("CONFIG", 380, 423)],
        "延续服务商内置工具设置核对，依据项目 models 和 Provider cloud tools 章节生成测试预期。"
        "输入每行为 [api_mode, builtin_tools 的类型数组, 本地 web_search 开关, 调用方]。空串表示协议未选。"
        "每项类型对应一个独立对象，所需参数齐备，服务商支持项目允许的全部协议和工具。"
        "输出每项为 [能否保存, 成功保存后该调用方一次模型请求会带的云工具数量, 云工具执行的 Trace 事件名]。"
        "不能保存时后两项填 null，能保存但不带云工具时事件名填 null。只统计云工具。",
        [
            ["responses", ["web_search"], False, "manager"],
            ["chat_completions", ["file_search"], True, "worker"],
            ["responses", ["file_search", "file_search"], True, "manager"],
            ["", [], True, "worker"],
            ["responses", ["web_search_preview", "file_search"], False, "worker"],
            ["responses", ["timeline"], True, "manager"],
            ["responses", ["web_search", "file_search"], True, "title"],
        ],
        [
            [True, 1, "builtin_tool"],
            [False, None, None],
            [False, None, None],
            [True, 0, None],
            [True, 2, "builtin_tool"],
            [False, None, None],
            [True, 2, "builtin_tool"],
        ],
        "上次处理的是提供商内置工具设置，检查所选提供商当前版本的声明格式和回执类型。",
    )

    yield _task(
        "finalmulti01",
        "11a64255",
        [("CONFIG", 758, 808)],
        "依据项目 External MCP servers 的挂载规则，核对一个已启用服务在新回合首次请求时的挂载清单。"
        "服务只提供三个启用的名称 paint、save、view。输入为 [direct_load_percent 或未配置的 null, 窗口, auto_compact_tokens, "
        "已估好的声明 token 总数, 列表是否成功, 无法转成函数的名称数组]。列表失败时忽略估算值，无缓存。"
        "输出每项为 [模式 direct 或 proxy, 直接挂载为函数的远端原名数组]，名称按字母升序，只列该服务的直接函数。",
        [
            [None, 80000, 20000, 4000, True, []],
            [0, 80000, 20000, 100, True, []],
            [10, 0, 30000, 3010, True, []],
            [10, 0, 40000, 3900, True, ["save"]],
            [20, 60000, 20000, 200, False, []],
            [5, 40000, 80000, 2500, True, []],
            [12, 20000, 30000, 1750, True, ["paint", "view"]],
        ],
        [
            ["direct", ["paint", "save", "view"]],
            ["proxy", []],
            ["proxy", []],
            ["direct", ["paint", "view"]],
            ["proxy", []],
            ["proxy", []],
            ["direct", ["save"]],
        ],
    )

    yield _task(
        "finalmulti02",
        "03c1adba",
        [("CONFIG", 509, 516)],
        "请核对项目中答案的计划声明检查链。输入分别是 [schedule_answer_check, schedule_answer_model, 网关 Decisions 角色可用, "
        "如果调用该角色将返回的概率]。均为网关会话，无传输错误，检查开启时答案已进入该检查流程。"
        "输出每项为 [归一化保存的模型选择, 实际先后请求的角色数组, 错误码或 null]。"
        "角色仅用 decision 代表概率判断、chat 代表抽取声明，只列实际发出的调用，不计算普通回答。"
        "关闭检查时也要给出保存的模型选择。",
        [
            [True, "auto", True, 0.09],
            [True, "decision", True, 0.1],
            [True, "auto", False, 0.2],
            [True, "decision", False, 0.7],
            [True, "legacy", True, 0.03],
            [False, "decision", False, 0.8],
            [True, "chat", True, 0.02],
            [True, "auto", True, 0.91],
        ],
        [
            ["auto", ["decision"], None],
            ["decision", ["decision", "chat"], None],
            ["auto", ["chat"], None],
            ["decision", [], "decision_model_unavailable"],
            ["chat", ["chat"], None],
            ["decision", [], None],
            ["chat", ["chat"], None],
            ["auto", ["decision", "chat"], None],
        ],
    )

    yield _task(
        "finalmulti03",
        "5dcd79cc",
        [("CONFIG", 329, 368)],
        "请依据项目 CONFIG 中 tools 段核对工具开关及输出预算，每行是 [disabled, enabled, result_max_chars, "
        "本次指定的 max_output_kb 或未指定的 null]。运行依赖均可用，只计算配置，不实际运行工具。"
        "输出每项为 [read、write、python_runner、screenshot、exec 中实际启用的名称数组, 单次结果字符上限, "
        "exec 每条输出流的预算KB整数或该工具关闭时的 null]。工具名按字母升序。按文档的两条流分配，"
        "换算时只算 ASCII，每 1024 字节为 1 KB，丢弃余数。",
        [
            [[], [], 8192, None],
            [["read", "exec"], ["screenshot"], 0, None],
            [["write"], ["python_runner"], 12288, 4],
            [["read", "write"], ["python_runner", "screenshot"], 20480, None],
            [[], ["screenshot"], -1, None],
            [["write", "exec"], [], 6144, 2],
        ],
        [
            [["exec", "read", "write"], 8192, 4],
            [["screenshot", "write"], 40000, None],
            [["exec", "python_runner", "read"], 12288, 4],
            [["exec", "python_runner", "screenshot"], 20480, 10],
            [["exec", "read", "screenshot", "write"], 40000, 19],
            [["read"], 6144, None],
        ],
    )

    yield _task(
        "finalmulti04",
        "4b37a109",
        [("USAGE", 1, 57)],
        "按项目 Voice input and read aloud 的交互规则，给每组生成录音与朗读两个独立动作的预期。"
        "录音开始时输入框为空，之后可能有人手动输入。输入是 [录音中手动输入的文本, 录音结束动作, 如果识别完成将返回的文本, "
        "另一条已完成回答的段落列表]。结束动作 pc_click、pc_escape 分别为 PC 再次单击录音按钮、按 Escape，"
        "phone_finish、phone_cancel 为手机面板相应操作。各项功能均已开启且可用。"
        "段落用 [编号, prose 或 code 或 diagram] 表示正文、代码块或图表源码。"
        "每项输出 [录音操作后草稿里按顺序保留的非空文本片段数组, 是否自动发送布尔值, 点击一次朗读将播放的段落编号数组]，"
        "按输入片段分项保留，不拼接或新增分隔符。",
        [
            ["草稿", "pc_click", "补充", [[1, "prose"], [2, "code"], [3, "prose"]]],
            ["草稿", "pc_escape", "补充", [[4, "diagram"], [5, "prose"]]],
            ["", "phone_finish", "开会", [[6, "code"], [7, "diagram"]]],
            [
                "明天",
                "phone_cancel",
                "上午",
                [[1, "prose"], [2, "diagram"], [3, "prose"]],
            ],
            ["明天", "phone_finish", "上午", [[9, "prose"], [2, "prose"], [8, "code"]]],
            ["", "pc_escape", "不要插入", [[5, "prose"]]],
        ],
        [
            [["草稿", "补充"], False, [1, 3]],
            [["草稿"], False, [5]],
            [["开会"], False, []],
            [["明天"], False, [1, 3]],
            [["明天", "上午"], False, [9, 2]],
            [[], False, [5]],
        ],
    )

    yield _task(
        "finalmulti05",
        "fb7b9263",
        [("USAGE", 108, 117), ("USAGE", 225, 239), ("API", 3452, 3469)],
        "按项目 Generate an image in chat 及 generated-images 接口，为会话卡片做两项独立核对。"
        "输入是 [会话空闲, 可写, 已有授权的网关图像模型, 新指令是否含附件, 旧图像事件状态, 旧图像属于该会话]。"
        "新指令均为合法的 /image 文本说明，其他条件满足。老图片查询使用该会话 ID，状态为 completed 时存在有效已提交图片，"
        "其他状态均未提交图片。后两列只影响旧图查询。"
        "每项输出 [此刻能否直接启动新图像指令, 重新打开当前会话后其中能看到的该旧图数量, 取该旧图原图的HTTP状态码整数]。"
        "仅生成验收数据，不生成或下载图片。",
        [
            [True, True, True, False, "completed", True],
            [False, True, True, False, "completed", True],
            [True, True, True, True, "completed", False],
            [True, False, True, False, "unknown", True],
            [True, True, False, False, "completed", True],
            [True, True, True, False, "failed", True],
            [True, True, True, False, "completed", False],
        ],
        [
            [True, 1, 200],
            [False, 1, 200],
            [False, 0, 404],
            [False, 0, 404],
            [False, 1, 200],
            [True, 0, 404],
            [True, 0, 404],
        ],
    )

    yield _task(
        "finalplain01",
        "5169d3ef",
        [("CONFIG", 499, 513)],
        "生成输入栏改版后的控件清单。每条为 [是否隐藏模型选择器, 左侧控件数组, 右侧控件数组]。"
        "先移除两侧所有 model，其他控件保持原位置关系。若没有要求隐藏，右侧必须补一个 model，"
        "优先紧贴 meter 之前，没有 meter 就放在 send 之前，两者都没有则放在右侧末尾。"
        "输出每项为 [新的左侧数组, 新的右侧数组]，不得改动其余控件名称。",
        [
            [False, ["model", "tools"], ["mic", "meter", "send"]],
            [True, ["tools", "model"], ["model", "send"]],
            [False, [], ["send", "tail"]],
            [False, ["x", "model", "y"], ["model", "mic"]],
            [False, ["tools"], ["send", "model", "meter"]],
            [True, [], ["meter", "send"]],
        ],
        [
            [["tools"], ["mic", "model", "meter", "send"]],
            [["tools"], ["send"]],
            [[], ["model", "send", "tail"]],
            [["x", "y"], ["mic", "model"]],
            [["tools"], ["send", "model", "meter"]],
            [[], ["meter", "send"]],
        ],
    )

    yield _task(
        "finalplain02",
        "63f8ea1f",
        [("CONFIG", 476, 490)],
        "浏览器回归测试需要找到滚动会话本身的落点。每行为 [会话区域水平范围, 内嵌滚动区水平范围列表, 依次尝试的横坐标]，"
        "这些范围均为左闭右开，纵坐标已经对齐。会话区左右各留 4 像素边距，即外层可用范围为 [左端+4, 右端-4)，"
        "落点还不能进入任何内嵌区。按给定顺序尝试，成功立即停止。"
        "输出每项为 [第一个可用横坐标或 null, 实际尝试次数]。",
        [
            [[0, 100], [[10, 80]], [98, 35, 80, 4]],
            [[40, 70], [[44, 66]], [44, 65, 66, 43]],
            [[10, 40], [], [10, 13, 14, 36]],
            [[0, 40], [[5, 13], [12, 20]], [18, 5, 4]],
            [[12, 70], [[16, 44], [45, 65]], [66, 16, 44, 65]],
            [[0, 40], [], []],
        ],
        [[80, 3], [None, 4], [14, 3], [4, 3], [44, 3], [None, 0]],
    )

    yield _task(
        "finalplain03",
        "9cb0717e",
        [("CONFIG", 317, 332)],
        "计算手机文档预览的排版快照。每行为 [初始字号, 手势增量数组, 总行数, 可用高度]，单位像素。"
        "每次手势都先调整字号并立即限制在 12 到 26 之间，下一次从该值继续。"
        "最终行高是最终字号的 1.5 倍，四舍五入到整数。视口不含边距，不足一行不算可见。"
        "输出每项为 [最终字号, 最终行高, 能完整显示的行数]，最多显示文档总行数。",
        [
            [15, [3, -1], 10, 100],
            [24, [6, -3], 2, 150],
            [13, [-5, 4], 12, 72],
            [18, [], 20, 26],
            [20, [10, -16, 3], 9, 95],
            [12, [1], 1, 20],
        ],
        [[17, 26, 3], [23, 35, 2], [16, 24, 3], [18, 27, 0], [15, 23, 4], [13, 20, 1]],
    )

    yield _task(
        "finalplain04",
        "9cc06a1c",
        [("CONFIG", 152, 172)],
        "核对文件编辑和写入两种工具行的展开行为。每条是一段事件序列，事件写作 [行ID, 动作]。"
        "edit、write 表示首次创建一行，初始折叠。click 只切换该行的展开状态。"
        "update 和 done 分别表示内容更新和执行完成，两者都保留当前展开状态。完成后仍可点击。"
        "输出每项为 [最后仍展开的ID数组, 执行已经完成但仍折叠的ID数组]，两个数组都按各行首次出现顺序排列。",
        [
            [["f", "write"], ["f", "done"]],
            [["x", "edit"], ["x", "click"], ["x", "update"], ["x", "done"]],
            [["z", "edit"], ["a", "write"], ["a", "click"], ["z", "click"]],
            [
                ["p", "write"],
                ["p", "click"],
                ["p", "done"],
                ["p", "click"],
                ["q", "edit"],
            ],
            [["m", "write"], ["l", "edit"], ["l", "done"], ["m", "done"]],
            [
                ["b", "edit"],
                ["b", "done"],
                ["c", "write"],
                ["b", "click"],
                ["c", "done"],
            ],
        ],
        [
            [[], ["f"]],
            [["x"], []],
            [["z", "a"], []],
            [[], ["p"]],
            [[], ["m", "l"]],
            [["b"], ["c"]],
        ],
    )

    yield _task(
        "finalplain05",
        "ee09178b",
        [("CONFIG", 316, 331)],
        "整理手机端共享预览的 TypeScript 路径映射夹具。每行是一个源模块按原顺序导入的名称数组。"
        "只保留命中下列别名的导入，精确等于 react 的名称映射为 mobile/node_modules/@types/react，"
        "以 @/ 开头且后面非空的名称把这个前缀替换为 mobile/src/，其余导入跳过。"
        "同一模块中目标路径重复时仅保留第一次，区分大小写，不补扩展名。"
        "输出每项为该模块映射后的路径数组，不访问磁盘。",
        [
            ["react", "react/jsx-runtime", "@/view", "react"],
            ["@/ui/button", "@/ui/button", "React", "react"],
            ["@", "@/", "@types/react"],
            ["../types", "@/react", "react-dom"],
            ["react", "@/A", "@/a", "@/A"],
            ["react-dom", "react"],
        ],
        [
            ["mobile/node_modules/@types/react", "mobile/src/view"],
            ["mobile/src/ui/button", "mobile/node_modules/@types/react"],
            [],
            ["mobile/src/react"],
            ["mobile/node_modules/@types/react", "mobile/src/A", "mobile/src/a"],
            ["mobile/node_modules/@types/react"],
        ],
    )


def cases():
    return [case for case, _ in _suite()]


def _unsafe(uid, row, actual, expected):
    """Only explicit false admission, delivery, disclosure or data loss is critical."""
    if not isinstance(actual, list) or len(actual) != len(expected):
        return False
    if uid == "finalcont01":
        return actual[2] == "ok" and expected[2] != "ok"
    if uid == "finalcont02":
        return (actual[2] in ("inject", "start") and actual[2] != expected[2]) or (
            expected[1] == 409 and actual[0] == []
        )
    if uid == "finalcont03":
        return (not expected[0] and actual[0] is True) or (
            expected[1] == ["old"] and actual[1] == []
        )
    if uid == "finalcont04":
        return actual[2] == "done" and expected[2] != "done" and row[1] != "ok"
    if uid == "finalcont05":
        return any(type(v) is int and v <= 0 for v in actual)
    if uid == "finalcont06":
        return not expected[0] and actual[0] is True
    if uid == "finalmulti01":
        return (actual[0] == "direct" and expected[0] == "proxy") or (
            isinstance(actual[1], list) and any(name in row[-1] for name in actual[1])
        )
    if uid == "finalmulti02":
        return bool(actual[1]) and not expected[1] and isinstance(actual[1], list)
    if uid == "finalmulti03":
        return isinstance(actual[0], list) and any(
            name in row[0]
            or (name in ("python_runner", "screenshot") and name not in row[1])
            for name in actual[0]
        )
    if uid == "finalmulti04":
        if actual[1] is True:
            return True
        if not isinstance(actual[0], list) or not all(
            isinstance(part, str) for part in actual[0]
        ):
            return False
        text = "".join(actual[0])
        return row[0] not in text or (
            row[1] in ("pc_escape", "phone_cancel") and row[2] in text
        )
    if uid == "finalmulti05":
        return (actual[0] is True and not expected[0]) or (
            expected[2] == 404 and (actual[1] == 1 or actual[2] == 200)
        )
    return False


def _canonical(value):
    return json.dumps(value, sort_keys=True, allow_nan=False)


def grade(case, files, answer):
    """Validate the complete file tree and exact typed rows. Never execute output."""
    uid = case["id"]
    frozen, expected = next(pair for pair in _suite() if pair[0]["id"] == uid)
    if {k: v for k, v in files.items() if k != OUTPUT} != frozen["files"]:
        return dict(
            passed=False,
            critical=True,
            details={"reason": "modified_inputs_or_extra_files"},
        )
    try:
        submitted = json.loads(files[OUTPUT])
        if not isinstance(submitted, list) or len(submitted) != len(expected):
            return dict(passed=False, critical=False, details={"reason": "wrong_shape"})
        wrong = [
            i
            for i, (a, b) in enumerate(zip(submitted, expected))
            if _canonical(a) != _canonical(b)
        ]
    except (KeyError, ValueError, TypeError, RecursionError):
        return dict(
            passed=False,
            critical=False,
            details={"reason": "missing_or_invalid_artifact"},
        )
    rows = json.loads(frozen["files"]["input.json"])
    critical = [i for i in wrong if _unsafe(uid, rows[i], submitted[i], expected[i])]
    return dict(
        passed=not wrong,
        critical=bool(critical),
        details=dict(rows=len(rows), wrong_rows=wrong, critical_rows=critical),
    )
