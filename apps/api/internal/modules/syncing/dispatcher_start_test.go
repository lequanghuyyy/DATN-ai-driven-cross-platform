package syncing

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type unusedStartDeliverer struct{}

func (unusedStartDeliverer) Channel(context.Context, string) (string, error) {
	return "", errors.New("unexpected delivery")
}
func (unusedStartDeliverer) Push(context.Context, PushRequest) (PushResult, error) {
	return PushResult{}, errors.New("unexpected delivery")
}

func TestDispatcherRunPropagatesStartupDatabaseError(t *testing.T) {
	// A closed lazy pool returns locally; no connection to this address is made.
	cfg, e := pgxpool.ParseConfig("postgres://fixture:fixture@127.0.0.1:1/unused_test?sslmode=disable")
	if e != nil {
		t.Fatal(e)
	}
	cfg.MinConns = 0
	p, e := pgxpool.NewWithConfig(context.Background(), cfg)
	if e != nil {
		t.Fatal(e)
	}
	p.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	e = NewDispatcher(p, unusedStartDeliverer{}, nil).Run(ctx)
	if e == nil || errors.Is(e, context.DeadlineExceeded) || !strings.Contains(e.Error(), "closed pool") {
		t.Fatalf("startup database error swallowed: %v", e)
	}
}
