# -*- coding: utf-8 -*-
"""猫平方产品介绍 PPT 生成脚本（面向管理者与投资人）"""
from pptx import Presentation
from pptx.util import Inches, Pt, Emu
from pptx.dml.color import RGBColor
from pptx.enum.text import PP_ALIGN, MSO_ANCHOR
from pptx.enum.shapes import MSO_SHAPE
from pptx.oxml.ns import qn

# ---------- 主题 ----------
C_PRIMARY = RGBColor(0x1F, 0x3B, 0x63)   # 深蓝
C_ACCENT  = RGBColor(0x2A, 0x9D, 0x8F)   # 青绿
C_ORANGE  = RGBColor(0xE6, 0xA2, 0x3C)   # 橙
C_RED     = RGBColor(0xC6, 0x28, 0x28)
C_TEXT    = RGBColor(0x1F, 0x23, 0x29)
C_SUB     = RGBColor(0x64, 0x6A, 0x73)
C_BG      = RGBColor(0xF5, 0xF6, 0xF7)
C_WHITE   = RGBColor(0xFF, 0xFF, 0xFF)
C_LINE    = RGBColor(0xD8, 0xDC, 0xE0)
C_LIGHT   = RGBColor(0xEA, 0xF2, 0xF1)

FONT = "微软雅黑"

prs = Presentation()
prs.slide_width = Inches(13.333)
prs.slide_height = Inches(7.5)
BLANK = prs.slide_layouts[6]

SW, SH = 13.333, 7.5

def add_slide():
    return prs.slides.add_slide(BLANK)

def set_font(run, size=14, color=C_TEXT, bold=False):
    run.font.name = FONT
    run.font.size = Pt(size)
    run.font.color.rgb = color
    run.font.bold = bold
    rPr = run._r.get_or_add_rPr()
    ea = rPr.find(qn('a:ea'))
    if ea is None:
        ea = rPr.makeelement(qn('a:ea'), {})
        rPr.append(ea)
    ea.set('typeface', FONT)

def add_rect(slide, x, y, w, h, fill, line=None, shadow=False, round_=False):
    shape_type = MSO_SHAPE.ROUNDED_RECTANGLE if round_ else MSO_SHAPE.RECTANGLE
    sp = slide.shapes.add_shape(shape_type, Inches(x), Inches(y), Inches(w), Inches(h))
    if round_:
        try:
            sp.adjustments[0] = 0.06
        except Exception:
            pass
    sp.fill.solid()
    sp.fill.fore_color.rgb = fill
    if line:
        sp.line.color.rgb = line
        sp.line.width = Pt(0.75)
    else:
        sp.line.fill.background()
    sp.shadow.inherit = shadow
    return sp

def add_text(slide, x, y, w, h, lines, align=PP_ALIGN.LEFT, anchor=MSO_ANCHOR.TOP, line_spacing=1.0):
    """lines: list of (text, size, color, bold) or list of list-of-runs"""
    tb = slide.shapes.add_textbox(Inches(x), Inches(y), Inches(w), Inches(h))
    tf = tb.text_frame
    tf.word_wrap = True
    tf.vertical_anchor = anchor
    for i, item in enumerate(lines):
        p = tf.paragraphs[0] if i == 0 else tf.add_paragraph()
        p.alignment = align
        p.line_spacing = line_spacing
        p.space_after = Pt(2)
        runs = item if isinstance(item, list) else [item]
        for (t, size, color, bold) in runs:
            r = p.add_run()
            r.text = t
            set_font(r, size, color, bold)
    return tb

def header(slide, title, subtitle=None, num=None):
    add_rect(slide, 0, 0, SW, 1.0, C_PRIMARY)
    add_rect(slide, 0, 1.0, SW, 0.06, C_ACCENT)
    add_text(slide, 0.55, 0.12, 10.5, 0.8, [(title, 26, C_WHITE, True)], anchor=MSO_ANCHOR.MIDDLE)
    if subtitle:
        add_text(slide, 0.57, 0.62, 10.5, 0.4, [(subtitle, 11.5, RGBColor(0xBF,0xD2,0xE6), False)])
    if num:
        add_text(slide, 12.2, 0.18, 0.9, 0.6, [(num, 22, RGBColor(0x5A,0x7A,0xA0), True)], align=PP_ALIGN.RIGHT)

def footer(slide, note=None):
    add_text(slide, 0.55, 7.08, 12.3, 0.35,
             [(note or "猫平方 · 商业一体化综合服务平台 | 管理者与投资人介绍", 9, C_SUB, False)])

def card(slide, x, y, w, h, title, body_lines, accent=C_ACCENT, title_size=14, body_size=11.5, fill=C_WHITE):
    add_rect(slide, x, y, w, h, fill, line=C_LINE, round_=True)
    add_rect(slide, x, y, 0.09, h, accent, round_=False)
    lines = [(title, title_size, C_PRIMARY, True)] + body_lines
    add_text(slide, x+0.25, y+0.14, w-0.4, h-0.28, lines, line_spacing=1.05)

