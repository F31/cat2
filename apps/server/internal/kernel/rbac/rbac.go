// Package rbac 后台 RBAC（p4 §3，ADR-002）：
// 五角色 + 权限点矩阵为**默认种子**，除超管外角色权限可配置（支持自定义角色）。
// 超管固定：以 `idn_user.admin_role>0` 为准（运维引导 `catcube grant-admin`），隐含全部权限、不可编辑/删除。
// 服务端为唯一权威；反提权（只能授予自身权限子集）与防锁死（保证恒有超管）在此强制。
package rbac

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"catcube/internal/kernel/db"
)

// 角色编码（内置五角色）。
const (
	RoleSuper          = "super"
	RoleOps            = "ops"
	RoleAuditor        = "auditor"
	RoleFinance        = "finance"
	RoleChannelManager = "channel_manager"
)

// 权限点（<module>:<resource>:<action>，只增不改名）。
const (
	PermUserRead       = "governance:user:read"
	PermUserRestrict   = "governance:user:restrict"
	PermModeration     = "content:moderation:decide"
	PermRestore        = "content:restore:decide"
	PermCertReview     = "verify:cert:review"
	PermBadgeSet       = "verify:badge:set"
	PermBroadcast      = "notice:announcement:broadcast"
	PermMemberAdjust   = "membership:member:adjust"
	PermOrderRead      = "trade:order:read"
	PermRefundApprove  = "trade:refund:approve"
	PermCommissionSet  = "channel:commission_rule:set"
	PermOperatorFeeSet = "channel:operator_fee:set"
	PermOperatorReview = "channel:operator:review"
	PermSettleCreate   = "channel:settlement:create"
	PermSettleReview   = "channel:settlement:review"
	PermSettlePay      = "channel:settlement:pay"
	PermExportCreate   = "ops:export:create"
	PermAuditRead      = "ops:audit:read"
	PermSettingsRead   = "ops:settings:read"
	PermSettingsSet    = "ops:settings:set"
	PermJobRun         = "ops:job:run"
	PermDashboardRead  = "ops:dashboard:read"
	PermRBACManage     = "ops:rbac:manage"
	PermOrgManage      = "governance:org:manage"
	// 后台媒体：读取（封面/头像等公共素材）与上传分开授权；
	// 私有材料（绑定 user:<id> 的证件/资质）另需 PermCertReview，见 media.SetPrivateReadGuard。
	PermMediaRead  = "ops:media:read"
	PermMediaWrite = "ops:media:upload"
)

// Role 角色。
type Role struct {
	Code           string   `json:"code"`
	Name           string   `json:"name"`
	Protected      bool     `json:"protected"` // 超管：不可编辑/删除
	Builtin        bool     `json:"builtin"`   // 内置角色：不可删除
	Perms          []string `json:"perms,omitempty"`
	RegionCodes    []string `json:"region_codes,omitempty"`    // 数据范围：多区域（空=不限，D5）
	IncludeSubtree bool     `json:"include_subtree,omitempty"` // 含子区域
}

// PermDef 权限点定义（后台「角色与权限」页展示）。
type PermDef struct {
	Perm  string `json:"perm"`
	Label string `json:"label"`
}

// buildinRoles 内置角色（超管 protected；其余默认权限见 defaultPerms）。
var builtinRoles = []Role{
	{Code: RoleSuper, Name: "超级管理员", Protected: true, Builtin: true},
	{Code: RoleOps, Name: "运营", Builtin: true},
	{Code: RoleAuditor, Name: "审核员", Builtin: true},
	{Code: RoleFinance, Name: "财务", Builtin: true},
	{Code: RoleChannelManager, Name: "渠道经理", Builtin: true},
}

// defaultPerms 默认权限矩阵（decision-checklist-13 §2.2 种子；超管隐含全部，不列）。
var defaultPerms = map[string][]string{
	RoleOps: {
		PermUserRead, PermUserRestrict, PermModeration, PermRestore, PermCertReview, PermBadgeSet, PermBroadcast,
		PermOrderRead, PermCommissionSet, PermOperatorFeeSet, PermExportCreate, PermAuditRead, PermSettingsRead, PermSettingsSet,
		PermJobRun, PermDashboardRead, PermRBACManage, PermOrgManage, PermMediaRead, PermMediaWrite,
	},
	RoleAuditor: {PermUserRead, PermModeration, PermRestore, PermCertReview, PermDashboardRead, PermMediaRead},
	RoleFinance: {
		PermUserRead, PermMemberAdjust, PermOrderRead, PermRefundApprove, PermCommissionSet, PermOperatorFeeSet,
		PermSettleReview, PermSettlePay, PermExportCreate, PermAuditRead, PermDashboardRead, PermMediaRead,
	},
	RoleChannelManager: {
		PermUserRead, PermOperatorReview, PermSettleCreate, PermExportCreate, PermDashboardRead, PermMediaRead,
	},
}

