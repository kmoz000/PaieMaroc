package relaysync

import (
	"context"
	"fmt"
)

// JoinHook lets the app prepare its database around the first catch-up of an
// admitted instance (joining with local data: migrate or replace). Both run
// with the engine's lock held: they must not call back into the engine
// except Status and Enqueue.
type JoinHook interface {
	// BeforeApply runs once the instance is admitted, before any event of the
	// group is applied. An error stops this round: nothing is applied and the
	// round is retried later.
	BeforeApply(ctx context.Context, status Status) error
	// AfterCatchUp runs after every catch-up that reached the relay's head.
	// An error is recorded; the next round calls it again.
	AfterCatchUp(ctx context.Context, status Status) error
}

// joinBefore runs the hook's BeforeApply until it succeeds once.
func (engine *Engine) joinBefore(ctx context.Context) error {
	if engine.join == nil || engine.joinReady {
		return nil
	}
	if err := engine.join.BeforeApply(ctx, engine.Status(ctx)); err != nil {
		err = fmt.Errorf("adhésion au groupe : %w", err)
		engine.recordError(err)
		return err
	}
	engine.joinReady = true
	return nil
}

func (engine *Engine) joinAfter(ctx context.Context) {
	if engine.join == nil {
		return
	}
	if err := engine.join.AfterCatchUp(ctx, engine.Status(ctx)); err != nil {
		engine.recordError(fmt.Errorf("adhésion au groupe : %w", err))
	}
}