def kpi(slide, x, y, w, h, value, label, accent=C_PRIMARY):
    add_rect(slide, x, y, w, h, C_LIGHT, round_=True)
    add_text(slide, x, y+0.08, w, 0.55, [(value, 24, accent, True)], align=PP_ALIGN.CENTER)
    add_text(slide, x, y+0.62, w, 0.5, [(label, 11, C_SUB, False)], align=PP_ALIGN.CENTER)

def bullets(slide, x, y, w, h, items, size=12.5, gap=6, color=C_TEXT):
    lines = []
    for it in items:
        if isinstance(it, tuple):
            head, rest = it
            lines.append([("▪ ", size, C_ACCENT, True), (head, size, C_PRIMARY, True), (rest, size, color, False)])
        else:
            lines.append([("▪ ", size, C_ACCENT, True), (it, size, color, False)])
    add_text(slide, x, y, w, h, lines, line_spacing=1.12)

# ============================================================
# S1 封面
# ============================================================
s = add_slide()
add_rect(s, 0, 0, SW, SH, C_PRIMARY)
add_rect(s, 0, 6.9, SW, 0.6, RGBColor(0x18,0x2F,0x4E))
add_rect(s, 0.9, 2.0, 1.4, 0.12, C_ACCENT)
add_text(s, 0.9, 2.25, 11.5, 1.6, [
    ("猫平方 · 商业一体化综合服务平台", 44, C_WHITE, True),
    ("让合作从「聊过」变成「办成」", 24, RGBColor(0x9F,0xC5,0xBF), False),
])
add_text(s, 0.9, 4.6, 11.0, 1.6, [
    ("产品定位 · 用户 · 组织 · 功能 · 技术架构", 16, RGBColor(0xC9,0xD6,0xE4), False),
    ("面向管理者与投资人 | 依据《猫平方详细设计方案》v1.5 / v1.4 编制", 13, RGBColor(0x8A,0x9C,0xB2), False),
])
add_text(s, 0.9, 6.95, 11, 0.4, [("2026 年 10 月", 11, RGBColor(0x8A,0x9C,0xB2), False)])

# ============================================================
# S2 目录
# ============================================================
s = add_slide()
header(s, "目录", "从价值主张到落地保障")
items = [
    ("01", "项目概览", "一句话说清猫平方"),
    ("02", "产品定位", "解决什么问题，凭什么赢"),
    ("03", "用户与市场", "服务谁，规模如何"),
    ("04", "组织与治理", "角色体系与平台治理"),
    ("05", "功能全景", "四 Tab 架构与核心场景"),
    ("06", "商业模式", "会员、订阅与渠道收入"),
    ("07", "技术架构", "工程方法论与可演进性"),
    ("08", "落地路线", "实施节奏、风险与投资亮点"),
]
for i, (no, t, d) in enumerate(items):
    col, row = i % 2, i // 2
    x, y = 0.7 + col * 6.2, 1.5 + row * 1.35
    add_rect(s, x, y, 5.9, 1.1, C_BG, round_=True)
    add_text(s, x+0.25, y+0.18, 1.0, 0.7, [(no, 24, C_ACCENT, True)])
    add_text(s, x+1.25, y+0.12, 4.5, 0.9, [
        (t, 16, C_PRIMARY, True),
        (d, 11, C_SUB, False),
    ])

# ============================================================
# S3 项目概览
# ============================================================
s = add_slide()
header(s, "项目概览：一句话说清猫平方", None, "01")
add_rect(s, 0.55, 1.35, 12.2, 1.05, C_LIGHT, round_=True)
add_text(s, 0.85, 1.5, 11.8, 0.8, [
    [("猫平方是面向 ", 15, C_TEXT, False), ("跨行业、跨组织合作场景", 15, C_ACCENT, True),
     (" 的一体化综合服务平台：以 ", 15, C_TEXT, False), ("「找对人 + 联系上 + 办成事」", 15, C_PRIMARY, True),
     (" 为核心闭环，", 15, C_TEXT, False)],
    [("把「认识人 → 谈合作 → 组团队 → 履约交付」全链路沉淀在一个微信小程序内。", 15, C_TEXT, False)],
])
kpis = [
    ("两端 + 1", "小程序 + 运营后台 + 运营商身份"),
    ("17 个", "业务/共享模块，模块化单体"),
    ("万级", "首年注册用户目标"),
    ("千级", "日活目标 / 峰值并发百级"),
    ("73 页", "小程序页面，四 Tab 导航"),
    ("≥99.5%", "可用性目标 / 首屏 ≤3 秒"),
]
for i, (v, l) in enumerate(kpis):
    kpi(s, 0.55 + i*2.05, 2.75, 1.9, 1.15, v, l)
