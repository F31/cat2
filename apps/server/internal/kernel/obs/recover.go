package obs

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
)

// RecoverMiddleware 兜底 panic：结构化 500 + ERROR 日志（含 request_id 与堆栈）+ 计数。
//
// 装配顺序必须是 RequestIDMiddleware(RecoverMiddleware(mux))：
// 这样 panic 发生时上下文里已经有 request_id/trace_id，日志与响应才能对上。
//
// 背景：此前链是 Secure(pagination(RequestID(mux)))，任一 handler panic 由 net/http 兜底 ——
// 连接直接断开、无 JSON 错误体、不计数、堆栈里还带着未脱敏的参数，前端只看到"网络错误"。
func RecoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rw := &recoverWriter{ResponseWriter: w}
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}
			// 标准库约定：ErrAbortHandler 表示调用方主动中断连接，必须继续向上抛。
			if rec == http.ErrAbortHandler {
				panic(rec)
			}
			ctx := r.Context()
			Default().Inc("catcube_panic_total")
			slogErrorPanic(ctx, r, rec)
			if rw.wrote {
				return // 响应已开始写出，无法再改状态码，只能记录
			}
			rw.Header().Set("Content-Type", "application/json; charset=utf-8")
			rw.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(rw).Encode(map[string]any{"code": 9, "message": "服务错误"})
		}()
		next.ServeHTTP(rw, r)
	})
}

// recoverWriter 记录是否已写响应头，避免 panic 后二次 WriteHeader 触发 superfluous 警告。
type recoverWriter struct {
	http.ResponseWriter
	wrote bool
}

func (w *recoverWriter) WriteHeader(code int) {
	if w.wrote {
		return
	}
	w.wrote = true
	w.ResponseWriter.WriteHeader(code)
}

func (w *recoverWriter) Write(b []byte) (int, error) {
	if !w.wrote {
		w.wrote = true
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap 让 http.ResponseController 仍能拿到底层 ResponseWriter（Flush/Hijack 等）。
func (w *recoverWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// slogErrorPanic 单独成函数，保证堆栈只在这里采集一次，且日志字段固定可检索。
func slogErrorPanic(ctx context.Context, r *http.Request, rec any) {
	slog.ErrorContext(ctx, "panic recovered",
		"request_id", RequestID(ctx),
		"method", r.Method,
		"path", r.URL.Path,
		"panic", fmt.Sprint(rec),
		"stack", string(debug.Stack()),
	)
}
