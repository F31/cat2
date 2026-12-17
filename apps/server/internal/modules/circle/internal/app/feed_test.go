package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"catcube/internal/modules/circle/internal/domain"
)

func TestPublishFeedRejectsInvalidText(t *testing.T) {
	s := New(Options{})
	if _, err := s.PublishFeed(context.Background(), 1, 1, "", nil, false); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("empty feed: got %v, want ErrInvalidInput", err)
	}
	if _, err := s.PublishFeed(context.Background(), 1, 1, strings.Repeat("字", 51), nil, false); !errors.Is(err, domain.ErrFeedTooLong) {
		t.Fatalf("overlong feed: got %v, want ErrFeedTooLong", err)
	}
}