card(s, 0.55, 4.25, 6.0, 2.55, "一期交付范围", [
    ("微信小程序（用户端）：73 页，覆盖发现、猫立方、消息、我的四大板块", 12, C_TEXT, False),
    ("猫平方总管理后台（Web 运营端）：审核、治理、财务、渠道全功能", 12, C_TEXT, False),
    ("运营商移动端身份：推广、分佣、提现，不设独立后台，轻量启动", 12, C_TEXT, False),
    ("AI 能力为可选装载：可降级增强，不影响核心链路", 12, C_TEXT, False),
], accent=C_ACCENT)
card(s, 6.75, 4.25, 6.0, 2.55, "设计依据与版本基线", [
    ("《产品需求说明书 v2.5》—— 一期唯一需求依据", 12, C_TEXT, False),
    ("《技术方案设计 v2.5》—— 架构基线", 12, C_TEXT, False),
    ("详细设计方案 v1.4 → v1.5：导航由 5 Tab 收敛为 4 Tab，", 12, C_TEXT, False),
    ("　发现内含「广场/圈子」双频道；功能字段与业务规则不变", 12, C_TEXT, False),
    ("《6方合作服务平台需求概要》—— 战略方向预留（多站点等）", 12, C_TEXT, False),
], accent=C_ORANGE)
footer(s)

# ============================================================
# S4 产品定位
# ============================================================
s = add_slide()
header(s, "产品定位：解决什么问题，凭什么赢", None, "02")
card(s, 0.55, 1.4, 3.9, 2.6, "行业痛点", [
    ("▪ 合作靠人脉：找不到对的人，找不到可信赖的组织", 12, C_TEXT, False),
    ("▪ 联系难触达：名片换来换去，联系方式不互通", 12, C_TEXT, False),
    ("▪ 合作难落地：聊完就散，没有共同工作台跟进交付", 12, C_TEXT, False),
], accent=C_RED, title_size=15)
card(s, 4.7, 1.4, 3.9, 2.6, "猫平方的答案", [
    ("▪ 供需画像 + 智能匹配：先给 3 条粗匹配，完善画像解锁更多", 12, C_TEXT, False),
    ("▪ 会员可见联系方式：让「联系上」成为付费价值", 12, C_TEXT, False),
    ("▪ 圈子聚人、猫立方办事：合作有沉淀、有跟进、有交付", 12, C_TEXT, False),
], accent=C_ACCENT, title_size=15)
card(s, 8.85, 1.4, 3.95, 2.6, "差异化定位", [
    ("▪ 不是社交平台：圈内不聊天、不点赞、不转发，防泛娱乐化", 12, C_TEXT, False),
    ("▪ 不是信息黄页：匹配可解释、画像三层递进、认证背书", 12, C_TEXT, False),
    ("▪ 是「合作操作系统」：识别 → 联系 → 组队 → 履约一体闭环", 12, C_TEXT, False),
], accent=C_ORANGE, title_size=15)
add_rect(s, 0.55, 4.3, 12.25, 2.5, C_BG, round_=True)
add_text(s, 0.85, 4.45, 11.8, 0.5, [("三层场景，构成增长与变现飞轮", 15, C_PRIMARY, True)])
fly = [
    ("广场", "公开流量场", "六类内容卡片流\n匹配排序 · 搜索", C_PRIMARY),
    ("圈子", "主题聚合场", "围绕一个题聚人\n拉新漏斗顶部 · 免费", C_ACCENT),
    ("猫立方", "深度协作场", "小团队工作台\n订阅付费 · 履约沉淀", C_ORANGE),
]
for i, (t, sub, body, c) in enumerate(fly):
    x = 1.1 + i * 4.1
    add_rect(s, x, 5.05, 3.3, 1.55, C_WHITE, line=c, round_=True)
    add_text(s, x+0.2, 5.15, 2.9, 1.35, [
        (t + "｜" + sub, 14, c, True),
        (body, 11.5, C_SUB, False),
    ])
    if i < 2:
        add_text(s, x+3.35, 5.55, 0.7, 0.6, [("→", 22, C_ACCENT, True)], align=PP_ALIGN.CENTER)
footer(s)

# ============================================================
# S5 用户与市场
# ============================================================
s = add_slide()
header(s, "用户与市场：服务谁", None, "03")
card(s, 0.55, 1.4, 6.0, 2.7, "六类主体，覆盖合作两端", [
    ("个人侧", 12.5, C_ACCENT, True),
    ("▪ 伙伴（个人）—— 找机会、找合作、找组织", 12, C_TEXT, False),
    ("▪ 企业/机构 —— 找客户、找渠道、找交付伙伴", 12, C_TEXT, False),
    ("平台侧", 12.5, C_ACCENT, True),
    ("▪ 项目 / 产品 / 会议 / 活动四类内容发布方", 12, C_TEXT, False),
    ("▪ 运营商 —— 区域渠道，移动端身份推广分佣", 12, C_TEXT, False),
], accent=C_PRIMARY, title_size=15)
card(s, 6.75, 1.4, 6.05, 2.7, "用户成长路径（渐进式，低门槛获客）", [
    ("游客：可浏览、搜索、看详情 —— 内容即获客", 12, C_TEXT, False),
    ("注册：微信一键授权，选身份类型即建名片", 12, C_TEXT, False),
    ("完善画像：先给后要，逐层解锁更多匹配", 12, C_TEXT, False),
    ("实名/认证：发布、建圈、建猫立方的门槛", 12, C_TEXT, False),
    ("会员：联系方式可见 + 核心优势可见 + 单聊", 12, C_TEXT, False),
], accent=C_ACCENT, title_size=15)
add_rect(s, 0.55, 4.35, 12.25, 2.45, C_BG, round_=True)
add_text(s, 0.85, 4.5, 11.5, 0.45, [("关键数字约束（PRD 10.4 / 11.5）—— 一期稳态容量，预留 5~10 倍压测余量", 14, C_PRIMARY, True)])
rows = [
    ("注册用户", "万级 / 首年"), ("日活", "千级"), ("峰值并发", "百级"),
    ("内容量", "万级"), ("圈子", "千级"), ("猫立方", "百级"),
    ("首屏", "≤ 3 秒"), ("常规查询", "≤ 1 秒"), ("可用性", "≥ 99.5%"),
]
for i, (k, v) in enumerate(rows):
    x = 0.85 + i * 1.36
    add_rect(s, x, 5.1, 1.22, 1.35, C_WHITE, line=C_LINE, round_=True)
    add_text(s, x, 5.2, 1.22, 0.6, [(v, 12.5, C_ACCENT, True)], align=PP_ALIGN.CENTER)
    add_text(s, x, 5.85, 1.22, 0.5, [(k, 10.5, C_SUB, False)], align=PP_ALIGN.CENTER)
