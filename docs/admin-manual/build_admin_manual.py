# -*- coding: utf-8 -*-
"""生成《猫平方后台管理操作说明书》DOCX。"""
from docx import Document
from docx.shared import Pt, Cm, RGBColor
from docx.enum.text import WD_ALIGN_PARAGRAPH
from docx.enum.table import WD_TABLE_ALIGNMENT
from docx.oxml.ns import qn
from docx.oxml import OxmlElement

OUT = r"E:\projects\cat2\docs\猫平方后台管理操作说明书_v1.0.docx"


def set_font(run, name="宋体", size=None, bold=None, color=None):
    run.font.name = name
    run._element.rPr.rFonts.set(qn("w:eastAsia"), name)
    if size:
        run.font.size = Pt(size)
    if bold is not None:
        run.bold = bold
    if color:
        run.font.color.rgb = RGBColor(*color)


def style_doc(doc):
    normal = doc.styles["Normal"]
    normal.font.name = "宋体"
    normal._element.rPr.rFonts.set(qn("w:eastAsia"), "宋体")
    normal.font.size = Pt(10.5)
    for i in range(1, 4):
        st = doc.styles[f"Heading {i}"]
        st.font.name = "黑体"
        st._element.rPr.rFonts.set(qn("w:eastAsia"), "黑体")
        st.font.color.rgb = RGBColor(0x1F, 0x23, 0x2B)
        st.font.size = Pt([16, 14, 12][i - 1])


def h(doc, text, level=1):
    p = doc.add_heading(level=level)
    r = p.add_run(text)
    set_font(r, "黑体", [16, 14, 12][level - 1], True)
    return p


def para(doc, text, bold=False, size=10.5):
    p = doc.add_paragraph()
    r = p.add_run(text)
    set_font(r, "宋体", size, bold)
    p.paragraph_format.space_after = Pt(4)
    return p


def bullet(doc, text):
    p = doc.add_paragraph(style="List Bullet")
    r = p.add_run(text)
    set_font(r, "宋体", 10.5)
    return p


def steps(doc, items):
    for i, t in enumerate(items, 1):
        p = doc.add_paragraph()
        r = p.add_run(f"{i}. {t}")
        set_font(r, "宋体", 10.5)
        p.paragraph_format.left_indent = Cm(0.5)
        p.paragraph_format.space_after = Pt(2)


def table(doc, headers, rows, widths=None):
    t = doc.add_table(rows=1, cols=len(headers))
    t.style = "Table Grid"
    t.alignment = WD_TABLE_ALIGNMENT.CENTER
    hdr = t.rows[0].cells
    for i, text in enumerate(headers):
        hdr[i].text = ""
        r = hdr[i].paragraphs[0].add_run(text)
        set_font(r, "黑体", 10, True)
        shade = OxmlElement("w:shd")
        shade.set(qn("w:fill"), "F2F2F2")
        hdr[i]._tc.get_or_add_tcPr().append(shade)
    for row in rows:
        cells = t.add_row().cells
        for i, text in enumerate(row):
            cells[i].text = ""
            r = cells[i].paragraphs[0].add_run(str(text))
            set_font(r, "宋体", 9.5)
    if widths:
        for i, w in enumerate(widths):
            for row in t.rows:
                row.cells[i].width = Cm(w)
    doc.add_paragraph()
    return t


def note(doc, text):
    p = doc.add_paragraph()
    r = p.add_run("提示：" + text)
    set_font(r, "宋体", 9.5)
    r.font.color.rgb = RGBColor(0x8A, 0x5A, 0x00)
    return p


