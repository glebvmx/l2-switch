// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
)

const (
	maxBody   = 4 << 20
	maxPorts  = 256 // Includes an over-limit candidate for rejection tests.
	maxList   = 4096
	maxFrame  = 4096
	maxReplay = 1_000_000
)

var (
	errLimit = errors.New("driver record exceeds bounds")
	errWire  = errors.New("malformed driver record")
)

// Client is a single-writer connection. A transport failure stops further
// requests because the last event may already have been applied.
type Client struct {
	cmd    *exec.Cmd
	input  io.WriteCloser
	output io.ReadCloser
	err    error
}

func Start(path string) (*Client, error) {
	cmd := exec.Command(path)
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &Client{cmd: cmd, input: in, output: out}, nil
}

// PID identifies the live driver for Linux process measurements.
func (c *Client) PID() int {
	if c.cmd == nil {
		return 0
	}
	return c.cmd.Process.Pid
}

func (c *Client) Close() error {
	if c.cmd == nil {
		return c.err
	}
	err := c.input.Close()
	if c.err != nil {
		c.output.Close()
	}
	c.err = errors.Join(c.err, err, c.cmd.Wait())
	c.cmd = nil
	return c.err
}

func (c *Client) call(op byte, e *encoder) (Response, error) {
	if c.err != nil {
		return Response{}, c.err
	}
	if e == nil {
		e = &encoder{}
	}
	if e.err != nil {
		return Response{}, e.err
	}
	if len(e.buf) >= maxBody {
		return Response{}, errLimit
	}
	if c.cmd == nil {
		return Response{}, io.ErrClosedPipe
	}
	response, err := c.exchange(op, e.buf)
	if err != nil {
		c.err = fmt.Errorf("driver request %d: %w", op, err)
		return Response{}, c.err
	}
	return response, nil
}

func (c *Client) exchange(op byte, payload []byte) (Response, error) {
	request := make([]byte, 5, 5+len(payload))
	binary.BigEndian.PutUint32(request, uint32(1+len(payload)))
	request[4] = op
	request = append(request, payload...)
	if n, err := c.input.Write(request); err != nil {
		return Response{}, err
	} else if n != len(request) {
		return Response{}, io.ErrShortWrite
	}
	var header [4]byte
	if _, err := io.ReadFull(c.output, header[:]); err != nil {
		return Response{}, err
	}
	size := binary.BigEndian.Uint32(header[:])
	if size == 0 || size > maxBody {
		return Response{}, errLimit
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(c.output, body); err != nil {
		return Response{}, err
	}
	return decode(op, body)
}

func decode(op byte, body []byte) (Response, error) {
	var resp Response
	r := bytes.NewReader(body)
	read := func(v any) error { return binary.Read(r, binary.BigEndian, v) }
	var status byte
	var count uint16
	if read(&status) != nil || status > 1 || read(&resp.Generation) != nil ||
		read(&resp.Sequence) != nil || read(&resp.Now) != nil ||
		read(&count) != nil || count > 255 || (op != receive && count != 0) {
		return Response{}, errWire
	}
	resp.Accepted = status == 1
	for range count {
		var port, size uint16
		if read(&port) != nil || read(&size) != nil || size < 14 || size > 1518 || int(size) > r.Len() {
			return Response{}, errWire
		}
		data := make([]byte, size)
		if _, err := io.ReadFull(r, data); err != nil {
			return Response{}, err
		}
		resp.Outputs = append(resp.Outputs, Output{Port: port, Bytes: data})
	}
	switch op {
	case snapshot:
		var entries uint32
		if read(&entries) != nil || entries > 65535 || int(entries)*20 != r.Len() {
			return Response{}, errWire
		}
		if entries != 0 {
			resp.FDB = make([]Entry, entries)
			if read(resp.FDB) != nil {
				return Response{}, errWire
			}
		}
	case replay:
		if read(&resp.Frames) != nil || read(&resp.Checksum) != nil {
			return Response{}, errWire
		}
	}
	if r.Len() != 0 {
		return Response{}, errWire
	}
	return resp, nil
}