footer(s)

# ============================================================
# S6 组织与治理
# ============================================================
s = add_slide()
header(s, "组织与治理：角色体系与平台可控性", None, "04")
card(s, 0.55, 1.4, 6.0, 2.8, "后台 RBAC 固定五角色（操作级权限点）", [
    ("▪ 超级管理员：全部权限、账号与配置中心", 12, C_TEXT, False),
    ("▪ 运营：主体与内容管理、字典、公告", 12, C_TEXT, False),
    ("▪ 审核员：审核队列、举报复核、认证审核", 12, C_TEXT, False),
    ("▪ 财务：订单、退款、对账、结算复核", 12, C_TEXT, False),
    ("▪ 渠道经理：运营商开户、佣金规则、保底跟踪", 12, C_TEXT, False),
    ("敏感操作二次确认 + 全量审计；复核与执行强制分人", 11.5, C_RED, False),
], accent=C_PRIMARY, title_size=15)
card(s, 6.75, 1.4, 6.05, 2.8, "资源内业务角色（平台不越位）", [
    ("▪ 组织管理员：审核成员身份核验（verify）", 12, C_TEXT, False),
    ("▪ 猫王 / 猫蜜：猫立方创建者与协作管理人（cube）", 12, C_TEXT, False),
    ("▪ 圈主：圈子审核与圈务管理（circle）", 12, C_TEXT, False),
    ("▪ 运营商：区域推广与业绩管理（channel）", 12, C_TEXT, False),
    ("平台做基础设施与治理，业务判断交还给角色 owner", 11.5, C_SUB, False),
], accent=C_ACCENT, title_size=15)
card(s, 0.55, 4.45, 6.0, 2.35, "内容安全与风控", [
    ("▪ 默认免审 + 机器过滤 + 举报兜底，高风险类目人工抽检", 12, C_TEXT, False),
    ("▪ 违规记分：3 次限发 7 天，严重者封号", 12, C_TEXT, False),
    ("▪ 敏感词库后台可维护（含竞品/引流词）", 12, C_TEXT, False),
], accent=C_RED, title_size=15)
card(s, 6.75, 4.45, 6.05, 2.35, "审计与可追溯", [
    ("▪ 四要素审计：谁/在哪/何时/做了什么 + 结果", 12, C_TEXT, False),
    ("▪ 追加写 + 哈希链防篡改，留存 ≥180 天（资金类 ≥3 年）", 12, C_TEXT, False),
    ("▪ 运营代操作统一入口，二次确认 + 前后值快照", 12, C_TEXT, False),
], accent=C_ORANGE, title_size=15)
footer(s)

# ============================================================
# S7 功能全景
# ============================================================
s = add_slide()
header(s, "功能全景：四 Tab 信息架构（v1.5）", "发现内含「广场 / 圈子」双频道", "05")
tabs = [
    ("发现", "外层导航壳 · 双频道", [
        "广场：六类卡片流（人/企业/项目/产品/会议/活动）",
        "匹配排序：需求供给40%+行业25%+区域20%+身份15%",
        "搜索：六类内容按名称检索",
        "完善资料提示条：先给后要驱动画像",
        "圈子频道：发现/加入/创建/挂载/圈内发布",
    ], C_PRIMARY),
    ("猫立方", "小群体协作工作台", [
        "邀请制加入，猫王+猫蜜必配",
        "四大模块：合作研究 / 项目承接 / 内部安排 / 关于我们",
        "任务四态：待办→进行中→待确认→已完成",
        "重点客户报备 + 项目进度跟踪",
        "订阅三档，支持分摊成团",
    ], C_ACCENT),
    ("消息", "统一收件箱", [
        "系统通知置顶 + 单聊 + 猫立方群聊",
        "未读数 = 会话最大序号 − 已读游标",
        "3 秒轮询增量同步，二期 WebSocket 加速",
        "微信订阅消息触达 + 站内信兜底",
    ], C_ORANGE),
    ("我的", "个人中心", [
        "名片（一账号一张）+ 画像完成度",
        "发布 / 收藏 / 关注粉丝 / 活动管理",
        "会员（VIP/SVIP/企业版）与子账号",
        "猫²认证五类 + 身份核验",
        "运营商身份入口：推广 / 佣金 / 提现",
    ], C_RED),
]
for i, (t, sub, lines, c) in enumerate(tabs):
    x = 0.5 + i * 3.24
    add_rect(s, x, 1.45, 3.04, 0.85, c, round_=True)
    add_text(s, x, 1.52, 3.04, 0.4, [(t, 17, C_WHITE, True)], align=PP_ALIGN.CENTER)
    add_text(s, x, 1.92, 3.04, 0.35, [(sub, 10, RGBColor(0xE8,0xEF,0xF5), False)], align=PP_ALIGN.CENTER)
    add_rect(s, x, 2.38, 3.04, 4.35, C_WHITE, line=C_LINE, round_=True)
    body = [[("▪ ", 11, c, True), (l, 11, C_TEXT, False)] for l in lines]
    add_text(s, x+0.15, 2.55, 2.78, 4.05, body, line_spacing=1.15)
