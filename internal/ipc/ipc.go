// Package ipc provides the per-user control endpoint that lets a new launch
// wake the running tray supervisor and open or focus its GUI window.
package ipc

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"
)

// ErrNotRunning reports that no tray supervisor owns the control endpoint.
var ErrNotRunning = errors.New("tachograph tray is not running")

// ErrAlreadyRunning reports that another tray supervisor owns the endpoint.
var ErrAlreadyRunning = errors.New("tachograph tray is already running")

const (
	commandOpen = "open"
	replyOK     = "ok"
	dialTimeout = 750 * time.Millisecond
	ioTimeout   = 2 * time.Second
)

// RequestOpen asks a running tray to open or focus the GUI. It returns nil
// when the request was acknowledged, and an error wrapping ErrNotRunning when
// no tray accepted the connection.
func RequestOpen() error {
	conn, err := dial(dialTimeout)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNotRunning, err)
	}
	//nolint:errcheck // closing the request connection has no recovery path
	defer conn.Close()
	if err := sendCommand(conn, commandOpen); err != nil {
		return err
	}
	line, err := bufio.NewReader(io.LimitReader(conn, 64)).ReadString('\n')
	if err != nil {
		return fmt.Errorf("read tray reply: %w", err)
	}
	if reply := strings.TrimSpace(line); reply != replyOK {
		return fmt.Errorf("unexpected tray reply %q", reply)
	}

	return nil
}

// Running reports whether a tray supervisor accepts connections on the
// control endpoint.
func Running() bool {
	conn, err := dial(dialTimeout)
	if err != nil {
		return false
	}
	//nolint:errcheck // closing the probe connection has no recovery path
	_ = conn.Close()

	return true
}

// Server accepts open requests for one tray supervisor.
type Server struct {
	listener net.Listener
	cleanup  func()
	once     sync.Once
}

// Listen binds the per-user endpoint. It returns ErrAlreadyRunning when
// another tray supervisor already owns it.
func Listen() (*Server, error) {
	ln, cleanup, err := listen()
	if err != nil {
		return nil, err
	}

	return &Server{listener: ln, cleanup: cleanup}, nil
}

// Serve dispatches open requests to onOpen until Close is called.
func (s *Server) Serve(onOpen func()) {
	if s == nil || s.listener == nil {
		return
	}
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go handleConnection(conn, onOpen)
	}
}

// Close stops accepting requests and releases the endpoint.
func (s *Server) Close() error {
	if s == nil {
		return nil
	}
	var err error
	s.once.Do(func() {
		if s.listener != nil {
			err = s.listener.Close()
		}
		if s.cleanup != nil {
			s.cleanup()
		}
	})

	return err
}

func handleConnection(conn net.Conn, onOpen func()) {
	//nolint:errcheck // closing the request connection has no recovery path
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(ioTimeout)); err != nil {
		return
	}
	line, err := bufio.NewReader(io.LimitReader(conn, 256)).ReadString('\n')
	if err != nil {
		return
	}
	if strings.TrimSpace(line) != commandOpen {
		if _, err := io.WriteString(conn, "error unknown command\n"); err != nil {
			return
		}

		return
	}
	if onOpen != nil {
		onOpen()
	}
	if _, err := io.WriteString(conn, replyOK+"\n"); err != nil {
		return
	}
}

func sendCommand(conn net.Conn, command string) error {
	if err := conn.SetDeadline(time.Now().Add(ioTimeout)); err != nil {
		return err
	}
	if _, err := io.WriteString(conn, command+"\n"); err != nil {
		return fmt.Errorf("send tray command: %w", err)
	}

	return nil
}
