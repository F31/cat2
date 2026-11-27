# -*- coding: utf-8 -*-
"""生成猫平方技术白皮书 DOCX。"""

from pathlib import Path

from docx import Document
from docx.enum.section import WD_SECTION
from docx.enum.table import WD_ALIGN_VERTICAL, WD_TABLE_ALIGNMENT
from docx.enum.text import WD_ALIGN_PARAGRAPH, WD_BREAK, WD_TAB_ALIGNMENT, WD_TAB_LEADER
from docx.oxml import OxmlElement
from docx.oxml.ns import qn
from docx.shared import Cm, Pt, RGBColor

ROOT = Path(r"E:\projects\cat2")
OUT = ROOT / "docs" / "猫平方技术白皮书-v1.0-2026-11-27.docx"
LOGO = ROOT / "apps" / "admin-web" / "public" / "brand-logo.png"

DARK = "0B1F2A"
TEAL = "0E7490"
CYAN = "22D3EE"
INK = "1F2933"
MUTED = "5B6770"
LIGHT = "F2F7F9"
LINE = "D8E3E8"
WARN = "B45309"

CN_FONT = "微软雅黑"
EN_FONT = "Calibri"


def set_run_font(run, size=None, bold=None, color=None, name=CN_FONT, italic=None):
    run.font.name = EN_FONT
    run._element.get_or_add_rPr().rFonts.set(qn("w:eastAsia"), name)
    if size is not None:
        run.font.size = Pt(size)
    if bold is not None:
        run.bold = bold
    if italic is not None:
        run.italic = italic
    if color:
        run.font.color.rgb = RGBColor.from_string(color)
    return run


def shade(cell, color):
    tcPr = cell._tc.get_or_add_tcPr()
    shd = OxmlElement("w:shd")
    shd.set(qn("w:val"), "clear")
    shd.set(qn("w:color"), "auto")
    shd.set(qn("w:fill"), color)
    tcPr.append(shd)


def cell_margins(cell, top=100, bottom=100, left=140, right=140):
    tcPr = cell._tc.get_or_add_tcPr()
    mar = OxmlElement("w:tcMar")
    for key, val in (("top", top), ("bottom", bottom), ("left", left), ("right", right)):
        node = OxmlElement(f"w:{key}")
        node.set(qn("w:w"), str(val))
        node.set(qn("w:type"), "dxa")
        mar.append(node)
    tcPr.append(mar)


def table_borders(table, color=LINE, sz=4):
    tblPr = table._tbl.tblPr
    borders = OxmlElement("w:tblBorders")
    for edge in ("top", "left", "bottom", "right", "insideH", "insideV"):
        el = OxmlElement(f"w:{edge}")
        el.set(qn("w:val"), "single")
        el.set(qn("w:sz"), str(sz))
        el.set(qn("w:space"), "0")
        el.set(qn("w:color"), color)
        borders.append(el)
    tblPr.append(borders)


def no_borders(table):
    tblPr = table._tbl.tblPr
    borders = OxmlElement("w:tblBorders")
    for edge in ("top", "left", "bottom", "right", "insideH", "insideV"):
        el = OxmlElement(f"w:{edge}")
        el.set(qn("w:val"), "nil")
        borders.append(el)
    tblPr.append(borders)


def set_col_widths(table, widths):
    table.autofit = False
    for row in table.rows:
        for idx, width in enumerate(widths):
            row.cells[idx].width = width


def repeat_header(row):
    trPr = row._tr.get_or_add_trPr()
    hdr = OxmlElement("w:tblHeader")
    hdr.set(qn("w:val"), "true")
    trPr.append(hdr)


def para_border_bottom(paragraph, color=CYAN, sz=12):
    pPr = paragraph._p.get_or_add_pPr()
    pBdr = OxmlElement("w:pBdr")
    bottom = OxmlElement("w:bottom")
    bottom.set(qn("w:val"), "single")
    bottom.set(qn("w:sz"), str(sz))
    bottom.set(qn("w:space"), "6")
    bottom.set(qn("w:color"), color)
    pBdr.append(bottom)
    pPr.append(pBdr)


def add_page_field(paragraph, code):
    run = paragraph.add_run()
    fld_begin = OxmlElement("w:fldChar")
    fld_begin.set(qn("w:fldCharType"), "begin")
    instr = OxmlElement("w:instrText")
    instr.set(qn("xml:space"), "preserve")
    instr.text = f" {code} "
    fld_sep = OxmlElement("w:fldChar")
    fld_sep.set(qn("w:fldCharType"), "separate")
    text = OxmlElement("w:t")
    text.text = "1"
    fld_end = OxmlElement("w:fldChar")
    fld_end.set(qn("w:fldCharType"), "end")
    run._r.append(fld_begin)
    run._r.append(instr)
    run._r.append(fld_sep)
    run._r.append(text)
    run._r.append(fld_end)
    return run


def add_toc(paragraph):
    run = paragraph.add_run()
    fld_begin = OxmlElement("w:fldChar")
    fld_begin.set(qn("w:fldCharType"), "begin")
    instr = OxmlElement("w:instrText")
    instr.set(qn("xml:space"), "preserve")
    instr.text = ' TOC \\o "1-3" \\h \\z \\u '
    fld_sep = OxmlElement("w:fldChar")
    fld_sep.set(qn("w:fldCharType"), "separate")
    placeholder = OxmlElement("w:t")
    placeholder.text = "目录将在打开文档时自动更新；如未更新，请右键选择“更新域”。"
    fld_end = OxmlElement("w:fldChar")
    fld_end.set(qn("w:fldCharType"), "end")
    run._r.append(fld_begin)
    run._r.append(instr)
    run._r.append(fld_sep)
    run._r.append(placeholder)
    run._r.append(fld_end)


def body(doc, text, size=10.5, color=INK, bold=False, space_after=6, first_indent=True):
    p = doc.add_paragraph()
    p.paragraph_format.space_before = Pt(0)
    p.paragraph_format.space_after = Pt(space_after)
    p.paragraph_format.line_spacing = 1.45
    if first_indent:
        p.paragraph_format.first_line_indent = Cm(0.74)
    p.alignment = WD_ALIGN_PARAGRAPH.JUSTIFY
    set_run_font(p.add_run(text), size=size, color=color, bold=bold)
    return p


def bullets(doc, items, size=10.5):
    for item in items:
        p = doc.add_paragraph()
        p.paragraph_format.left_indent = Cm(0.6)
        p.paragraph_format.first_line_indent = Cm(-0.35)
        p.paragraph_format.space_after = Pt(3)
        p.paragraph_format.line_spacing = 1.4
        set_run_font(p.add_run("•  "), size=size, color=TEAL, bold=True)
        set_run_font(p.add_run(item), size=size, color=INK)


def h1(doc, text, page_break=True):
    p = doc.add_heading(level=1)
    if page_break:
        p.paragraph_format.page_break_before = True
    p.paragraph_format.space_before = Pt(6)
    p.paragraph_format.space_after = Pt(12)
    p.paragraph_format.keep_with_next = True
    set_run_font(p.add_run(text), size=19, bold=True, color=DARK)
    para_border_bottom(p, color=TEAL, sz=8)
    return p


def h2(doc, text):
    p = doc.add_heading(level=2)
    p.paragraph_format.space_before = Pt(14)
    p.paragraph_format.space_after = Pt(6)
    p.paragraph_format.keep_with_next = True
    set_run_font(p.add_run(text), size=14, bold=True, color=TEAL)
    return p


def h3(doc, text):
    p = doc.add_heading(level=3)
    p.paragraph_format.space_before = Pt(10)
    p.paragraph_format.space_after = Pt(4)
    p.paragraph_format.keep_with_next = True
    set_run_font(p.add_run(text), size=11.5, bold=True, color=INK)
    return p