footer(s)

# ============================================================
# S8 核心场景：匹配与信任
# ============================================================
s = add_slide()
header(s, "核心场景一：找对人 + 联系上（广场与信任体系）", None, "05")
card(s, 0.55, 1.4, 6.0, 2.7, "智能匹配：先给后要，可解释", [
    ("▪ 注册即给 3 条粗匹配，无冷启动空白期", 12, C_TEXT, False),
    ("▪ 画像更新触发候选重算，Top-K 预计算保证首屏 ≤3 秒", 12, C_TEXT, False),
    ("▪ 评分：需求供给互补 40% + 行业 25% + 区域 20% + 身份互补 15%", 12, C_TEXT, False),
    ("▪ 同分按会员等级排序，不设推荐位插队", 12, C_TEXT, False),
    ("▪ 推荐理由规则模板生成，用户看得懂为什么推荐", 12, C_TEXT, False),
], accent=C_PRIMARY, title_size=15)
card(s, 6.75, 1.4, 6.05, 2.7, "信任体系：猫²认证五类 + 身份核验", [
    ("▪ 实名认证：第三方接口实时核验，零证件照上传", 12, C_TEXT, False),
    ("▪ 个人 / 企业 / 机构认证：平台审 1-3 工作日", 12, C_TEXT, False),
    ("▪ 个人企业身份认证：所认证企业自行审核", 12, C_TEXT, False),
    ("▪ 身份核验：组织管理员审，未核验置灰、核验红框", 12, C_TEXT, False),
    ("▪ 认证 Badge 体系可扩展（预留官方合作认证）", 12, C_TEXT, False),
], accent=C_ACCENT, title_size=15)
add_rect(s, 0.55, 4.35, 12.25, 2.45, C_BG, round_=True)
add_text(s, 0.85, 4.5, 11.5, 0.45, [("会员把「联系上」变成收入：联系方式 / 核心优势 / 发起单聊均为会员权益", 14, C_PRIMARY, True)])
bullets(s, 0.9, 5.1, 11.6, 1.6, [
    ("转化钩子自然：", "浏览免费，越接近成交越需要会员 —— 价值前置感知、付费节点精准"),
    ("企业版增强：", "仅已认证企业可开通，主账号 + 3 子账号共享权益，优先展示权重"),
    ("防滥用：", "联系方式 AES 加密 + 盲索引，查看全量审计 + 限频告警，开放 API 白名单不含联系方式"),
])
footer(s)

# ============================================================
# S9 核心场景：圈子与猫立方
# ============================================================
s = add_slide()
header(s, "核心场景二：办成事（圈子 → 猫立方）", None, "05")
card(s, 0.55, 1.4, 6.0, 2.8, "圈子：拉新漏斗顶部（免费）", [
    ("▪ 围绕一个题聚人：公开可发现、可申请、免费", 12, C_TEXT, False),
    ("▪ 常设 / 临时（7~180 天）两种时效，到期只读可转常设", 12, C_TEXT, False),
    ("▪ 加入四路：搜索申请 / 邀请链接 / 组织直加 / 活动自动入圈", 12, C_TEXT, False),
    ("▪ 防烂机制：每人每日跨圈 3 条，公告每圈每日 3 条", 12, C_TEXT, False),
    ("▪ 挂载项目产品引用不复制，数据不孤岛", 12, C_TEXT, False),
], accent=C_ACCENT, title_size=15)
card(s, 6.75, 1.4, 6.05, 2.8, "「到猫立方里办」：圈子的转化出口", [
    ("▪ 四前提校验：来自本圈 / 需多方协作 / 已入立方 / 有建项权限", 12, C_TEXT, False),
    ("▪ 一键把圈内需求转为猫立方项目，只带标题+正文+来源引用", 12, C_TEXT, False),
    ("▪ 两边状态独立：圈内条目标注「已转入猫立方办」", 12, C_TEXT, False),
    ("▪ 形成「在圈子里认识 → 到猫立方里办成」的正向循环", 12, C_TEXT, False),
], accent=C_ORANGE, title_size=15)
add_rect(s, 0.55, 4.45, 12.25, 2.35, C_BG, round_=True)
add_text(s, 0.85, 4.58, 11.5, 0.45, [("猫立方：协作与履约的收费主场（订阅三档，全部后台可配）", 14, C_PRIMARY, True)])
plans = [
    ("基础档", "免费", "1 个 / ≤10 人\n群聊 + 关于我们", C_SUB),
    ("进阶档", "¥999/年", "3 个 / ≤50 人\n项目跟进+任务+报备", C_ACCENT),
    ("高阶档", "¥2999/年", "不限量\n数据看板+跨组织协作", C_PRIMARY),
]
for i, (t, p, d, c) in enumerate(plans):
    x = 0.9 + i * 4.05
    add_rect(s, x, 5.15, 3.7, 1.5, C_WHITE, line=c, round_=True)
    add_text(s, x+0.2, 5.25, 3.3, 1.3, [
        [(t + "　", 13, c, True), (p, 15, c, True)],
        (d, 11, C_TEXT, False),
    ])
