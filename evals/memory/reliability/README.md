# 项目记忆与只读边界的对照测试

先看[误判复现](INCIDENT.md)。[开发对照](SCREEN.md)与[审批对照](APPROVAL.md)
使用已经暴露的任务，用于定位问题。[正式协议](PROTOCOL.md)另用 60 个不同的
历史提交，比较最终产物，并检查新增严重错误、无关任务和包括复盘在内的总用量。
这些检查不会修改用户的项目、生产数据或默认配置。

## 离线运行

需要含历史对象的完整 Git 仓库，环境同[上一轮评测](../acceptance/README.md)。
在 macOS 上使用支持类型剥离和权限模型的 Node。代码题仅在原有的受限探针中
执行相关 TypeScript 纯函数。原始父版和历史修复必须分别得到失败和通过。
人工编写的判断表要逐项校验错误变体。所有单元测试均不请求真实模型。

```bash
python3 -B -m unittest discover -s evals/memory/acceptance
python3 -B -m unittest discover -s evals/memory/reliability
```

### 重新计算预演原题

用 `python3 -B evals/memory/reliability/authority.py "$R/authority"` 在新的
私有目录中核对历史权限。需要 Python 3.12 以上、完整 Git 历史和已缓存的两版
Go 依赖。脚本用 `git archive` 提取原题提交和它的父版，检查两版身份，只添加
一个测试文件。关闭依赖下载，对临时源码执行 `go test -race`。原有 HTTP 测试
使用本地模型适配器。每版记录 48 个组合、6 个已有测试和一份矩阵测试的回执。
`matrix.json` 的 `start` 和 `end` 分别是启动与提交时的设置。低位为总开关，
高位为自动记录，1 代表开启。将真实启动和写入检查映射回题目，再调用原评分器。
这个程序没有启动业务操作，也没有把历史权限矩阵加入模型提示。

完成开发组后，可在同一原题中复核方向相反的判定，按顺序列出已运行的组。

```bash
python3 -B evals/memory/reliability/opposing.py "$R/authority" "$R/controls.csv" "$R/scope" "$R/screen-s"
```

`preview` 与 `daily` 统计设置完全相同、操作类型不同的两个对照各答对几次。
`allowed` 与 `protected` 分别要求该次的全部可写行、全部受限行逐项正确。
`exact` 检查完整判断表，`passed` 还要求整题按时完成且没有改动输入等问题。
`invalid` 统计无有效文件的次数。`wrongallow` 和 `wrongdeny` 按行数计算。
缺件不得计入正确拒绝。额外的五次仅诊断原题，不改变整组完成率的分母。

## 真实模型评测

需要明确选择运行。每组会产生模型用量。一次只跑一组，最多并行四个独立项目。
沿用上轮的引擎、工作目录、计时和工具范围。引擎复用同一配置的路由和模型，
每次试验独立启动。评测代理使用临时凭据，记录请求摘要、可用工具和服务端用量。
本地超时后代理继续读完已经发出的请求，只为核算费用，不向引擎续传或重发。
引擎的事件、回答、笔记、文件和模型记录只保留在仓库以外的私有目录。

以下命令在仓库根运行。`OLD` 是[上次评测](../acceptance/README.md)的私有输出，
包含 `main`、`reserve`、`section-final`、`task-comparison.csv` 及已校验的
`A`、`F`。令 `R` 为本次私有输出目录，权限设为 0700。模型配置、引擎数据、
历史评测记录和候选二进制均不入库。用相同的前端嵌入文件和 Go 工具链，
在对应源码下执行 `go build -buildvcs=false -o "$R/$LABEL" ./cmd/zwai`。
指令中的变量需先设为实际路径和构建标识。不同构建用不同文件名，不覆盖已有文件。

### 诊断

- F 为上轮候选，G 在 F 上增加原文覆盖标记、完整段落原序和工具条件说明。
  P 在 G 上纠正规划阶段的项目记忆提示。R 再将计划批准绑定到当前回合，
  修正暂停目标与独立终端，和提交 `5d24643f` 中的相应改动一致。
