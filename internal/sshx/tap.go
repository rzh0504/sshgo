package sshx

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
)

// Tap wraps a connection and keeps the bytes read through it, so that an
// app can find a marker in a terminal's output without taking it away from
// the terminal.
type Tap struct {
	conn  io.ReadWriteCloser
	limit int

	mu     sync.Mutex
	buf    []byte
	base   int64
	total  int64
	closed bool
	notify chan struct{}
}

// NewTap wraps conn, keeping at most limit bytes of what it reads.
func NewTap(conn io.ReadWriteCloser, limit int) *Tap {
	if limit <= 0 {
		limit = 1 << 20
	}
	return &Tap{conn: conn, limit: limit, notify: make(chan struct{})}
}

// Read reads from the connection and keeps a copy of what it read.
func (t *Tap) Read(p []byte) (int, error) {
	n, err := t.conn.Read(p)
	if n > 0 {
		t.mu.Lock()
		t.buf = append(t.buf, p[:n]...)
		if over := len(t.buf) - t.limit; over > 0 {
			t.buf = append([]byte(nil), t.buf[over:]...)
			t.base += int64(over)
		}
		t.total += int64(n)
		t.signalLocked()
		t.mu.Unlock()
	}
	if err != nil {
		t.mu.Lock()
		t.closed = true
		t.signalLocked()
		t.mu.Unlock()
	}
	return n, err
}

func (t *Tap) Write(p []byte) (int, error) { return t.conn.Write(p) }

func (t *Tap) Close() error {
	t.mu.Lock()
	t.closed = true
	t.signalLocked()
	t.mu.Unlock()
	return t.conn.Close()
}

// Resize tells the connection the terminal's size when it takes one.
func (t *Tap) Resize(cols, rows int) error {
	if r, ok := t.conn.(interface{ Resize(cols, rows int) error }); ok {
		return r.Resize(cols, rows)
	}
	return nil
}

// Position is how many bytes the connection has delivered so far.
func (t *Tap) Position() int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.total
}

// WaitFor waits until marker appears in what was read after from. It
// returns the bytes from from through the end of the marker, whether some
// of them were no longer kept, and the position just past the marker. An
// ended connection or an ended context returns what was kept and why.
func (t *Tap) WaitFor(ctx context.Context, from int64, marker string) ([]byte, bool, int64, error) {
	return t.WaitForSequence(ctx, from, marker, "")
}

// WaitForSequence waits until marker and then end appear after from. It is
// WaitFor for a sequence whose tail, such as a status code, is not known
// before it arrives.
func (t *Tap) WaitForSequence(ctx context.Context, from int64, marker, end string) ([]byte, bool, int64, error) {
	if marker == "" {
		return nil, false, 0, errors.New("sshx: empty marker")
	}
	needle := []byte(marker)
	stop := []byte(end)
	for {
		t.mu.Lock()
		start := max(from, t.base)
		lost := from < t.base
		off := int(start - t.base)
		if off > len(t.buf) {
			off = len(t.buf)
		}
		if i := bytes.Index(t.buf[off:], needle); i >= 0 {
			at := off + i + len(needle)
			through := at
			found := end == ""
			if !found {
				if j := bytes.Index(t.buf[at:], stop); j >= 0 {
					through = at + j + len(stop)
					found = true
				}
			}
			if found {
				data := append([]byte(nil), t.buf[off:through]...)
				t.mu.Unlock()
				return data, lost, t.base + int64(through), nil
			}
		}
		if t.closed {
			data := append([]byte(nil), t.buf[off:]...)
			total := t.total
			t.mu.Unlock()
			return data, lost, total, io.EOF
		}
		notify := t.notify
		t.mu.Unlock()
		select {
		case <-notify:
		case <-ctx.Done():
			t.mu.Lock()
			start := max(from, t.base)
			lost := from < t.base
			off := int(start - t.base)
			if off > len(t.buf) {
				off = len(t.buf)
			}
			data := append([]byte(nil), t.buf[off:]...)
			total := t.total
			t.mu.Unlock()
			return data, lost, total, ctx.Err()
		}
	}
}

// WaitForData waits until more than from bytes have been read, then
// returns what was kept from there, whether bytes were lost, and the
// position after them.
func (t *Tap) WaitForData(ctx context.Context, from int64) ([]byte, bool, int64, error) {
	for {
		t.mu.Lock()
		start := max(from, t.base)
		lost := from < t.base
		off := int(start - t.base)
		if off > len(t.buf) {
			off = len(t.buf)
		}
		total := t.total
		if total > start {
			data := append([]byte(nil), t.buf[off:]...)
			t.mu.Unlock()
			return data, lost, total, nil
		}
		if t.closed {
			data := append([]byte(nil), t.buf[off:]...)
			t.mu.Unlock()
			return data, lost, total, io.EOF
		}
		notify := t.notify
		t.mu.Unlock()
		select {
		case <-notify:
		case <-ctx.Done():
			t.mu.Lock()
			start := max(from, t.base)
			lost := from < t.base
			off := int(start - t.base)
			if off > len(t.buf) {
				off = len(t.buf)
			}
			data := append([]byte(nil), t.buf[off:]...)
			total := t.total
			t.mu.Unlock()
			return data, lost, total, ctx.Err()
		}
	}
}

// WaitForOSC waits for one of the OSC sequences that start with prefixes
// through its BEL or ST terminator.
func (t *Tap) WaitForOSC(ctx context.Context, from int64, prefixes ...string) ([]byte, bool, int64, error) {
	matches := make([][]byte, 0, len(prefixes))
	for _, prefix := range prefixes {
		if prefix != "" {
			matches = append(matches, []byte(prefix))
		}
	}
	if len(matches) == 0 {
		return nil, false, 0, errors.New("sshx: empty OSC prefix")
	}
	for {
		t.mu.Lock()
		start := max(from, t.base)
		lost := from < t.base
		off := int(start - t.base)
		if off > len(t.buf) {
			off = len(t.buf)
		}
		at := -1
		for _, needle := range matches {
			if i := bytes.Index(t.buf[off:], needle); i >= 0 {
				candidate := off + i + len(needle)
				if at < 0 || candidate < at {
					at = candidate
				}
			}
		}
		if at >= 0 {
			for j := at; j < len(t.buf); j++ {
				through := 0
				switch {
				case t.buf[j] == 0x07:
					through = j + 1
				case t.buf[j] == 0x1b && j+1 < len(t.buf) && t.buf[j+1] == '\\':
					through = j + 2
				}
				if through > 0 {
					data := append([]byte(nil), t.buf[off:through]...)
					t.mu.Unlock()
					return data, lost, t.base + int64(through), nil
				}
			}
		}
		if t.closed {
			data := append([]byte(nil), t.buf[off:]...)
			total := t.total
			t.mu.Unlock()
			return data, lost, total, io.EOF
		}
		notify := t.notify
		t.mu.Unlock()
		select {
		case <-notify:
		case <-ctx.Done():
			t.mu.Lock()
			start := max(from, t.base)
			lost := from < t.base
			off := int(start - t.base)
			if off > len(t.buf) {
				off = len(t.buf)
			}
			data := append([]byte(nil), t.buf[off:]...)
			total := t.total
			t.mu.Unlock()
			return data, lost, total, ctx.Err()
		}
	}
}

// signalLocked wakes every waiter, then arms a channel for the next change.
func (t *Tap) signalLocked() {
	close(t.notify)
	t.notify = make(chan struct{})
}
