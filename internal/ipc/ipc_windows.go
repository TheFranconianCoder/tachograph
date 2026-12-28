//go:build windows

package ipc

import (
	"context"
	"net"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

func endpoint() (string, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}

	return `\\.\pipe\tachograph-` + user.User.Sid.String(), nil
}

func dial(timeout time.Duration) (net.Conn, error) {
	path, err := endpoint()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	return winio.DialPipeContext(ctx, path)
}

func listen() (net.Listener, func(), error) {
	path, err := endpoint()
	if err != nil {
		return nil, nil, err
	}
	if conn, dialErr := dial(250 * time.Millisecond); dialErr == nil {
		//nolint:errcheck // closing the probe connection has no recovery path
		_ = conn.Close()

		return nil, nil, ErrAlreadyRunning
	}
	ln, err := winio.ListenPipe(path, nil)
	if err != nil {
		if conn, dialErr := dial(250 * time.Millisecond); dialErr == nil {
			//nolint:errcheck // closing the probe connection has no recovery path
			_ = conn.Close()

			return nil, nil, ErrAlreadyRunning
		}

		return nil, nil, err
	}

	return ln, func() {}, nil
}