def add_table(doc, headers, rows, widths=None, font_size=9, header_color=TEAL, zebra=True, cell_pad=100):
    table = doc.add_table(rows=1, cols=len(headers))
    table.alignment = WD_TABLE_ALIGNMENT.CENTER
    table.style = "Table Grid"
    table_borders(table)
    hdr = table.rows[0]
    repeat_header(hdr)
    for i, text in enumerate(headers):
        cell = hdr.cells[i]
        cell.vertical_alignment = WD_ALIGN_VERTICAL.CENTER
        shade(cell, header_color)
        cell_margins(cell, top=cell_pad, bottom=cell_pad)
        p = cell.paragraphs[0]
        p.paragraph_format.space_after = Pt(0)
        set_run_font(p.add_run(text), size=font_size, bold=True, color="FFFFFF")
    for r_idx, row in enumerate(rows):
        cells = table.add_row().cells
        for i, text in enumerate(row):
            cells[i].vertical_alignment = WD_ALIGN_VERTICAL.CENTER
            cell_margins(cells[i], top=cell_pad, bottom=cell_pad)
            if zebra and r_idx % 2 == 1:
                shade(cells[i], LIGHT)
            p = cells[i].paragraphs[0]
            p.paragraph_format.space_after = Pt(0)
            p.paragraph_format.line_spacing = 1.25
            set_run_font(p.add_run(str(text)), size=font_size, color=INK)
    if widths:
        set_col_widths(table, widths)
    doc.add_paragraph().paragraph_format.space_after = Pt(2)
    return table


def caption(doc, text):
    p = doc.add_paragraph()
    p.alignment = WD_ALIGN_PARAGRAPH.CENTER
    p.paragraph_format.space_before = Pt(2)
    p.paragraph_format.space_after = Pt(10)
    set_run_font(p.add_run(text), size=8.5, color=MUTED)


def callout(doc, title, text, color=LIGHT, border=TEAL):
    table = doc.add_table(rows=1, cols=1)
    table.alignment = WD_TABLE_ALIGNMENT.CENTER
    no_borders(table)
    cell = table.cell(0, 0)
    shade(cell, color)
    cell_margins(cell, top=140, bottom=140, left=200, right=200)
    tcPr = cell._tc.get_or_add_tcPr()
    borders = OxmlElement("w:tcBorders")
    left = OxmlElement("w:left")
    left.set(qn("w:val"), "single")
    left.set(qn("w:sz"), "18")
    left.set(qn("w:color"), border)
    borders.append(left)
    tcPr.append(borders)
    p = cell.paragraphs[0]
    p.paragraph_format.space_after = Pt(3)
    set_run_font(p.add_run(title), size=10, bold=True, color=TEAL)
    p2 = cell.add_paragraph()
    p2.paragraph_format.space_after = Pt(0)
    p2.paragraph_format.line_spacing = 1.4
    set_run_font(p2.add_run(text), size=9.5, color=INK)
    doc.add_paragraph().paragraph_format.space_after = Pt(2)


def code_block(doc, text):
    table = doc.add_table(rows=1, cols=1)
    table.alignment = WD_TABLE_ALIGNMENT.CENTER
    table_borders(table, color="243447", sz=4)
    cell = table.cell(0, 0)
    shade(cell, "0B1626")
    cell_margins(cell, top=120, bottom=120, left=160, right=160)
    p = cell.paragraphs[0]
    p.paragraph_format.space_after = Pt(0)
    p.paragraph_format.line_spacing = 1.15
    lines = text.strip("\n").split("\n")
    for i, line in enumerate(lines):
        run = p.add_run(line)
        run.font.name = "Consolas"
        run._element.get_or_add_rPr().rFonts.set(qn("w:eastAsia"), "Consolas")
        run.font.size = Pt(8.5)
        run.font.color.rgb = RGBColor.from_string("C9E8F2")
        if i != len(lines) - 1:
            run.add_break()
    doc.add_paragraph().paragraph_format.space_after = Pt(2)


def add_contents_entries(doc, entries):
    for num, title, page in entries:
        p = doc.add_paragraph()
        p.paragraph_format.space_after = Pt(3)
        p.paragraph_format.line_spacing = 1.25
        p.paragraph_format.tab_stops.add_tab_stop(Cm(16.2), WD_TAB_ALIGNMENT.RIGHT, WD_TAB_LEADER.DOTS)
        set_run_font(p.add_run(f"{num}  {title}"), size=9.5, color=INK)
        set_run_font(p.add_run(f"\t{page}"), size=9.5, color=MUTED)


def add_header_footer(section):
    section.different_first_page_header_footer = True
    header = section.header
    hp = header.paragraphs[0]
    hp.text = ""
    hp.paragraph_format.tab_stops.add_tab_stop(Cm(16.8), alignment=2)
    set_run_font(hp.add_run("猫平方技术白皮书"), size=8.5, color=MUTED)
    set_run_font(hp.add_run("\t内部资料 · V1.0"), size=8.5, color=MUTED)
    para_border_bottom(hp, color=LINE, sz=4)

    footer = section.footer
    fp = footer.paragraphs[0]
    fp.alignment = WD_ALIGN_PARAGRAPH.CENTER
    set_run_font(fp.add_run("第 "), size=8.5, color=MUTED)
    add_page_field(fp, "PAGE")
    set_run_font(fp.add_run(" 页 / 共 "), size=8.5, color=MUTED)
    add_page_field(fp, "NUMPAGES")
    set_run_font(fp.add_run(" 页"), size=8.5, color=MUTED)


doc = Document()

# 页面与默认样式
sec = doc.sections[0]
sec.page_width = Cm(21.0)
sec.page_height = Cm(29.7)
sec.top_margin = Cm(2.1)
sec.bottom_margin = Cm(1.9)
sec.left_margin = Cm(2.2)
sec.right_margin = Cm(2.2)
sec.header_distance = Cm(1.0)
sec.footer_distance = Cm(0.9)

normal = doc.styles["Normal"]
normal.font.name = EN_FONT
normal._element.rPr.rFonts.set(qn("w:eastAsia"), CN_FONT)
normal.font.size = Pt(10.5)
normal.font.color.rgb = RGBColor.from_string(INK)
normal.paragraph_format.space_after = Pt(6)
normal.paragraph_format.line_spacing = 1.45

for level in (1, 2, 3):
    st = doc.styles[f"Heading {level}"]
    st.font.name = EN_FONT
    st._element.rPr.rFonts.set(qn("w:eastAsia"), CN_FONT)

doc.core_properties.title = "猫平方商业一体化综合服务平台技术白皮书"
doc.core_properties.subject = "模块化单体、事件驱动与安全工程实践"
doc.core_properties.author = "猫平方技术团队"
doc.core_properties.keywords = "猫平方, 技术白皮书, 模块化单体, 微信小程序, 管理后台, Go, PostgreSQL"
doc.core_properties.comments = "基于 2026-11-27 当前仓库实现编制"

# 让 Word 打开时更新目录与页码
settings = doc.settings.element
update = OxmlElement("w:updateFields")
update.set(qn("w:val"), "true")
settings.append(update)

# ---------------- 封面 ----------------
cover = doc.add_table(rows=1, cols=1)
cover.alignment = WD_TABLE_ALIGNMENT.CENTER
no_borders(cover)
cell = cover.cell(0, 0)
cell.width = Cm(16.6)
shade(cell, DARK)
cell_margins(cell, top=280, bottom=280, left=360, right=360)
tr = cover.rows[0]
tr.height = Cm(7.4)

p = cell.paragraphs[0]
p.paragraph_format.space_after = Pt(12)
if LOGO.exists():
    p.add_run().add_picture(str(LOGO), width=Cm(4.3))

p = cell.add_paragraph()
p.paragraph_format.space_after = Pt(8)
set_run_font(p.add_run("CAT² CONSOLE  ·  TECHNICAL WHITEPAPER"), size=8.5, bold=True, color=CYAN)

p = cell.add_paragraph()
p.paragraph_format.space_after = Pt(6)
set_run_font(p.add_run("猫平方商业一体化综合服务平台"), size=24, bold=True, color="FFFFFF")

p = cell.add_paragraph()
p.paragraph_format.space_after = Pt(10)
set_run_font(p.add_run("技术白皮书"), size=20, bold=True, color="A5F3FC")

p = cell.add_paragraph()
p.paragraph_format.space_after = Pt(0)
set_run_font(p.add_run("模块化单体 · 事件驱动 · 安全默认开启 · 可渐进演进"), size=10, color="B8D4E3")

doc.add_paragraph().paragraph_format.space_after = Pt(14)

p = doc.add_paragraph()
p.paragraph_format.space_after = Pt(10)
set_run_font(p.add_run("从业务边界到生产部署的工程实践"), size=15, bold=True, color=DARK)

p = doc.add_paragraph()
p.paragraph_format.space_after = Pt(18)
p.paragraph_format.line_spacing = 1.5
set_run_font(
    p.add_run(
        "本白皮书面向研发、架构、运维与项目管理，系统说明猫平方平台的总体架构、模块边界、"
        "关键业务机制、数据与安全体系、部署运维方式及当前实现状态。"
    ),
    size=10.5,
    color=MUTED,
)

