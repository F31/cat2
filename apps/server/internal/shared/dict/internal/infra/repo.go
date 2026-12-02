// Package infra dict 仓储实现（PG，dct_ 前缀）。
package infra

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"catcube/internal/kernel/db"
	"catcube/internal/shared/dict/contract"
)

// Repo PG 仓储。
type Repo struct{ pool *db.Pool }

func NewRepo(pool *db.Pool) *Repo { return &Repo{pool: pool} }

func (r *Repo) Options(ctx context.Context, dimension string) ([]contract.Option, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT dimension, code, label, COALESCE(parent_code,''), sort, status=1
		 FROM dct_taxonomy_option WHERE dimension=$1 ORDER BY sort, code`, dimension)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []contract.Option
	for rows.Next() {
		var o contract.Option
		if err := rows.Scan(&o.Dimension, &o.Code, &o.Label, &o.ParentCode, &o.Sort, &o.Enabled); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// NamesByCodes 按编码批量取名称（前端首屏批量化：一次请求解析整屏字典码）。
func (r *Repo) NamesByCodes(ctx context.Context, dimension string, codes []string) (map[string]string, error) {
	out := make(map[string]string, len(codes))
	if len(codes) == 0 {
		return out, nil
	}
	rows, err := r.pool.Query(ctx,
		`SELECT code, label FROM dct_taxonomy_option
		  WHERE dimension=$1 AND code = ANY($2) AND status=1`, dimension, codes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var code, label string
		if err := rows.Scan(&code, &label); err != nil {
			return nil, err
		}
		out[code] = label
	}
	return out, rows.Err()
}

func (r *Repo) Resolve(ctx context.Context, code string) (contract.Option, error) {
	var o contract.Option
	err := r.pool.QueryRow(ctx,
		`SELECT dimension, code, label, COALESCE(parent_code,''), sort, status=1
		 FROM dct_taxonomy_option WHERE code=$1`, code).
		Scan(&o.Dimension, &o.Code, &o.Label, &o.ParentCode, &o.Sort, &o.Enabled)
	return o, err
}

// UpdateOption 后台编辑字典选项（名称/排序/启用状态）。
func (r *Repo) UpdateOption(ctx context.Context, code, label string, sort int, enabled bool) error {
	status := 0
	if enabled {
		status = 1
	}
	_, err := r.pool.Exec(ctx,
		`UPDATE dct_taxonomy_option SET label=$2, sort=$3, status=$4, updated_at=now() WHERE code=$1`,
		code, label, sort, status)
	return err
}

// FieldDefs 字段池。
func (r *Repo) FieldDefs(ctx context.Context) ([]contract.FieldDef, error) {
	rows, err := r.pool.Query(ctx, `SELECT field, label, value_type FROM dct_field_def ORDER BY field`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []contract.FieldDef
	for rows.Next() {
		var d contract.FieldDef
		if err := rows.Scan(&d.Field, &d.Label, &d.ValueType); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// FieldTemplateFields 读取某主体类型的模板字段声明 [{field,required,sort}]。
func (r *Repo) FieldTemplateFields(ctx context.Context, subjectTypeCode string) ([]byte, error) {
	var raw []byte
	err := r.pool.QueryRow(ctx, `SELECT fields FROM dct_field_template WHERE name=$1`, subjectTypeCode).Scan(&raw)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return raw, nil
}

func (r *Repo) SubjectTypes(ctx context.Context) ([]contract.SubjectType, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT code, name, COALESCE(icon_file_id,0), can_publish, home_visible, sort, status=1
		 FROM dct_subject_type ORDER BY sort, code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []contract.SubjectType
	for rows.Next() {
		var t contract.SubjectType
		if err := rows.Scan(&t.Code, &t.Name, &t.IconFileID, &t.CanPublish, &t.HomeVisible, &t.Sort, &t.Enabled); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