footer(s)

# ============================================================
# S10 商业模式
# ============================================================
s = add_slide()
header(s, "商业模式：三条收入曲线", None, "06")
cols = [
    ("会员订阅", C_PRIMARY, [
        "VIP / SVIP（预留）/ 企业版",
        "年费锚点后台可配，多年价 = 年费×年限×折扣",
        "（3 年 0.9 / 5 年 0.8，前台同显原价与折后价）",
        "企业版：认证企业专属，3 子账号共享权益",
        "企业版 > SVIP > VIP 的展示权重，不卖推荐位",
    ]),
    ("猫立方订阅", C_ACCENT, [
        "进阶 ¥999/年、高阶 ¥2999/年（可月付）",
        "分摊成团：猫王设人数不设价，每人 = 档价÷N",
        "7 天截止，满 N 即时成团开通（强一致）",
        "未成团逐笔全额原路退回（幂等）",
        "高粘性：协作数据沉淀在平台，续费动力强",
    ]),
    ("渠道分佣", C_ORANGE, [
        "运营商：一地一家，代理费首年 3 万 / 次年 2 万",
        "保证金 1 万（可退台账，不与收入混记）",
        "佣金：首单 30% / 续费 10%（规则可配，快照计提）",
        "用户直接付平台、平台月结佣金 —— 禁二清",
        "referrer 单列字段，结构性杜绝多级分销",
        "保底：12 个月 ≥50 付费会员或 ≥3 落地项目",
    ]),
]
for i, (t, c, lines) in enumerate(cols):
    x = 0.55 + i * 4.2
    add_rect(s, x, 1.45, 3.95, 0.8, c, round_=True)
    add_text(s, x, 1.58, 3.95, 0.5, [(t, 17, C_WHITE, True)], align=PP_ALIGN.CENTER)
    add_rect(s, x, 2.35, 3.95, 3.6, C_WHITE, line=C_LINE, round_=True)
    body = [[("▪ ", 11.5, c, True), (l, 11.5, C_TEXT, False)] for l in lines]
    add_text(s, x+0.18, 2.5, 3.6, 3.35, body, line_spacing=1.18)
add_rect(s, 0.55, 6.15, 12.25, 0.75, C_LIGHT, round_=True)
add_text(s, 0.85, 6.28, 11.7, 0.55, [
    [("定价策略：", 12.5, C_PRIMARY, True),
     ("全部价格、比例、限额、权重后台可配、不发版、带版本与审计 —— 运营可随时根据市场反馈调价试验，", 12.5, C_TEXT, False),
     ("「规则即数据」", 12.5, C_ACCENT, True)],
])
footer(s)

# ============================================================
# S11 技术架构
# ============================================================
s = add_slide()
header(s, "技术架构：五层结构，模块化单体", None, "07")
layers = [
    ("接入层", "小程序 /api/mp　·　运营后台 /api/admin　·　开放 API /api/open（二期）｜认证 · 限流 · 幂等 · request_id", C_PRIMARY),
    ("聚合层 bff", "只读聚合：首页 / 详情页 / 个人中心；admin 后台按模块注册菜单与路由组装", RGBColor(0x2C,0x4E,0x7A)),
    ("业务模块层", "17 个模块按依赖阶梯 R0→R6 组织：每个模块 = contract 对外 + internal 实现（编译器强制）", C_ACCENT),
    ("平台内核 kernel", "模块装载 · 配置 · 事件(Outbox) · 调度 · 状态机 · 授权策略 · 配额 · 审计 · 幂等 · 可观测", RGBColor(0x1E,0x7A,0x70)),
    ("端口与适配器", "Cache / Queue / Search / Storage / Pay / Moderation / Notify / LLM / OCR —— 外部能力全部可替换", RGBColor(0xC9,0x8A,0x2D)),
    ("数据层", "PostgreSQL(+pgvector)【必选】　·　对象存储【必选】　·　Redis【可选】", RGBColor(0x8A,0x5A,0x2D)),
]
y = 1.4
for t, d, c in layers:
    add_rect(s, 0.7, y, 1.9, 0.62, c, round_=True)
    add_text(s, 0.7, y+0.08, 1.9, 0.45, [(t, 12, C_WHITE, True)], align=PP_ALIGN.CENTER)
    add_rect(s, 2.75, y, 9.95, 0.62, C_BG, line=C_LINE, round_=True)
    add_text(s, 2.95, y+0.08, 9.6, 0.45, [(d, 11, C_TEXT, False)])
    y += 0.72
