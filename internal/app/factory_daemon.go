package app

import (
	"context"
	"errors"
	"os"
)

// Use the same queue and ownership lock as the foreground scheduler.
// Only initialized routes whose current policy matches local trust may run.
func init() {
	for kind, file := range map[string]string{"factory": "config.yaml", "factory-github": "github.yaml"} {
		daemonExtensions[kind] = func(u daemonUnit) (daemonWorker, error) {
			if os.Getenv("WH_HOME") != "" && file == "github.yaml" {
				return nil, errors.New("GitHub daemon requires default WH home")
			}
			return factoryWorker(u, queueDir(file), func(q queue) routes { return q.discoverFor(file) }), nil
		}
	}
}
func factoryWorker(u daemonUnit, dir string, discover func(queue) routes) daemonWorker {
	return func(ctx context.Context) (err error) {
		defer containFactoryFailure(&err)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		q, err := openQueueAt(dir)
		if err != nil {
			return err
		}
		defer q.Close()
		rs := discover(q)
		if len(rs) == 0 {
			return errors.New("no initialized Factory routes")
		}
		return q.serveIn(ctx, rs, u.Slots, u.Poll, dir)
	}
}

// Storage uses panic on failures that make it unsafe to continue dispatch.
// Fail the affected queue without exposing provider or database contents.
var errFactoryFailure = errors.New("Factory queue failure; inspect local storage before restarting")

func containFactoryFailure(err *error) {
	if recover() != nil {
		*err = errFactoryFailure
	}
}
func runFactoryTask(fn func() error) (err error) {
	defer containFactoryFailure(&err)
	return fn()
}
