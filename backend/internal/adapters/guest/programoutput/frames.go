// Package programoutput is how minke-guest tells the API, over one stream, what a program
// writes and how it ends. The microsandbox CLI alone cannot say that: it knows no signals, and
// takes a program for running while anything that it started still holds its outputs open.
//
// A frame is a byte for its kind, four bytes for the length of its data, and the data. Both
// ends are from the same build of Minke, but an agent that is root in its VM can write
// anything here. So a reader trusts no length.
package programoutput

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strconv"
	"sync"
)

// Kind is what a frame holds.
type Kind byte

// The kinds.
const (
	Started Kind = 1 // The program runs, or its end follows. No data.
	Stdout  Kind = 2
	Stderr  Kind = 3
	Ended   Kind = 4 // The exit code as a decimal number. Output may still follow.
	// InputNotRead means that a program with a terminal did not read what was typed, and that
	// it was dropped. No data.
	InputNotRead Kind = 5
)

const (
	headerBytes = 5
	// MaxData is the most that one frame holds.
	MaxData = 64 << 10
)

// Writer writes frames. Several goroutines may use it.
type Writer struct {
	mu  sync.Mutex
	out io.Writer
}

// NewWriter returns a Writer.
func NewWriter(out io.Writer) *Writer { return &Writer{out: out} }

// Write writes data in as many frames as it takes, and at least one.
func (w *Writer) Write(kind Kind, data []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	for {
		part := data[:min(len(data), MaxData)]
		frame := make([]byte, headerBytes, headerBytes+len(part))
		frame[0] = byte(kind)
		binary.BigEndian.PutUint32(frame[1:], uint32(len(part))) //nolint:gosec // At most MaxData.
		if _, err := w.out.Write(append(frame, part...)); err != nil {
			return err
		}
		if data = data[len(part):]; len(data) == 0 {
			return nil
		}
	}
}

// WriteEnd writes the exit code.
func (w *Writer) WriteEnd(code int) error { return w.Write(Ended, []byte(strconv.Itoa(code))) }

// Reader reads frames.
type Reader struct {
	in     io.Reader
	header [headerBytes]byte
	data   [MaxData]byte
}

// NewReader returns a Reader.
func NewReader(in io.Reader) *Reader { return &Reader{in: in} }

// Next returns the next frame, whose data counts until the next call. It returns io.EOF at
// the end.
func (r *Reader) Next() (Kind, []byte, error) {
	if _, err := io.ReadFull(r.in, r.header[:]); err != nil {
		return 0, nil, err
	}
	kind, length := Kind(r.header[0]), binary.BigEndian.Uint32(r.header[1:])
	if kind < Started || kind > InputNotRead || length > MaxData {
		return 0, nil, errors.New("what the sandbox sends is not from minke-guest")
	}
	if _, err := io.ReadFull(r.in, r.data[:length]); err != nil {
		return 0, nil, fmt.Errorf("the output ended in the middle: %w", err)
	}
	return kind, r.data[:length], nil
}

// ExitCode reads the data of an Ended frame.
func ExitCode(data []byte) (int, error) {
	code, err := strconv.Atoi(string(data))
	if err != nil || code < 0 || code > 255 {
		return 0, fmt.Errorf("%q is no exit code", data)
	}
	return code, nil
}