// permLabels 权限点中文名（后台展示）。
var permLabels = map[string]string{
	PermUserRead: "用户查看/检索", PermUserRestrict: "用户封禁/限制",
	PermModeration: "内容审核处置", PermRestore: "恢复上架审核", PermCertReview: "认证审核", PermBadgeSet: "标识配置/授予",
	PermBroadcast: "定向公告", PermMemberAdjust: "会员人工调整", PermOrderRead: "订单查看",
	PermRefundApprove: "订单退款",
	PermCommissionSet: "佣金规则配置", PermOperatorFeeSet: "代理费/保证金口径配置",
	PermOperatorReview: "运营商开户审核", PermSettleCreate: "结算发起", PermSettleReview: "结算复核",
	PermSettlePay: "结算打款", PermExportCreate: "导出中心", PermAuditRead: "审计查询",
	PermSettingsRead: "系统配置查看", PermSettingsSet: "系统配置/特性开关", PermJobRun: "任务重跑/死信重放",
	PermDashboardRead: "看板/埋点", PermRBACManage: "角色与权限管理", PermOrgManage: "组织管理",
	PermMediaRead: "后台媒体读取", PermMediaWrite: "后台媒体上传",
}

// Registry 全部权限点（按定义顺序，稳定）。
func Registry() []PermDef {
	order := []string{
		PermUserRead, PermUserRestrict, PermModeration, PermRestore, PermCertReview, PermBadgeSet, PermBroadcast,
		PermMemberAdjust, PermOrderRead, PermRefundApprove, PermCommissionSet, PermOperatorFeeSet, PermOperatorReview,
		PermSettleCreate, PermSettleReview, PermSettlePay, PermExportCreate, PermAuditRead,
		PermSettingsRead, PermSettingsSet, PermJobRun, PermDashboardRead, PermRBACManage, PermOrgManage,
		PermMediaRead, PermMediaWrite,
	}
	out := make([]PermDef, 0, len(order))
	for _, p := range order {
		out = append(out, PermDef{Perm: p, Label: permLabels[p]})
	}
	return out
}

// PermGrant 一次性权限回填项。
type PermGrant struct{ Role, Perm string }

// BackfillPerms 新增权限点上线时的一次性授予清单：
// 仅当全系统尚无任何角色持有该权限时才授予内置角色，避免覆盖运营后续的权限调整。
func BackfillPerms() []PermGrant {
	return []PermGrant{
		{RoleOps, PermOrgManage},
		{RoleOps, PermMediaWrite},
		{RoleOps, PermMediaRead},
		{RoleAuditor, PermMediaRead},
		{RoleFinance, PermMediaRead},
		{RoleChannelManager, PermMediaRead},
	}
}

// Schema 内核表迁移（p4 §3，ADR-002）。
const Schema = `
CREATE TABLE IF NOT EXISTS sys_admin_user (
	id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	user_id bigint NOT NULL UNIQUE,     -- 关联平台用户（idn_user.id）
	account varchar(64),
	status smallint NOT NULL DEFAULT 1,
	created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS sys_admin_role (
	id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	code varchar(32) NOT NULL UNIQUE,
	name varchar(64) NOT NULL,
	protected boolean NOT NULL DEFAULT false,  -- 超管：不可编辑/删除
	builtin boolean NOT NULL DEFAULT false,    -- 内置：不可删除
	space_id smallint,                          -- 数据范围（门店/区域维度）
	region_code varchar(16),
	created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS sys_admin_user_role (
	user_id bigint NOT NULL,
	role_id bigint NOT NULL,
	PRIMARY KEY (user_id, role_id)
);

CREATE TABLE IF NOT EXISTS sys_admin_role_permission (
	role_id bigint NOT NULL,
	perm varchar(64) NOT NULL,
	PRIMARY KEY (role_id, perm)
);

-- 数据范围（D5/§3.11）：多区域 + 含子区域
ALTER TABLE sys_admin_role ADD COLUMN IF NOT EXISTS region_codes text[];
ALTER TABLE sys_admin_role ADD COLUMN IF NOT EXISTS include_subtree boolean NOT NULL DEFAULT false;

-- 审核员可执行恢复上架审核；已存在的内置角色补授权。
INSERT INTO sys_admin_role_permission (role_id, perm)
SELECT id, 'content:restore:decide' FROM sys_admin_role WHERE code='auditor'
ON CONFLICT DO NOTHING;
`