meta = doc.add_table(rows=5, cols=2)
meta.alignment = WD_TABLE_ALIGNMENT.CENTER
table_borders(meta, color=LINE, sz=4)
meta_rows = [
    ("文档编号", "CAT²-TWP-001"),
    ("版本 / 日期", "V1.0  /  2026-11-27"),
    ("适用对象", "研发 / 架构 / 运维 / 项目管理"),
    ("依据", "《产品需求说明书 v2.5》《技术方案设计 v2.5》及当前仓库实现"),
    ("密级", "内部资料"),
]
for i, (k, v) in enumerate(meta_rows):
    c0, c1 = meta.rows[i].cells
    for c in (c0, c1):
        cell_margins(c, top=90, bottom=90, left=150, right=150)
        c.vertical_alignment = WD_ALIGN_VERTICAL.CENTER
    shade(c0, LIGHT)
    set_run_font(c0.paragraphs[0].add_run(k), size=9, bold=True, color=TEAL)
    set_run_font(c1.paragraphs[0].add_run(v), size=9, color=INK)
set_col_widths(meta, [Cm(3.6), Cm(12.8)])

doc.add_paragraph().paragraph_format.space_after = Pt(10)
p = doc.add_paragraph()
p.alignment = WD_ALIGN_PARAGRAPH.RIGHT
set_run_font(p.add_run("猫平方技术团队"), size=10.5, bold=True, color=DARK)
p = doc.add_paragraph()
p.alignment = WD_ALIGN_PARAGRAPH.RIGHT
set_run_font(p.add_run("2026 年 11 月"), size=9.5, color=MUTED)

doc.add_paragraph().add_run().add_break(WD_BREAK.PAGE)

# 第二页起：文档信息 + 目录
p = doc.add_paragraph()
p.paragraph_format.space_before = Pt(4)
p.paragraph_format.space_after = Pt(8)
set_run_font(p.add_run("文档信息"), size=17, bold=True, color=DARK)
para_border_bottom(p, color=TEAL, sz=8)

add_table(
    doc,
    ["项目", "说明"],
    [
        ("文档性质", "技术白皮书（基于当前仓库实现，不是规划稿）"),
        ("覆盖范围", "后端 apps/server、管理后台 apps/admin-web、微信小程序 apps/miniapp、共享包 packages/*"),
        ("当前版本", "小程序 0.1.8；后端 / 管理后台随 main 分支持续部署"),
        ("统计口径", "模块、路由、表、事件、页面数量按 2026-11-27 仓库静态扫描统计"),
        ("阅读建议", "架构与研发重点阅读第 2～6 章；运维重点阅读第 7～9 章；管理者可先阅读摘要与第 11 章"),
    ],
    widths=[Cm(3.6), Cm(12.8)],
    font_size=9,
)

p = doc.add_paragraph()
p.paragraph_format.space_before = Pt(16)
p.paragraph_format.space_after = Pt(8)
set_run_font(p.add_run("目录"), size=17, bold=True, color=DARK)
para_border_bottom(p, color=TEAL, sz=8)
add_contents_entries(
    doc,
    [
        ("摘要", "平台定位、架构结论与关键指标", "03"),
        ("1", "项目背景与平台定位", "04"),
        ("2", "总体架构", "06"),
        ("3", "技术栈与工程结构", "09"),
        ("4", "业务模块设计", "11"),
        ("5", "关键业务机制", "13"),
        ("6", "数据模型与存储", "16"),
        ("7", "安全与合规", "18"),
        ("8", "性能与可观测", "21"),
        ("9", "部署与运维", "23"),
        ("10", "质量保障", "25"),
        ("11", "当前实现状态与演进", "27"),
        ("12", "结论", "29"),
        ("附录 A", "关键配置项", "30"),
        ("附录 B", "术语表", "31"),
    ],
)


# ---------------- 摘要 ----------------
h1(doc, "摘要", page_break=True)
body(
    doc,
    "猫平方是面向企业、商协会、科研机构、服务机构与商务个人的商业一体化服务平台。平台以“合作广场、圈子、猫立方、消息”为核心场景，"
    "把内容发布、信任认证、圈层协作、项目推进、会员与渠道经营放在同一套账号、权限与数据体系内，降低 B2B 合作中的信息不对称与协作成本。",
)
body(
    doc,
    "技术实现采用“平台内核 + 可装载业务模块 + 可替换能力适配器”的模块化单体。当前仓库包含 16 个业务模块、约 279 条 HTTP 路由、"
    "70 余张业务表与 56 个事件契约；同一份 Go 代码既可作为单体运行，也可按角色拆分 API、Worker、Scheduler 与管理端。",
)
body(
    doc,
    "架构重点是边界而非框架：模块内部实现全部收口在 internal，对外只暴露 contract；跨模块读取走契约、事件或注册表，不跨模块读表；"
    "首页与详情页等多域读取放入只读 BFF 聚合层；状态机、配额、审计、幂等、配置等横切能力沉入平台内核。",
)
body(
    doc,
    "安全方面默认开启 JWT 鉴权、后台 RBAC、字段级 AES-256-GCM 加密、手机号 HMAC 盲索引、审计哈希链、上传文件头与尺寸校验、"
    "请求体限制、安全响应头、限流与幂等键。性能方面通过分页上限、批量查询、轻量聚合、索引与并行读取，把首页读路径控制在毫秒级。",
)
callout(
    doc,
    "一句话概括",
    "用模块化单体获得微服务级的边界，用契约与事件获得可拆分性，用配置与状态机获得业务可运营性，用默认安全与可观测获得生产可运维性。",
)

# ---------------- 1 ----------------
h1(doc, "1  项目背景与平台定位")

h2(doc, "1.1 业务背景")
body(
    doc,
    "B2B 合作长期存在三个结构性问题：第一，供需信息分散在群聊、名片和线下关系里，缺少可检索、可验证的结构化表达；"
    "第二，合作建立在信任之上，但企业资质、个人身份、组织归属与历史行为缺少统一凭证；第三，从“认识”到“合作”缺少可跟踪的协作载体，"
    "需求、项目、任务、分摊与结算容易脱节。",
)
body(
    doc,
    "猫平方把这三类问题映射为平台能力：以内容与画像解决“被看见”，以认证、标识、审计与举报解决“可信任”，"
    "以圈子与猫立方解决“能协作”，再以会员、渠道、佣金与结算解决“可持续经营”。",
)

h2(doc, "1.2 产品范围")
caption(doc, "表 1  平台业务板块与技术承载")
add_table(
    doc,
    ["板块", "核心能力", "技术承载"],
    [
        ("合作广场", "项目、产品、会议、活动四类内容；搜索、推荐、曝光与线索", "content / discovery / profile"),
        ("圈子", "建圈、加入、动态、需求、挂载、成员与圈主治理", "circle / social"),
        ("猫立方", "成员、项目、任务、报备、分摊与成团", "cube / trade"),
        ("消息与通知", "单聊、群聊、已读游标、系统通知、订阅消息", "msg / notice"),
        ("认证与信任", "实名、个人/企业/机构认证、组织归属、标识、内容审核", "verify / trust"),
        ("会员与渠道", "会员等级、价格、子账号、渠道运营商、佣金与结算", "membership / channel"),
        ("运营后台", "用户、内容、订单、组织、审核、配置、审计、导出", "ops + admin-web"),
    ],
    widths=[Cm(2.8), Cm(9.0), Cm(4.6)],
    font_size=8.5,
    cell_pad=55,
)

h2(doc, "1.3 设计目标")
bullets(
    doc,
    [
        "一个事实只有一个 owner：每张表只属于一个模块，其他模块通过契约或事件获取数据。",
        "引用而不是复制：圈子挂载、立方项目、收藏、关注、举报均以 EntityRef 指向原实体。",
        "规则即数据：价格、比例、限额、权重、主体类型、内容字段等进入配置或 schema，不写死在代码里。",
        "状态机显式化：会员到期、内容审核、订单支付、圈子结束、分摊截止等状态流转由声明式状态机约束。",
        "AI 可选可降级：AI 只产出草稿与建议，失败不影响主链路，所有 AI 能力都有手动路径。",
        "安全默认开启：敏感字段默认不输出，需要策略显式放行；越权、伪造、重放与资源滥用默认被拒绝。",
    ],
)