add_text(s, 0.7, y+0.02, 12, 0.4, [("pkg/ 纯技术工具库（L0）被所有层使用", 10, C_SUB, False)])
card(s, 0.7, 6.1, 5.9, 0.95, "技术选型（定案）", [
    ("Go 单二进制 · pgx+sqlc · PostgreSQL · Taro+React+TS 小程序 · React+AntD 后台 · OpenAPI 3 契约先行 · OTel 可观测", 11, C_TEXT, False),
], accent=C_PRIMARY, title_size=12.5)
card(s, 6.85, 6.1, 5.9, 0.95, "部署三档，成本随规模弹性", [
    ("S0 一体机（内测）→ S1 分角色（正式运营）→ S2 分布式/K8s（二期）——不引入 Consul/Kong 等重型中间件", 11, C_TEXT, False),
], accent=C_ACCENT, title_size=12.5)
footer(s)

# ============================================================
# S12 工程方法论
# ============================================================
s = add_slide()
header(s, "工程方法论：低成本试错，高确定性演进", None, "07")
principles = [
    ("先单体后拆分", "一期一个 Go 二进制，模块边界由编译器与 CI 强制；满足判据（伸缩/发布/合规）后按 msg→ai→discovery→trade 顺序低成本拆出，业务代码不动"),
    ("依赖只向下", "R0→R6 阶梯，向上通信只有「事件 + 注册表」；跨模块写用本地事务+Outbox 最终一致"),
    ("一个事实一个 owner", "每张表只属于一个模块，跨模块禁止 JOIN 读表；引用统一 EntityRef{type,id}"),
    ("规则即数据", "价格/比例/限额/权重/状态机全部配置化、带版本与审计，运营不发版调参"),
    ("状态机显式化", "PRD 17 张状态流转表逐张归属模块，非法转移在引擎层直接拒绝"),
    ("机制优于约定", "internal 目录、archcheck、契约测试、CODEOWNERS —— 用工具链而非文档守边界"),
]
for i, (t, d) in enumerate(principles):
    col, row = i % 2, i // 2
    x, y2 = 0.55 + col * 6.25, 1.4 + row * 1.5
    add_rect(s, x, y2, 6.0, 1.32, C_WHITE, line=C_LINE, round_=True)
    add_rect(s, x, y2, 0.09, 1.32, C_ACCENT)
    add_text(s, x+0.25, y2+0.1, 5.6, 1.15, [
        (t, 13.5, C_PRIMARY, True),
        (d, 11, C_TEXT, False),
    ], line_spacing=1.05)
add_rect(s, 0.55, 6.0, 12.25, 0.85, C_LIGHT, round_=True)
add_text(s, 0.85, 6.1, 11.7, 0.7, [
    [("对投资人的意义：", 13, C_PRIMARY, True),
     ("初期以最小技术成本验证商业模式；规模化后无需重写即可平滑扩容 —— ", 12.5, C_TEXT, False),
     ("技术债风险被机制性锁定在低位。", 12.5, C_ACCENT, True)],
], anchor=MSO_ANCHOR.MIDDLE)
footer(s)

# ============================================================
# S13 安全与合规
# ============================================================
s = add_slide()
header(s, "安全与合规：默认开启，红线进 schema", None, None)
items = [
    ("账号与令牌", "Access 2h + Refresh 7 天滚动轮换可吊销；同账号 ≤3 会话；登录失败锁定；authz_ver 消除权限陈旧窗口", C_PRIMARY),
    ("敏感数据", "手机号/证件号 AES-256-GCM 加密 + HMAC 盲索引；DTO 用 Visible[T] 包装 —— 漏写策略的结果是「看不到」而非泄漏", C_ACCENT),
    ("数据范围", "ScopedRepo 强制注入数据范围，拿不到裸查询；RLS 兜底；后台账号强制二次验证", C_ORANGE),
    ("资金合规", "平台统一收款禁二清；佣金月结、复核与执行分人；退款只由后台财务发起；对账闭环", C_RED),
    ("内容合规", "微信内容安全必接；举报 24h 人工复核；ICP 备案 / 隐私协议 / 注销与数据删除入口齐备", C_PRIMARY),
    ("防抓取与留痕", "联系方式查看全量审计+限频告警；审计哈希链防篡改；聊天留存 ≥6 个月按月归档", C_ACCENT),
]
for i, (t, d, c) in enumerate(items):
    col, row = i % 2, i // 2
    x, y2 = 0.55 + col * 6.25, 1.4 + row * 1.85
    add_rect(s, x, y2, 6.0, 1.65, C_WHITE, line=C_LINE, round_=True)
    add_rect(s, x, y2, 0.09, 1.65, c)
    add_text(s, x+0.25, y2+0.12, 5.6, 1.45, [
        (t, 13.5, c, True),
        (d, 11, C_TEXT, False),
    ], line_spacing=1.08)
footer(s)

