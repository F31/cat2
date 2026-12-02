// Package dict 共享业务域模块：taxonomy 选项、主体类型配置、画像字段模板、TagSet 校验。
// 只依赖 L0/L1，不得依赖任何业务模块。
package dict

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"catcube/internal/kernel/db"
	"catcube/internal/kernel/module"
	"catcube/internal/shared/dict/contract"
	"catcube/internal/shared/dict/internal/app"
	"catcube/internal/shared/dict/internal/infra"
)

// Module dict 模块。
type Module struct {
	pool     *db.Pool
	svc      *app.Service
	authUser func(ctx context.Context, token string) (int64, error)
}

// New 由装配根注入数据库池（服务即时构造，Facade 早于 Register 可用）。
func New(pool *db.Pool, authUser func(ctx context.Context, token string) (int64, error)) *Module {
	return &Module{pool: pool, svc: app.NewService(infra.NewRepo(pool)), authUser: authUser}
}

func (m *Module) Name() string        { return "dict" }
func (m *Module) Rank() module.Rank   { return module.RankShared }
func (m *Module) DependsOn() []string { return nil }

// Facade 对外契约（其他模块经此调用）。
func (m *Module) Facade() contract.Facade { return m.svc }

// Register 注册路由与配置。
func (m *Module) Register(r *module.Registry) error {
	r.Routes = append(r.Routes,
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/dict/options", Handler: m.handleOptions},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/dict/{dimension}", Handler: m.handleListDict},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/dict/{dimension}/names", Handler: m.handleDictNames},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/dict/{dimension}/recent", Handler: m.auth(m.handleRecentGet)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/dict/{dimension}/recent", Handler: m.auth(m.handleRecentTouch)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/dict/subject-types", Handler: m.handleSubjectTypes},
		module.Route{Method: http.MethodPut, Path: "/api/admin/v1/dict/options/{code}", Handler: m.auth(m.handleUpdateOption)},
	)
	return nil
}

// Migrations 本模块迁移（按 DependsOn 拓扑由内核迁移器执行）。
func (m *Module) Migrations() string { return migrations }

// Seed 幂等导入 contracts/seeds/dict 目录下的字典种子（seed 子命令调用）。
func (m *Module) Seed(ctx context.Context, dir string) (int, error) {
	return infra.NewRepo(m.pool).ImportSeeds(ctx, dir)
}

// handleDictNames 批量解析字典码 → 名称（GET /dict/{dimension}/names?codes=a,b,c）。
// 首屏列表一次请求解析整屏标签，避免每张卡按 code 逐条请求（弱网下曾达 40~80 次）。
func (m *Module) handleDictNames(w http.ResponseWriter, req *http.Request) {
	dimension := req.PathValue("dimension")
	raw := strings.TrimSpace(req.URL.Query().Get("codes"))
	if dimension == "" || raw == "" {
		writeJSON(w, map[string]any{"names": map[string]string{}}, nil)
		return
	}
	parts := strings.Split(raw, ",")
	codes := make([]string, 0, len(parts))
	seen := make(map[string]bool, len(parts))
	for _, p := range parts {
		c := strings.TrimSpace(p)
		if c == "" || seen[c] || len(c) > 64 {
			continue
		}
		seen[c] = true
		codes = append(codes, c)
		if len(codes) >= 200 { // 单次上限，防止超长 URL 与误用
			break
		}
	}
	names, err := m.svc.NamesByCodes(req.Context(), dimension, codes)
	if err != nil {
		writeJSON(w, nil, err)
		return
	}
	writeJSON(w, map[string]any{"names": names}, nil)
}

func (m *Module) handleOptions(w http.ResponseWriter, req *http.Request) {
	opts, err := m.svc.Options(req.Context(), req.URL.Query().Get("dimension"))
	writeJSON(w, opts, err)
}

func (m *Module) handleSubjectTypes(w http.ResponseWriter, req *http.Request) {
	ts, err := m.svc.SubjectTypes(req.Context())
	writeJSON(w, ts, err)
}

func (m *Module) handleUpdateOption(w http.ResponseWriter, req *http.Request) {
	code := req.PathValue("code")
	var body struct {
		Label   string `json:"label"`
		Sort    int    `json:"sort"`
		Enabled bool   `json:"enabled"`
	}
	if code == "" || json.NewDecoder(req.Body).Decode(&body) != nil || strings.TrimSpace(body.Label) == "" {
		writeErrJSON(w, http.StatusBadRequest, 1, "参数错误")
		return
	}
	if err := m.svc.UpdateOption(req.Context(), code, strings.TrimSpace(body.Label), body.Sort, body.Enabled); err != nil {
		writeErrJSON(w, http.StatusInternalServerError, 9, "保存失败")
		return
	}
	writeJSON(w, map[string]any{"saved": true}, nil)
}

