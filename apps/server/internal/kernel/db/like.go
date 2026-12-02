package db

import "strings"

// LikeEscape 转义 LIKE/ILIKE 通配符（%、_、\）。
//
// 用户输入里的 % 或 _ 未转义会把"包含匹配"放大成任意通配（可枚举、可放大查询面）；
// Postgres 的 LIKE 默认转义符就是反斜杠，因此转义后无需额外 ESCAPE 子句。
func LikeEscape(s string) string {
	if !strings.ContainsAny(s, `%_\`) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 4)
	for _, r := range s {
		switch r {
		case '\\', '%', '_':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}