h2(doc, "1.4 关键约束")
bullets(
    doc,
    [
        "一期不做独立站点后台，但数据模型预留 Space 维度，避免未来多站点改造重写主键与隔离逻辑。",
        "不引入服务发现、配置中心、API 网关等重型中间件；能由 PostgreSQL 与进程内机制完成的，不增加外部依赖。",
        "外部能力必须可降级：微信、短信、OCR、支付、对象存储都通过端口接入，失败时保留人工路径。",
        "规则变更必须可审计：配置、价格、比例、限额的修改进入设置中心与审计日志，不允许直接改代码常量。",
        "任何跨模块读取都必须有明确归属：优先 contract，其次事件，最后才是 BFF 只读聚合。",
    ],
)

# ---------------- 2 ----------------
h1(doc, "2  总体架构")

h2(doc, "2.1 五层结构")
add_table(
    doc,
    ["层级", "职责", "当前实现"],
    [
        ("接入层", "小程序 / 管理后台 / 未来开放 API；认证、限流、幂等、请求 ID、版本", "Go net/http + 中间件 + Nginx TLS"),
        ("聚合层", "只读跨域聚合：首页、详情页、个人中心、后台看板", "internal/bff"),
        ("业务模块层", "16 个业务模块，按依赖阶梯组织；contract 对外，internal 对内", "internal/modules/*"),
        ("平台内核", "模块装载、配置、事件、调度、状态机、RBAC、配额、审计、幂等、迁移", "internal/kernel/*"),
        ("端口与适配器", "存储、支付、短信、OCR、审核、对象存储、Redis、LLM、可观测", "internal/ports + internal/adapters"),
        ("数据层", "PostgreSQL 16 为主库；Redis 可选；对象存储存文件", "pgx / pgxpool / OSS / Redis"),
    ],
    widths=[Cm(3.0), Cm(8.6), Cm(5.0)],
)
caption(doc, "表 2  五层架构与代码落点")

body(
    doc,
    "业务模块不直接依赖具体适配器，而是依赖 ports 中的最小接口；装配根负责把 PostgreSQL、Redis、微信、短信、OCR、对象存储等实现注入。"
    "这样同一份业务代码可以在单机、分离角色或未来拆分部署中复用。",
)

h2(doc, "2.2 为什么是模块化单体")
body(
    doc,
    "平台一期量级为万级注册、千级日活、百级峰值并发，业务规则复杂但团队规模有限。直接采用微服务会引入服务发现、分布式事务、链路治理与多套部署流水线，"
    "其运维成本高于业务收益。模块化单体保留单体部署的简单性，同时用编译期边界、契约、事件与模块注册表保留未来拆分的可能。",
)
callout(
    doc,
    "边界机制",
    "模块内部实现放在 internal，Go 编译器拒绝跨模块引用；跨模块只允许 contract、事件、注册表三种方式；架构测试对 HTTP 层直接 SQL 设基线，"
    "已登记文件只允许下降，新文件出现直接 SQL 即失败。",
)

h2(doc, "2.3 依赖阶梯")
add_table(
    doc,
    ["层级", "模块", "规则"],
    [
        ("R0", "identity / trust / ai", "最底层业务能力，不依赖其他业务模块"),
        ("R1", "profile / msg / trade / social", "可依赖 R0 与共享域"),
        ("R2", "verify / content", "可依赖 R0～R1"),
        ("R3", "membership / cube", "可依赖 R0～R2"),
        ("R4", "circle / channel", "可依赖 R0～R3"),
        ("R5", "discovery", "消费内容与画像投影，向 R6 提供搜索"),
        ("R6", "notice", "订阅全平台事件，负责最终触达"),
        ("Shared", "dict / media / entityref", "共享业务域，可被所有层依赖"),
    ],
    widths=[Cm(2.0), Cm(6.6), Cm(8.0)],
)
caption(doc, "表 3  模块依赖阶梯")
body(
    doc,
    "依赖只向下：低阶模块不能 import 高阶模块。需要向上通知时，低阶模块发布事件，高阶模块订阅；需要扩展点时，高阶模块把实现注册进低阶模块开放的注册表。"
    "这条规则避免循环依赖，也让模块可以按阶梯逐步拆出。",
)

h2(doc, "2.4 BFF 只读聚合")
body(
    doc,
    "首页、内容详情、个人主页等页面需要同时读取内容、名片、认证标识、会员等级、关注关系与未读数。若把这些读取放进任一业务模块，会破坏数据归属；"
    "若让前端逐个接口拼装，会增加请求数并暴露内部模型。平台因此设置 internal/bff 只读聚合层：它只依赖多个模块的 contract，不写业务表，"
    "负责把多域数据组装成页面所需的读模型。",
)
body(
    doc,
    "聚合层同样受性能约束：列表认证标识由逐条查询改为 BadgesOfMany 批量查询；未读数由拉取全部会话改为 UnreadTotal 聚合；"
    "画像完成度、关注未读、消息未读三个查询并行执行。当前集成测试中首页 feed 读路径均值约 4.8ms。",
)

h2(doc, "2.5 部署形态演进")
add_table(
    doc,
    ["阶段", "形态", "适用场景"],
    [
        ("一期", "单机 Compose：PostgreSQL + Redis + API + Worker/Scheduler + 备份", "首上线、4C8G 单机"),
        ("二期", "角色拆分：API、Worker、Scheduler、Admin 独立进程，共用数据库", "流量增长、任务隔离"),
        ("三期", "按模块拆分：高负载模块独立服务，事件总线替换为 MQ", "单模块成为瓶颈"),
    ],
    widths=[Cm(2.2), Cm(9.6), Cm(4.8)],
)
caption(doc, "表 4  部署形态演进")

# ---------------- 3 ----------------
h1(doc, "3  技术栈与工程结构")

h2(doc, "3.1 技术选型")
add_table(
    doc,
    ["层次", "选型", "说明"],
    [
        ("后端语言", "Go 1.26", "单二进制、低内存、部署简单"),
        ("HTTP", "net/http + 路由模式", "标准库优先，减少框架绑定"),
        ("数据库", "PostgreSQL 16 + pgx/pgxpool", "事务、JSONB、全文/模糊检索、行级约束"),
        ("缓存", "Redis 7（可选）", "多实例共享缓存、限流、分布式锁"),
        ("异步", "Outbox + PG 任务表 + 进程内事件总线", "业务表与事件同事务写入，避免丢事件"),
        ("对象存储", "OSS / 本地落库回退", "图片与材料，开发态可离线"),
        ("可观测", "OpenTelemetry + 结构化日志", "Trace / Metric / Log 统一上下文"),
        ("小程序", "Taro 3.6 + React 18 + TypeScript", "与后台共享类型与请求客户端"),
        ("管理后台", "React 18 + Ant Design 5 + Vite 5", "深色科技主题、RBAC 菜单"),
        ("包管理", "pnpm workspace", "多端与共享包同仓"),
        ("契约", "OpenAPI 3 + 事件 JSON Schema", "HTTP 与事件共用契约"),
    ],
    widths=[Cm(2.8), Cm(7.2), Cm(6.6)],
)
caption(doc, "表 5  主要技术选型")

h2(doc, "3.2 仓库结构")
code_block(
    doc,
    """cat2/
├── apps/
│   ├── server/          Go 模块化单体（API / Worker / Scheduler）
│   ├── miniapp/         Taro + React 微信小程序
│   └── admin-web/       React + AntD 运营后台
├── packages/
│   ├── api-client/      类型化 HTTP 客户端
│   ├── domain-types/    领域类型
│   ├── form-kit/        表单与校验
│   ├── policy-hints/    权限提示
│   ├── taxonomy-kit/    标签与分类
│   └── utils/           通用工具
├── contracts/           OpenAPI + 事件 JSON Schema + 枚举
├── deploy/              Compose / Nginx / 备份 / 运维手册
├── docs/                产品、技术、交付与优化文档
└── scripts/             构建、上传、生成脚本""",
)

h2(doc, "3.3 契约与数据约定")
add_table(
    doc,
    ["约定", "实现"],
    [
        ("主键", "int64，应用侧时间有序生成；JSON 一律输出字符串，避免 JS 53 位精度丢失"),
        ("金额", "int64 分；折扣系数使用万分比整数；展示层换算为元/百分比"),
        ("时间", "数据库 timestamptz（UTC）；业务自然日按 Asia/Shanghai 计算"),
        ("错误", "统一 code + HTTP status + 用户可读 message；未知错误不泄漏内部原因"),
        ("分页", "limit 默认 20/50，全局上限可配置，默认 200"),
        ("事件", "JSON Schema 定义 payload，Outbox 投递，消费者幂等"),
    ],
    widths=[Cm(3.0), Cm(13.4)],
)
caption(doc, "表 6  关键数据与接口约定")

