package pagination

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClamp(t *testing.T) {
	cases := []struct {
		limit, def, max, want int
	}{
		{0, 20, 200, 20},
		{-1, 50, 200, 50},
		{10, 20, 200, 10},
		{500, 20, 200, 200},
		{500, 0, 0, 200},
	}
	for _, c := range cases {
		if got := Clamp(c.limit, c.def, c.max); got != c.want {
			t.Fatalf("Clamp(%d,%d,%d)=%d want %d", c.limit, c.def, c.max, got, c.want)
		}
	}
}

func TestMiddlewareClampsOnlyOversized(t *testing.T) {
	seen := ""
	h := Middleware(200, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.URL.Query().Get("limit")
	}))
	for _, tc := range []struct{ in, want string }{
		{"500", "200"},
		{"50", "50"},
		{"", ""},
	} {
		req := httptest.NewRequest(http.MethodGet, "/x?limit="+tc.in, nil)
		h.ServeHTTP(httptest.NewRecorder(), req)
		if seen != tc.want {
			t.Fatalf("limit %q => %q want %q", tc.in, seen, tc.want)
		}
	}
}
