// Package terminal carries a person's shell in a sandbox to their browser.
// What the person types reaches the sandbox in frames, so the size of
// their window travels with it; the shell's output comes back as it is.
package terminal

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// Kinds of frame.
const (
	Input byte = 0 // what the person typed
	Size  byte = 1 // the window's columns and rows, two bytes each
)

// MaxFrame is the most a frame carries.
const MaxFrame = 1 << 16

// Message is a frame as the browser sends it: its kind, then what it
// carries.
func Message(kind byte, payload []byte) []byte {
	return append([]byte{kind}, payload...)
}

// SizePayload is what a Size frame carries.
func SizePayload(cols, rows uint16) []byte {
	return binary.BigEndian.AppendUint16(binary.BigEndian.AppendUint16(nil, cols), rows)
}

// Forward writes a message from the browser to w as a frame, refusing
// what is no frame.
func Forward(w io.Writer, msg []byte) error {
	if len(msg) == 0 {
		return errors.New("an empty message")
	}
	kind, payload := msg[0], msg[1:]
	switch {
	case kind != Input && kind != Size:
		return fmt.Errorf("no frame of kind %d", kind)
	case kind == Size && len(payload) != 4:
		return errors.New("a size is two numbers of two bytes")
	case len(payload) > MaxFrame:
		return fmt.Errorf("a frame carries at most %d bytes", MaxFrame)
	}
	head := binary.BigEndian.AppendUint32([]byte{kind}, uint32(len(payload)))
	_, err := w.Write(append(head, payload...))
	return err
}

// read reads frames from r until it ends, handing input to in and window
// sizes to size.
func read(r io.Reader, in io.Writer, size func(cols, rows uint16) error) error {
	head := make([]byte, 5)
	buf := make([]byte, MaxFrame)
	for {
		if _, err := io.ReadFull(r, head); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		n := binary.BigEndian.Uint32(head[1:])
		if n > MaxFrame {
			return fmt.Errorf("a frame of %d bytes", n)
		}
		p := buf[:n]
		if _, err := io.ReadFull(r, p); err != nil {
			return err
		}
		switch head[0] {
		case Input:
			if _, err := in.Write(p); err != nil {
				return err
			}
		case Size:
			if n != 4 {
				return errors.New("a size frame of the wrong length")
			}
			if err := size(binary.BigEndian.Uint16(p), binary.BigEndian.Uint16(p[2:])); err != nil {
				return err
			}
		default:
			return fmt.Errorf("no frame of kind %d", head[0])
		}
	}
}
