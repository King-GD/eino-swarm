type BilingualText = { zh: string; en: string }

export interface FofaToolDisplay {
  title: BilingualText
  parameter?: string
  detail?: BilingualText
  hidden?: boolean
}

// Index by the public Gateway alias. Templates interpolate only the named public parameter.
const tools: Record<string, FofaToolDisplay> = {
  behavior: { title: { zh: "查看使用概况", en: "View usage overview" } },
  behavior_001: { title: { zh: "查看账号搜索请求", en: "View account search requests" } },
  behavior_002: { title: { zh: "统计账号搜索请求分布", en: "Summarize account search request distribution" } },
  behavior_003: { title: { zh: "核对账号注册资料", en: "Check account registration details" } },
  behavior_004: { title: { zh: "查看当前账号信息", en: "View current account details" } },
  behavior_005: { title: { zh: "查看登录记录", en: "View sign-in history" } },
  behavior_006: { title: { zh: "核对订单", en: "Review orders" } },
  behavior_007: { title: { zh: "查看账号操作记录", en: "View account activity log" } },
  behavior_008: {
    title: { zh: "查看资产关注趋势", en: "View asset attention trends" },
    parameter: "query",
    detail: { zh: "查询 {query} 的关注热度", en: "Query the attention trend for {query}" },
  },
  behavior_009: { title: { zh: "查看资产被搜索记录", en: "View asset search history" } },
  behavior_010: { title: { zh: "查看产品搜索热度趋势", en: "View product search popularity trends" } },
  behavior_011: { title: { zh: "核对账户收支流水", en: "Review account transactions" } },

  data_001: {
    title: { zh: "梳理分支机构", en: "Review company branches" },
    parameter: "keyword",
    detail: { zh: "查询 {keyword} 的分支机构", en: "Query branches of {keyword}" },
  },
  data_002: {
    title: { zh: "核对工商信息", en: "Check business registration details" },
    parameter: "keyword",
    detail: { zh: "查询 {keyword} 的工商信息", en: "Query business registration information for {keyword}" },
  },
  data_003: {
    title: { zh: "梳理股权投资关系", en: "Review equity and investment relationships" },
    parameter: "keyword",
    detail: { zh: "查询 {keyword} 的组织关系", en: "Query organizational relationships for {keyword}" },
  },
  data_004: {
    title: { zh: "查找候选企业", en: "Find matching companies" },
    parameter: "word",
    detail: { zh: "搜索 {word}", en: "Search for {word}" },
  },
  data_005: {
    title: { zh: "核对备案信息", en: "Check ICP filing information" },
    parameter: "value",
    detail: { zh: "查询 {value} 的 ICP 备案", en: "Query ICP filing information for {value}" },
  },
  data_006: { title: { zh: "读取网页内容", en: "Read web page content" } },
  data_007: { title: { zh: "检索公开网页", en: "Search public web pages" } },
  data_008: { title: { zh: "核对域名注册信息", en: "Check domain registration information" } },
  data_009: { title: { zh: "查看历史注册记录", en: "View historical domain registration records" } },

  meta: { title: { zh: "查询基础信息", en: "Look up basic information" } },
  meta_001: { title: { zh: "查看历史解析记录", en: "View historical DNS records" } },
  meta_002: {
    title: { zh: "梳理域名资产", en: "Review domain assets" },
    parameter: "domain",
    detail: { zh: "查询 {domain} 的域名资产", en: "Query domain assets for {domain}" },
  },
  meta_003: {
    title: { zh: "查看主机资产详情", en: "View host asset details" },
    parameter: "host",
    detail: { zh: "查询主机 {host} 的相关数据", en: "Query data for host {host}" },
  },
  meta_004: {
    title: { zh: "统计关联域名", en: "Count associated domains" },
    parameter: "ips",
    detail: { zh: "查询 {ips} 关联的域名数量", en: "Query the number of domains associated with {ips}" },
  },
  meta_005: { title: { zh: "核对资产明细", en: "Check asset details" } },
  meta_006: {
    title: { zh: "检索相关资产", en: "Find matching assets" },
    parameter: "query",
    detail: { zh: "查询 {query} 的资产数据", en: "Query asset data for {query}" },
  },
  meta_007: {
    title: { zh: "统计资产分布", en: "Summarize asset distribution" },
    parameter: "query",
    detail: { zh: "查询 {query} 的数据", en: "Query data for {query}" },
  },
  meta_008: {
    title: { zh: "汇总去重资产", en: "Summarize deduplicated assets" },
    parameter: "query",
    detail: { zh: "查询 {query} 的去重数据", en: "Query deduplicated data matching {query}" },
  },
  meta_009: {
    title: { zh: "统计资产多维分布", en: "Summarize asset distribution across dimensions" },
    parameter: "query",
    detail: { zh: "查询 {query} 的数据", en: "Query data for {query}" },
  },
  meta_010: {
    title: { zh: "查看蜜罐交互记录", en: "View honeypot interaction records" },
    parameter: "keyword",
    detail: { zh: "查看 {keyword} 的蜜罐信息", en: "View honeypot information for {keyword}" },
  },
  meta_011: { title: { zh: "核对IP归属地", en: "Check IP geolocation" } },
  meta_012: {
    title: { zh: "按类别梳理资产", en: "Review assets by category" },
    parameter: "category",
    detail: { zh: "查询 {category} 分类的资产数据", en: "Query asset data in the {category} category" },
  },
  meta_013: {
    title: { zh: "按地区梳理资产", en: "Review assets by region" },
    parameter: "location_value",
    detail: { zh: "检索符合 {location_value} 的资产", en: "Search for assets matching {location_value}" },
  },

  tag: { title: { zh: "查看标签信息", en: "View tag information" } },
  tag_001: { title: { zh: "查看账号情报标注", en: "View account intelligence annotations" } },
  tag_002: { title: { zh: "汇总目标关注情况", en: "Summarize attention to the target" } },
  tag_003: { title: { zh: "核查资产企业归属", en: "Check corporate ownership of assets" } },
  tag_004: { title: { zh: "核对企业资料与域名", en: "Check company details and domains" } },
  tag_005: {
    title: { zh: "核查文件暴露情况", en: "Check file exposure" },
    parameter: "name_keyword",
    detail: { zh: "查询与 {name_keyword} 匹配的开放目录与暴露文件", en: "Search for open directories and exposed files matching {name_keyword}" },
  },
  tag_006: {
    title: { zh: "计算图标指纹", en: "Compute icon fingerprints" },
    parameter: "value",
    detail: { zh: "查询图标哈希值 {value}", en: "Query the icon hash value {value}" },
  },
  tag_007: { title: { zh: "查询图标数据", en: "Look up icon data" } },
  tag_008: { title: { zh: "查看IP人工标注", en: "View manually assigned IP tags" } },
  tag_009: { title: { zh: "核对公共标签命中", en: "Check public tag matches" } },
  tag_010: { title: { zh: "查看产品规则", en: "View product identification rules" } },
  tag_011: {
    title: { zh: "核对产品名称", en: "Check product names" },
    parameter: "q",
    detail: { zh: "查询产品 {q}", en: "Query the product {q}" },
  },
  tag_012: { title: { zh: "核对漏洞详情", en: "Review vulnerability details" } },
  tag_013: { title: { zh: "查询漏洞情报", en: "Look up vulnerability intelligence" } },
  tag_014: { title: { zh: "核对资产指纹", en: "Check asset fingerprints" } },
  tag_015: { title: { zh: "查看产品上榜履历", en: "View product trending history" } },
  tag_016: { title: { zh: "核查资产敏感词命中", en: "Check assets for sensitive keyword matches" } },
}

export function getFofaToolDisplay(toolName: string): FofaToolDisplay | undefined {
  return Object.hasOwn(tools, toolName) ? tools[toolName] : undefined
}