# ---------------- 4 ----------------
h1(doc, "4  业务模块设计")

h2(doc, "4.1 模块清单")
add_table(
    doc,
    ["模块", "核心职责", "关键数据"],
    [
        ("identity", "账号、登录、手机号、JWT、后台账号", "idn_user / idn_login_attempt"),
        ("profile", "名片、画像字段、完成度、主体类型", "prf_card / prf_*"),
        ("content", "四类内容发布、审核状态、报名、我的发布", "cnt_item + 类型子表"),
        ("circle", "建圈、成员、申请、动态、需求、挂载", "cir_circle / cir_mount / cir_demand"),
        ("cube", "立方、成员、项目、任务、报备、分摊", "cub_cube / cub_project / cub_apportion"),
        ("trade", "订单、支付、退款、履约、对账", "trd_order / trd_payment / trd_refund"),
        ("membership", "会员等级、价格、子账号、到期", "mem_member / mem_sub_account"),
        ("channel", "渠道运营商、归属、佣金、结算", "chn_operator / chn_commission"),
        ("verify", "实名、个人/企业/机构认证、组织归属、标识", "vfy_cert / vfy_badge / vfy_affiliation"),
        ("trust", "内容审核、举报、审核任务、SLA", "tru_task / tru_report"),
        ("discovery", "搜索、推荐、曝光、匹配读模型", "dsc_* 投影表"),
        ("msg", "会话、消息、已读游标、群聊", "msg_session / msg_message"),
        ("notice", "模板、站内通知、订阅消息、摘要", "ntc_template / ntc_notice"),
        ("social", "关注、收藏、联系人", "soc_*"),
        ("ai", "草稿、提示词、配额、降级、用量", "ai_* / sys_outbox"),
        ("ops", "看板、配置、导出、审计、死信、反馈、任务", "sys_settings / sys_audit"),
    ],
    widths=[Cm(2.6), Cm(9.4), Cm(4.6)],
    font_size=8.5,
)
caption(doc, "表 7  16 个业务模块")

h2(doc, "4.2 共享业务域")
body(
    doc,
    "dict 提供行业、区域、合作需求等字典与字段模板；media 提供上传、签名 URL、引用计数与孤儿清理；entityref 提供跨模块实体引用解析。"
    "这三类能力被多个模块使用，因此放在 RankShared，任何层都可以依赖，但它们不反向依赖业务模块。",
)

h2(doc, "4.3 模块内部结构")
code_block(
    doc,
    """internal/modules/<module>/
├── module.go              # 模块注册：路由、作业、设置、审计点
├── migrations.go          # 本模块表结构（前缀隔离）
├── contract/
│   └── facade.go          # 唯一对外接口与 DTO
└── internal/
    ├── app/               # 应用服务：事务、权限、业务编排
    ├── domain/            # 领域规则、状态机、值对象
    └── infra/             # 仓储、SQL、外部适配""",
)
body(
    doc,
    "HTTP handler 只做参数解析、身份获取、调用应用服务与统一错误输出；业务规则在 app/domain；SQL 在 infra。"
    "架构测试禁止 handler 直接持有 Pool 查询，避免 HTTP 层重新长成业务与 SQL 的混合体。",
)

# ---------------- 5 ----------------
h1(doc, "5  关键业务机制")

h2(doc, "5.1 Outbox 与领域事件")
body(
    doc,
    "业务表与 outbox 记录在同一数据库事务内写入：业务成功则事件一定落库，业务失败则一起回滚。Worker 通过 PG 任务表拉取未投递事件，"
    "交给进程内事件总线；消费者按事件 ID 或业务唯一键幂等。当前 contracts/events 下共有 56 个事件 Schema，覆盖身份、内容、圈子、立方、交易、渠道、认证等域。",
)
body(
    doc,
    "系统不宣称“恰好一次”。工程上采用“至少一次投递 + 幂等消费”：允许重复投递，但重复消费不会产生重复订单、重复通知或重复佣金。",
)

h2(doc, "5.2 显式状态机")
body(
    doc,
    "内容审核、订单支付、退款、会员到期、圈子结束、需求截止、分摊成团等流程均以声明式状态机注册。状态机定义合法事件与目标状态，"
    "非法流转在领域层被拒绝；到期类流转由 Scheduler 定时任务驱动，避免依赖用户访问触发。",
)
callout(
    doc,
    "设计价值",
    "状态机把散落在 if/else 中的隐性规则变成可枚举、可测试、可审计的状态与事件，减少“某个入口漏改状态”的问题。",
)

h2(doc, "5.3 ContentKind 插件")
body(
    doc,
    "四类内容（项目、产品、会议、活动）字段差异大，但共享信封、审核、搜索、挂载、报名等能力。平台采用“信封表 + 类型子表 + Kind 插件”的结构："
    "cnt_item 保存标题、 owner、状态、区域、标签等公共字段；类型子表保存各自字段；Kind 插件声明字段 schema、卡片/详情/会员可见字段、"
    "审核文本与图片提取规则。",
)
body(
    doc,
    "后端通过 GET /api/mp/v1/content-kinds 输出字段 schema，小程序发布页据此校准必填，详情页据此排序字段；新增内容类型只需注册一个 Kind 与一张子表，"
    "不需要在管理端、小程序、OpenAPI 四处复制字段表。",
)

h2(doc, "5.4 EntityRef：引用而不是复制")
body(
    doc,
    "圈子挂载内容、猫立方关联项目、收藏、关注、举报、通知跳转都使用 EntityRef{type,id} 指向原实体。挂载不复制内容正文，"
    "因此内容更新后所有引用自然一致；权限判断回到原实体 owner，避免“副本权限”失控。",
)

h2(doc, "5.5 搜索、推荐与曝光")
body(
    doc,
    "discovery 不直接 JOIN 内容表，而是消费内容发布/更新事件构建读模型，保存可检索字段、标签、区域、热度与曝光统计。"
    "查询走 PostgreSQL 检索能力，按匹配分、时间、区域与曝光控制排序；曝光过滤采用时间分层，避免新内容因缺少曝光而永久沉底。",
)

h2(doc, "5.6 交易、支付与佣金")
body(
    doc,
    "订单金额统一使用 int64 分；创建订单、支付回调、退款与佣金累计均要求幂等键或业务唯一键。支付回调先验签、再校验金额与订单状态，"
    "重复回调返回首次结果。渠道佣金按首单/续费比例配置，佣金范围排除立方分摊与保证金；结算执行复核与打款分离，资金类操作进入双人复核清单。",
)

h2(doc, "5.7 消息与通知")
body(
    doc,
    "消息域保存会话、消息与每个成员的已读游标。会话列表的“未读/已读”不是单一布尔值：最后一条由对方发出时，用我的 read_seq 判断我是否已读；"
    "最后一条由我发出时，用对方 read_seq 判断对方是否已读；群聊不做全员聚合，显示“已发送”。",
)
body(
    doc,
    "通知域订阅全平台事件，按模板生成站内通知，并按渠道配置尝试微信订阅消息或短信；订阅消息额度不足或发送失败时回退站内通知，不丢消息。"
    "微信一次性订阅的额度由应用侧 ntc_subscribe_quota 记录，默认 0，用户每授权一次加 1，发送成功消耗 1，发送失败退还。",
)

h2(doc, "5.8 媒体上传")
body(
    doc,
    "上传支持预签名直传与本地落库回退。服务端以文件头识别真实类型，拒绝伪造 Content-Type；只读取图片元数据，不解压整图；"
    "限制单边、总像素、文件大小与单账号频率；私有文件按 owner 校验后签发短时 URL。所有限制均可由后台配置，客户端通过公开接口同步上限。",
)

bullets(
    doc,
    [
        "预签名直传：客户端申请 ticket → 直传对象存储 → 回写 file_id → 业务表记录引用。",
        "本地回退：未配置对象存储时写 med_file + med_blob，开发态与单机部署可直接使用。",
        "服务端校验：MIME 白名单、文件头、尺寸/像素、5MB 默认上限、30 次/分钟限流。",
        "访问控制：公开图走 CDN/签名 URL；私有材料校验 owner 后签发短时 URL，不暴露长期地址。",
        "运营配置：上限、像素、频率、URL TTL 均由后台设置，客户端通过 /media/limits 同步。",
    ],
)

