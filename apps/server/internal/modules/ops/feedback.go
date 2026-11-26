package ops

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"catcube/internal/kernel/audit"
	"catcube/pkg/ids"
)

var feedbackCategories = map[string]string{
	"bug":        "故障/Bug",
	"feature":    "功能需求",
	"experience": "体验建议",
	"other":      "其他",
}

const (
	feedbackStatusPending  = 0
	feedbackStatusDoing    = 1
	feedbackStatusResolved = 2
	feedbackStatusClosed   = 3
)

type feedbackItem struct {
	ID           int64     `json:"id,string"`
	UserID       int64     `json:"user_id,string"`
	Category     string    `json:"category"`
	Content      string    `json:"content"`
	Contact      string    `json:"contact,omitempty"`
	ImageFileIDs []string  `json:"image_file_ids,omitempty"`
	Status       int16     `json:"status"`
	Reply        string    `json:"reply,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func scanFeedback(rows pgx.Rows) ([]feedbackItem, error) {
	out := make([]feedbackItem, 0)
	for rows.Next() {
		var it feedbackItem
		var images []byte
		if err := rows.Scan(&it.ID, &it.UserID, &it.Category, &it.Content, &it.Contact,
			&images, &it.Status, &it.Reply, &it.CreatedAt, &it.UpdatedAt); err != nil {
			return nil, err
		}
		if len(images) > 0 {
			_ = json.Unmarshal(images, &it.ImageFileIDs)
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// parseImageIDs 接受字符串或数字形式的文件 ID（uint64 避免 JS 精度丢失）。
func parseImageIDs(raws []json.RawMessage) ([]string, error) {
	out := make([]string, 0, len(raws))
	for _, raw := range raws {
		s := strings.Trim(strings.TrimSpace(string(raw)), `"`)
		if _, err := strconv.ParseUint(s, 10, 64); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// handleFeedbackCreate 用户提交反馈（Bug/需求/体验/其他）。
func (m *Module) handleFeedbackCreate(w http.ResponseWriter, req *http.Request) {
	uid := userIDFrom(req.Context())
	var body struct {
		Category     string            `json:"category"`
		Content      string            `json:"content"`
		Contact      string            `json:"contact"`
		ImageFileIDs []json.RawMessage `json:"image_file_ids"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeErr(w, 1, "参数错误")
		return
	}
	category := strings.TrimSpace(body.Category)
	content := strings.TrimSpace(body.Content)
	contact := strings.TrimSpace(body.Contact)
	imageIDs, err := parseImageIDs(body.ImageFileIDs)
	if err != nil {
		writeErr(w, 1, "图片参数错误")
		return
	}
	if len(imageIDs) > 3 {
		writeErr(w, 1, "最多上传 3 张图片")
		return
	}
	if _, ok := feedbackCategories[category]; !ok {
		writeErr(w, 1, "反馈分类不正确")
		return
	}
	if n := utf8.RuneCountInString(content); n < 5 || n > 1000 {
		writeErr(w, 1, "反馈内容需 5–1000 字")
		return
	}
	if len(contact) > 64 {
		writeErr(w, 1, "联系方式过长")
		return
	}
	var today int
	_ = m.deps.Pool.QueryRow(req.Context(), `
		SELECT count(1) FROM ops_feedback
		 WHERE user_id=$1 AND created_at >= date_trunc('day', now())`, uid).Scan(&today)
	if today >= 20 {
		writeErr(w, 429, "今日反馈次数已达上限")
		return
	}
	it := feedbackItem{
		ID: int64(ids.New()), UserID: uid, Category: category, Content: content,
		Contact: contact, ImageFileIDs: imageIDs, Status: feedbackStatusPending,
	}
	imageJSON, _ := json.Marshal(it.ImageFileIDs)
	if err := m.deps.Pool.QueryRow(req.Context(), `
		INSERT INTO ops_feedback (id, user_id, category, content, contact, image_file_ids, status, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6::jsonb,0,now(),now())
		RETURNING created_at, updated_at`, it.ID, uid, category, content, contact, string(imageJSON)).
		Scan(&it.CreatedAt, &it.UpdatedAt); err != nil {
		logErr("feedback create", err)
		writeErr(w, 9, "提交失败，请稍后重试")
		return
	}
	writeData(w, it)
}

// handleFeedbackMine 我的反馈列表。
func (m *Module) handleFeedbackMine(w http.ResponseWriter, req *http.Request) {
	rows, err := m.deps.Pool.Query(req.Context(), `
		SELECT id, user_id, category, content, COALESCE(contact,''), COALESCE(image_file_ids,'[]'::jsonb), status,
		       COALESCE(reply,''), created_at, updated_at
		  FROM ops_feedback WHERE user_id=$1
		 ORDER BY created_at DESC LIMIT 50`, userIDFrom(req.Context()))
	if err != nil {
		writeErr(w, 9, "服务错误")
		return
	}
	defer rows.Close()
	items, err := scanFeedback(rows)
	if err != nil {
		writeErr(w, 9, "服务错误")
		return
	}
	writeData(w, map[string]any{"items": items})
}

// handleAdminFeedbackList 后台反馈列表（按状态/分类筛选）。
func (m *Module) handleAdminFeedbackList(w http.ResponseWriter, req *http.Request) {
	q := req.URL.Query()
	status := strings.TrimSpace(q.Get("status"))
	category := strings.TrimSpace(q.Get("category"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	args := make([]any, 0, 3)
	where := "WHERE 1=1"
	if status != "" {
		if v, err := strconv.Atoi(status); err == nil {
			args = append(args, v)
			where += " AND status=$" + strconv.Itoa(len(args))
		}
	}
	if category != "" {
		args = append(args, category)
		where += " AND category=$" + strconv.Itoa(len(args))
	}
	args = append(args, limit)
	rows, err := m.deps.Pool.Query(req.Context(), `
		SELECT id, user_id, category, content, COALESCE(contact,''), COALESCE(image_file_ids,'[]'::jsonb), status,
		       COALESCE(reply,''), created_at, updated_at
		  FROM ops_feedback `+where+`
		 ORDER BY created_at DESC LIMIT $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		writeErr(w, 9, "服务错误")
		return
	}
	defer rows.Close()
	items, err := scanFeedback(rows)
	if err != nil {
		writeErr(w, 9, "服务错误")
		return
	}
	writeData(w, map[string]any{"items": items})
}

// handleAdminFeedbackCreate 后台新增用户反馈（可代用户录入）。
func (m *Module) handleAdminFeedbackCreate(w http.ResponseWriter, req *http.Request) {
	var body struct {
		UserID       string            `json:"user_id"`
		Category     string            `json:"category"`
		Content      string            `json:"content"`
		Contact      string            `json:"contact"`
		ImageFileIDs []json.RawMessage `json:"image_file_ids"`
		Status       int16             `json:"status"`
		Reply        string            `json:"reply"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeErr(w, 1, "参数错误")
		return
	}
	uid, err := strconv.ParseInt(strings.TrimSpace(body.UserID), 10, 64)
	if err != nil || uid <= 0 {
		// 后台未传用户时默认当前登录管理员
		uid = userIDFrom(req.Context())
	}
	if uid <= 0 {
		writeErr(w, 1, "请选择用户")
		return
	}
	category := strings.TrimSpace(body.Category)
	content := strings.TrimSpace(body.Content)
	contact := strings.TrimSpace(body.Contact)
	reply := strings.TrimSpace(body.Reply)
	imageIDs, err := parseImageIDs(body.ImageFileIDs)
	if err != nil || len(imageIDs) > 3 {
		writeErr(w, 1, "图片参数错误（最多 3 张）")
		return
	}
	if _, ok := feedbackCategories[category]; !ok {
		writeErr(w, 1, "反馈分类不正确")
		return
	}
	if n := utf8.RuneCountInString(content); n < 5 || n > 1000 {
		writeErr(w, 1, "反馈内容需 5–1000 字")
		return
	}
	if len(contact) > 64 {
		writeErr(w, 1, "联系方式过长")
		return
	}
	if body.Status < 0 || body.Status > 3 || utf8.RuneCountInString(reply) > 1000 {
		writeErr(w, 1, "状态或回复不合法")
		return
	}
	// 管理员后台代录时允许使用管理员账号 ID（不在 idn_user 也允许）。
	it := feedbackItem{
		ID: int64(ids.New()), UserID: uid, Category: category, Content: content,
		Contact: contact, ImageFileIDs: imageIDs, Status: body.Status, Reply: reply,
	}
	imageJSON, _ := json.Marshal(it.ImageFileIDs)
	if err := m.deps.Pool.QueryRow(req.Context(), `
		INSERT INTO ops_feedback (id, user_id, category, content, contact, image_file_ids, status, reply, handled_by, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7,$8,$9,now(),now())
		RETURNING created_at, updated_at`, it.ID, uid, category, content, contact, string(imageJSON),
		body.Status, reply, userIDFrom(req.Context())).Scan(&it.CreatedAt, &it.UpdatedAt); err != nil {
		logErr("admin feedback create", err)
		writeErr(w, 9, "新增失败")
		return
	}
	if m.deps.Audit != nil {
		_ = m.deps.Audit.Record(req.Context(), nil, audit.Entry{
			ActorID: userIDFrom(req.Context()), ActorType: audit.ActorAdmin, Channel: "admin",
			Action: "ops:feedback:create", TargetRef: `{"type":"feedback","id":"` + strconv.FormatInt(it.ID, 10) + `"}`,
			Result: audit.ResultOK, IP: audit.ClientIP(req), RequestID: audit.RequestIDOf(req.Context()),
		})
	}
	writeData(w, it)
}

// handleAdminFeedbackUpdate 处理反馈：更新状态 + 回复。
func (m *Module) handleAdminFeedbackUpdate(w http.ResponseWriter, req *http.Request) {
	id, err := strconv.ParseInt(req.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		writeErr(w, 1, "参数错误")
		return
	}
	var body struct {
		Status       int16             `json:"status"`
		Reply        string            `json:"reply"`
		Category     string            `json:"category"`
		Content      string            `json:"content"`
		Contact      *string           `json:"contact"`
		ImageFileIDs []json.RawMessage `json:"image_file_ids"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeErr(w, 1, "参数错误")
		return
	}
	if body.Status < 0 || body.Status > 3 {
		writeErr(w, 1, "状态不正确")
		return
	}
	reply := strings.TrimSpace(body.Reply)
	if utf8.RuneCountInString(reply) > 1000 {
		writeErr(w, 1, "回复内容过长")
		return
	}
	op := userIDFrom(req.Context())
	var before feedbackItem
	var beforeImages []byte
	if err := m.deps.Pool.QueryRow(req.Context(), `
		SELECT id, user_id, category, content, COALESCE(contact,''), COALESCE(image_file_ids,'[]'::jsonb), status,
		       COALESCE(reply,''), created_at, updated_at
		  FROM ops_feedback WHERE id=$1`, id).
		Scan(&before.ID, &before.UserID, &before.Category, &before.Content, &before.Contact,
			&beforeImages, &before.Status, &before.Reply, &before.CreatedAt, &before.UpdatedAt); err != nil {
		writeErr(w, 404, "反馈不存在")
		return
	}
	if len(beforeImages) > 0 {
		_ = json.Unmarshal(beforeImages, &before.ImageFileIDs)
	}
	category := before.Category
	if v := strings.TrimSpace(body.Category); v != "" {
		if _, ok := feedbackCategories[v]; !ok {
			writeErr(w, 1, "反馈分类不正确")
			return
		}
		category = v
	}
	content := before.Content
	if v := strings.TrimSpace(body.Content); v != "" {
		if n := utf8.RuneCountInString(v); n < 5 || n > 1000 {
			writeErr(w, 1, "反馈内容需 5–1000 字")
			return
		}
		content = v
	}
	contact := before.Contact
	if body.Contact != nil {
		contact = strings.TrimSpace(*body.Contact)
		if len(contact) > 64 {
			writeErr(w, 1, "联系方式过长")
			return
		}
	}
	images := before.ImageFileIDs
	if body.ImageFileIDs != nil {
		ids, perr := parseImageIDs(body.ImageFileIDs)
		if perr != nil || len(ids) > 3 {
			writeErr(w, 1, "图片参数错误（最多 3 张）")
			return
		}
		images = ids
	}
	imageJSON, _ := json.Marshal(images)
	if _, err := m.deps.Pool.Exec(req.Context(), `
		UPDATE ops_feedback SET status=$2, reply=$3, category=$5, content=$6, contact=$7,
		       image_file_ids=$8::jsonb, handled_by=$4, updated_at=now() WHERE id=$1`,
		id, body.Status, reply, op, category, content, contact, string(imageJSON)); err != nil {
		writeErr(w, 9, "保存失败")
		return
	}
	if m.deps.Audit != nil {
		_ = m.deps.Audit.Record(req.Context(), nil, audit.Entry{
			ActorID: op, ActorType: audit.ActorAdmin, Channel: "admin",
			Action: "ops:feedback:handle", TargetRef: `{"type":"feedback","id":"` + strconv.FormatInt(id, 10) + `"}`,
			Detail: audit.Change{Before: map[string]any{"status": before.Status, "reply": before.Reply},
				After: map[string]any{"status": body.Status, "reply": reply}}.Snapshot("反馈处理"),
			Result: audit.ResultOK, IP: audit.ClientIP(req), RequestID: audit.RequestIDOf(req.Context()),
		})
	}
	writeData(w, map[string]any{"saved": true})
}