# ============================================================
# S14 实施路线
# ============================================================
s = add_slide()
header(s, "实施路线：七个阶段，按依赖阶梯自底向上", None, "08")
stages = [
    ("阶段 0", "立项准备", "订阅模板/ICP/支付合规/AI 合规评估"),
    ("阶段 1", "地基", "monorepo+CI、内核、R0、权限矩阵框架"),
    ("阶段 2", "主链路", "画像/实名/内容/匹配/会员支付/单聊"),
    ("阶段 3", "协作", "猫立方/圈子/通知，并发成团验证"),
    ("阶段 4", "渠道与后台", "运营商、RBAC、对账结算闭环"),
    ("阶段 5", "AI 一期", "一句话入驻/发布草稿/NL 搜索/智能客服"),
    ("阶段 6", "联调上线", "渗透/压测/S1 环境/灰度放量"),
]
# timeline
add_rect(s, 0.8, 3.02, 11.8, 0.07, C_LINE)
for i, (st, t, d) in enumerate(stages):
    x = 0.62 + i * 1.74
    c = C_PRIMARY if i % 2 == 0 else C_ACCENT
    add_rect(s, x, 1.5, 1.55, 1.35, C_WHITE, line=c, round_=True)
    add_text(s, x+0.1, 1.58, 1.38, 1.2, [
        (st, 11.5, c, True),
        (t, 12.5, C_TEXT, True),
    ], align=PP_ALIGN.CENTER)
    add_shape_circle = s.shapes.add_shape(MSO_SHAPE.OVAL, Inches(x+0.66), Inches(2.92), Inches(0.26), Inches(0.26))
    add_shape_circle.fill.solid()
    add_shape_circle.fill.fore_color.rgb = c
    add_shape_circle.line.fill.background()
    add_text(s, x-0.06, 3.35, 1.85, 1.0, [(d, 9.5, C_SUB, False)], align=PP_ALIGN.CENTER)
add_rect(s, 0.55, 4.6, 12.25, 0.85, C_LIGHT, round_=True)
add_text(s, 0.85, 4.7, 11.7, 0.68, [
    [("关键里程碑：", 13, C_PRIMARY, True),
     ("阶段 2 结束即跑通「找对人 + 联系上 + 付费开通」商业闭环；阶段 3 结束完成核心协作场景；三条泳道并行推进缩短工期。", 12.5, C_TEXT, False)],
], anchor=MSO_ANCHOR.MIDDLE)
card(s, 0.55, 5.7, 6.0, 1.2, "质量门禁（CI 必过）", [
    ("依赖阶梯检查 · 权限矩阵表驱动用例 · 17 张状态机合法/非法转移 · 支付与分摊并发测试 · 契约测试", 11, C_TEXT, False),
], accent=C_ACCENT, title_size=12.5)
card(s, 6.85, 5.7, 5.95, 1.2, "立项前已识别 22 项待确认事项", [
    ("分摊资金口径、AI 合规、五角色划分等已逐条登记责任方；重大合规红线（禁二清/禁多级分销）已在 schema 层固化", 11, C_TEXT, False),
], accent=C_ORANGE, title_size=12.5)
footer(s)

# ============================================================
# S15 投资亮点 / 总结
# ============================================================
s = add_slide()
add_rect(s, 0, 0, SW, SH, C_PRIMARY)
add_rect(s, 0.9, 0.7, 1.3, 0.1, C_ACCENT)
add_text(s, 0.9, 0.9, 11.5, 0.9, [("为什么值得关注猫平方", 32, C_WHITE, True)])
points = [
    ("清晰的商业闭环", "浏览免费获客 → 画像匹配建信任 → 会员解锁联系方式 → 圈子聚人 → 猫立方订阅收年费 → 渠道分佣扩张，每一步都有明确变现节点"),
    ("结构性竞争壁垒", "合作过程数据沉淀在猫立方（任务/报备/研究记录），越用越离不开；认证与核验体系建立真实信任资产"),
    ("克制的产品设计", "不做社交泛娱乐、不卖推荐位、禁止多级分销 —— 靠真实合作价值驱动增长，合规风险低"),
    ("弹性技术架构", "模块化单体起步，规则全配置化，三档部署随规模演进；初期成本可控，规模化无需重写"),
    ("可验证的落地路径", "七阶段实施路线 + 全链路质量门禁 + 22 项风险逐条登记，执行确定性强"),
]
y = 2.0
for i, (t, d) in enumerate(points):
    add_rect(s, 0.9, y, 0.42, 0.42, C_ACCENT, round_=True)
    add_text(s, 0.9, y+0.03, 0.42, 0.36, [(str(i+1), 14, C_WHITE, True)], align=PP_ALIGN.CENTER)
    add_text(s, 1.6, y-0.05, 11.0, 0.85, [
        [(t + "　", 16, C_WHITE, True), (d, 13, RGBColor(0xC9,0xD6,0xE4), False)],
    ], line_spacing=1.05)
    y += 0.94
add_text(s, 0.9, 6.85, 11.5, 0.5, [
    ("让合作从「聊过」变成「办成」 —— 猫平方，商业一体化综合服务平台", 13, RGBColor(0x9F,0xC5,0xBF), False),
])

prs.save(r"E:\projects\cat2\docs\猫平方产品介绍-管理者投资人版.pptx")
print("saved OK,", len(prs.slides.__iter__.__self__._sldIdLst), "slides")
