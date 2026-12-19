package bus

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// LogPath is the trace log location relative to the project root.
const LogPath = ".mob/bus.jsonl"

// Filter selects envelopes; empty fields match everything.
type Filter struct {
	TraceID string
	// Bot matches envelopes where the bot is the sender or the receiver.
	Bot string
}

func (f Filter) match(e Envelope) bool {
	if f.TraceID != "" && e.TraceID != f.TraceID {
		return false
	}
	if f.Bot != "" && e.From != f.Bot && e.To != f.Bot {
		return false
	}
	return true
}

// JSONLLog is an append-only log with one JSON envelope per line.
// Appends are serialized within the process; each line is written with a
// single O_APPEND write.
type JSONLLog struct {
	path string
	mu   sync.Mutex
}

// NewJSONLLog returns a log stored at path (created on first append).
func NewJSONLLog(path string) *JSONLLog { return &JSONLLog{path: path} }

// Append writes e as one line.
func (l *JSONLLog) Append(e Envelope) error {
	line, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("log: encode: %w", err)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(l.path), 0o755); err != nil {
		return fmt.Errorf("log: %w", err)
	}
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("log: %w", err)
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		f.Close()
		return fmt.Errorf("log: write: %w", err)
	}
	return f.Close()
}

// Read returns the envelopes matching f in log order.
func (l *JSONLLog) Read(f Filter) ([]Envelope, error) {
	file, err := os.Open(l.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("log: %w", err)
	}
	defer file.Close()
	var out []Envelope
	sc := bufio.NewScanner(file)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for n := 1; sc.Scan(); n++ {
		var e Envelope
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			return nil, fmt.Errorf("log: %s line %d: %w", l.path, n, err)
		}
		if f.match(e) {
			out = append(out, e)
		}
	}
	return out, sc.Err()
}
