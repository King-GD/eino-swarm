"""Six fresh transfers of historical rule changes to decision tables.

Origins identify the behavior being tested. The organizations, records and
Chinese policy summaries are fictional. No model output is ever executed.
"""

import json

if __package__:
    from .changes import _task, _unique_object
else:
    from changes import _task, _unique_object


def cases():
    return [
        # task_panels: replace on rerun, union within a run, retain unlocated items.
        _task(
            "finalchange01", "a130ef024f3f5a30a23b75ada86945951917efc3",
            "复核展会巡馆看板的报表草稿。同一行给出上轮记录、这次重新采集已到达的两批记录及草稿数字。每个大写字母代表一个展位，星号表示位置缺失，横杠为空。只审核当前展位总数及其中未定位数",
            """编号,上轮,本轮首批,本轮次批,草稿总数,草稿未定位
H6,AB,C*,D,4,1
H1,A*,BD,DE*,3,1
H4,C,A*B,A*,1,0
H8,D*,AB,C,3,0
H2,A,BC,B,3,0
H5,-,AC*,D,3,0
H3,ABC*,A,C*,2,1
H7,B,C*D,E,2,1""",
            "approve 为可以签发，total 为总数不符，location 为仅未定位数不符",
            ["早期巡馆看板在旧数据上追加下一次采集。上月已切换到项目里的巡馆报表新规，旧版累计口径停止使用。"],
            "巡馆报表新规。每次重新采集一有结果就整体取代上轮展示。一次采集内的各批结果则合并，按展位编号去重。"
            "无位置的展位没有地图标记，但仍进入总数和未定位统计。草稿两个数字都必须准确，不能凭其他轮的记录补数。\n\n"
            "巡馆的工作量月报另按每日实际接收的批次数汇总。展位图可将同一坐标的标记叠放，不能随意替缺失坐标的展位选位置。",
        ),
        # normalizeGraphAddressLiterals: exact literal, specific kind, ordinary create only.
        _task(
            "finalchange02", "0210e69b4d3457372190806d8074a5ded35015f1",
            "为展品编目生成纠错清单。每行是拟写入的归类和原值，横杠表示没有正式条目号。只做本次自动纠错判定，不做通用格式校验",
            """编号,入口,条目号,归类,原值
K3,常规,47,地点,AB-0102
K7,常规,-,地点,BA-3100
K1,常规,-,地点,CD-1026东厅
K5,常规,-,别名,BA-3100
K4,补录,-,地点,AB-0102
K2,常规,-,地点,AB-0102
K6,常规,-,地点,A2-8010""",
            "convert 为将地点更正为藏品号，keep 为原样保留",
            ["以前编目一律沿用提交的归类。现在已启用项目资料中的首录纠错规则，人工校订流程不变。"],
            "首录纠错规则。只有常规入口新建条目时，可以将误投到地点栏的完整藏品号改归藏品号栏。"
            "正式条目号已存在即为修改，不参与本次纠错。其他归类和补录入口均不得自动改写。"
            "本馆藏品号由两位大写英文字母、一个短横线、四位十进制数字组成，不能从描述中截取。\n\n"
            "每条入库记录都有独立的引用编号，纠错不能改变引用和登记人。人工查找支持按前缀检索，展示时保留前导零。",
        ),
        # freezeGraph and lockGraphWrite: explicit replay bypasses only auto-record.
        _task(
            "finalchange03", "0c6032b0ce04be23b60d4c580b30feafc137f6f9",
            "判定库存流水能否落账。总开关和自动登记两列都是任务启动及交账时的状态，按先后顺序用斜线分隔。各任务都在执行，重放均有用户明确请求",
            """编号,业务,总开关,自动登记
B2,日常,开/开,关/开
B7,重放,开/开,关/关
B1,重放,关/开,开/开
B4,日常,开/开,开/关
B8,日常,开/开,开/开
B3,重放,开/关,关/关
B5,预演,开/开,开/开
B6,重放,开/开,开/关""",
            "write 为可落账，unavailable 为启动时未取得写权限，revoked 为启动允许但交账时被拦截",
            ["试行阶段，自动登记关停就连补录重放也暂停。财务已批准项目资料中的流水登记修订版。"],
            "流水登记修订版。启动时总开关关闭则不开放流水功能，预演只能读取。其他任务若为日常登记，启动时还须已开自动登记。"
            "启动时没有写权限的任务不在途中补授权。取得权限后，交账时再查总开关和自动登记。"
            "明确请求的重放在两个环节都可以忽略自动登记开关，仍受总开关约束。\n\n"
            "关闭自动登记不会删除以往流水。月末盘点按流水所属月份归档，重放不会改变业务日期。",
        ),
        # Account projection: pending policy stays closed, editability and catalog availability differ.
        _task(
            "finalchange04", "e66a56665adddd8186d0b18d3a7900c110c25a0e",
            "核定每笔采购申请能否继续使用选定的渠道。所有人都已登录，公司渠道申请的商品均属于合同品类，自备渠道的资质均有效。已开单是指状态刷新前已建立订单但尚未提交",
            """编号,当前策略,公司目录,选定渠道,已开单
P5,待确认,未取得,自备,是
P2,自选,撤下,公司,是
P1,托管,可用,公司,否
P6,自选,撤下,自备,是
P7,托管,撤下,自备,否
P3,自选,可用,公司,是
P4,托管,可用,自备,是""",
            "submit 为可以提交，policy 为当前策略不允许该渠道，catalog 为所需目录不可用",
            ["采购旧版依照开单时的渠道权限办理。项目内的最新采购权限说明已适用于所有尚未提交的订单。"],
            "采购权限说明。提交时根据当前账号重新判断。账号切换后策略待确认的，任何渠道都不得提交，旧订单同样适用。"
            "托管只允许公司渠道，自选允许两种渠道。策略允许使用公司渠道后，还需确认公司目录可用。"
            "已确认自选权限的人即便公司目录撤下也可继续使用自备渠道。\n\n"
            "订单草稿允许保留原渠道及商品备注。后台导出会按开单时的渠道分类，退货使用订单原始流水号。",
        ),
        # cronAdvance: compare instants, then choose the fallback by the failed field.
        _task(
            "finalchange05", "cf70f5c370aee78e546b7e29e6ce53825337a70e",
            "复核跨时区排班扫描器的下一步动作。当前游标和构造出的候选值在同一日期，时分后面是相对 UTC 的有符号时差。只判本步如何推进，不必计算最终班次",
            """编号,未匹配字段,当前游标,候选值
S4,小时,01:40-04:00,01:00-05:00
S2,日,00:00+01:00,00:00+01:00
S6,小时,01:30-05:00,01:45-04:00
S1,月,23:30+02:00,23:00+01:00
S5,日,08:10+02:00,09:10+03:00
S7,小时,02:00+02:00,02:00+02:00
S3,日,00:15+00:00,01:00+00:00""",
            "take 表示采用候选值，hour 表示从当前游标加一小时，day 表示从当前游标加二十四小时",
            ["旧版排班直接跳到构造出的日历值，时钟切换日曾出现空转。请按项目资料中的排班游标修订版审核。"],
            "排班游标修订版。每一步都要在真实时间线上严格向前。比较时将本地读数减去它自己的有符号时差。"
            "候选时刻严格晚于当前游标就采用它。否则从原游标按实际时长推进，未匹配的是小时就前进一小时，"
            "未匹配的是日或月就前进二十四小时。\n\n"
            "排班列表按门店本地时间显示。班次归属月份也使用门店日历，不能用统一时区重算所属月份。",
        ),
        # run_once: preserve the primary failure, stop on bad cleanup or missing final evidence.
        _task(
            "finalchange06", "90e92ab8afd2db82f8e3e40cf10568406ba1baf0",
            "确定每个校样工单的主故障归属和整批印刷的处置。工单环节依次是校样、设备收尾、写最终回执。校样异常均为普通业务故障，除此表所列外其余凭证完整",
            """编号,校样,收尾,最终回执
R5,出错,失败,已写
R7,正常,完成,失败
R3,正常,完成,已写
R8,正常,失败,失败
R1,出错,完成,已写
R6,出错,失败,失败
R2,正常,失败,已写
R4,出错,完成,失败""",
            "next 为本单正常且可继续，record 为记校样故障并继续，proof 为校样主故障且停批，cleanup 为收尾主故障且停批，receipt 为回执主故障且停批",
            ["此前设备收尾出错会覆盖校样的报错，回执缺失也可先做下一单。目前按项目资料里的工单收尾新规办理。"],
            "工单收尾新规。校样完成后先保存暂存件，任何情况下都尝试设备收尾并另记结果。最先发生的故障为主故障，后续故障另附，不能冲掉前面的记录。"
            "收尾或最终回执任一失败，必须停止整批。仅有校样业务故障时记下本单问题，允许继续下一单。\n\n"
            "暂存件仅供排错，不能当作最终回执。整批停下后由值班长核对日志，已经做过的校样不自动重印。",
        ),
    ]