caption(doc, "表 5-1  媒体上传默认限制")
add_table(
    doc,
    ["配置键", "默认值", "作用"],
    [
        ("media.upload.max_bytes", "5242880", "单文件上限（5MB）"),
        ("media.upload.max_dimension", "10000", "图片单边上限"),
        ("media.upload.max_pixels", "40000000", "总像素上限"),
        ("media.upload.rate_per_minute", "30", "单账号分钟上传次数"),
        ("media.url.rate_per_minute", "120", "签名 URL 分钟次数"),
    ],
    widths=[Cm(6.4), Cm(3.6), Cm(6.4)],
    font_size=8.5,
    cell_pad=55,
)

# ---------------- 6 ----------------
h1(doc, "6  数据模型与存储")

h2(doc, "6.1 存储分工")
add_table(
    doc,
    ["存储", "定位", "使用原则"],
    [
        ("PostgreSQL", "唯一必选主库", "业务表、配置、审计、Outbox、任务、搜索投影"),
        ("Redis", "可选加速层", "缓存、限流、分布式锁；不可作为唯一事实源"),
        ("对象存储", "文件事实源", "图片与材料；本地落库仅作开发/兜底"),
        ("进程内缓存", "单机短缓存", "配置与热点数据；多实例需 Redis 或主动失效"),
    ],
    widths=[Cm(3.2), Cm(4.6), Cm(8.6)],
)
caption(doc, "表 8  存储分工")

h2(doc, "6.2 表前缀与归属")
add_table(
    doc,
    ["前缀", "归属", "示例"],
    [
        ("idn_", "identity", "idn_user / idn_login_attempt"),
        ("prf_", "profile", "prf_card"),
        ("cnt_", "content", "cnt_item / cnt_project"),
        ("cir_", "circle", "cir_circle / cir_mount"),
        ("cub_", "cube", "cub_project / cub_apportion"),
        ("trd_", "trade", "trd_order / trd_refund"),
        ("mem_", "membership", "mem_member"),
        ("chn_", "channel", "chn_commission"),
        ("vfy_", "verify", "vfy_cert / vfy_badge"),
        ("tru_", "trust", "tru_task"),
        ("dsc_", "discovery", "dsc_card"),
        ("msg_", "msg", "msg_session / msg_message"),
        ("ntc_", "notice", "ntc_notice"),
        ("sys_", "kernel/ops", "sys_settings / sys_audit / sys_outbox"),
    ],
    widths=[Cm(2.4), Cm(4.4), Cm(9.6)],
    font_size=8.5,
)
caption(doc, "表 9  表前缀与模块归属")

body(
    doc,
    "表前缀既是命名约定，也是架构测试的检查依据：模块只能访问本模块前缀的表；跨模块数据通过 contract 获取。"
    "当前仓库模块迁移中包含 71 处 CREATE TABLE，另有内核表与分区表。",
)

h2(doc, "6.3 标识、金额与时间")
bullets(
    doc,
    [
        "主键：int64 时间有序 ID，JSON 输出字符串，避免前端精度丢失。",
        "金额：int64 分；折扣与佣金比例使用万分比整数；展示层统一换算。",
        "时间：timestamptz 存储 UTC；自然日配额与通知合并按 Asia/Shanghai。",
        "软删除：关闭不等于删除；需要保留审计与恢复能力的实体使用状态位或 deleted_at。",
        "迁移：模块自带幂等迁移，启动时按序执行；新增索引使用 IF NOT EXISTS，避免重复部署失败。",
    ],
)

h2(doc, "6.4 备份与恢复")
body(
    doc,
    "单机部署启用 PostgreSQL WAL 归档与定时备份边车；备份覆盖数据库与对象存储清单。恢复流程以“先恢复数据库、再校验对象存储引用、最后启动 API/Worker”为原则，"
    "避免应用在数据未就绪时对外服务。镜像保留历史标签，支持快速回滚。",
)

# ---------------- 7 ----------------
h1(doc, "7  安全与合规")

h2(doc, "7.1 身份认证")
add_table(
    doc,
    ["对象", "认证方式", "说明"],
    [
        ("小程序用户", "微信登录 + JWT", "Access Token 只携带身份与权限版本，权限实时判定"),
        ("后台管理员", "手机号 + 密码 + JWT", "PBKDF2-SHA256 口令哈希；登录失败限频"),
        ("内部任务", "角色与进程边界", "Worker/Scheduler 通过角色开关启用，不暴露公网"),
    ],
    widths=[Cm(3.6), Cm(5.8), Cm(7.0)],
)
caption(doc, "表 10  身份认证方式")

h2(doc, "7.2 授权模型")
body(
    doc,
    "授权采用“能力 + 资源内角色 + 状态门”的组合：能力回答“这个账号是否能做这类事”，资源内角色回答“在这个圈子/立方里是什么身份”，"
    "状态门回答“当前会员是否有效、圈子是否结束、内容是否展示中”。后台使用 RBAC：角色绑定权限点，权限点绑定路由；超级管理员隐含全部权限。",
)
body(
    doc,
    "后台鉴权收敛为单链：统一入口解析管理员身份、注入 user id、校验 RBAC 权限与区域范围，再进入 handler。handler 不再各自实现一套管理员判断，"
    "避免漏鉴权与权限语义漂移。",
)

h2(doc, "7.3 敏感数据")
body(
    doc,
    "手机号、证件号等敏感字段使用 AES-256-GCM 字段级加密；需要等值查询的字段额外计算 HMAC 盲索引，数据库只保存密文与盲索引，不保存明文。"
    "接口默认脱敏输出，只有明确策略放行才返回完整值；日志与审计不记录明文敏感数据。",
)

h2(doc, "7.4 审计与双人复核")
body(
    doc,
    "高风险操作写入审计表，记录操作人、动作、目标、结果、IP、request_id、前后哈希与链式 prev_hash，形成可校验的哈希链。"
    "退款、渠道结算、会员人工调整、佣金规则、导出等资金类操作进入双人复核清单；复核与执行分离，同一人不能既复核又执行。",
)

h2(doc, "7.5 上传与内容安全")
body(
    doc,
    "上传只允许 JPEG/PNG；服务端读取文件头确认真实类型，拒绝伪造 Content-Type；限制 5MB 默认大小、单边 10000px、总像素 4000 万与单账号 30 次/分钟；"
    "私有文件按 owner 校验后签发短时 URL。内容审核由 trust 模块统一编排：机审、人工审核、举报复核与高风险抽检共用审核任务与 SLA。",
)

h2(doc, "7.6 HTTP 层加固")
add_table(
    doc,
    ["措施", "当前值"],
    [
        ("安全响应头", "nosniff / DENY / no-referrer / Permissions-Policy / CSP / HSTS（生产）"),
        ("请求体限制", "非 multipart 1MB；multipart 由媒体配置限制"),
        ("服务器超时", "ReadHeader 10s / Read 60s / Write 120s / Idle 120s"),
        ("最大请求头", "1MB"),
        ("分页上限", "默认 200，可由环境变量配置"),
        ("幂等", "订单、退款、导出等写操作要求幂等键"),
        ("限流", "登录失败、短信、上传、媒体 URL 均有窗口限流"),
    ],
    widths=[Cm(3.4), Cm(13.0)],
)
caption(doc, "表 11  HTTP 层安全措施")

h2(doc, "7.7 残余风险")
bullets(
    doc,
    [
        "上传与短信限流为进程内固定窗口，多实例部署时需要迁移到 Redis 全局限流。",
        "微信一次性订阅无法支撑持续提醒，服务号模板消息 / 短信兜底仍是产品待建设项。",
        "后台静态资源由 Nginx 提供，安全响应头需在 Nginx 层补齐，不能只依赖 Go API。",
        "外部 OCR、支付、微信接口的可用性依赖第三方，需保留降级与人工路径。",
        "管理端静态资源版本与 API 版本需同步发布，避免旧页面调用已变更接口。",
        "敏感字段加密依赖密钥管理；密钥轮换需要双密钥过渡与历史数据重加密方案。",
        "审计哈希链能发现篡改，但不能替代数据库权限与备份；高权限账号仍需最小化。",
    ],
)