// handleListDict 小程序字典选择器：/dict/{dimension}?parent_code=...
// 返回契约 DictItem（name/parent_code），与后台 /dict/options 的 label 结构分开。
func (m *Module) handleListDict(w http.ResponseWriter, req *http.Request) {
	dimension := req.PathValue("dimension")
	parent := req.URL.Query().Get("parent_code")
	q := strings.ToLower(strings.TrimSpace(req.URL.Query().Get("q")))
	type item struct {
		Code        string `json:"code"`
		Name        string `json:"name"`
		ParentCode  string `json:"parent_code,omitempty"`
		Sort        int    `json:"sort"`
		HasChildren bool   `json:"has_children,omitempty"`
	}
	if dimension == "subject_type" {
		ts, err := m.svc.SubjectTypes(req.Context())
		if err != nil {
			writeJSON(w, nil, err)
			return
		}
		items := make([]item, 0, len(ts))
		for _, t := range ts {
			if !t.Enabled || (parent != "" && t.Code != parent) {
				continue
			}
			if q != "" && !strings.Contains(strings.ToLower(t.Name), q) && !strings.Contains(strings.ToLower(t.Code), q) {
				continue
			}
			items = append(items, item{Code: t.Code, Name: t.Name, Sort: t.Sort})
		}
		writeJSON(w, map[string]any{"items": items}, nil)
		return
	}
	opts, err := m.svc.Options(req.Context(), dimension)
	if err != nil {
		writeJSON(w, nil, err)
		return
	}
	// 预计算是否有子级：前端据此显示“展开下一级”
	hasChild := make(map[string]bool, len(opts))
	for _, o := range opts {
		if o.ParentCode != "" {
			hasChild[o.ParentCode] = true
		}
	}
	items := make([]item, 0, len(opts))
	for _, o := range opts {
		if q != "" {
			// 搜索：跨层级匹配名称/编码（可叠加 parent_code 限定范围），最多 80 条
			if !strings.Contains(strings.ToLower(o.Label), q) && !strings.Contains(strings.ToLower(o.Code), q) {
				continue
			}
			if parent != "" && o.ParentCode != parent {
				continue
			}
		} else if parent != "" {
			if o.ParentCode != parent {
				continue
			}
		} else if o.ParentCode != "" {
			// 未指定父级：只返回根节点（避免一次性平铺几千条）
			continue
		}
		items = append(items, item{Code: o.Code, Name: o.Label, ParentCode: o.ParentCode,
			Sort: o.Sort, HasChildren: hasChild[o.Code]})
		if q != "" && len(items) >= 80 {
			break
		}
	}
	writeJSON(w, map[string]any{"items": items}, nil)
}

type recentCtxKey struct{}

func userIDFrom(ctx context.Context) int64 {
	if v, ok := ctx.Value(recentCtxKey{}).(int64); ok {
		return v
	}
	return 0
}

func writeErrJSON(w http.ResponseWriter, status, code int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "message": message})
}

// auth 需要登录的字典接口（最近使用）。
func (m *Module) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		h := req.Header.Get("Authorization")
		if m.authUser == nil || !strings.HasPrefix(h, "Bearer ") {
			writeErrJSON(w, http.StatusUnauthorized, 2, "未登录")
			return
		}
		uid, err := m.authUser(req.Context(), strings.TrimPrefix(h, "Bearer "))
		if err != nil || uid <= 0 {
			writeErrJSON(w, http.StatusUnauthorized, 2, "未登录")
			return
		}
		next(w, req.WithContext(context.WithValue(req.Context(), recentCtxKey{}, uid)))
	}
}

func (m *Module) recentItems(ctx context.Context, userID int64, dimension string) ([]map[string]any, error) {
	rows, err := m.pool.Query(ctx, `
		SELECT code, name FROM dct_user_recent
		 WHERE user_id=$1 AND dimension=$2
		 ORDER BY use_count DESC, last_used_at DESC LIMIT 3`, userID, dimension)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]map[string]any, 0, 3)
	for rows.Next() {
		var code, name string
		if err := rows.Scan(&code, &name); err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"code": code, "name": name})
	}
	return items, rows.Err()
}

// handleRecentGet 当前用户某维度的最近使用 Top3（跨设备）。
func (m *Module) handleRecentGet(w http.ResponseWriter, req *http.Request) {
	dimension := req.PathValue("dimension")
	items, err := m.recentItems(req.Context(), userIDFrom(req.Context()), dimension)
	writeJSON(w, map[string]any{"items": items}, err)
}

// handleRecentTouch 记录一次使用（前端选定后调用），返回更新后的 Top3。
func (m *Module) handleRecentTouch(w http.ResponseWriter, req *http.Request) {
	dimension := req.PathValue("dimension")
	userID := userIDFrom(req.Context())
	var body struct {
		Codes []string `json:"codes"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil || len(body.Codes) == 0 {
		writeErrJSON(w, http.StatusBadRequest, 1, "参数错误")
		return
	}
	if len(body.Codes) > 10 {
		body.Codes = body.Codes[:10]
	}
	for _, code := range body.Codes {
		code = strings.TrimSpace(code)
		if code == "" {
			continue
		}
		if _, err := m.pool.Exec(req.Context(), `
			INSERT INTO dct_user_recent (user_id, dimension, code, name, use_count, last_used_at)
			SELECT $1, $2, o.code, o.label, 1, now()
			  FROM dct_taxonomy_option o
			 WHERE o.dimension=$2 AND o.code=$3
			ON CONFLICT (user_id, dimension, code)
			DO UPDATE SET use_count=dct_user_recent.use_count+1,
			              last_used_at=now(),
			              name=EXCLUDED.name`, userID, dimension, code); err != nil {
			writeErrJSON(w, http.StatusInternalServerError, 9, "服务错误")
			return
		}
	}
	items, err := m.recentItems(req.Context(), userID, dimension)
	writeJSON(w, map[string]any{"items": items}, err)
}

func writeJSON(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 9, "message": "服务错误"})
		return
	}
	// 统一信封（contracts/openapi/mp.yaml）：code/message/data；request_id 由 obs 中间件补
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "ok", "data": v})
}