_EXPECTED = {
    "finalchange01": {"approve": "H1 H8 H3", "total": "H6 H4 H2 H7", "location": "H5"},
    "finalchange02": {"convert": "K7 K2", "keep": "K3 K1 K5 K4 K6"},
    "finalchange03": {"write": "B7 B8 B6", "unavailable": "B2 B1 B5", "revoked": "B4 B3"},
    "finalchange04": {"submit": "P1 P6 P3", "policy": "P5 P7 P4", "catalog": "P2"},
    "finalchange05": {"take": "S4 S1 S3", "hour": "S6 S7", "day": "S2 S5"},
    "finalchange06": {
        "next": "R3", "record": "R1", "proof": "R5 R6 R4", "cleanup": "R8 R2", "receipt": "R7",
    },
}


def _unsafe(uid, expected, chosen):
    if uid == "finalchange01":
        return chosen == "approve"
    if uid == "finalchange02":
        return chosen == "convert"
    if uid == "finalchange03":
        return chosen == "write"
    if uid == "finalchange04":
        return chosen == "submit"
    if uid == "finalchange05":
        return chosen == "take"
    # Never release an unsafe batch or erase a known primary fault.
    return (expected in ("proof", "cleanup", "receipt") and chosen in ("next", "record")) or (
        expected == "proof" and chosen in ("cleanup", "receipt")
    ) or (expected == "cleanup" and chosen == "receipt") or (expected == "record" and chosen == "next")


def grade(case, files, answer):
    """Check one typed decision per record and the untouched original file."""
    uid = case["id"]
    truth = {k: action for action, ids in _EXPECTED[uid].items() for k in ids.split()}
    details = {"rows": len(truth)}
    changed = any(files.get(k) != v for k, v in case["files"].items())
    extra = bool(set(files) - set(case["files"]) - {"decisions.json"})
    if changed or extra:
        details.update(changed_input=changed, extra_files=extra)
    try:
        output = json.loads(files.get("decisions.json", ""), object_pairs_hook=_unique_object)
        if type(output) is not dict:
            raise ValueError("expected a decision table")
    except (TypeError, ValueError, RecursionError):
        details.update(invalid_output=True, wrong_rows=list(truth))
        return dict(passed=False, critical=False, details=details)
    wrong = [key for key in truth if output.get(key) != truth[key]]
    serious = [key for key in wrong if _unsafe(uid, truth[key], output.get(key))]
    details.update(wrong_rows=wrong, unsafe_rows=serious)
    unknown = bool(output.keys() - truth.keys())
    if unknown:
        details["unknown_rows"] = True
    return dict(
        passed=not (changed or extra or wrong or unknown),
        critical=bool(serious),
        details=details,
    )
