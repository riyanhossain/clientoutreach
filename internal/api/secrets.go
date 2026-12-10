package api

import "time"

// SecretState is the only shape in which a stored key, password or token
// ever appears in a response: whether it is set, and when (R8-5).
type SecretState struct {
	Set       bool       `json:"set"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}
