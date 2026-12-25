// Package wire is what ikki and the process that runs a plugin's server.js say
// to each other: one JSON object per line, on the standard input and output.
package wire

import "encoding/json"

// ToPlugin is a message for the process. One of the fields is set.
type ToPlugin struct {
	Start  *Start  `json:"start,omitempty"` // the first message
	Call   *Call   `json:"call,omitempty"`
	Answer *Answer `json:"answer,omitempty"` // to an Ask
}

// FromPlugin is a message from the process.
type FromPlugin struct {
	Result *Answer `json:"result,omitempty"` // of a Call
	Ask    *Ask    `json:"ask,omitempty"`
	Log    string  `json:"log,omitempty"`
}

type Start struct {
	Script   string            `json:"script"`
	Version  string            `json:"version"` // of ikki
	Lang     string            `json:"lang"`
	Settings map[string]string `json:"settings"`
}

// Call runs one of the functions the script registered.
type Call struct {
	ID   int64           `json:"id"`
	Kind string          `json:"kind"` // search, details, ...
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
	File []byte          `json:"file,omitempty"`
	// HasFile tells an empty file from none.
	HasFile bool `json:"has_file,omitempty"`
}

// Ask is something the script cannot do itself: connect, or keep data.
type Ask struct {
	ID   int64           `json:"id"`
	Do   string          `json:"do"`
	Args json.RawMessage `json:"args"`
	Body []byte          `json:"body,omitempty"`
}

// Answer ends a Call or an Ask.
type Answer struct {
	ID    int64           `json:"id"`
	Value json.RawMessage `json:"value,omitempty"`
	Body  []byte          `json:"body,omitempty"`
	Error *Error          `json:"error,omitempty"`
}

// Error is an error of either side. Status is an HTTP status, when there is one.
type Error struct {
	Message    string `json:"message"`
	Status     int    `json:"status,omitempty"`
	RetryAfter int    `json:"retry_after,omitempty"` // seconds
}

func (e *Error) Error() string { return e.Message }

// How the process ends when the script goes too far.
const (
	ExitMemory = 3
	ExitTime   = 4
)