// Store RBAC 存储与解析。
type Store struct {
	pool *db.Pool

	// 账号鉴权快照缓存：后台每个请求要做 超管/准入/权限点/数据范围 四次判定，
	// 每次都查库会把后台读接口的延迟放大数倍。快照 TTL 见 snapshotTTL，
	// 写路径（角色/权限/范围/分配）会整体失效；绕过 Store 直接改库（grant-admin CLI）最长滞后一个 TTL。
	ttl   time.Duration
	mu    sync.RWMutex
	snaps map[int64]*userSnapshot
}

// snapshotTTL 鉴权快照有效期。
const snapshotTTL = 30 * time.Second

// userSnapshot 一个账号的鉴权快照（一次构建，多次复用）。
type userSnapshot struct {
	super   bool
	isAdmin bool
	perms   []string
	permSet map[string]bool
	codes   []string
	subtree bool
	exp     time.Time
}

// New 构造。
func New(pool *db.Pool) *Store {
	return &Store{pool: pool, ttl: snapshotTTL, snaps: map[int64]*userSnapshot{}}
}

// SetTTL 覆盖快照有效期（0 关闭缓存；测试用）。
func (s *Store) SetTTL(d time.Duration) { s.ttl = d }

// invalidateAll 角色/权限/范围变更后失效全部快照（变更通常影响多个账号）。
func (s *Store) invalidateAll() {
	s.mu.Lock()
	s.snaps = map[int64]*userSnapshot{}
	s.mu.Unlock()
}

// snapshot 取账号鉴权快照（带 TTL 缓存）。
func (s *Store) snapshot(ctx context.Context, userID int64) (*userSnapshot, error) {
	if s.ttl > 0 {
		s.mu.RLock()
		sn, ok := s.snaps[userID]
		s.mu.RUnlock()
		if ok && time.Now().Before(sn.exp) {
			return sn, nil
		}
	}
	sn, err := s.loadSnapshot(ctx, userID)
	if err != nil {
		return nil, err
	}
	if s.ttl > 0 {
		sn.exp = time.Now().Add(s.ttl)
		s.mu.Lock()
		s.snaps[userID] = sn
		s.mu.Unlock()
	}
	return sn, nil
}