h2(doc, "7.8 安全运营")
bullets(
    doc,
    [
        "密钥轮换：JWT、字段加密、盲索引、支付与微信密钥建立版本与轮换窗口，旧密钥只验不签。",
        "权限复核：按季度复核超管、财务、审核、渠道结算角色，离职与转岗当日回收权限。",
        "审计告警：登录失败、批量导出、退款、佣金调整、权限变更进入告警规则，异常峰值人工确认。",
        "应急响应：越权、数据泄漏、支付异常、内容事故各有止损开关与回滚路径，演练记录进入运维手册。",
    ],
)

# ---------------- 8 ----------------
h1(doc, "8  性能与可观测")

h2(doc, "8.1 当前性能基线")
add_table(
    doc,
    ["指标", "当前值", "说明"],
    [
        ("首页 feed 读路径", "约 4.8ms", "集成测试均值，预算 300ms"),
        ("后端全量集成测试", "约 24s", "含数据库迁移与端到端流程"),
        ("列表认证标识", "1 次批量查询", "原为每条一次，N+1 已消除"),
        ("会话未读", "1 次聚合", "原为拉取全部会话再累加"),
        ("分页上限", "200", "全局中间件收敛，防大结果集"),
    ],
    widths=[Cm(4.6), Cm(4.6), Cm(7.2)],
)
caption(doc, "表 12  性能基线")

h2(doc, "8.2 关键优化")
bullets(
    doc,
    [
        "批量查询：feed 的认证标识由逐条 BadgesOf 改为 BadgesOfMany，一次 SQL 命中联合唯一索引。",
        "轻量聚合：消息未读改为 UnreadTotal，避免加载全部会话与消息摘要。",
        "并行读取：画像完成度、关注未读、消息未读并行执行，降低串行等待。",
        "索引补齐：圈子挂载按 item_ref + mounted_by + status 建立复合索引。",
        "配置缓存：媒体限制读取后台配置并缓存 30 秒，避免每张图片查询配置库。",
        "前端拆分：管理端 API 按领域拆分，admin.ts 从约 37KB 降到约 4KB；小程序详情页拆出媒体、发布者、字典、时间与格式化模块。",
    ],
)

h2(doc, "8.3 可观测性")
body(
    doc,
    "服务使用 OpenTelemetry 统一 Trace / Metric / Log，请求入口生成 request_id 并贯穿日志、审计与错误响应；"
    "关键指标包括 outbox 积压、最老事件年龄、死信数、履约重试、审核积压、联系查看日限额等。健康检查区分存活与就绪，停机时先置未就绪、再排空、最后关闭。",
)

h2(doc, "8.4 扩展策略")
body(
    doc,
    "优先通过索引、查询收敛、缓存与读模型解决性能问题；只有当单模块成为独立瓶颈时，才按依赖阶梯拆分服务。"
    "拆分时保留 contract 与事件不变，把进程内事件总线替换为 MQ，把共享库替换为独立数据库，避免业务代码重写。",
)

h2(doc, "8.5 容量规划")
bullets(
    doc,
    [
        "API 无状态，按 CPU 与连接数水平扩展；多实例前先把限流、会话与配置缓存迁移到 Redis。",
        "PostgreSQL 优先做连接池与慢查询治理；消息、审计等大表按时间分区，历史数据归档到冷存储。",
        "Worker 与 Scheduler 独立扩容；Outbox 消费按 topic 拆分，避免单一队列被慢消费者拖住。",
        "对象存储与 CDN 承担图片流量，API 不代理大文件；缩略图与签名 URL 控制带宽成本。",
        "容量评估以峰值并发、P95 延迟、Outbox 积压、审核积压四个指标为输入，不以平均 CPU 作为唯一依据。",
    ],
)

# ---------------- 9 ----------------
h1(doc, "9  部署与运维")

h2(doc, "9.1 单机拓扑")
add_table(
    doc,
    ["服务", "作用", "资源/说明"],
    [
        ("Nginx", "TLS 终止、静态后台、反向代理", "公网唯一入口"),
        ("api", "HTTP API、管理端接口、BFF", "无状态，可水平扩展"),
        ("worker", "Outbox 投递、通知、导出、清理", "与 api 同镜像，不同角色"),
        ("scheduler", "定时任务、到期转态、对账", "PG 咨询锁保证单活"),
        ("PostgreSQL 16", "主库、Outbox、任务、审计", "WAL 归档 + 定时备份"),
        ("Redis 7", "缓存、限流、锁", "可选；不可作为唯一事实源"),
        ("backup", "数据库与对象存储备份", "边车容器"),
    ],
    widths=[Cm(3.4), Cm(7.0), Cm(6.0)],
)
caption(doc, "表 13  单机部署服务")

code_block(
    doc,
    """公网
  │  HTTPS / TLS
  ▼
Nginx ──► /var/www/catcube-admin（管理后台静态资源）
  │
  ▼
api:8080 ──► PostgreSQL:5432
  │            ▲
  ├──► Redis:6379（可选）
  └──► 对象存储 / 本地文件

worker / scheduler ──► PostgreSQL（Outbox / 任务）
""",
)

h2(doc, "9.2 配置分层")
add_table(
    doc,
    ["层", "载体", "适用"],
    [
        ("启动配置", "环境变量 / .env", "数据库、Redis、JWT、微信、支付、部署角色"),
        ("业务配置", "sys_settings + 后台设置中心", "价格、比例、限额、模板、开关；热生效"),
        ("代码常量", "常量 / schema 默认值", "协议、状态码、不可运营化的技术参数"),
    ],
    widths=[Cm(3.2), Cm(7.0), Cm(6.2)],
)
caption(doc, "表 14  配置分层")

h2(doc, "9.3 发布与回滚")
body(
    doc,
    "后端以镜像 tag 标识版本，发布时先构建新镜像，再滚动重建 api/worker；管理端构建静态资源后以目录原子替换发布，先 nginx -t 再 reload。"
    "每次发布保留上一版镜像与静态目录，出现问题时切回旧 tag / 旧目录即可回滚。数据库迁移保持向前兼容，避免“代码回滚但表已改”导致不可用。",
)
body(
    doc,
    "上线检查包括：健康检查、关键接口冒烟、管理端登录与菜单、小程序核心路径、支付回调验签、通知发送、审计写入与死信队列。",
)

h2(doc, "9.4 备份与容灾")
body(
    doc,
    "PostgreSQL 开启 WAL 归档，备份边车定期做基础备份；对象存储保存文件，数据库保存元数据与引用。恢复时先恢复数据库到目标时间点，"
    "再校验 med_file 与对象存储的对应关系，最后启动 API/Worker。Redis 仅作缓存，丢失后可由数据库重建。",
)

# ---------------- 10 ----------------
h1(doc, "10  质量保障")

h2(doc, "10.1 质量门禁")
add_table(
    doc,
    ["门禁", "命令/机制", "当前状态"],
    [
        ("后端编译", "go build ./...", "通过"),
        ("后端静态检查", "go vet ./...", "通过"),
        ("架构基线", "HTTP 层直接 SQL 基线测试", "全部模块为 0"),
        ("后端集成测试", "go test -tags=integration ./internal/app/...", "约 24s 通过"),
        ("管理端类型", "tsc --noEmit", "通过"),
        ("管理端 lint", "eslint src --ext .ts,.tsx", "通过"),
        ("管理端构建", "vite build", "通过"),
        ("小程序类型", "tsc --noEmit", "通过"),
        ("小程序构建", "taro build --type weapp", "通过"),
        ("契约", "OpenAPI + 事件 Schema 校验", "纳入测试"),
    ],
    widths=[Cm(3.6), Cm(9.0), Cm(3.8)],
    font_size=8.5,
)
caption(doc, "表 15  质量门禁")

h2(doc, "10.2 测试策略")
body(
    doc,
    "后端以集成测试为主：真实 PostgreSQL、真实迁移、真实 HTTP 路由，覆盖登录、内容发布与审核、圈子、立方、订单支付退款、通知、后台权限与导出等主链路；"
    "单元测试覆盖状态机、金额、权限、加密、分页、错误模型等纯逻辑。前端以类型检查、lint、构建与关键页面手工回归为主。",
)
body(
    doc,
    "架构测试是本项目的重要质量门禁：它不仅检查功能，还检查“代码是否仍然遵守边界”。当 handler 重新出现直接 SQL、模块越界引用或错误码漂移时，CI 会直接失败。",
)

