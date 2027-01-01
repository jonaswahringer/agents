package door

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"sync"
	"time"

	"github.com/hashicorp/yamux"
)

// Pipe is the in and out of a program as one stream.
type Pipe struct {
	io.Reader
	io.WriteCloser
}

// stream reports a deadline the way Go's own connections do. Without this, the
// encryption takes the first one, which the web server uses to stop waiting,
// for the end of the connection.
type stream struct{ net.Conn }

func (s stream) Read(p []byte) (int, error) {
	n, err := s.Conn.Read(p)
	if errors.Is(err, yamux.ErrTimeout) {
		err = os.ErrDeadlineExceeded
	}
	return n, err
}

func settings() *yamux.Config {
	c := yamux.DefaultConfig()
	c.LogOutput = io.Discard
	// All windows together are the most that the door can be made to hold. The
	// pipe is short, so small ones are as fast.
	c.MaxStreamWindowSize = 256 << 10
	c.AcceptBacklog = maxConnections
	// A ping makes the other side work and wait, so neither side sends any.
	c.EnableKeepAlive = false
	// A connection that one side has closed still takes memory.
	c.StreamCloseTimeout = 10 * time.Second
	return c
}

// maxConnections is how many a sandbox can have open at once.
const maxConnections = 256

// Answer serves the pipe of a sandbox until it closes.
func (d *Door) Answer(pipe Pipe) error {
	session, err := yamux.Server(Pipe{&frames{in: pipe.Reader}, pipe.WriteCloser}, settings())
	if err != nil {
		return err
	}
	defer session.Close()
	open := make(chan struct{}, maxConnections)
	for {
		open <- struct{}{}
		conn, err := session.Accept()
		if err != nil {
			return err
		}
		if session.NumStreams() > 2*maxConnections {
			return errors.New("the sandbox leaves too many connections half open")
		}
		go func() {
			defer func() { <-open }()
			d.Serve(stream{conn})
		}()
	}
}

// frames reads along with what the sandbox sends and ends the connection when
// it is something that Link never sends.
type frames struct {
	in   io.Reader
	head []byte // of the frame that is coming in
	left uint32 // of its content
}

var errPing = errors.New("the sandbox sent something that link does not send")

func (f *frames) Read(p []byte) (int, error) {
	n, err := f.in.Read(p)
	for text := p[:n]; len(text) > 0; {
		if f.left > 0 {
			skip := min(int(f.left), len(text))
			f.left, text = f.left-uint32(skip), text[skip:]
			continue
		}
		take := min(12-len(f.head), len(text))
		f.head, text = append(f.head, text[:take]...), text[take:]
		if len(f.head) < 12 {
			continue
		}
		switch kind := f.head[1]; kind {
		case 0: // data
			f.left = binary.BigEndian.Uint32(f.head[8:])
		case 2: // a ping
			return 0, errPing
		}
		f.head = f.head[:0]
	}
	return n, err
}

// Link is the other end, in the sandbox: it takes connections on an address
// there and sends them through the pipe. It calls ready when it listens.
func Link(address string, pipe Pipe, ready func()) error {
	session, err := yamux.Client(pipe, settings())
	if err != nil {
		return err
	}
	defer session.Close()
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	defer listener.Close()
	go func() { <-session.CloseChan(); listener.Close() }()
	ready()
	for {
		conn, err := listener.Accept()
		if errors.Is(err, net.ErrClosed) {
			return nil
		} else if err != nil {
			return err
		}
		go func() {
			defer conn.Close()
			out, err := session.Open()
			if err != nil {
				return
			}
			defer out.Close()
			var sending sync.WaitGroup
			sending.Go(func() { io.Copy(out, conn); out.Close() })
			io.Copy(conn, out)
			// The door has closed, so nothing that is still being sent gets
			// anywhere. It is read for a moment, because closing at once would
			// also drop the answer.
			out.Close()
			conn.(*net.TCPConn).CloseWrite()
			conn.SetReadDeadline(time.Now().Add(2 * time.Second))
			sending.Wait()
			io.Copy(io.Discard, conn)
		}()
	}
}
