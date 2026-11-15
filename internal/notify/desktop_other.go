//go:build !darwin

package notify

// show does nothing: desktop notifications are macOS only.
func show(runner, string, string) error { return nil }
