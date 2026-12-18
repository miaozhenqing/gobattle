package bttrace

import (
	"context"
	"fmt"
	"math/rand/v2"
)

type traceKey struct {
}

func New() uint64 {
	for {
		if i := rand.Uint64(); i != 0 {
			return i
		}
	}
}

func With(ctx context.Context, traceId uint64) context.Context {
	if traceId == 0 {
		return ctx
	}
	return context.WithValue(ctx, traceKey{}, traceId)
}
func Id(ctx context.Context) uint64 {
	value, _ := ctx.Value(traceKey{}).(uint64)
	return value
}

func Hex(id uint64) string {
	if id == 0 {
		return ""
	}
	return fmt.Sprintf("%016x", id)
}

func Str(ctx context.Context) string {
	return Hex(Id(ctx))
}
