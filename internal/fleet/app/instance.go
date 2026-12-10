package app

import "context"

// listContainers records Docker's state of every container it lists.
func (a *App) listContainers(ctx context.Context) error {
	cts, err := a.docker.List(ctx)
	if err != nil {
		return err
	}
	states := make(map[string]string, len(cts))
	for _, ct := range cts {
		states[ct.Name] = ct.State
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.containers = states
	return nil
}

func (a *App) containerState(name string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.containers[name]
}

func (a *App) setContainerState(name, state string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.containers[name] = state
}
