package store

import (
	"context"
	"database/sql"
	"fmt"
	"sync/atomic"
)

// One transaction around a unit of work spanning several store calls (a
// synchronised change applied from another poste: InTx). Every store query
// goes through store.q(), which runs it on the transaction carried by ctx
// when there is one; a store method opening its own transaction inside gets
// a savepoint, so its commit or rollback keeps its meaning and the outer
// transaction decides in the end.

type txKey struct{}

// txState is the transaction of an InTx call.
type txState struct {
	tx        *sql.Tx
	savepoint atomic.Int64
	after     []func() // run once the transaction commits (afterCommit)
}

func txFrom(ctx context.Context) *txState {
	state, _ := ctx.Value(txKey{}).(*txState)
	return state
}

// afterCommit runs fn once ctx's InTx transaction has committed (never when
// it rolls back), or now when ctx carries none: work that must not lengthen
// the transaction (it runs on its own, after it).
func afterCommit(ctx context.Context, fn func()) {
	if state := txFrom(ctx); state != nil {
		state.after = append(state.after, fn)
		return
	}
	fn()
}

// querier runs the store's statements on the pool or on ctx's transaction.
type querier struct{ db *sql.DB }

func (store *Store) q() querier { return querier{db: store.db} }

func (q querier) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if state := txFrom(ctx); state != nil {
		return state.tx.ExecContext(ctx, query, args...)
	}
	return q.db.ExecContext(ctx, query, args...)
}

func (q querier) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if state := txFrom(ctx); state != nil {
		return state.tx.QueryContext(ctx, query, args...)
	}
	return q.db.QueryContext(ctx, query, args...)
}

func (q querier) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	if state := txFrom(ctx); state != nil {
		return state.tx.QueryRowContext(ctx, query, args...)
	}
	return q.db.QueryRowContext(ctx, query, args...)
}

// Tx is a store transaction: a real one, or a savepoint of ctx's InTx
// transaction (Commit releases it, Rollback rolls back to it).
type Tx struct {
	*sql.Tx
	ctx       context.Context
	savepoint string
	done      bool
}

// BeginTx opens a transaction, or a savepoint inside ctx's transaction.
func (q querier) BeginTx(ctx context.Context, opts *sql.TxOptions) (*Tx, error) {
	if state := txFrom(ctx); state != nil {
		name := fmt.Sprintf("store_sp_%d", state.savepoint.Add(1))
		if _, err := state.tx.ExecContext(ctx, "SAVEPOINT "+name); err != nil {
			return nil, err
		}
		return &Tx{Tx: state.tx, ctx: ctx, savepoint: name}, nil
	}
	tx, err := q.db.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &Tx{Tx: tx}, nil
}

// Commit commits the transaction (releases the savepoint).
func (tx *Tx) Commit() error {
	if tx.savepoint == "" {
		return tx.Tx.Commit()
	}
	if tx.done {
		return sql.ErrTxDone
	}
	tx.done = true
	_, err := tx.Tx.ExecContext(context.WithoutCancel(tx.ctx), "RELEASE SAVEPOINT "+tx.savepoint)
	return err
}

// Rollback rolls back the transaction (to the savepoint); after Commit it
// does nothing, like sql.Tx.
func (tx *Tx) Rollback() error {
	if tx.savepoint == "" {
		return tx.Tx.Rollback()
	}
	if tx.done {
		return sql.ErrTxDone
	}
	tx.done = true
	_, err := tx.Tx.ExecContext(context.WithoutCancel(tx.ctx), "ROLLBACK TO SAVEPOINT "+tx.savepoint)
	return err
}

// InTx runs fn in one transaction: every store call made with the ctx it
// receives is part of it; it commits when fn returns nil and rolls back
// otherwise (nothing of a failed unit of work stays). Nested InTx calls join
// the outer transaction through a savepoint.
func (store *Store) InTx(ctx context.Context, fn func(ctx context.Context) error) (err error) {
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	inner := ctx
	var state *txState
	if tx.savepoint == "" {
		state = &txState{tx: tx.Tx}
		inner = context.WithValue(ctx, txKey{}, state)
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			_ = tx.Rollback()
			panic(recovered)
		}
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if err = fn(inner); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if state != nil {
		for _, after := range state.after {
			after()
		}
	}
	return nil
}
