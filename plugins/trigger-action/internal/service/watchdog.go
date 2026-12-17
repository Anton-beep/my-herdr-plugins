package service

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

const (
	defaultWatchdogInterval    = 5 * time.Second
	defaultWatchdogTimeout     = 2 * time.Second
	defaultWatchdogMaxFailures = 4

	maxPingResponseBytes = 64 * 1024
	pingRequest          = "{\"id\":\"watchdog\",\"method\":\"ping\",\"params\":{}}\n"
)

// ErrHerdrGone reports that Herdr stopped answering pings for the configured
// number of consecutive attempts.
var ErrHerdrGone = errors.New("herdr server unavailable")

// Watchdog periodically pings the Herdr Unix socket and reports when the
// server has been unreachable for MaxFailures consecutive attempts.
type Watchdog struct {
	SocketPath  string
	Interval    time.Duration
	Timeout     time.Duration
	MaxFailures int
}

// Run pings the Herdr socket immediately and then on every Interval until ctx
// is canceled or MaxFailures consecutive pings fail. It returns ctx.Err() on
// cancellation and an error wrapping ErrHerdrGone when the server is gone.
func (w Watchdog) Run(ctx context.Context) error {
	if w.SocketPath == "" {
		return errors.New("watchdog: socket path is empty")
	}
	interval := w.Interval
	if interval <= 0 {
		interval = defaultWatchdogInterval
	}
	timeout := w.Timeout
	if timeout <= 0 {
		timeout = defaultWatchdogTimeout
	}
	maxFailures := w.MaxFailures
	if maxFailures <= 0 {
		maxFailures = defaultWatchdogMaxFailures
	}

	failures := 0
	check := func() error {
		pingErr := Ping(ctx, w.SocketPath, timeout)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if pingErr != nil {
			failures++
			if failures >= maxFailures {
				return fmt.Errorf("%w: %d consecutive ping failures at %s: %w", ErrHerdrGone, failures, w.SocketPath, pingErr)
			}
			return nil
		}
		failures = 0
		return nil
	}

	if err := check(); err != nil {
		return err
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if err := check(); err != nil {
				return err
			}
		}
	}
}

// Ping sends a raw Herdr socket ping request and requires a pong response.
func Ping(ctx context.Context, socketPath string, timeout time.Duration) error {
	if socketPath == "" {
		return errors.New("ping herdr socket: socket path is empty")
	}
	if timeout <= 0 {
		timeout = defaultWatchdogTimeout
	}

	dialCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	dialer := net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(dialCtx, "unix", socketPath)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("ping herdr socket %s: dial: %w", socketPath, ctxErr)
		}
		return fmt.Errorf("ping herdr socket %s: dial: %w", socketPath, err)
	}
	defer conn.Close()

	if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		return fmt.Errorf("ping herdr socket %s: set deadline: %w", socketPath, err)
	}
	stopCancel := context.AfterFunc(ctx, func() {
		_ = conn.SetDeadline(time.Now())
	})
	defer stopCancel()

	fail := func(op string, err error) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("ping herdr socket %s: %s: %w", socketPath, op, ctxErr)
		}
		return fmt.Errorf("ping herdr socket %s: %s: %w", socketPath, op, err)
	}

	if _, err := io.WriteString(conn, pingRequest); err != nil {
		return fail("write request", err)
	}

	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 1024), maxPingResponseBytes)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return fail("read response", err)
		}
		return fail("read response", io.ErrUnexpectedEOF)
	}

	var response struct {
		Result struct {
			Type string `json:"type"`
		} `json:"result"`
	}
	if err := json.Unmarshal(scanner.Bytes(), &response); err != nil {
		return fmt.Errorf("ping herdr socket %s: decode response: %w", socketPath, err)
	}
	if response.Result.Type != "pong" {
		return fmt.Errorf("ping herdr socket %s: unexpected response type %q", socketPath, response.Result.Type)
	}
	return nil
}
