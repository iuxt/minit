package mrunners

import (
	"context"
	"time"

	"github.com/yankeguo/minit/internal/munit"
	"github.com/yankeguo/rg"
)

func init() {
	Register(munit.KindDaemon, func(opts RunnerOptions) (runner Runner, err error) {
		defer rg.Guard(&err)
		rg.Must0(opts.Unit.RequireCommand())

		runner.Long = true
		runner.Action = &actionDaemon{RunnerOptions: opts}
		return
	})
}

type actionDaemon struct {
	RunnerOptions
}

func (r *actionDaemon) Do(ctx context.Context) (err error) {
	r.Print("controller started")
	defer r.Print("controller exited")
	defer rg.Guard(&err)

	for ctx.Err() == nil {
		err = r.Execute(ctx)
		if ctx.Err() != nil {
			return nil
		}
		r.Print("restarting")
		select {
		case <-time.After(5 * time.Second):
		case <-ctx.Done():
			return nil
		}
	}
	return nil
}