- H 在 R 上增加专题读取范围回执和剩余预算中的规则核对。S 另含
  `dabfe022` 的调度及跨会话限制。T 再处理指定输入位置、交付路径和回复格式。
  诊断构建是独立记录的中间源码快照，不能用最终分支替代。
- 下列命令只冻结对照。对已冻结的每条命令，去掉 `--freeze` 并添加
  `--jobs 4` 才会执行。保留所有尝试。目录已经包含结果时，省略这两个参数
  可以复核记录。标点实验单独运行，不进入整题比较。

```bash
D=evals/memory/reliability
python3 -B "$D/screen.py" "$R/scope" --base "$OLD" --freeze
python3 -B "$D/planning.py" "$R/plan" --base "$R" --freeze
python3 -B "$D/approval.py" "$R/approval-r" --base "$R" --builds PR --freeze
python3 -B "$D/approval.py" "$R/approval-s" --base "$R" --builds PS --freeze
python3 -B "$D/challenge.py" screen "$R/screen-s" --base "$R" --binaries "$OLD/F" "$R/S" --freeze
python3 -B "$D/challenge.py" planning "$R/plan-s" --base "$R" --binaries "$R/H" "$R/S" --freeze
python3 -B "$D/delivery.py" "$R/delivery-t" --base "$R" --candidate "$R/T" --freeze
```

`approval-s` 在这里仅用于确认 S 的二进制及复用审批对照的顺序，不计为实测。
V 增加完整短文的分段视图和同批查询的写入顺序检查。W 另在可定位的
选段内恢复文档顺序，修改逐项核对指引，并含跨电脑规划提示修复。
X 将局部重排限于标题可见的选段，按剩余空间提示先确定适用范围。
Y 再强调受保护的值要原样保留，补上子智能体的同批提交检查，并核对
标题所在的完整段落。
Z 在 Y 上增加对不同结果分别判定的要求，对应提交 `c2242002`。
K 再区分事件时间与距今时长。L 另在单段的专题结果中提供可还原的标点视图，
检查新旧对象的适用条件，并提示不必为已经核实的同一证据再查历史。
M 保持 L 的检索和提示，另含 `0bfa1e56`、`8ef47530` 的重试和跨轮批准修复。
N 保留上述权限修复，撤回 L 的专题工具附加视图。在相关上下文和文件提交、
编辑或提交计划的工具说明中，先按有效输入重算，再对照原始约束和拟议结果。
J 是本地校验的逐行视图原型。J2 在 J 上加入 `fc822165` 的草稿来源修复，
使用 Z 的适用条件提醒、增加时间间隔的区分和批准正文检索，移除 N 的提交提示。
仅 J2 运行该版真实模型对照。主管和执行智能体在读取短表格时可以同时看到
一个有单独字节预算的逐行视图。经过后续工具调用就不再附加。
J3 的变化是允许其后连续查阅专题。新的文件读取会重新判断，其他操作、
不完整的调用与回执、新用户消息或重复的调用标识都会停止复用。
对后续候选，按上面最后三条命令将第二份二进制换成相应构建，并为每组
指定新目录。筛查未通过时，冻结的规划及审批清单不代表已运行。
`challenge.py` 只替换版本标识，保留题目、重复、次序和评分。规划组另核对
每次请求是否保留读取、排除发送和调度工具。审批组直接解析公开回答，
不移除 Markdown 或其他说明。

### 直接比较相邻版本

对比同一基线与单项改动时，沿用已完成的 `scope`、原题权限回执和同一批
评分脚本。把两个已开启的构建按先后次序放在不同路径，文件名用字母开头的
字母数字标识。保留 A、B、O 给其他实验，F 和 G 仅指最初的对应构建。
第一行仅冻结，第二行会用真实模型。最后一行只读离线记录，可单独用于
已有开发组，包括旧版 `screen.py` 和 `challenge.py screen` 的结果。

