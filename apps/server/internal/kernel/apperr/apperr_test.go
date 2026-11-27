package apperr

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWriteKeepsStatusAndHidesCause(t *testing.T) {
	rec := httptest.NewRecorder()
	Write(rec, Forbidden(140002, "无权操作该圈子"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status=%d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"code":140002`) {
		t.Fatalf("body=%s", rec.Body.String())
	}
}

func TestWriteUnknownErrorIsSafe(t *testing.T) {
	rec := httptest.NewRecorder()
	Write(rec, errors.New("pq: password authentication failed for user catcube"))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "password") || strings.Contains(body, "catcube") {
		t.Fatalf("内部错误泄露: %s", body)
	}
	if !strings.Contains(body, "服务错误") {
		t.Fatalf("body=%s", body)
	}
}

func TestWrapUnwrap(t *testing.T) {
	cause := errors.New("db down")
	err := Wrap(cause, http.StatusInternalServerError, 9, "服务错误")
	if !errors.Is(err, cause) {
		t.Fatal("应保留原因链")
	}
}
