package displayname

import (
	"context"
	"testing"

	"catcube/internal/shared/entityref"
)

type staticUserResolver struct{ title string }

func (r staticUserResolver) Resolve(_ context.Context, ref entityref.Ref) (entityref.Info, error) {
	if ref.Type != "user" {
		return entityref.Info{}, nil
	}
	return entityref.Info{Title: r.title, Status: "active"}, nil
}

func TestNamesFromEntitiesFallsBackToEntityTitle(t *testing.T) {
	reg := entityref.NewRegistry()
	reg.Register("user", staticUserResolver{title: " 最新名片名 "})
	r := NewFromEntities(reg, nil)
	got := r.Names(context.Background(), []int64{7, 7, 0})
	if len(got) != 1 || got[7] != "最新名片名" {
		t.Fatalf("entityref display names = %#v, want one trimmed name", got)
	}
}
