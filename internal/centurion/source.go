package centurion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/locusipse/etui-go"
)

// How often a run is read while no event says it changed. A model turn's
// progress writes no event.
const readEvery = time.Second

// A Source is one run as the run screen follows it. The screen is told what has
// changed between one reading of the run and the next; every change is kept
// with its place, so a stream opened again neither misses nor repeats one.
type Source struct {
	Centurion *Centurion
	Run       string
	// Hold keeps the daemon up while a stream is open.
	Hold bool
	// Words gives the result and the error of a run that has ended, to be shown.
	Words func(state etui.State, info Info) (result, why string)
	// Waiting is called when the run waits for an answer and there is nothing
	// more to tell. Optional.
	Waiting func()

	mu    sync.Mutex
	log   []etui.Event
	seen  map[string]Gate // every gate ever read
	open  []string        // the gates that wait, oldest first
	state etui.State
	step  string
	busy  bool   // a model turn was running
	after uint64 // the last event of the run that was received
	keys  map[etui.Answer]string
	end   Info
}

// End is the last reading of a run that has ended, and its state.
func (s *Source) End() (etui.State, Info) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state, s.end
}

// Follow implements etui.Source.
func (s *Source) Follow(ctx context.Context, after uint64) (etui.Stream, error) {
	conn, err := s.Centurion.Connect(ctx)
	if err != nil {
		return nil, err
	}
	st := &stream{source: s, conn: conn, next: int(after)}
	if err := st.open(ctx); err != nil {
		conn.Close()
		return nil, err
	}
	return st, nil
}

type stream struct {
	source *Source
	conn   *Conn
	events chan frame // of run.follow
	next   int        // the place of the next event to give
}

func (st *stream) open(ctx context.Context) error {
	s := st.source
	if s.Hold {
		if err := st.conn.Call(ctx, "daemon.hold", map[string]string{"reason": "forma extract"}, nil); err != nil {
			return err
		}
	}
	info, err := s.read(ctx, st.conn)
	if err != nil || info.Ended {
		return err
	}
	s.mu.Lock()
	if s.after == 0 {
		s.after = info.LastSequence
	}
	after := s.after
	s.mu.Unlock()
	st.events, err = st.conn.send("run.follow", map[string]any{"run_id": s.Run, "after_sequence": after, "until_settled": false}, 64)
	return err
}

// Close implements etui.Stream.
func (st *stream) Close() error {
	st.conn.Close()
	return nil
}

// Next implements etui.Stream.
func (st *stream) Next(ctx context.Context) (etui.Event, error) {
	s := st.source
	for {
		s.mu.Lock()
		if st.next < len(s.log) {
			ev := s.log[st.next]
			st.next++
			s.mu.Unlock()
			return ev, nil
		}
		waiting := len(s.open) > 0
		s.mu.Unlock()
		if waiting && s.Waiting != nil {
			s.Waiting()
		}
		if err := st.wait(ctx); err != nil {
			return etui.Event{}, err
		}
		if _, err := s.read(ctx, st.conn); err != nil {
			return etui.Event{}, err
		}
	}
}

// wait waits for an event of the run, or for the time to read it again.
func (st *stream) wait(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	timer := time.NewTimer(readEvery)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-st.conn.done:
		return st.conn.broken()
	case <-timer.C:
		return nil
	case f := <-st.events:
		for {
			switch {
			case f.Error != nil:
				return f.Error
			case f.Type == "end":
				return fmt.Errorf("Centurion ended the stream: %s", f.Reason)
			}
			var event struct {
				Sequence uint64 `json:"sequence"`
			}
			if err := json.Unmarshal(f.Data, &event); err != nil {
				return err
			}
			st.source.mu.Lock()
			st.source.after = max(st.source.after, event.Sequence)
			st.source.mu.Unlock()
			select {
			case f = <-st.events: // read the run once for all that has arrived
			default:
				return nil
			}
		}
	}
}