def build():
    doc = Document()
    style_doc(doc)

    # 封面
    for _ in range(6):
        doc.add_paragraph()
    p = doc.add_paragraph()
    p.alignment = WD_ALIGN_PARAGRAPH.CENTER
    r = p.add_run("猫平方后台管理操作说明书")
    set_font(r, "黑体", 26, True)
    p = doc.add_paragraph()
    p.alignment = WD_ALIGN_PARAGRAPH.CENTER
    r = p.add_run("管理后台 · 运营与审核人员使用")
    set_font(r, "宋体", 13)
    for _ in range(8):
        doc.add_paragraph()
    for line in ["版本：V1.0", "适用系统：猫平方 V2.6", "编制日期：2026-12-11"]:
        p = doc.add_paragraph()
        p.alignment = WD_ALIGN_PARAGRAPH.CENTER
        r = p.add_run(line)
        set_font(r, "宋体", 11)
    doc.add_page_break()

    # 目录（手工）
    h(doc, "目录", 1)
    for item in [
        "1. 文档说明",
        "2. 登录与界面",
        "3. 工作台",
        "4. 内容管理",
        "5. 猫平方认证与入驻审核",
        "6. 交易与会员",
        "7. 广场：圈子与猫立方",
        "8. 运营管理",
        "9. 系统管理",
        "10. 系统设置详解",
        "11. 常见操作流程",
        "12. 权限说明",
        "13. 注意事项与常见问题",
    ]:
        bullet(doc, item)
    doc.add_page_break()

    # 1
    h(doc, "1. 文档说明", 1)
    para(doc, "本说明书面向猫平方管理后台的运营、审核与系统管理员，介绍各菜单的功能、操作步骤与注意事项。")
    para(doc, "适用版本：猫平方 V2.6（2026 年 12 月）。界面以实际部署为准，菜单项会根据账号权限自动隐藏。")
    h(doc, "1.1 角色与权限", 2)
    table(
        doc,
        ["角色", "典型权限", "主要工作"],
        [
            ["超级管理员", "全部权限", "系统配置、权限分配、数据处置"],
            ["运营", "内容、会员、圈子、渠道", "内容下架、会员与订单处理、渠道维护"],
            ["审核员", "认证审核、入驻审核", "实名/资质/入驻材料审核"],
            ["只读账号", "查看类权限", "查看数据、导出报表"],
        ],
        [3.2, 6.5, 6.5],
    )
    note(doc, "看不到某个菜单时，通常是当前账号缺少对应权限，可让超级管理员在「系统管理 → 权限管理 → 角色管理」中授权。")

    # 2
    h(doc, "2. 登录与界面", 1)
    h(doc, "2.1 登录", 2)
    steps(
        doc,
        [
            "浏览器打开后台地址（如 https://bjmpf.com/admin/）。",
            "输入管理员账号与密码，完成登录。",
            "首次登录或密码重置后，建议立即修改密码（右上角账号菜单）。",
        ],
    )
    h(doc, "2.2 界面结构", 2)
    bullet(doc, "左侧：一级菜单（内容管理、交易与会员、广场、运营管理、系统管理），点击展开二级菜单。")
    bullet(doc, "顶部：当前页面标题、刷新、账号信息与退出。")
    bullet(doc, "主体区域：列表页支持筛选、搜索、分页；部分列表可展开查看详情。")
    bullet(doc, "操作反馈：成功/失败以右上角提示或弹窗显示，失败时请记录提示文字。")

    # 3
    h(doc, "3. 工作台", 1)
    para(doc, "登录后默认进入工作台，展示待办与关键指标（待审认证、待审入驻、近 7 日新增用户/内容/订单等）。")
    para(doc, "工作台数据为实时查询，页面顶部可手动刷新。")

    # 4
    h(doc, "4. 内容管理", 1)
    h(doc, "4.1 内容列表（内容处置）", 2)
    para(doc, "V2.6 起内容免审上线：发布即展示，平台通过「下架」进行处置，不再有「审核中」状态。")
    steps(
        doc,
        [
            "进入「内容管理 → 内容审核 → 内容列表」。",
            "按类型（项目/产品/会议/活动）或状态（展示中/已下架）筛选，也可用关键词搜索。",
            "点击标题查看详情（含字段、图片、报名名单等）。",
            "对违规内容点「下架」并填写原因；已下架内容可在「待恢复内容」中恢复。",
            "回收站中的内容可彻底删除。",
        ],
    )
    note(doc, "下架原因会展示给内容作者；批量操作支持批量下架/批量删除。")
    h(doc, "4.2 审核队列（机审）", 2)
    para(doc, "展示自动检测命中或待复核的内容，可按建议通过/驳回；机审结果仅作辅助，最终以人工判断为准。")
    h(doc, "4.3 认证标识", 2)
    para(doc, "维护名片与内容上展示的认证标识（编码、名称、层级）。列表可直接搜索；点击「编辑」可修改名称与层级。")
    table(
        doc,
        ["字段", "说明"],
        [
            ["编码", "系统内唯一标识（如 realname / verified / official），创建后不建议修改"],
            ["名称", "前端展示文字，如「实名」「已认证」"],
            ["层级", "数字越小越靠前，用于排序"],
        ],
        [3.5, 12.5],
    )
    h(doc, "4.4 产品库", 2)
    para(doc, "维护平台产品数据（新增、编辑、上下架），产品会出现在小程序产品列表与详情。")
    h(doc, "4.5 内容配置", 2)
    bullet(doc, "主体类型与选项：维护行业、区域、合作需求等字典，供小程序选择器使用。")
    bullet(doc, "画像字段模板：配置名片字段池与不同主体类型的展示字段。")

    # 5
    h(doc, "5. 猫平方认证与入驻审核", 1)
    para(doc, "入口：运营管理 → 猫平方认证。包含个人认证、组织认证、入驻审核三个子菜单。")
    h(doc, "5.1 个人认证", 2)
    para(doc, "按认证类型分 Tab：全部、实名认证、个人资质认证、个人组织认证；列表支持按用户 ID、姓名、证件号等搜索。")
    steps(
        doc,
        [
            "选择对应 Tab，点开待审记录的「查看详情」核对材料。",
            "实名认证可点「查看实名」查看姓名与脱敏证件号、OCR 比对结果（证件号一致/姓名一致/照片质量）。",
            "通过：点「通过」；驳回：点「驳回」并填写原因（用户可见）。",
            "对已通过的认证，可点「撤销认证」并填写原因，账号回到「未认证」状态。",
        ],
    )
    note(doc, "撤销企业/机构认证会同时解除该账号的组织管理员关系；撤销实名后该账号不能发布内容、建圈、建立方。")
    h(doc, "5.2 组织认证", 2)
    para(doc, "展示企业认证与机构认证的申请，审核要点：营业执照/登记证书真实有效、名称与证件一致、法人/负责人信息匹配。")
    h(doc, "5.3 入驻审核", 2)
    para(doc, "入驻是平台的门槛身份核验（个人/组织），通过后才能关注收藏、发布内容、建圈建立方。")
    steps(
        doc,
        [
            "进入「入驻审核」，默认「待审」Tab。",
            "展开记录查看完整资料：区域、行业、合作需求、身份标签 / 组织类型、主要交付、简介、资质材料缩略图。",
            "组织入驻会展示 OCR 识别结果（名称/信用代码/法人/期限）；与填写值不一致时会标红提示。",
            "通过：点「通过」；驳回：点「驳回」并填写原因。",
            "已通过的账号可在「已通过」Tab 点「撤销入驻」，账号回到「未入驻」并需重新提交。",
        ],
    )
    note(doc, "审核以人工为准，OCR 仅作辅助；识别失败不影响审核，直接看材料判断。")

    # 6
    h(doc, "6. 交易与会员", 1)
    h(doc, "6.1 订单管理", 2)
    para(doc, "查看会员订单与支付状态，可按订单号、用户、时间筛选；异常订单可查看详情并做备注。")
    h(doc, "6.2 会员管理", 2)
    para(doc, "查看会员列表、等级与到期时间；支持按等级/到期状态筛选，用于续费提醒与运营触达。")
    h(doc, "6.3 会员价格", 2)
    para(doc, "入口：运营管理 → 渠道管理 → 会员价格。可调整 VIP / SVIP 年费与多年折扣，保存后小程序下单即时生效。")
    table(
        doc,
        ["配置项", "说明", "示例"],
        [
            ["VIP 年费", "单位：元/年", "799"],
            ["SVIP 年费", "单位：元/年", "1999"],
            ["3 年折扣 / 5 年折扣", "百分比，100 表示原价", "90 / 80"],
        ],
        [4.0, 7.0, 5.0],
    )
    h(doc, "6.4 导出中心", 2)
    para(doc, "按需导出用户、订单、内容等数据，导出任务生成后可下载；敏感字段按权限脱敏。")

    # 7
    h(doc, "7. 广场：圈子与猫立方", 1)
    h(doc, "7.1 圈子管理", 2)
    para(doc, "查看圈子列表（小猫圈/大猫圈）、圈主、成员数、状态；可查看圈子详情、处理违规圈子。")
    bullet(doc, "小猫圈：每人 1 个、10 人上限、不可挂载内容。")
    bullet(doc, "大猫圈：VIP 5 个 / SVIP 10 个、50/200 人、可挂载项目产品活动会议。")
    note(doc, "圈子数量与人数上限可在「系统管理 → 系统配置 → 系统设置 → 圈子」中调整，保存即时生效。")
    h(doc, "7.2 猫立方管理", 2)
    para(doc, "查看立方列表、档位（小猫/大猫）、成员数与到期状态；可查看详情、处理异常。")
    bullet(doc, "小猫立方仅开放群聊与关于我们；大猫立方开放项目、任务、报备。")
    bullet(doc, "会员到期后立方转只读：可查看，不能新建项目/任务或修改资料。")

    # 8
    h(doc, "8. 运营管理", 1)
    h(doc, "8.1 渠道管理", 2)
    bullet(doc, "运营商：维护渠道运营商信息与状态。")
    bullet(doc, "渠道结算：查看结算单、审核结算（需权限）。")
    bullet(doc, "渠道与佣金：配置佣金比例与结算范围。")
    bullet(doc, "渠道运营：查看渠道带来的用户与转化数据。")
    h(doc, "8.2 组织管理", 2)
    para(doc, "维护组织名片资料、组织管理员与成员；可代组织提交认证、添加/移除成员。")
    h(doc, "8.3 组织归属审核", 2)
    para(doc, "处理「一人多单位」的归属核验申请，核对任职证明后通过或驳回。")
    h(doc, "8.4 会员管理", 2)
    para(doc, "见 6.2。")
    h(doc, "8.5 运营工具", 2)
    bullet(doc, "代操作：以指定账号身份执行运营动作，全部写审计日志。")
    bullet(doc, "AI 提示词与用量：维护 AI 场景提示词模板，查看调用量。")
    bullet(doc, "用户违规记录：查看与登记违规，用于处置依据。")
    bullet(doc, "身份变更审核：审核用户修改姓名/组织名称等实名信息的申请。")

    # 9
    h(doc, "9. 系统管理", 1)
    h(doc, "9.1 权限管理", 2)
    bullet(doc, "用户管理：查询用户、封禁/解封、重置资料。")
    bullet(doc, "角色管理：创建角色、勾选权限点、分配管理员账号。")
    bullet(doc, "身份变更审核：同 8.5。")
    h(doc, "9.2 系统配置", 2)
    para(doc, "包含系统设置、短信网关、AI 网关、小程序设置、OCR 接入、存储设置、用户反馈。详见第 10 章。")
    h(doc, "9.3 运维工具", 2)
    bullet(doc, "日志审计：按操作人/动作/时间检索后台操作记录。")
    bullet(doc, "特性开关：灰度或紧急关闭功能，保存即时生效。")
    bullet(doc, "死信队列：查看消费失败的消息并重试。")
    bullet(doc, "通知模板：维护站内信/订阅消息模板与文案。")

    # 10
    h(doc, "10. 系统设置详解", 1)
    para(doc, "入口：系统管理 → 系统配置 → 系统设置。左侧按分组展示，修改后点「保存」即时生效（敏感项不回显明文）。")
    table(
        doc,
        ["分组", "主要内容"],
        [
            ["小程序设置", "小程序名称、分享文案、客服信息等"],
            ["账号安全 / 登录安全 / 密码策略", "登录失败锁定、会话有效期、密码复杂度"],
            ["短信网关", "短信服务商、签名、模板、每日上限"],
            ["OCR 接入", "腾讯云 SecretId/Key、地域、身份证预检开关、营业执照识别开关"],
            ["圈子", "小猫圈数量、大猫圈数量、成员上限、需求有效期等"],
            ["猫立方", "三档人数/创建/加入上限与价格（V2.6 两档展示）"],
            ["名片设置", "名片分享链接有效期、字段开关"],
            ["权益限额", "联系方式/单聊/发布/圈内发布的每日额度（-1 不限、0 不可用）"],
            ["通知设置", "通知开关与合并策略"],
            ["运行环境", "站点地址、客服与备案信息"],
            ["AI 网关", "模型服务商、密钥、超时"],
            ["复核策略", "机审与人工复核阈值"],
            ["渠道与佣金", "默认佣金比例与结算周期"],
            ["会员价格", "同 6.3"],
            ["匹配参数", "推荐/匹配权重"],
            ["审计与告警", "审计保留天数、告警接收人"],
            ["消息留存", "聊天记录保留天数"],
        ],
        [5.0, 11.0],
    )
    note(doc, "「单文件上传上限」按 MB 填写，保存时自动换算为字节；修改后立即影响小程序与后台的上传校验。")

    # 11
    h(doc, "11. 常见操作流程", 1)
    h(doc, "11.1 审核一条入驻申请", 2)
    steps(
        doc,
        [
            "运营管理 → 猫平方认证 → 入驻审核 → 待审。",
            "展开记录核对资料与资质图片；组织入驻同时看 OCR 结果是否与填写一致。",
            "通过 → 用户获得关注/收藏、发布、建圈等权益；驳回 → 填写原因，用户可修改后重新提交。",
        ],
    )
    h(doc, "11.2 撤销一个已通过的认证", 2)
    steps(
        doc,
        [
            "猫平方认证 → 个人认证/组织认证 → 选择对应认证类型 Tab。",
            "找到状态为「已通过」的记录，点「撤销认证」。",
            "填写撤销原因并确认；账号回到「未认证」，相关标识与权限立即失效。",
        ],
    )
    h(doc, "11.3 下架违规内容", 2)
    steps(
        doc,
        [
            "内容管理 → 内容列表，搜索目标内容。",
            "点「下架」并填写原因（作者可见）。",
            "如需恢复：切换到「待恢复内容」，点「通过恢复」。",
        ],
    )
    h(doc, "11.4 调整权益额度", 2)
    steps(
        doc,
        [
            "系统管理 → 系统设置 → 权益限额。",
            "按免费/VIP/SVIP 修改每日额度（-1 不限、0 不可用）。",
            "保存后即时生效，可在小程序验证。",
        ],
    )
    h(doc, "11.5 更新小程序版本说明", 2)
    steps(
        doc,
        [
            "编辑版本文件 release.json（版本号、发布日期、更新说明）。",
            "执行同步脚本发布到站点根目录（/release.json）。",
            "小程序「关于」页会自动读取最新内容，无需重新发版。",
        ],
    )

    # 12
    h(doc, "12. 权限说明", 1)
    para(doc, "后台菜单与接口均按权限点控制；无权限的菜单不显示，直接访问接口会返回 403。")
    table(
        doc,
        ["权限点", "作用范围"],
        [
            ["content:moderation:decide", "内容查看、下架、恢复、删除"],
            ["verify:cert:review", "认证审核与撤销"],
            ["governance:user:restrict", "入驻审核、用户限制、身份变更"],
            ["ops:settings:read / set", "系统设置查看与修改"],
            ["governance:org:manage", "组织与归属管理"],
            ["verify:badge:set", "认证标识配置与授予"],
        ],
        [6.5, 9.5],
    )

    # 13
    h(doc, "13. 注意事项与常见问题", 1)
    h(doc, "13.1 注意事项", 2)
    bullet(doc, "驳回/撤销必须填写原因，原因会展示给用户，请使用规范、可理解的表述。")
    bullet(doc, "敏感配置（SecretKey 等）保存后不回显，修改时直接覆盖；建议使用仅授予必要权限的子账号。")
    bullet(doc, "代操作、审核、下架等关键动作都会写审计日志，请勿共享管理员账号。")
    bullet(doc, "调整价格、额度、上限前，先确认影响范围（新老用户/已购订单）。")
    h(doc, "13.2 常见问题", 2)
    table(
        doc,
        ["现象", "处理方式"],
        [
            ["看不到某个菜单", "检查账号权限；必要时重新登录刷新菜单"],
            ["列表字段显示为空", "Ctrl+F5 强刷；仍为空请反馈具体页面与字段"],
            ["保存设置失败", "确认有 ops:settings:set 权限；查看提示中的具体错误"],
            ["认证列表搜索不到", "确认 Tab 与状态筛选；搜索支持用户 ID/姓名/企业名/证件号"],
            ["内容下架后作者仍可见", "作者可在「内容管理」看到已下架状态；对外已不可访问"],
        ],
        [6.0, 10.0],
    )
    para(doc, "如遇无法处理的问题，请提供：页面路径、操作步骤、提示文字截图、发生时间，便于技术排查。")

    doc.save(OUT)
    print("saved", OUT)


if __name__ == "__main__":
    build()
