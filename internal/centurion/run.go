package centurion

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"time"
)

// A Gate is a pending question or approval of a run.
type Gate struct {
	ID        string   `json:"interaction_id"`
	Kind      string   `json:"kind"`
	Prompt    string   `json:"prompt"`
	Choices   []string `json:"choices"`
	MayAnswer bool     `json:"may_answer"`
}

// IsQuestion reports whether the gate asks for information. A kind that is not
// known is an approval.
func (g Gate) IsQuestion() bool { return g.Kind == "question" }

// An Info is what centurion.run.get says of a run.
type Info struct {
	Format       string `json:"format"`
	Status       string `json:"status"`
	Ended        bool   `json:"ended"`
	LastSequence uint64 `json:"last_event_sequence"`
	Step         *struct {
		Key string `json:"key"`
	} `json:"step"`
	Turns  []json.RawMessage `json:"turns"`
	Result json.RawMessage   `json:"result"`
	Error  json.RawMessage   `json:"error"`
	Gates  []Gate            `json:"gates"`
}

// Get reads a run.
func (c *Conn) Get(ctx context.Context, run string) (Info, error) {
	var info Info
	err := c.Call(ctx, "centurion.run.get", map[string]string{"run_id": run}, &info)
	if err == nil && info.Format != "centurion.run.v1" {
		err = ErrOldDaemon
	}
	return info, err
}

// A Run is a run as the engine lists it.
type Run struct {
	ID         string          `json:"id"`
	Definition string          `json:"definition_id"`
	Status     string          `json:"status"`
	Input      json.RawMessage `json:"input"`
	Created    time.Time       `json:"created_at"`
}

// Live returns the runs that have not ended of any installed version of the
// workflow, newest first.
func (c *Conn) Live(ctx context.Context, workflow string) ([]Run, error) {
	var bundles struct {
		Bundles []struct {
			Name       string `json:"name"`
			Definition string `json:"definition_id"`
		} `json:"bundles"`
	}
	if err := c.Call(ctx, "bundle.list", nil, &bundles); err != nil {
		return nil, err
	}
	var definitions []string
	for _, b := range bundles.Bundles {
		if b.Name == workflow && b.Definition != "" {
			definitions = append(definitions, b.Definition)
		}
	}
	return c.liveOf(ctx, definitions)
}

// liveOf returns the runs of these definitions that have not ended.
func (c *Conn) liveOf(ctx context.Context, definitions []string) ([]Run, error) {
	var out []Run
	args := map[string]any{"status": "live", "limit": 1000}
	for {
		var page struct {
			Runs []Run   `json:"runs"`
			Next *string `json:"next"`
		}
		if err := c.Call(ctx, "run.list", args, &page); err != nil {
			return nil, err
		}
		for _, r := range page.Runs {
			if slices.Contains(definitions, r.Definition) {
				out = append(out, r)
			}
		}
		if page.Next == nil {
			return out, nil
		}
		args["after"] = *page.Next
	}
}

// GrantedTo returns the runs that have not ended of a bundle of this name that
// was installed with folder written into what it needs: the earlier form of a
// workflow, whose runs name no project.
func (c *Conn) GrantedTo(ctx context.Context, name, folder string) ([]Run, error) {
	var bundles struct {
		Bundles []struct {
			Name       string `json:"name"`
			Version    uint64 `json:"version"`
			Definition string `json:"definition_id"`
		} `json:"bundles"`
	}
	if err := c.Call(ctx, "bundle.list", nil, &bundles); err != nil {
		return nil, err
	}
	var definitions []string
	for _, b := range bundles.Bundles {
		if b.Name != name {
			continue
		}
		var bundle struct {
			Manifest struct {
				Needs []struct {
					Limits struct {
						Worktree any `json:"worktree"`
					} `json:"limits"`
				} `json:"needs"`
			} `json:"manifest"`
		}
		if err := c.Call(ctx, "bundle.get", map[string]any{"name": b.Name, "version": b.Version}, &bundle); err != nil {
			return nil, err
		}
		for _, n := range bundle.Manifest.Needs {
			if n.Limits.Worktree == folder {
				definitions = append(definitions, b.Definition)
			}
		}
	}
	if len(definitions) == 0 {
		return nil, nil
	}
	return c.liveOf(ctx, definitions)
}

// NewKey is a request key that no other request has.
func NewKey() string {
	var b [16]byte
	rand.Read(b[:]) // it never fails
	return hex.EncodeToString(b[:])
}

// The budget of a run that waits at gates for a person: a day, and room for the
// turns and records of a whole drawing. The engine's default ends a run after
// half an hour, time spent at a gate included.
var budget = map[string]any{
	"input_bytes":          16 << 20,
	"result_bytes":         16 << 20,
	"evidence_bytes":       16 << 20,
	"activity_concurrency": 4,
	"attempt_ceiling":      4096,
	"run_deadline_ms":      (24 * time.Hour).Milliseconds(),
	"effect_log_bytes":     256 << 20,
}

// Start starts an installed workflow and returns the run. A reply that is lost
// is asked for again with the same key, which starts nothing twice.
func (c *Centurion) Start(ctx context.Context, workflow string, version uint64, input any) (Run, error) {
	args := map[string]any{"bundle": workflow, "version": version, "input": input, "request_key": NewKey(), "budget": budget}
	var made struct {
		Run Run `json:"run"`
	}
	err := c.retry(ctx, "run.start_bundle", args, &made)
	return made.Run, err
}

// Cancel stops a run.
func (c *Centurion) Cancel(ctx context.Context, run, reason string) error {
	return c.retry(ctx, "run.cancel", map[string]any{"run_id": run, "request_key": NewKey(), "reason": reason}, nil)
}

// retry asks for a mutation on a connection of its own, and again, with the same
// arguments, while its reply is lost or the daemon cannot serve.
func (c *Centurion) retry(ctx context.Context, op string, args, result any) error {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	for {
		conn, err := c.Connect(ctx)
		if err == nil {
			err = conn.Call(ctx, op, args, result)
			conn.Close()
		}
		var refused *Error
		if err == nil || errors.As(err, &refused) && refused.Code != "unavailable" || errors.Is(err, ErrTooOld) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(250 * time.Millisecond):
		}
	}
}