// loadSnapshot 一次读取超管标记、角色权限与数据范围：
//   - 超管：idn_user.admin_role>0（引导态），隐含全部权限、不限范围
//   - 普通后台账号：角色权限并集（LEFT JOIN 保留"有角色但无权限"的账号，保证 IsAdmin 语义不变）
func (s *Store) loadSnapshot(ctx context.Context, userID int64) (*userSnapshot, error) {
	var adminRole int16
	// 与旧实现一致：查询失败/账号不存在/非正常状态一律按"非超管"处理
	if err := s.pool.QueryRow(ctx,
		`SELECT admin_role FROM idn_user WHERE id=$1 AND status IN (0,1)`, userID).Scan(&adminRole); err == nil && adminRole > 0 {
		return &userSnapshot{super: true, isAdmin: true, permSet: allPermSet(), perms: allPermList()}, nil
	}

	rows, err := s.pool.Query(ctx, `
		SELECT COALESCE(rp.perm, '')
		FROM sys_admin_user_role ur
		JOIN sys_admin_user au ON au.id=ur.user_id AND au.status=1
		LEFT JOIN sys_admin_role_permission rp ON rp.role_id=ur.role_id
		WHERE au.user_id=$1`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	set := map[string]bool{}
	hasRole := false
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		hasRole = true
		if p != "" {
			set[p] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !hasRole {
		return &userSnapshot{permSet: map[string]bool{}, perms: []string{}}, nil
	}
	codes, subtree, err := s.regionScopeOf(ctx, userID)
	if err != nil {
		return nil, err
	}
	perms := make([]string, 0, len(set))
	for p := range set {
		perms = append(perms, p)
	}
	sort.Strings(perms)
	return &userSnapshot{isAdmin: true, perms: perms, permSet: set, codes: codes, subtree: subtree}, nil
}

// allPermSet / allPermList 超管隐含全部已登记权限点。
func allPermSet() map[string]bool {
	reg := Registry()
	set := make(map[string]bool, len(reg))
	for _, d := range reg {
		set[d.Perm] = true
	}
	return set
}

func allPermList() []string {
	reg := Registry()
	out := make([]string, 0, len(reg))
	for _, d := range reg {
		out = append(out, d.Perm)
	}
	sort.Strings(out)
	return out
}

// Seed 幂等写入内置角色与默认权限：角色首次创建时写默认权限（此后由运营配置，不回填）。
func (s *Store) Seed(ctx context.Context) error {
	for _, r := range builtinRoles {
		tag, err := s.pool.Exec(ctx, `
			INSERT INTO sys_admin_role (code, name, protected, builtin) VALUES ($1,$2,$3,$4)
			ON CONFLICT (code) DO NOTHING`, r.Code, r.Name, r.Protected, r.Builtin)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 || r.Protected {
			continue // 已存在（不覆盖运营修改）；超管不存权限（隐含全部）
		}
		for _, p := range defaultPerms[r.Code] {
			if _, err := s.pool.Exec(ctx, `
				INSERT INTO sys_admin_role_permission (role_id, perm)
				SELECT id, $2 FROM sys_admin_role WHERE code=$1
				ON CONFLICT DO NOTHING`, r.Code, p); err != nil {
				return err
			}
		}
	}
	return nil
}

// IsSuper 是否超管（引导态 `idn_user.admin_role>0`）。
func (s *Store) IsSuper(ctx context.Context, userID int64) (bool, error) {
	sn, err := s.snapshot(ctx, userID)
	if err != nil {
		return false, nil // 与旧实现一致：查询失败按非超管处理
	}
	return sn.super, nil
}

// IsAdmin 后台准入：超管或拥有任一角色。
func (s *Store) IsAdmin(ctx context.Context, userID int64) (bool, error) {
	sn, err := s.snapshot(ctx, userID)
	if err != nil {
		return false, err
	}
	return sn.isAdmin, nil
}

// Perms 用户有效权限（超管=全部；否则角色权限并集，已排序）。
func (s *Store) Perms(ctx context.Context, userID int64) ([]string, error) {
	sn, err := s.snapshot(ctx, userID)
	if err != nil {
		return nil, err
	}
	if len(sn.perms) == 0 {
		return []string{}, nil
	}
	return sn.perms, nil
}

// HasPerm 是否具备某权限（O(1) 查快照，不再每次取全量权限列表再线性遍历）。
func (s *Store) HasPerm(ctx context.Context, userID int64, perm string) (bool, error) {
	sn, err := s.snapshot(ctx, userID)
	if err != nil {
		return false, err
	}
	return sn.permSet[perm], nil
}

// AdminUserIDsWithPerm 拥有某权限点的后台用户（含超级管理员）。
// 供通知类扇出使用：例如"新的认证申请"要通知所有能审认证的人。
func (s *Store) AdminUserIDsWithPerm(ctx context.Context, perm string) ([]int64, error) {
	if perm == "" {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT au.user_id
		  FROM sys_admin_user au
		  JOIN sys_admin_user_role ur ON ur.user_id=au.id
		  JOIN sys_admin_role_permission rp ON rp.role_id=ur.role_id
		 WHERE au.status=1 AND rp.perm=$1
		 GROUP BY au.user_id
		 ORDER BY au.user_id`, perm)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var uid int64
		if err := rows.Scan(&uid); err != nil {
			return nil, err
		}
		out = append(out, uid)
	}
	return out, rows.Err()
}

// Roles 全部角色（含各类权限）。
func (s *Store) Roles(ctx context.Context) ([]Role, error) {
	rows, err := s.pool.Query(ctx, `SELECT code, name, protected, builtin, COALESCE(region_codes,'{}'), include_subtree FROM sys_admin_role ORDER BY protected DESC, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Role
	for rows.Next() {
		var r Role
		if err := rows.Scan(&r.Code, &r.Name, &r.Protected, &r.Builtin, &r.RegionCodes, &r.IncludeSubtree); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Protected {
			continue // 超管隐含全部
		}
		ps, err := s.RolePerms(ctx, out[i].Code)
		if err != nil {
			return nil, err
		}
		out[i].Perms = ps
	}
	return out, nil
}

// RolePerms 角色权限列表。
func (s *Store) RolePerms(ctx context.Context, code string) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT rp.perm FROM sys_admin_role_permission rp
		JOIN sys_admin_role r ON r.id=rp.role_id WHERE r.code=$1 ORDER BY rp.perm`, code)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// roleByCode 取角色（不存在返回 nil, nil）。
func (s *Store) roleByCode(ctx context.Context, code string) (*Role, error) {
	var r Role
	err := s.pool.QueryRow(ctx,
		`SELECT code, name, protected, builtin FROM sys_admin_role WHERE code=$1`, code).
		Scan(&r.Code, &r.Name, &r.Protected, &r.Builtin)
	if err != nil {
		return nil, nil
	}
	return &r, nil
}

// SetRolePerms 设置角色权限（超管不可改；权限点须在注册表内）。
// editorPerms 为操作者权限：非超管只能授予自身权限子集（反提权）。
func (s *Store) SetRolePerms(ctx context.Context, code string, perms []string, editorIsSuper bool, editorPerms []string) error {
	r, err := s.roleByCode(ctx, code)
	if err != nil {
		return err
	}
	if r == nil {
		return fmt.Errorf("角色不存在")
	}
	if r.Protected {
		return fmt.Errorf("超管角色不可修改")
	}
	set := map[string]bool{}
	for _, p := range Registry() {
		set[p.Perm] = true
	}
	own := map[string]bool{}
	for _, p := range editorPerms {
		own[p] = true
	}
	for _, p := range perms {
		if !set[p] {
			return fmt.Errorf("未知权限点: %s", p)
		}
		if !editorIsSuper && !own[p] {
			return fmt.Errorf("反提权：无权授予 %s", p)
		}
	}
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM sys_admin_role_permission WHERE role_id=(SELECT id FROM sys_admin_role WHERE code=$1)`, code); err != nil {
			return err
		}
		for _, p := range perms {
			if _, err := tx.Exec(ctx,
				`INSERT INTO sys_admin_role_permission (role_id, perm) SELECT id, $2 FROM sys_admin_role WHERE code=$1 ON CONFLICT DO NOTHING`,
				code, p); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	s.invalidateAll()
	return nil
}

// CreateRole 创建自定义角色（非内置）。
func (s *Store) CreateRole(ctx context.Context, code, name string) error {
	code = strings.TrimSpace(code)
	name = strings.TrimSpace(name)
	if code == "" || name == "" {
		return fmt.Errorf("角色编码/名称不能为空")
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO sys_admin_role (code, name, protected, builtin) VALUES ($1,$2,false,false)
		ON CONFLICT (code) DO NOTHING`, code, name)
	if err != nil {
		return err
	}
	s.invalidateAll()
	return nil
}

// DeleteRole 删除角色（超管/内置不可删；有在用账号不可删）。
func (s *Store) DeleteRole(ctx context.Context, code string) error {
	r, err := s.roleByCode(ctx, code)
	if err != nil {
		return err
	}
	if r == nil {
		return fmt.Errorf("角色不存在")
	}
	if r.Protected || r.Builtin {
		return fmt.Errorf("内置/超管角色不可删除")
	}
	var n int
	if err := s.pool.QueryRow(ctx, `SELECT count(1) FROM sys_admin_user_role WHERE role_id=(SELECT id FROM sys_admin_role WHERE code=$1)`, code).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("角色仍被 %d 个账号使用", n)
	}
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM sys_admin_role_permission WHERE role_id=(SELECT id FROM sys_admin_role WHERE code=$1)`, code); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM sys_admin_role WHERE code=$1`, code)
		return err
	}); err != nil {
		return err
	}
	s.invalidateAll()
	return nil
}

// AssignRoles 设置账号角色（替换式）。反提权：非超管只能分配权限不超出自身的角色。
// 防锁死：不得使系统失去全部 rbac:manage 持有者（超管身份不因分配丢失）。
func (s *Store) AssignRoles(ctx context.Context, userID int64, codes []string, editorIsSuper bool, editorPerms []string) error {
	own := map[string]bool{}
	for _, p := range editorPerms {
		own[p] = true
	}
	for _, c := range codes {
		r, err := s.roleByCode(ctx, c)
		if err != nil {
			return err
		}
		if r == nil {
			return fmt.Errorf("角色不存在: %s", c)
		}
		if !editorIsSuper && !r.Protected {
			perms, err := s.RolePerms(ctx, c)
			if err != nil {
				return err
			}
			for _, p := range perms {
				if !own[p] {
					return fmt.Errorf("反提权：无权分配含 %s 的角色", p)
				}
			}
		}
	}
	// 目标用户是否超管（引导态）：超管身份不因角色分配而失去
	super, _ := s.IsSuper(ctx, userID)
	if !super {
		// 变更后是否仍有 rbac:manage 持有者
		keep := false
		for _, c := range codes {
			perms, err := s.RolePerms(ctx, c)
			if err != nil {
				return err
			}
			for _, p := range perms {
				if p == PermRBACManage {
					keep = true
				}
			}
		}
		if !keep {
			n, err := s.countRBACHolders(ctx, userID)
			if err != nil {
				return err
			}
			if n == 0 {
				return fmt.Errorf("防锁死：必须保留至少一个具备 %s 的账号", PermRBACManage)
			}
		}
	}
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		var adminID int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO sys_admin_user (user_id, status) VALUES ($1,1)
			ON CONFLICT (user_id) DO UPDATE SET status=1 RETURNING id`, userID).Scan(&adminID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sys_admin_user_role WHERE user_id=$1`, adminID); err != nil {
			return err
		}
		for _, c := range codes {
			if _, err := tx.Exec(ctx, `
				INSERT INTO sys_admin_user_role (user_id, role_id)
				SELECT $1, id FROM sys_admin_role WHERE code=$2 ON CONFLICT DO NOTHING`, adminID, c); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	s.invalidateAll()
	return nil
}

// AdminRoles 某账号当前角色编码。
func (s *Store) AdminRoles(ctx context.Context, userID int64) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT r.code FROM sys_admin_user_role ur
		JOIN sys_admin_user au ON au.id=ur.user_id
		JOIN sys_admin_role r ON r.id=ur.role_id
		WHERE au.user_id=$1 ORDER BY r.code`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// countSuperAdmins 超管数量。
func (s *Store) countSuperAdmins(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(1) FROM idn_user WHERE admin_role>0`).Scan(&n)
	return n, err
}

// countRBACHolders 除 excluding 外，仍持有 rbac:manage 的账号数（超管计入）。
func (s *Store) countRBACHolders(ctx context.Context, excluding int64) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT count(DISTINCT au.user_id) FROM sys_admin_user_role ur
		JOIN sys_admin_user au ON au.id=ur.user_id AND au.status=1
		JOIN sys_admin_role_permission rp ON rp.role_id=ur.role_id
		WHERE rp.perm=$1 AND au.user_id<>$2`, PermRBACManage, excluding).Scan(&n)
	if err != nil {
		return 0, err
	}
	supers, err := s.countSuperAdmins(ctx)
	if err != nil {
		return 0, err
	}
	return n + supers, nil
}

// modulePermPrefixes 模块 → 能让该模块菜单可见的权限前缀。
//
// 权限是按"管理面"命名的，不等于模块名：例如用户/组织治理落在 governance:*，
// 内容审核落在 content:*，认证落在 verify:*。用"权限前缀 == 模块名"推导可见性，
// 会让只持有 governance:*/verify:* 的非超管丢失用户、组织、认证等菜单（L-2）。
var modulePermPrefixes = map[string][]string{
	"content":    {"content"},
	"trust":      {"content", "trust", "governance"},
	"verify":     {"verify", "governance", "content"},
	"identity":   {"identity", "governance", "ops"},
	"profile":    {"profile", "governance"},
	"trade":      {"trade", "membership"},
	"membership": {"membership", "trade"},
	"cube":       {"cube"},
	"circle":     {"circle"},
	"channel":    {"channel", "ops"},
	"ops":        {"ops", "governance", "channel", "notice"},
	"notice":     {"notice", "ops"},
	"ai":         {"ai", "ops"},
	"dict":       {"content", "ops"},
	"discovery":  {"discovery", "content"},
}

// ModuleVisible 该主体是否能看到某模块的菜单（持有任一相关权限即可）。
// 未登记的模块退化为"同名权限前缀"，保持向后兼容。
func ModuleVisible(module string, permSet map[string]bool) bool {
	prefixes, ok := modulePermPrefixes[module]
	if !ok {
		prefixes = []string{module}
	}
	for _, pre := range prefixes {
		if permSet[pre] {
			return true
		}
		for p := range permSet {
			if strings.HasPrefix(p, pre+":") {
				return true
			}
		}
	}
	return false
}

// VisibleModules 可见模块集合（超管=全部；否则按 modulePermPrefixes 推导）。
// Deprecated: 菜单可见性请用 ModuleVisible（按菜单项判定，支持模块名与权限前缀不一致的情况）。
func VisibleModules(perms []string) map[string]bool {
	permSet := make(map[string]bool, len(perms))
	for _, p := range perms {
		permSet[p] = true
	}
	mods := map[string]bool{}
	for m := range modulePermPrefixes {
		if ModuleVisible(m, permSet) {
			mods[m] = true
		}
	}
	return mods
}

// SetRoleScope 设置角色数据范围（多区域 + 含子区域；超管不可改，D5/§3.11）。
func (s *Store) SetRoleScope(ctx context.Context, code string, regionCodes []string, includeSubtree bool) error {
	r, err := s.roleByCode(ctx, code)
	if err != nil {
		return err
	}
	if r == nil {
		return fmt.Errorf("角色不存在")
	}
	if r.Protected {
		return fmt.Errorf("超管角色不可修改")
	}
	clean := make([]string, 0, len(regionCodes))
	for _, c := range regionCodes {
		if c = strings.TrimSpace(c); c != "" {
			clean = append(clean, c)
		}
	}
	_, err = s.pool.Exec(ctx,
		`UPDATE sys_admin_role SET region_codes=$2, include_subtree=$3 WHERE code=$1`,
		code, clean, includeSubtree)
	if err != nil {
		return err
	}
	s.invalidateAll()
	return nil
}

// RegionScope 用户数据范围：超管不限（返回空）；否则为其各角色区域并集 + 是否含子区域。
func (s *Store) RegionScope(ctx context.Context, userID int64) ([]string, bool, error) {
	sn, err := s.snapshot(ctx, userID)
	if err != nil {
		return nil, false, err
	}
	if sn.super || len(sn.codes) == 0 {
		return nil, sn.subtree, nil
	}
	return sn.codes, sn.subtree, nil
}

// regionScopeOf 直查角色区域（供快照构建；不递归回快照）。
func (s *Store) regionScopeOf(ctx context.Context, userID int64) ([]string, bool, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT COALESCE(r.region_codes,'{}'), r.include_subtree FROM sys_admin_user_role ur
		JOIN sys_admin_user au ON au.id=ur.user_id AND au.status=1
		JOIN sys_admin_role r ON r.id=ur.role_id
		WHERE au.user_id=$1`, userID)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	set := map[string]bool{}
	subtree := false
	for rows.Next() {
		var rc []string
		var sub bool
		if err := rows.Scan(&rc, &sub); err != nil {
			return nil, false, err
		}
		for _, c := range rc {
			if c != "" {
				set[c] = true
			}
		}
		subtree = subtree || sub
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	out := make([]string, 0, len(set))
	for c := range set {
		out = append(out, c)
	}
	sort.Strings(out)
	return out, subtree, nil
}

// RegionAllowed 区域是否在范围内：未限定（regions 为空）= 不限；含子区域时按行政区划前缀匹配。
func RegionAllowed(regions []string, subtree bool, region string) bool {
	if len(regions) == 0 {
		return true
	}
	for _, n := range regions {
		if region == n {
			return true
		}
		if subtree && regionWithin(region, n) {
			return true
		}
	}
	return false
}

// regionWithin 行政区划层级判定：去尾零取前缀（省 110000→11，市 110100→1101），子区域以其为前缀。
func regionWithin(region, node string) bool {
	base := strings.TrimRight(node, "0")
	if base == "" {
		return region == node
	}
	return strings.HasPrefix(region, base)
}
