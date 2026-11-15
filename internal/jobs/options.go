package jobs

import "time"

const defaultMaxAttempts = 5

type enqueueOptions struct {
	runAt       time.Time
	dedupeKey   string
	maxAttempts int
}

// Option changes how Enqueue stores a job.
type Option func(*enqueueOptions)

// RunAt delays the job until t. The default is now.
func RunAt(t time.Time) Option { return func(o *enqueueOptions) { o.runAt = t } }

// DedupeKey makes Enqueue return the existing job, and insert nothing, while
// a job with key k is queued or running. The key is free again once that job
// is done or dead.
func DedupeKey(k string) Option { return func(o *enqueueOptions) { o.dedupeKey = k } }

// MaxAttempts sets how many failed runs make the job dead. The default is 5.
func MaxAttempts(n int) Option { return func(o *enqueueOptions) { o.maxAttempts = n } }