h2(doc, "10.3 代码治理")
body(
    doc,
    "本轮治理完成了三类工作：清理管理端与小程序未使用符号、删除后端确认无引用的辅助函数、把媒体上传限制从硬编码迁到后台配置；"
    "管理端 API 按领域拆分后，admin.ts 从约 37KB 降到约 4KB；小程序内容详情页拆出媒体、发布者、字典、时间与格式化模块。",
)
body(
    doc,
    "死代码扫描仍有约 60 个“不可达”候选，主要集中在公共库、测试工具与尚未接线的适配器。项目没有一次性批量删除，而是按“能力是否保留”逐项决策，避免误删扩展点。",
)

# ---------------- 11 ----------------
h1(doc, "11  当前实现状态与演进")

h2(doc, "11.1 实现规模")
add_table(
    doc,
    ["指标", "当前值"],
    [
        ("业务模块", "16 个"),
        ("HTTP 路由", "约 279 条"),
        ("模块迁移表", "71 处 CREATE TABLE"),
        ("事件契约", "56 个 JSON Schema"),
        ("管理后台页面", "35 个"),
        ("小程序页面", "54 个"),
        ("管理端 API 文件", "24 个领域模块"),
        ("小程序版本", "0.1.8"),
    ],
    widths=[Cm(5.0), Cm(11.4)],
)
caption(doc, "表 16  当前实现规模")

h2(doc, "11.2 已交付能力")
bullets(
    doc,
    [
        "统一错误模型与后台鉴权单链；HTTP 层直接 SQL 清零并由架构测试防回归。",
        "内容四类 Kind 插件、发布/审核/详情/报名/挂载闭环。",
        "圈子、猫立方、订单支付退款、会员、渠道佣金与结算主链路。",
        "实名/企业/机构认证、组织归属、标识、内容审核与举报。",
        "站内通知、微信订阅消息额度、短信网关与模板配置。",
        "管理后台深色科技主题、指标看板、RBAC 菜单、审计与导出。",
        "小程序 0.1.8 已上传开发版，管理端与后端已部署生产环境。",
    ],
)

h2(doc, "11.3 已知限制")
add_table(
    doc,
    ["限制", "影响", "建议"],
    [
        ("微信一次性订阅额度有限", "离线提醒只能覆盖少量消息", "服务号模板消息 + 短信兜底 + 每日摘要"),
        ("限流为进程内窗口", "多实例下限流不共享", "迁移 Redis 全局限流"),
        ("深分页仍用 offset", "大数据量下页越深越慢", "改游标分页"),
        ("数据库连接池未显式调优", "高并发下可能排队", "增加 DB_MAX_CONNS / DB_MIN_CONNS"),
        ("未接入 pprof / 慢查询采样", "极端性能问题定位慢", "生产开启采样与慢查询日志"),
        ("部分后台静态安全头缺失", "管理端页面安全头不完整", "Nginx 补 CSP / HSTS / X-Frame-Options"),
    ],
    widths=[Cm(4.2), Cm(6.6), Cm(5.6)],
    font_size=8.5,
)
caption(doc, "表 17  已知限制与建议")

h2(doc, "11.4 演进路线")
add_table(
    doc,
    ["阶段", "重点", "目标"],
    [
        ("近期", "微信提醒体系、Redis 限流、深分页、连接池、慢查询", "生产稳定性与触达能力"),
        ("中期", "服务号绑定、短信兜底、多实例部署、配置中心审计", "可运营的会员触达与灰度能力"),
        ("长期", "按模块拆分、Space 多站点、开放 API / Webhook", "平台化与生态扩展"),
    ],
    widths=[Cm(2.4), Cm(9.6), Cm(4.4)],
)
caption(doc, "表 18  演进路线")

# ---------------- 12 ----------------
h1(doc, "12  结论")
body(
    doc,
    "猫平方当前的技术实现不是“把功能堆进一个 Go 服务”，而是以模块边界、契约、事件和状态机为核心的系统工程："
    "业务模块各自拥有数据与规则，BFF 负责只读聚合，内核提供横切能力，适配器隔离外部依赖。",
)
body(
    doc,
    "这套结构让平台在一期可以用单机 Compose 快速上线，在流量增长时可以按角色拆分，在单模块成为瓶颈时可以沿依赖阶梯继续拆分，而不需要重写业务。"
    "同时，安全默认开启、质量门禁与可观测性使系统具备生产可运维性，而不是只在演示环境可用。",
)
body(
    doc,
    "下一阶段的重点不在继续增加抽象，而在把已经存在的机制真正运营起来：微信提醒从“一次性订阅”升级为可持续触达，限流与幂等从单机走向多实例，"
    "深分页与连接池从“能用”走向“稳定”，并把配置、审计与灰度形成闭环。",
)
callout(
    doc,
    "技术判断",
    "模块化单体是当前阶段的最优解：它用低于微服务的成本获得清晰的边界，用高于传统单体的可拆分性保护未来。边界、契约与事件，比框架选择更重要。",
)

# ---------------- 附录 ----------------
h1(doc, "附录 A  关键配置项")

h2(doc, "A.1 媒体上传")
add_table(
    doc,
    ["配置键", "默认值", "说明"],
    [
        ("media.upload.max_bytes", "5242880", "单文件上限（字节）"),
        ("media.upload.max_dimension", "10000", "图片单边上限（像素）"),
        ("media.upload.max_pixels", "40000000", "图片总像素上限"),
        ("media.upload.rate_per_minute", "30", "单账号每分钟上传次数"),
        ("media.url.rate_per_minute", "120", "单账号每分钟签名 URL 次数"),
        ("media.url.ttl_seconds", "600", "签名 URL 有效期"),
    ],
    widths=[Cm(7.0), Cm(4.0), Cm(5.4)],
    font_size=8.5,
)
caption(doc, "表 A-1  媒体上传配置")

h2(doc, "A.2 分页与通知")
add_table(
    doc,
    ["配置键", "默认值", "说明"],
    [
        ("CATCUBE_PAGINATION_MAX_LIMIT", "200", "列表单次最大条数"),
        ("notice.wechat_templates", "空", "msg.MessageSent.v1=微信模板ID，逗号分隔"),
        ("sms.provider", "disabled", "disabled / dev / tencent"),
        ("sms.daily_limit.phone", "10", "单手机号每日验证码上限"),
        ("sms.daily_limit.ip", "20", "单 IP 每日验证码上限"),
        ("policy.dual_control", "内置清单", "强制双人复核的操作清单"),
    ],
    widths=[Cm(7.0), Cm(4.0), Cm(5.4)],
    font_size=8.5,
)
caption(doc, "表 A-2  分页、通知与安全配置")

h2(doc, "A.3 环境变量（节选）")
code_block(
    doc,
    """CATCUBE_ENV=production
CATCUBE_DATABASE_URL=postgres://...
CATCUBE_HTTP_ADDR=:8080
CATCUBE_JWT_KEY_FILE=/run/secrets/jwt_private_key.pem
CATCUBE_IDENTITY_ENC_KEY=<32字节hex>
CATCUBE_BLIND_KEY=<32字节hex>
CATCUBE_REDIS_ADDR=redis:6379
CATCUBE_MODERATION=wechat
CATCUBE_OTEL_ENABLED=true
CATCUBE_PAGINATION_MAX_LIMIT=200""",
)

h1(doc, "附录 B  术语表")
add_table(
    doc,
    ["术语", "含义"],
    [
        ("模块化单体", "单进程部署，但代码按业务模块与依赖阶梯严格分界的架构"),
        ("contract", "模块唯一对外接口与 DTO，其他模块只能依赖它"),
        ("BFF", "Backend for Frontend，只读跨域聚合层"),
        ("Outbox", "业务表与事件同事务写入的可靠事件投递模式"),
        ("EntityRef", "跨模块实体引用 {type,id}，不复制原实体"),
        ("ContentKind", "内容类型插件，声明字段、校验、审核提取与展示规则"),
        ("Space", "多站点预留维度，一期不启用独立站点后台"),
        ("RBAC", "基于角色的访问控制，后台角色绑定权限点"),
        ("双人复核", "资金类操作复核与执行分离，同一人不可既复核又执行"),
        ("盲索引", "对敏感值做 HMAC 后存索引，用于等值查询而不存明文"),
    ],
    widths=[Cm(3.4), Cm(13.0)],
    font_size=8.5,
)
caption(doc, "表 B-1  术语表")

# 尾页说明
p = doc.add_paragraph()
p.paragraph_format.space_before = Pt(24)
p.alignment = WD_ALIGN_PARAGRAPH.CENTER
set_run_font(p.add_run("— 本文档基于 2026-11-27 当前仓库实现编制 —"), size=9, color=MUTED)

add_header_footer(sec)

doc.save(str(OUT))
print(OUT)
