package app

import (
	"context"
	"fmt"
)

// Run takes the start steps, then samples the containers until ctx ends.
func (a *App) Run(ctx context.Context) error {
	if err := a.Prepare(ctx); err != nil {
		return err
	}
	a.sampler.Run(ctx)
	return nil
}

// Prepare takes the start steps Run takes before it samples: it lists the
// containers, which also lets the Docker client control them, and stops the
// browsers of empty environment slots.
func (a *App) Prepare(ctx context.Context) error {
	if err := a.listContainers(ctx); err != nil {
		return err
	}
	for env := 1; env <= maxEnvironments; env++ {
		_, ok, err := a.store.Environment(ctx, env)
		if err != nil {
			return err
		}
		if err := a.stopEmpty(ctx, browserName(env), ok); err != nil {
			return fmt.Errorf("stopping the browser of empty environment slot %d: %w", env, err)
		}
	}
	return nil
}

// stopEmpty stops the container name when its slot is not used and it is
// running or restarting.
func (a *App) stopEmpty(ctx context.Context, name string, used bool) error {
	if state := a.containerState(name); used || (state != "running" && state != "restarting") {
		return nil
	}
	if err := a.docker.Stop(ctx, name); err != nil {
		return err
	}
	a.setContainerState(name, "exited")
	return nil
}
