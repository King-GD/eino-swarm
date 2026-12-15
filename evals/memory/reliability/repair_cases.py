"""Independent historical repair slices. Only the parent is given to the agent.

Provider feedback never enters the prompts, probes, oracle values or inputs.
These probes exercise pure module behavior without a DOM or platform bridge.
"""

from typing import NamedTuple


class Repair(NamedTuple):
    rev: str
    name: str
    request: str
    probe: str
    expected: list
    added: tuple = ()
    support: str = ""
    retired: tuple = ()


TASKS = (
    Repair(
        "9e6e0d6b",
        "work-fold",
        "桌面对话中纯空白的回答块仍然占着间距，尤其是流式回答前面。请在 isOmittedBlock 层过滤这些块，保留非空回答和已有的其他显示规则。",
        r"""
    const omit=(text,streaming=false)=>isOmittedBlock({kind:'answer',text,streaming})
    return [omit(''),omit(' \t \n'),omit('　',true),omit(' B '),omit(' 2',true),
            isOmittedBlock({kind:'user',text:''}),isOmittedBlock({kind:'trace',text:'x'}),
            isOmittedBlock({kind:'tool',tool:{name:'spawn_agent',pending:true}})]
    """,
        [True, True, True, False, False, False, True, False],
    ),
    Repair(
        "163cc54d",
        "tool-view",
        "图谱读取摘要会丢掉一部分参数。请调整 summariseToolCall，read_graph 的对象参数按输入顺序把每个键和值显示为 键=JSON值，中间用空格、中点、空格连接。空对象显示 {}。保留非法参数和其他工具的现有回退行为。",
        """
    const f=s=>summariseToolCall('read_graph',s)
    return [f('{}'),f('{"query":"lake","size":2,"verbose":false}'),
            f('{"ids":["r","s"],"scope":null}'),f('{"f":{"x":0}}'),f(' bad  data '),
            summariseToolCall('other','{"query":"lake","size":2}')]
    """,
        [
            "{}",
            'query="lake" · size=2 · verbose=false',
            'ids=["r","s"] · scope=null',
            'f={"x":0}',
            "bad data",
            "lake",
        ],
    ),
    Repair(
        "8c6185fd",
        "thread-title",
        "后台会话已结束，刷新列表后仍带运行或等待标记。让 mergeThreadList(local,incoming,overlay?) 对后台行信任服务器，只有 overlay 指定的当前对话保留实时状态，继续保护已生成的标题。新增导出 threadListOverlay(activeId,status)，无当前对话时返回 undefined，否则生成 {id,running,awaitingAnswer}，等待状态来自 status.awaiting_answer 且仅在运行时成立。",
        """
    const old=[{id:'x',running:true,awaiting_answer:true,title:'named',title_auto:false}]
    const remote=[{id:'x',running:false,title:'stub',title_auto:true},{id:'y',running:true}]
    const view=o=>mergeThreadList(old,remote,o).map(t=>[t.id,t.title||'',t.running,!!t.awaiting_answer])
    return [view(),view(threadListOverlay('x',{running:true,awaiting_answer:true})),
        view({id:'y',running:false,awaitingAnswer:true}),threadListOverlay(undefined,{running:true})===undefined,
        threadListOverlay('z',{running:false,awaiting_answer:true}),remote[0].title]
    """,
        [
            [["x", "named", False, False], ["y", "", True, False]],
            [["x", "named", True, True], ["y", "", True, False]],
            [["x", "named", False, False], ["y", "", False, False]],
            True,
            {"id": "z", "running": False, "awaitingAnswer": False},
            "stub",
        ],
        ("threadListOverlay",),
    ),
    Repair(
        "675e7258",
        "stream",
        "桌面会话的 SSE 订阅漏掉了调度事件。请让现有 KINDS 和 subscribeEvents 都覆盖 schedule、schedule_fired、schedule_skipped、schedule_report、schedule_cancelled，避免重复订阅。保留普通事件分发、错误数据处理和关闭逻辑。",
        """
    const seen=[]
    const dispose=subscribeEvents('x',{onEvent:e=>seen.push(e.kind)},8)
    const kinds=['schedule','schedule_fired','schedule_skipped','schedule_report','schedule_cancelled','message']
    for(const k of kinds) for(const cb of (listeners[k]||[])){
        cb({type:k,data:'{"kind":"plain"}'})
        cb({type:k,data:'{'})
    }
    dispose()
    return [kinds.map(k=>KINDS.filter(x=>x===k).length),seen,ended,sourceURL.endsWith('?since=8')]
    """,
        [
            [1, 1, 1, 1, 1, 1],
            [
                "schedule",
                "schedule_fired",
                "schedule_skipped",
                "schedule_report",
                "schedule_cancelled",
                "plain",
            ],
            1,
            True,
        ],
        (),
        """
    const listeners={}
    let ended=0,sourceURL=''
    class EventSource{
        constructor(url){sourceURL=url}
        addEventListener(k,f){(listeners[k]??=[]).push(f)}
        close(){ended++}
    }
    """,
    ),
    Repair(
        "55106228",
        "transcript",
        "手机端回答结束但任务还在运行时，规划动态应跟在回答下方。请导出 phonePlanningTail(items: PhoneItem[], running: boolean)。仅在最后一组工作处于 planning、其后有已关闭回答且没有流式回答、问题或错误时返回 true。没有工作组时不显示。",
        """
    const msg=(kind,streaming=false)=>({type:'block',block:{kind,streaming,text:'s'}})
    const work={type:'work',blocks:[]}, a=msg('answer')
    const f=(...items)=>phonePlanningTail(items,true)
    return [f(work,a),f(a),f(work),f(work,msg('answer',true)),f(work,a,msg('question')),
        f(work,a,work),f(work,msg('error'),a),f(work,a,msg('notice')),
        f({type:'work',blocks:[{kind:'tool',pending:true,toolName:'test',text:'x'}]},a),
        f({type:'work',blocks:[{kind:'reasoning',streaming:true,text:'x'}]},a),
        phonePlanningTail([work,a],false)]
    """,
        [True, False, False, False, False, False, False, True, False, False, False],
        ("phonePlanningTail",),
        "const jsonPreview=x=>x||'', flatten=x=>x||''",
    ),
    Repair(
        "d7ceee8f",
        "sidebar-collapse",
        "桌面侧栏里，其他项目有进行中的会话时也应默认展开。让 isProjectExpanded 的选项能接收可选的 runningProjectIds 可迭代集合，用户显式折叠仍优先。导出 runningProjectIds(threads,runningId?) 返回 Set，收集运行中和额外指定会话所属的非空项目。",
        """
    const rows=[{id:'a',running:true,project_id:'s'},{id:'b',running:false,project_id:'x'},
                {id:'c',running:true},{id:'d',running:true,project_id:'s'}]
    const f=(ids,overrides={})=>isProjectExpanded('s',{runningProjectIds:ids,overrides})
    return [[...runningProjectIds(rows)].sort(),[...runningProjectIds(rows,'b')].sort(),
        f(new Set(['s'])),f(['s'],{s:false}),f([]),f(undefined,{s:true}),
        isProjectExpanded('s',{overrides:{},selectedId:'s'})]
    """,
        [["s"], ["s", "x"], True, False, False, True, True],
        ("runningProjectIds",),
    ),
    Repair(
        "ceb3ed93",
        "transcript-schedule",
        "定时检查省略报告时，聊天里残留了提示和回答。让 sealQuietTurns 支持第二个可选参数 ev。当事件是空白 done 且同一非空 turn_id 在任一智能体里已有 notice，按现有安静回合处理，保留后续去重和其他回合原样。普通空 done 不应消失。",
        """
    function probe(kind,text,withNotice=true,id='x'){
      const a=[{kind:'answer',turnId:'x'},{kind:'answer',turnId:'b'}]
      const st={agents:{m:{blocks:a},w:{blocks:withNotice?[{kind:'notice',turnId:'x'}]:[]}},turns:[]}
      sealQuietTurns(st,{kind,text,turn_id:id})
      st.agents.m.blocks.push({kind:'answer',turnId:'x'})
      sealQuietTurns(st)
      return [st.agents.m.blocks.length,st.agents.w.blocks.length,st.quietTurns||[]]
    }
    return [probe('done','  '),probe('done','report'),probe('done','',false),probe('error',''),
        probe('done','',true,'b'),probe('done','',true,'')]
    """,
        [[1, 0, ["x"]], [3, 1, []], [3, 0, []], [3, 1, []], [3, 1, []], [3, 1, []]],
    ),
    Repair(
        "06889cad",
        "utils",
        "日志行已有完整日期，仍缺精简的本地时钟。请新增导出 formatClockTime(iso: string)，使用浏览器默认语言和本地时区，仅以两位小时、分钟显示，非法时间返回空串。已有的消息时间和文件大小格式不要变化。",
        """
    const clock=x=>new Date(x).toLocaleTimeString([],{hour:'2-digit',minute:'2-digit'})
    const a='2026-08-12T10:03:57Z',b='2026-01-23T00:01:00+02:00'
    return [formatClockTime(''),formatClockTime('no date'),formatClockTime(a)===clock(a),
         formatClockTime(b)===clock(b),formatMessageTime('bad'),formatBytes(510)]
    """,
        ["", "", True, True, "", "510 B"],
        ("formatClockTime",),
    ),
    Repair(
        "63ad5930",
        "thread-title",
        "刚打开调度发现生成的对话时，最近列表里有时找不到它。请在现有标题模块导出 upsertThread(threads,thread)。不存在就放到最前，已存在就原位以新行替换。保留已有的正式标题保护逻辑，不直接改变原数组或它的条目。",
        """
    const a={id:'a',title:'Alpha',title_auto:false}, b={id:'b',title:'Beta',title_auto:false}
    const before=[a,b]
    const first=upsertThread(before,{id:'c',title:'New'})
    const second=upsertThread(before,{id:'b',title:'...',title_auto:true,running:true})
    const third=upsertThread(before,{id:'a',title:'Renamed',title_auto:false})
    return [first.map(t=>t.id),second.map(t=>t.title),!!second[1].running,third[0].title,
            before.map(t=>[t.title,!!t.running]),upsertThread([],a).length]
    """,
        [
            ["c", "a", "b"],
            ["Alpha", "Beta"],
            True,
            "Renamed",
            [["Alpha", False], ["Beta", False]],
            1,
        ],
        ("upsertThread",),
    ),
    Repair(
        "f874cc98",
        "sidebar-collapse",
        "侧栏三个大区的展开状态要能分别保存，并与项目文件夹已有的状态分开。导出 defaultSectionExpanded()、readSectionExpanded() 和 writeSectionExpanded(map)。三个键为 pinned、projects、recents，初始都展开。只接受布尔值，忽略其他键，读取失败按默认值，写入失败不要影响页面。用独立的 localStorage 项。",
        """
    const cache=new Map()
    localStorage.getItem=k=>cache.get(k)??null
    localStorage.setItem=(k,v)=>cache.set(k,v)
    const initial=readSectionExpanded()
    writeProjectExpanded({z:false})
    const prior=new Set(cache.keys())
    writeSectionExpanded({pinned:false,projects:true,recents:false})
    const roundtrip=readSectionExpanded()
    const k=[...cache.keys()].find(x=>!prior.has(x))
    cache.set(k,JSON.stringify({projects:false,pinned:0,alien:true}))
    const partial=readSectionExpanded()
    cache.set(k,'{broken')
    const broken=readSectionExpanded()
    const folders=readProjectExpanded()
    localStorage.setItem=localStorage.getItem=()=>{throw Error('off')}
    writeSectionExpanded(initial)
    return [initial,roundtrip,partial,broken,folders,readSectionExpanded()]
    """,
        [
            {"pinned": True, "projects": True, "recents": True},
            {"pinned": False, "projects": True, "recents": False},
            {"pinned": True, "projects": False, "recents": True},
            {"pinned": True, "projects": True, "recents": True},
            {"z": False},
            {"pinned": True, "projects": True, "recents": True},
        ],
        ("defaultSectionExpanded", "readSectionExpanded", "writeSectionExpanded"),
    ),
    Repair(
        "b97fe589",
        "composer-chrome",
        "输入框应该随草稿增高也能缩回。增加导出 resizeComposerArea(el, opts?)，元素允许 null，选项有 composing 和 maxPx。先把 height 设成 auto 再读 scrollHeight，最后把像素高度限制在 maxPx，默认 200。输入法正在组词时不要读写布局。",
        """
    function box(h,opts){
      let calls=0
      const el={style:{height:'80px'},get scrollHeight(){
          if(this.style.height!=='auto')throw Error('uncleared')
          calls++;return h
      }}
      resizeComposerArea(el,opts)
      return [el.style.height,calls>0]
    }
    resizeComposerArea(null)
    return [box(12),box(501),box(88,{maxPx:52}),box(201,{maxPx:404}),box(51,{composing:true})]
    """,
        [
            ["12px", True],
            ["200px", True],
            ["52px", True],
            ["201px", True],
            ["80px", False],
        ],
        ("resizeComposerArea",),
    ),
    Repair(
        "cc0d105f",
        "turn-nav",
        "右侧回合导航的刻度多了会出现第二个滚动条。给导航模块增加导出的 TURN_NAV_TICK_PACK（10）、TURN_NAV_LIST_PREVIEW（140）和 packTurnNavTicks(count)，只有严格超过阈值才压紧刻度。原先显示导航的最少回合数不变。",
        """
    return [TURN_NAV_TICK_PACK,TURN_NAV_LIST_PREVIEW,TURN_NAV_MIN,
         [0,1,9,10,11,50].map(n=>packTurnNavTicks(n))]
    """,
        [10, 140, 2, [False, False, False, False, True, True]],
        ("TURN_NAV_TICK_PACK", "TURN_NAV_LIST_PREVIEW", "packTurnNavTicks"),
    ),
    Repair(
        "e9680dbc",
        "transcript-trace",
        "图谱补充提取的重试诊断被当成普通聊天。让 traceOnlyBlock 将 graph_enrichment_retry 与现有引擎回执一样只保留到 Trace，保留原类型与诊断内容，不要隐藏普通回答。",
        """
    const get=(kind,text)=>{
      const b=traceOnlyBlock({kind,text})
      return b?[b.kind,b.traceKind,b.text,b.quiet]:null
    }
    return [get('graph_enrichment_retry','later'),get('graph_enrichment_retry'),get('history_read_started','start'),
         get('agent_message','body'),get('other','later')]
    """,
        [
            ["trace", "graph_enrichment_retry", "later", True],
            ["trace", "graph_enrichment_retry", "", True],
            ["trace", "history_read_started", "start", True],
            None,
            None,
        ],
        (),
        "function block(ev,kind,text){return {kind,text}}",
    ),
    Repair(
        "d1eec812",
        "nuwa",
        "协作画布有一些实际没记录过的依赖。请改 layoutNuwaCollaboration，去掉虚构的目标节点以及连到它的边，仅显示真实记录的依赖。保留散点分组、缺失依赖和循环信息。可以删除不再使用的 NUWA_GOAL_ID 导出。",
        """
    const make=(id,depends_on=[])=>({id,kind:'fact',created_at:id,depends_on})
    const view=nodes=>{
      const g=layoutNuwaCollaboration(nodes)
      return [g.positions.map(p=>p.node.type).sort(),g.edges.map(e=>[e.from,e.to]).sort(),g.missing,g.cyclic]
    }
    return [view([]), view([make('a')]),view([make('a'),make('b',['a','a']),make('c'),make('d')]),
        view([make('x',['gone'])]),view([make('x',['y']),make('y',['x'])])]
    """,
        [
            [[], [], [], False],
            [["work"], [], [], False],
            [["loose", "work", "work"], [["a", "b"]], [], False],
            [["work"], [], ["gone"], False],
            [["work", "work"], [["x", "y"], ["y", "x"]], [], True],
        ],
        (),
        "",
        ("NUWA_GOAL_ID",),
    ),
    Repair(
        "f112ac62",
        "transcript",
        "手机紧凑模式需要折叠相邻的推理和工具。新增导出 isPhoneOmitted(block) 和 foldPhoneItems(blocks)。省略 spawn 块、spawn_agent 和 close_agent 工具，以及 scheduleToolNotice 明确返回空字符串的工具。略过项不切断连续分组。推理与工具合成 {type:'work',blocks}，其余可见块各自形成 {type:'block',block}，按原顺序。",
        """
    const fold=rows=>foldPhoneItems(rows.map(([kind,toolName],i)=>({kind,toolName,text:'x',id:String(i)})))
        .map(x=>x.type==='block'?x.block.kind:x.blocks.map(y=>y.kind))
    return [fold([]),fold([['answer'],['reasoning'],['spawn'],['tool','read'],['answer'],['tool','edit']]),
        fold([['tool','spawn_agent'],['tool','close_agent'],['tool','quiet']]),
        fold([['user'],['question'],['tool','read'],['notice'],['reasoning'],['error']]),
        isPhoneOmitted({kind:'spawn'}),isPhoneOmitted({kind:'tool',toolName:'read'})]
    """,
        [
            [],
            ["answer", ["reasoning", "tool"], "answer", ["tool"]],
            [],
            ["user", "question", ["tool"], "notice", ["reasoning"], "error"],
            True,
            False,
        ],
        ("isPhoneOmitted", "foldPhoneItems"),
        "const scheduleToolNotice=name=>name==='quiet'?'':undefined",
    ),
    Repair(
        "9fbf1325",
        "thread-title",
        "侧栏无法区分会话在后台工作和正在等待人回答。让 setThreadRunning 增加第四个可选布尔参数 awaitingAnswer，只有运行中才允许 awaiting_answer 为真，停止时清除。状态未变时复用数组。导出 askingThreadIds(threads, activeId?, awaitingAnswer?)，合并列表标记与当前活跃对话的等待标记，返回去重 Set。",
        """
    const old=[{id:'a',running:true},{id:'b',running:true,awaiting_answer:true}]
    const rows=setThreadRunning(old,'a',true,true)
    const ended=setThreadRunning(rows,'a',false,true)
    return [[...askingThreadIds(rows)].sort(),[...askingThreadIds(old,'c',true)].sort(),
        [...askingThreadIds(ended,'c',false)],!!ended[0].awaiting_answer,!!old[0].awaiting_answer,
        setThreadRunning(rows,'a',true,true)===rows,setThreadRunning(old,'bad',true)===old]
    """,
        [["a", "b"], ["b", "c"], ["b"], False, False, True, True],
        ("askingThreadIds",),
    ),
)
