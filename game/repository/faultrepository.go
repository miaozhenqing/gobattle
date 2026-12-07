package repository

import (
	"context"
	"time"

	"github.com/jmoiron/sqlx"
)

type FaultRepository struct {
	tx *sqlx.Tx
}

func (r *FaultRepository) SlowQuery(ctx context.Context, delay time.Duration) error {
	var result int
	return r.tx.GetContext(ctx, &result, "SELECT SLEEP(?)", delay.Seconds())
}
