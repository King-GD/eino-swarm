package memory

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Each row groups search terms only. Sharing a row says nothing about
// whether two observations happened at the same time or had the same outcome.
var relationAliases = [][]string{
	{"audit", "audits", "audited", "审计", "审查", "核查"},
	{"correct", "corrects", "corrected", "纠正", "勘误", "修正", "更正"},
	{"supersede", "supersedes", "superseded", "取代", "替代", "替换"},
	{"document", "documents", "documented", "记载", "记录", "文档"},
	{"generate", "generates", "generated", "生成", "产生"},
	{"reference", "references", "referenced", "引用", "参考"},
	{"builds on", "built on", "基于", "建立在"},
	{"require", "requires", "required", "需要", "依赖"},
	{"support", "supports", "支持", "赞成"},
	{"issue", "issued", "issues", "发布", "发表", "发出", "签发"},
	{"attach", "attached", "attaches", "附带", "附件", "附上"},
	{"rank", "ranks", "ranked", "排名", "排序", "排行"},
	{"computed from", "calculated from", "计算", "算出", "数据源"},
	{"aggregate", "aggregates", "aggregated", "聚合", "汇总", "合并"},
	{"summarize", "summarizes", "summarized", "概括", "摘要", "总结"},
	{"serve", "serves", "served", "提供", "服务", "对外"},
	{"pin", "pins", "pinned", "锁定", "固定"},
	{"configure", "configures", "configured", "配置", "设置"},
	{"copies models to", "copied models to", "复制模型", "模型复制", "拷贝模型", "模型拷贝"},
	{"wifi transfers to", "无线传输", "无线传送"},
	{"bind", "binds", "bound to", "绑定", "挂载"},
	{"fork", "forked from", "分叉", "派生"},
	{"derived from", "衍生", "派生", "源自"},
	{"registered as", "注册", "登记"},
	{"founded", "创立", "创办", "成立"},
	{"announce", "announced", "announces", "宣布", "公布"},
	{"present", "presents", "presented", "介绍", "展示"},
	{"authored", "authors", "author", "撰写", "作者", "写的"},
	{"ran on", "runs on", "运行", "跑在"},
	{"works at", "任职", "就职", "供职"},
	{"auto reviews prs of", "auto reviews prs in", "自动审查", "自动评审", "自动审阅"},
	{"reviewed once then stopped", "停止", "停了"},
	{"deployed on", "部署"},
	{"publish", "published", "publishes", "发布", "发表"},
	{"analyze", "analyzes", "analyzed", "分析"},
	{"cite", "cites", "cited", "引用"},
	{"measure", "measured", "measures", "测量", "实测"},
}

func recallRelations(query string, facts []RecallRecord, budget int) string {
	// Surround English words with spaces so "pin" cannot match "spinning".
	words := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return unicode.Is(unicode.Han, r) || !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	english := " " + strings.Join(words, " ") + " "
	contains := func(term string) bool {
		if term[0] >= utf8.RuneSelf {
			return strings.Contains(query, term)
		}
		return strings.Contains(english, " "+term+" ")
	}
	matches := make(map[string]bool)
	for _, group := range relationAliases {
		if slices.ContainsFunc(group, contains) {
			for _, alias := range group {
				matches[alias] = true
			}
		}
	}
	if len(matches) == 0 {
		return ""
	}
	return recallBody(facts, budget, func(r RecallRecord) int {
		if r.Relation != "" && matches[relationSeparator.Replace(strings.ToLower(r.Relation))] {
			return 1
		}
		return 0
	})
}

var relationSeparator = strings.NewReplacer("-", " ", "_", " ")
