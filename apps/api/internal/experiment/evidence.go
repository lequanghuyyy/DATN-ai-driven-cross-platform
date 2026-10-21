package experiment

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// jsonlWriter appends one JSON object per line and flushes as it goes. The runner writes
// evidence while the experiment is still running, not only at the end: a run that is stopped or
// that panics has to leave behind the orders it already sent, or a reviewer cannot tell how far
// it got.
type jsonlWriter struct {
	mu  sync.Mutex
	f   *os.File
	enc *json.Encoder
}

func newJSONLWriter(path string) (*jsonlWriter, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return nil, err
	}
	return &jsonlWriter{f: file, enc: json.NewEncoder(file)}, nil
}

func (w *jsonlWriter) write(value any) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.enc.Encode(value); err != nil {
		return err
	}
	return w.f.Sync()
}

func (w *jsonlWriter) close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.f.Close()
}

type evidence struct {
	dir          string
	input        *jsonlWriter
	orders       *jsonlWriter
	attempts     *jsonlWriter
	snapshots    *jsonlWriter
	channelState *jsonlWriter
	logFile      *os.File
}

func newEvidence(dir string) (*evidence, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	e := &evidence{dir: dir}
	var err error
	if e.input, err = newJSONLWriter(filepath.Join(dir, "input.jsonl")); err != nil {
		return nil, err
	}
	if e.orders, err = newJSONLWriter(filepath.Join(dir, "orders.jsonl")); err != nil {
		return nil, err
	}
	if e.attempts, err = newJSONLWriter(filepath.Join(dir, "polling-attempts.jsonl")); err != nil {
		return nil, err
	}
	if e.snapshots, err = newJSONLWriter(filepath.Join(dir, "inventory-snapshots.jsonl")); err != nil {
		return nil, err
	}
	if e.channelState, err = newJSONLWriter(filepath.Join(dir, "channel-state.jsonl")); err != nil {
		return nil, err
	}
	if e.logFile, err = os.OpenFile(filepath.Join(dir, "run.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640); err != nil {
		return nil, err
	}
	return e, nil
}

func (e *evidence) path(name string) string { return filepath.Join(e.dir, name) }

func (e *evidence) writeJSON(name string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(e.path(name), data, 0o640)
}

func (e *evidence) writeText(name, contents string) error {
	return os.WriteFile(e.path(name), []byte(contents), 0o640)
}

func (e *evidence) close() error {
	var firstErr error
	for _, writer := range []*jsonlWriter{e.input, e.orders, e.attempts, e.snapshots, e.channelState} {
		if writer == nil {
			continue
		}
		if err := writer.close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if e.logFile != nil {
		if err := e.logFile.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (e *evidence) readme(outcome Outcome, cfg Config) string {
	return fmt.Sprintf(`# Experiment run %s

Scenario: %s
Status: %s
Config hash: %s
Input hash: %s

## Files

- config.json - the parameters this run was asked to use
- manifest.json - run identity, commit, database version, and the two hashes that make the run reproducible
- input.jsonl - the exact order events, in send order, that the workload attempted
- orders.jsonl - one row per order with BOTH decisions: what the simulated channel did and what the Core did
- polling-attempts.jsonl - inventory_poll_attempts copied out of the schema, the raw polling audit
- inventory-snapshots.jsonl - sampled Core balances over the run
- channel-state.jsonl - sampled channel published/accepted/available quantities
- summary.json - the derived numbers the report cites, plus the oversell status
- run.log - the runner's own structured log

## Reproducing

The input hash covers the event payloads and nothing about where the run was written, so a
second run with the same scenario, seed and weights must print the same input hash. The
manifest records the commit SHA so it is clear which code produced the numbers.

Nothing in this directory was produced by talking to a marketplace. Every channel row is
environment = 'simulated'.
`, outcome.RunID, cfg.Scenario, outcome.Status, outcome.ConfigHash, outcome.InputHash)
}
