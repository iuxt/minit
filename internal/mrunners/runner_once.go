package mrunners

import (
	"context"

	"github.com/yankeguo/minit/internal/munit"
	"github.com/yankeguo/rg"
)

func init() {
	Register(munit.KindOnce, func(opts RunnerOptions) (runner Runner, err error) {
		defer rg.Guard(&err)
		rg.Must0(opts.Unit.RequireCommand())

		runner.Background = opts.Unit.Blocking != nil && !*opts.Unit.Blocking
		runner.Action = &actionOnce{RunnerOptions: opts}
		return
	})
}

type actionOnce struct {
	RunnerOptions
}

func (r *actionOnce) Do(ctx context.Context) (err error) {
	r.Print("controller started")
	defer r.Print("controller exited")
	defer rg.Guard(&err)

	return r.Execute(ctx)
}