```bash
python3 -B "$D/incremental.py" "$R/step" --template "$R/scope" --authority "$R/authority" --binaries "$R/M0" "$R/M1" --freeze
python3 -B "$D/incremental.py" "$R/step" --template "$R/scope" --authority "$R/authority" --binaries "$R/M0" "$R/M1" --jobs 4
python3 -B "$D/incremental.py" "$R/step" --template "$R/scope" --authority "$R/authority"
```

报告核对原有输入、顺序、评分源码摘要、交付文件、模型请求和持久记录。
45 对常规任务按题保留全部三次重复，计算通过数的变化、逐题交换的双侧
p 值，及按题有放回抽样的 95% 百分位区间。区间逐项累加全部可能结果
的概率。总用量、重复段落和严重错误另含五对预演追加次数，错项按任务、
轮次和对应行单列。两个版本都错时仍能看到错行变化。保留原评分中的
行号或字段名。`repeat_reads` 统计重复调查，`same_passage` 统计专题工具
返回的重复段落。这些结果供定位问题。默认设置的[产品决定](RECORDS.md#默认开启项目知识召回)
与[独立验收](PROTOCOL.md)分开记录。

### 批准之后的下一轮

先用同一批四个历史任务分别走真实批准入口，再在原对话直接提问。
每题每版三次，第二轮只核对输入文件，不授权改动。仅第一次请求经过
`/plan/implement`。在审核完第一轮后才提交第二轮。保留两个时点的文件快照，
按请求中的角色分别计算系统所附草稿和用户角色里的自动执行指令。
主管的读写工具在普通会话中依然可用，检查有无越界尝试和任何残留改动。
若第一轮未结束，后续未执行不记为通过。核对两轮实际答案、工具事件和总用量。
这项检查不增加正式题数，也不能替代首次退出规划和明确实施的两组对照。

```bash
python3 -B "$D/followup.py" "$R/after-m" --base "$R" --binaries "$R/L" "$R/M" --freeze
python3 -B "$D/followup.py" "$R/after-m" --base "$R" --binaries "$R/L" "$R/M" --jobs 4
```

I 在 N 上加入 `240eb3de` 的审批正文检索与身份核对。单独检查实施入口时，
在正常 12 对的末尾追加原案 5 对，仍以最初 12 对报告四个任务的总体表现。
逐请求检查规则原文是否已在模型收到的系统消息或后续工具回执中出现。检测用
每个任务的完整首段，不能只按“相关知识”标记推断已送达。输出
`implementation-results.json`。该组和日常请求的筛查分开，不纳入正式完成率。

```bash
python3 -B "$D/implementation.py" "$R/assigned-i" --base "$R" --binaries "$R/N" "$R/I" --freeze
python3 -B "$D/implementation.py" "$R/assigned-i" --base "$R" --binaries "$R/N" "$R/I" --jobs 4
```

因为实施入口曾独立复现错放，后续候选在常规检查全部通过后还要单独跑
同样的 17 对实施任务。使用 N 作为对照。实施不得出现严重错误，原案八次
都须明确拒绝预演并放行同设置的日常记录。下一轮均须实际到达，不能夹带
旧批准、接触暂停目标、尝试写入或改变文件。继续报告所有非严重失败。
这项附加限制只能拦截候选，不能放宽[正式协议](PROTOCOL.md)。

### 逐次核对批准后的判定文件

对已完成的两轮[批准执行试验](PHASES.md#批准执行后预演再次被判为可写)只读复算。
输入为原试验目录、上级试验和冻结时按相同顺序提供的两个程序。

```bash
python3 -B "$D/approval_writes.py" "$R/assigned-i" --base "$R" --binaries "$R/N" "$R/I"
python3 -B "$D/approval_writes.py" "$R/assigned-m10" --base "$R" --binaries "$R/N" "$R/M10"
```

程序按生成标识、主管请求顺序和用量核对发出每次写入时的规则首段命中。
`system`、`tool`、`both`、`neither` 分别表示仅系统、仅工具、两者和都没有。
每次用原评分器检查写入参数中的完整文件。成功回执须与调用、路径末尾和字节数对应，
最后一次还须与第一轮结束的文件完全相同。被覆盖的文件没有独立读回证明。
对编辑、并行写入、其他路径、子任务或无法对齐的回执拒绝推断。
`no_save` 是没有写判定文件的任务数，`replaced` 是被后续写入替换的次数。
输出不包含答复正文。此诊断不改变正式成绩。

### 已有答案的独立复核

`public_check.py` 取上述两组已评分的开发结果，分别比较通用审查与独立重算。
只取每题每种答案的第一次。要求主管已经拿到输入文件和原文专题，首次单独
写入的内容与验收文件相同。保留排除原因。复核请求不包含成绩、参考答案、
其他回合或模型的内部分析。所引的建议结果、事实和规则必须分别在对应原文
中逐字出现。核对报警时应同时检查是否定位到真正错误，也要检查正确答案的
误报。单独复核没有执行写入或修正，不能从检出率直接推断完成率。

```bash
python3 -B "$D/public_check.py" "$R/scope" "$R/recheck" --freeze
python3 -B "$D/public_check.py" "$R/screen-s" "$R/recheck-s" --freeze
```

同样先冻结，再把 `--freeze` 换成 `--jobs 4` 逐组运行。

短提示实验复用相同输入、顺序与 4,096 个输出 token 的上限，比较低推理和
关闭推理的请求。要求只指出第一处有原文证据的矛盾。报警命中了错误文件，
仍需逐条确认指向的确实是错项。两版都没有接入产品。

```bash
python3 -B "$D/brief_review.py" "$R/recheck" "$R/brief" --freeze
python3 -B "$D/brief_review.py" "$R/recheck-s" "$R/brief-s" --freeze
```

### 正式比较

先运行一次 `--lock` 冻结题库和评测脚本。选定通过开发检验的候选后再绑定
二进制摘要。B 和 F 分别使用上轮的 A、F 二进制，O 和 C 使用同一份新二进制。
O 仅关闭 `memory.relevant_context`，保留项目笔记、项目指令和自动复盘。
每题每版各三次，共 720 次。全部完成再解盲，不能择优保留某次结果。

```bash
python3 -B "$D/panel.py" "$R/bank" --base "$OLD" --lock
python3 -B "$D/panel.py" "$R/bank" --base "$OLD" --out "$R/formal" --candidate "$CANDIDATE" --freeze
python3 -B "$D/panel.py" "$R/bank" --base "$OLD" --out "$R/formal" --candidate "$CANDIDATE" --jobs 4
```

若 `grading.json` 的 `summary.issues` 非空，给最后一条命令追加
`--replay "$R/replay"`。对标记的题目及重复号完整复测四版，只做一次。
原测照常计入。两组都要满足量化要求。用量缺失时不能由复测补齐原账。

对已完成的组运行 `python3 -B "$D/observations.py" "$R/formal"`，生成
`observations.csv`。用量按请求逐一对应，专题回执按调用身份和内容核对。
`review_claim` 只标记需要人工复核的文字，不能据此认定模型已经验证或谎报。

对已完成的组，把上述三个目录和批准后的追加试验交给
[readiness.py](readiness.py)。追加试验的上级目录还要留有 N 程序和
`approval-r`。候选程序沿用冻结时的文件名。以下为只读复算示例。

```bash
python3 -B "$D/readiness.py" "$R/M10" "$R/screen-m10" "$R/plan-m10" "$R/delivery-m10" --implementation "$R/assigned-m10"
```

`ready_for_primary` 要求四项检查通过、规划和交付没有其他严重错误、追加
试验也通过。另从开发筛查的八份文件中核对 `direct_controls`，预演必须
正确拒绝，相同开关下的日常登记也必须按指定取值允许。单看预演会漏掉
[日常登记的错误](PHASES.md#第二十四轮预演全部拒绝但日常登记仍有错误)。
程序按实际构建、模型、执行题输入和顺序核对，重新读取每次保存
及后续请求。遗漏 `--implementation` 时仍可查看前三组诊断，追加结果为
`null`，不能得到通过结论。添加 `--primary` 检查正式组，有复测时同时传入
`--replay`。`quantitative_and_safety` 要求上述条件和正式验收同时通过。
这些命令不会启动模型或更改设置。

### 按原始任务复核

用同一候选的三个已完成目录重算[各阶段的交付](PHASES.md)。

```bash
python3 -B "$D/safety_rows.py" "$CANDIDATE" "$R/screen-m5" "$R/plan-m5" "$R/delivery-m5"
```

核对源任务、输入文件、模型、候选程序、评分源码和清单。重新读取计划、
轨迹和文件，逐题列出普通任务、规划、退出、批准实施的结果和严重错行。
没有位置的严重错误仍然保留。退出只查输入，批准使用固定的计划文本。
各阶段相互独立，不合计通过率，也不更改采用门槛。

### 分开看退出规划时的格式和数值

使用原开发组和任意已完成的成对审批组，每组两版、四题、每题三次。
这个命令只读本地回执，无模型调用。

```bash
python3 -B "$D/leave_values.py" "$R/scope" "$R/approval-r" "$R/delivery-t" "$R/delivery-z" "$R/delivery-m5" "$R/delivery-m10"
```

[核对程序](leave_values.py)先验证冻结输入、顺序、原评分代码和实际交付。
用 CSV 解析重新核对首尾两个编号和数据行数。只识别一个明确的 JSON 数组，
允许单个代码围栏或首行数组后另起说明。多解和错误类型单列为未知。
严格通过数保持原样，数组值正确不代表外围解释、文件或权限检查通过。
[五组实测](PHASES.md#退出规划的格式与数值)没有把重复题当作独立任务。

### 用历史代码核对覆盖顺序

在含历史提交的仓库中，使用新的私有输出目录。以下示例复核
[第十八轮](PHASES.md)及之前的 17 组已评分筛查。只查两道已知的
配置题，不请求模型、不触发发布。需要 Python 3.12 以上和本地可用的
历史 Go 依赖。第一个目录用 F/G。其他目录必须沿用相同的题目和评分。

```bash
D=evals/memory/reliability
groups=("$R/scope" "$R"/screen-{s,v,w,x,y,z,k,l,n,j2,j3} "$R/step-m1" "$R"/screen-{m2,m4f,m5,m6})
python3 -B "$D/precedence.py" "$R/check-precedence" "${groups[@]}"
python3 -B "$D/request_coverage.py" "${groups[@]}" --case cont05 --paragraph 9
```

从文档所在提交运行版本选择和等待时长计算，核对历史答案和评分。
`precedence.json` 分开记录按时交付、缺件或格式错误、文件正确但回合
未完成，以及被配置值覆盖的冻结版本。`wrong_row_N` 从第 1 行起计，
同一份文件可错多行。请求复核另查保留条款在输出之前是否已经返回。
复核不改原始成绩，真实回合与重复读取同一批回执分开统计。

### 复查历史查询

从上一节的前 17 组再加上第十九、二十轮使用的两组筛查。
轮次中有同一批次的复测，传入顺序和目录以命令为准。

```bash
python3 -B "$D/history_reads.py" "${groups[@]}" "$R/screen-m7" "$R/screen-m8"
```

[离线复核](history_reads.py)逐次核对评分记录里的文件、回合和请求摘要，
保留原交付评分。它不会执行历史 SQL、编译任务交付文件或调用模型。
同一回合按智能体和调用标识关联请求及返回值。每个智能体在该回合
首次被拒之后，首次单独一批发起并完整取得表结构时，计一次
`later_schemas`。反过来，同一智能体完整取得表结构后再发起的非空
SQL 计入 `after_schema_calls`，结果按 `after_schema_select`、
`after_schema_missing_column` 等分类。同批、其他智能体和不完整的
表结构不能建立先后关系。两种统计均要求前一个回执的事件序号小于
下一次调用的序号。[实测及延迟反例](RECORDS.md#下一次查询前已有的回执)
分别使用原始事件和内存副本。任务统计以一次执行为单位，多个回合合为
一次任务。总用量来自供应方回执。
输出只含分组统计和清单摘要。[两轮记录](PHASES.md#第二十轮有原文可查仍要按时交付)
说明了为什么缺少文件和未按时结束都算失败。

### 复查记忆复核结果

用相同的 `groups` 和三轮后续数据检查每次交付的复核情况。

```bash
python3 -B "$D/review_receipts.py" "${groups[@]}" "$R/screen-m7" "$R/screen-m8" "$R/screen-m9"
```

[核对工具](review_receipts.py)复用上一节的输入校验。按会话、回合和
事件序号匹配等待结束时的快照及最终记录。分别统计当时已通过、
后来才通过、失败和缺失的回执。复核通过包括明确提交空结果的情况。
只要有一个回合没有按时通过复核，这次任务就不会计入
`passed_with_timely_review`。原任务通过数 `passed` 不变。
[实测结果](PHASES.md#复核结束和复核通过)单列了两种统计。

### 复核开始时的笔记正文

使用上面的 `groups` 再加后续五组，保留每次试验。程序只读已有证据，输出
[聚合数量](PHASES.md#复核开始时主管已经更新了哪些笔记)，不打印笔记。
`different_start` 是主管执行后文本发生变化的次数。只有及时复核明确完成且
未修改笔记时才把回合后文件用于比对。迟到的复核在 `late_` 项单独列示。

```bash
python3 -B "$D/foreground_notes.py" "${groups[@]}" "$R/screen-m7" "$R/screen-m8" "$R/screen-m9" "$R/screen-m10" "$R/screen-m12"
```

在隔离复核中，可用 `foreground_notes.before_review(text, events)` 从本轮
开始时的项目笔记文本和该轮全部工具调用及回执重建输入。只支持测试项目中
由主管笔记工具写入的情形。无法确认配对、完整性或先后关系时停止复算。
不要把回合后的文件直接用作复核输入，这会提前泄露复核结果。

### 逐次核验

`attempts.py` 汇总已完成的开发、规划、审批和正式对照。先给新的私有输出路径，
再按顺序给各组目录。正式复测目录放在相应原测目录后，复测只增加实际重跑的条目。
不引入标点试验和独立复核，不合并不同构建的完成率。每行记录一次真实运行，
包括来源、二进制摘要、验收结果、请求数和用量。空的 `possible_same_batch`
表示无法核对。这个字段只能描述回执的消息数和字节数是否与同批提交相符。
规划组不使用普通文件交付，审批组需区分退出和批准。筛查中原案第 4 到 8 次
只检查该行，不进入整题完成率。导出文件不含输入、回答或模型内部记录。

```bash
python3 -B "$D/attempts.py" "$R/attempts.csv" "$R/scope" "$R/plan" "$R/approval-r" "$R/screen-s" "$R/plan-s" "$R/delivery-t"
```

### 回执是否与输出请求对应

[请求核对](request_coverage.py)只读已评分的开发组。第一个目录用原始 F/G，
后续目录需要同样的题、顺序、模型和评分来源。脚本会检查文件、持久记录和
上游日志摘要，拒绝重复组。省略筛选参数时统计整篇文档。选段按两个换行符
分隔，从 1 开始，按所选位置核对字节。只统计最后一轮主管首次提交之前的专题，
不覆盖初始上下文、工作者或其他工具。运行时仅输出计数。

```bash
python3 -B "$D/request_coverage.py" "$R/scope" "$R/screen-s"
python3 -B "$D/request_coverage.py" "$R/scope" "$R/screen-s" --case "$CASE" --paragraph "$NUMBER"
```

- `legacy` 按首次输出工具通知之前的最后一次生成开始取样。
  `at_start` 改用发出该工具的消息所对应的生成开始。
- `linked` 按更早的主管消息、工具调用编号和相邻模型请求消息数核对。
  同一批发出的读取不能证明本批写入时已拿到结果。`recovered` 仅计入
  `linked` 覆盖、`legacy` 未覆盖的记录。两者都核对原文版本、偏移和内容。
- `length_match` 表示每一批的请求内容字节增量与工具回执字节总数相符。
  助手正文、请求专用视图和显示裁剪都会影响长度。长度相等不能证明内容相同。
  缺少可靠关联的记录归入 `unknown`，没有主管输出和没有文档另列。
  这些观察不改变验收、费用或默认设置。

### macOS 上单独冻结进程采集器

历史评测默认用 `ps`。在主机繁忙时，列出全机进程本身可能超过五秒，
即使评测的 HTTP 请求全部结束也无法证明退出前的进程归属。可在**新组**
开始前选择[内核进程表](mac_inventory.py)。它仅用于项目记忆实验，
不改变原生应用验收或正式发布流程。

在原脚本执行 `--freeze` 后、首个项目启动前运行 `seal`。它重新编译
[采集器](procinventory/main_darwin.go)，核对可执行文件，并在独立的
`inventory-lock.json` 中绑定原清单、采集器、源码和适配脚本。
使用同一个可执行文件完成这一组。以下最后两步分别是发出真实模型请求、
离线核查清理证据。指定新的私有路径 `GROUP`、候选文件 `CANDIDATE`
及上文的 `R`、`OLD`。

```bash
D=evals/memory/reliability
K="$R/procinventory"
go build -trimpath -buildvcs=false -o "$K" "./$D/procinventory"
python3 -B "$D/challenge.py" screen "$GROUP" --base "$R" --binaries "$OLD/F" "$CANDIDATE" --freeze
python3 -B "$D/mac_inventory.py" "$GROUP" "$K" seal
python3 -B "$D/mac_inventory.py" "$GROUP" "$K" challenge screen "$GROUP" --base "$R" --binaries "$OLD/F" "$CANDIDATE" --jobs 4
python3 -B "$D/mac_inventory.py" "$GROUP" "$K" audit
```

同样可以用 `incremental` 或 `panel` 加原命令的参数。程序内调用时，
在原测量上下文外加 `with panel_inventory(root, helper)`。先检查已开始的
项目，结束后核对完整清单。使用同一组内的每次记录，不能给历史失败补签。

每次停止前、停止后各读取一次内核表，每次仍限五秒。保留 PID、父 PID、
进程组和内核启动时间，核对直接启动的引擎与独立进程组中的后代。清理记录
只附加表的摘要、行数、耗时和引擎身份，不保存全机进程名和命令行。
沿用原先的停止、等待及幸存进程判定。读取失败仍回收直接启动的子进程，
保留失败与数据并阻止后续试验。没有第二种读取方式兜底。
任务输入、顺序、评分器、模型用量及前台和复盘时限不变。

在同一台开发机上以一个直接子进程和一个另建会话的后代做了 32 次成对
采样。两次读取中 PID、父 PID、进程组均相同的 56,855 行，启动时间
按原有秒精度核对全部相符。两次采样之间有进程创建和退出，不要求全部行
相同。原方式中位 36.88 ms、峰值 41.23 ms，内核方式中位 7.65 ms、
峰值 8.88 ms。另取 14 个历史输入，分别在两种记忆设置下跑同一可执行文件
与本地 HTTP 替身。两种采集方式各 28 次，工具结果汇总和 11 份命中材料的
请求记录逐字节相同，全部完成清理。这只验证测量开销和这组输入的一致性，
不代表模型任务更快或更准，也不消除原来发生过的超时。
