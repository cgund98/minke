// Package sidecar is the line protocol between the Tauri shell and this process.
//
// The shell writes one JSON line with the token to stdin, and this process
// answers with one JSON line on stdout once it is listening. After that the
// shell asks it to stop with a shutdown line, or by closing stdin, which also
// happens when the shell crashes.
package sidecar

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// minTokenLength rejects an empty or obviously weak token.
const minTokenLength = 32

type hello struct {
	Token string `json:"token"`
}

type message struct {
	Event string `json:"event"`
}

type ready struct {
	Event   string `json:"event"`
	Addr    string `json:"addr"`
	Version string `json:"version"`
}

// Conn is the sidecar's end of the protocol.
type Conn struct {
	in  *bufio.Reader
	out io.Writer
}

// NewConn returns a Conn that reads the shell's lines from in and answers on out.
func NewConn(in io.Reader, out io.Writer) *Conn {
	return &Conn{in: bufio.NewReader(in), out: out}
}

// ReadToken reads the first line, which carries the token every request needs.
func (c *Conn) ReadToken() (string, error) {
	line, err := c.in.ReadBytes('\n')
	if err != nil {
		return "", fmt.Errorf("read handshake: %w", err)
	}
	var msg hello
	// The error is dropped on purpose: it could quote part of the token.
	if json.Unmarshal(line, &msg) != nil {
		return "", errors.New("read handshake: not a JSON object")
	}
	if len(msg.Token) < minTokenLength {
		return "", fmt.Errorf("read handshake: token is shorter than %d characters", minTokenLength)
	}
	return msg.Token, nil
}

// Ready tells the shell which address the API is listening on.
func (c *Conn) Ready(addr, version string) error {
	if err := json.NewEncoder(c.out).Encode(ready{Event: "ready", Addr: addr, Version: version}); err != nil {
		return fmt.Errorf("write ready: %w", err)
	}
	return nil
}

// WaitForShutdown blocks until the shell asks this process to stop or goes away,
// and returns which of the two happened. Lines it does not know are ignored.
func (c *Conn) WaitForShutdown() string {
	for {
		line, err := c.in.ReadBytes('\n')
		var msg message
		if json.Unmarshal(line, &msg) == nil && msg.Event == "shutdown" {
			return "shutdown requested"
		}
		if err != nil {
			return "stdin closed"
		}
	}
}
