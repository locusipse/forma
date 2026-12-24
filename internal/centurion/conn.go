package centurion

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

// The daemon protocol: frames of a 4-byte big-endian length and one JSON object.

const (
	protocol    = 1
	maxFrame    = 8 << 20
	scope       = "local" // the person at their own terminal
	callTimeout = 20 * time.Second
)

// An Error is a refusal of the daemon.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details struct {
		Reason string `json:"reason"`
	} `json:"details"`
}

func (e *Error) Error() string { return e.Message + " (" + e.Code + ")" }

type frame struct {
	Type   string          `json:"type"`
	ID     uint64          `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *Error          `json:"error"`
	Data   json.RawMessage `json:"data"`
	Reason string          `json:"reason"`
	Ops    []string        `json:"ops"`
}

// A Conn is one connection to the daemon. It may be used by several goroutines.
type Conn struct {
	conn net.Conn
	Ops  []string // what the daemon serves

	mu      sync.Mutex
	next    uint64
	waiting map[uint64]chan frame
	err     error
	done    chan struct{} // closed once the connection is broken
}

func writeFrame(w io.Writer, v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = w.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(body))), body...))
	return err
}

func readFrame(r io.Reader) (frame, error) {
	var f frame
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return f, err
	}
	n := binary.BigEndian.Uint32(head[:])
	if n > maxFrame {
		return f, fmt.Errorf("the daemon sent a frame of %d bytes", n)
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return f, err
	}
	return f, json.Unmarshal(body, &f)
}

// dial connects to a daemon that is serving the socket.
func dial(ctx context.Context, socket, client string) (*Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	nc, err := (&net.Dialer{}).DialContext(ctx, "unix", socket)
	if err != nil {
		return nil, err
	}
	deadline, _ := ctx.Deadline()
	nc.SetDeadline(deadline)
	r := bufio.NewReader(nc)
	var welcome frame
	err = writeFrame(nc, map[string]any{"type": "hello", "protocols": []int{protocol}, "client": client, "scope": scope})
	if err == nil {
		welcome, err = readFrame(r)
	}
	if err == nil && welcome.Type != "welcome" {
		err = errors.New("the daemon speaks no protocol that Forma does")
	}
	if err != nil {
		nc.Close()
		return nil, err
	}
	nc.SetDeadline(time.Time{})
	c := &Conn{conn: nc, Ops: welcome.Ops, waiting: map[uint64]chan frame{}, done: make(chan struct{})}
	go c.read(r)
	return c, nil
}

func (c *Conn) read(r io.Reader) {
	for {
		f, err := readFrame(r)
		if err == nil && f.Type == "error" {
			err = errors.New("the daemon closed the connection")
		}
		if err != nil {
			c.fail(err)
			return
		}
		c.mu.Lock()
		ch := c.waiting[f.ID]
		if f.Type == "response" || f.Type == "end" {
			delete(c.waiting, f.ID)
		}
		c.mu.Unlock()
		if ch == nil {
			continue
		}
		select {
		case ch <- f:
		case <-c.done:
			return
		}
	}
}

func (c *Conn) fail(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err == nil {
		c.err = fmt.Errorf("the connection to Centurion broke: %w", err)
		close(c.done)
		c.conn.Close()
	}
}

// Close closes the connection, which releases what it holds.
func (c *Conn) Close() { c.fail(net.ErrClosed) }

func (c *Conn) broken() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// send writes a request and returns where its frames arrive.
func (c *Conn) send(op string, args any, buffer int) (chan frame, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return nil, c.err
	}
	c.next++
	ch := make(chan frame, buffer)
	c.waiting[c.next] = ch
	c.conn.SetWriteDeadline(time.Now().Add(callTimeout))
	if err := writeFrame(c.conn, map[string]any{"type": "request", "id": c.next, "op": op, "args": args}); err != nil {
		return nil, fmt.Errorf("the connection to Centurion broke: %w", err)
	}
	return ch, nil
}

// Call asks for one operation and reads its result into result, which may be
// nil. A refusal of the daemon is an *Error; any other error leaves it unknown
// whether the daemon did it.
func (c *Conn) Call(ctx context.Context, op string, args, result any) error {
	if args == nil {
		args = struct{}{}
	}
	ch, err := c.send(op, args, 1)
	if err != nil {
		return err
	}
	timeout := time.NewTimer(callTimeout)
	defer timeout.Stop()
	select {
	case f := <-ch:
		switch {
		case f.Error != nil:
			return f.Error
		case result == nil:
			return nil
		}
		return json.Unmarshal(f.Result, result)
	case <-c.done:
		return c.broken()
	case <-ctx.Done():
		return ctx.Err()
	case <-timeout.C:
		c.fail(errors.New("no reply"))
		return c.broken()
	}
}
