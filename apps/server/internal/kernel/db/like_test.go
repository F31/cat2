package db

import "testing"

func TestLikeEscape(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"猫平方", "猫平方"},
		{"100%", `100\%`},
		{"a_b", `a\_b`},
		{`c:\tmp`, `c:\\tmp`},
		{"%_", `\%\_`},
		{"50%off_now", `50\%off\_now`},
	}
	for _, c := range cases {
		if got := LikeEscape(c.in); got != c.want {
			t.Fatalf("LikeEscape(%q) = %q，期望 %q", c.in, got, c.want)
		}
	}
}

// TestLikeEscapeIdempotentShape 已含转义的串再转义会再加一层，属于预期（调用方只应转义一次）。
func TestLikeEscapeDoubleEscape(t *testing.T) {
	if got := LikeEscape(`\%`); got != `\\\%` {
		t.Fatalf("二次转义结果 = %q", got)
	}
}