// The words for the step a run is on, by how its key ends.
var steps = map[string]string{
	"facts":  "reading the code",
	"task":   "reading the code",
	"draft":  "drawing a proposal",
	"check":  "checking the proposal",
	"apply":  "adding it to the graph",
	"select": "reading your choice",
}

// read reads the run and keeps what changed.
func (s *Source) read(ctx context.Context, conn *Conn) (Info, error) {
	info, err := conn.Get(ctx, s.Run)
	if err != nil {
		return info, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Final() {
		return info, nil
	}
	if s.seen == nil {
		s.seen = map[string]Gate{}
	}
	now := map[string]bool{}
	for _, g := range info.Gates {
		now[g.ID] = true
	}
	var open []string
	for _, id := range s.open {
		if now[id] {
			open = append(open, id)
		} else {
			s.add(etui.Event{Settled: &etui.Settlement{PromptID: id}})
		}
	}
	s.open = open

	state := etui.Working
	switch {
	case info.Status == "completed":
		state = etui.Finished
	case info.Status == "cancelled":
		state = etui.Cancelled
	case info.Ended:
		state = etui.Failed
	case len(info.Gates) > 0:
		state = etui.Waiting
	}
	var ev etui.Event
	if info.Step != nil {
		word := steps[info.Step.Key[strings.LastIndexAny(info.Step.Key, "-.")+1:]]
		if word != "" && word != s.step {
			s.step, ev.Step = word, word
		}
	}
	busy := len(info.Turns) > 0
	if busy && !s.busy {
		ev.Progress = "a model is working from the facts of the code"
	}
	s.busy = busy
	if state.Final() {
		s.state, s.end = state, info
		ev.State = state
		if s.Words != nil {
			ev.Result, ev.Error = s.Words(state, info)
		}
		s.add(ev)
		return info, nil
	}
	if state != s.state {
		s.state, ev.State = state, state
	}
	if ev.State != 0 || ev.Step != "" || ev.Progress != "" {
		s.add(ev)
	}
	for _, g := range info.Gates {
		if _, ok := s.seen[g.ID]; ok {
			continue
		}
		s.seen[g.ID] = g
		s.open = append(s.open, g.ID)
		p := &etui.Prompt{ID: g.ID, Kind: etui.Approval, Text: g.Prompt}
		switch {
		case !g.MayAnswer:
			p.Kind = 0 // shown, and cannot be answered
		case g.IsQuestion():
			p.Kind, p.Choices = etui.Question, g.Choices
		}
		s.add(etui.Event{Prompt: p})
	}
	return info, nil
}

// add keeps an event with its place. The caller holds the lock.
func (s *Source) add(ev etui.Event) {
	ev.Seq = uint64(len(s.log)) + 1
	s.log = append(s.log, ev)
}

// Answer implements etui.Source. The same answer to the same prompt is always
// sent with the same request key, so one whose reply was lost is given once.
func (s *Source) Answer(ctx context.Context, a etui.Answer) error {
	s.mu.Lock()
	gate, known := s.seen[a.PromptID]
	if s.keys == nil {
		s.keys = map[etui.Answer]string{}
	}
	key := s.keys[a]
	if key == "" {
		key = NewKey()
		s.keys[a] = key
	}
	s.mu.Unlock()
	if !known {
		return errors.New("the run has no such prompt")
	}
	args := map[string]any{"target": a.PromptID, "request_key": key}
	if gate.IsQuestion() {
		args["answer"] = a.Text
	} else {
		args["decision"] = a.Decision.String()
		if a.Reason != "" {
			args["reason"] = a.Reason
		}
	}
	err := s.Centurion.retry(ctx, "centurion.gate.answer", args, nil)
	var refused *Error
	if errors.As(err, &refused) && (refused.Details.Reason == "already_answered" || refused.Details.Reason == "run_ended") {
		return fmt.Errorf("%w: %s", etui.ErrSettled, refused.Message)
	}
	return err
}
