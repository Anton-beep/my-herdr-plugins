package service

import (
	"bufio"
	"context"
	"errors"
	"net"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

const testPingRequest = "{\"id\":\"watchdog\",\"method\":\"ping\",\"params\":{}}\n"
const testPongResponse = "{\"id\":\"watchdog\",\"result\":{\"type\":\"pong\"}}\n"

func startFakeHerdrSocket(t *testing.T, handle func(conn net.Conn, attempt int)) (string, <-chan int) {
	t.Helper()
	socketPath := filepath.Join(t.TempDir(), "herdr.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatalf("listen fake herdr socket: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	attempts := make(chan int, 128)
	var counter atomic.Int32
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			attempt := int(counter.Add(1))
			attempts <- attempt
			go handle(conn, attempt)
		}
	}()
	return socketPath, attempts
}

func handlePong(conn net.Conn, _ int) {
	defer conn.Close()
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return
	}
	response := testPongResponse
	if line != testPingRequest {
		response = "{\"id\":\"watchdog\",\"result\":{\"type\":\"error\"}}\n"
	}
	_, _ = conn.Write([]byte(response))
}

func waitAttempts(t *testing.T, attempts <-chan int, want int, result <-chan error) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for seen := 0; seen < want; {
		select {
		case <-attempts:
			seen++
		case err := <-result:
			t.Fatalf("Run() returned early after %d pings: %v", seen, err)
		case <-deadline:
			t.Fatalf("timed out after %d of %d pings", seen, want)
		}
	}
}

func TestWatchdogStaysUntilContextCanceled(t *testing.T) {
	socketPath, attempts := startFakeHerdrSocket(t, handlePong)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		result <- Watchdog{
			SocketPath:  socketPath,
			Interval:    5 * time.Millisecond,
			Timeout:     200 * time.Millisecond,
			MaxFailures: 3,
		}.Run(ctx)
	}()

	waitAttempts(t, attempts, 2, result)
	cancel()

	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Run() error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run() did not return after context cancel")
	}
}

func TestWatchdogReturnsHerdrGoneAfterConsecutiveFailures(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "missing.sock")

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := Watchdog{
		SocketPath:  socketPath,
		Interval:    5 * time.Millisecond,
		Timeout:     5 * time.Millisecond,
		MaxFailures: 3,
	}.Run(ctx)

	if !errors.Is(err, ErrHerdrGone) {
		t.Fatalf("Run() error = %v, want ErrHerdrGone", err)
	}
}

func TestWatchdogResetsFailureCountAfterSuccess(t *testing.T) {
	handle := func(conn net.Conn, attempt int) {
		defer conn.Close()
		if _, err := bufio.NewReader(conn).ReadString('\n'); err != nil {
			return
		}
		if attempt == 3 {
			_, _ = conn.Write([]byte(testPongResponse))
		}
	}
	socketPath, attempts := startFakeHerdrSocket(t, handle)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		result <- Watchdog{
			SocketPath:  socketPath,
			Interval:    5 * time.Millisecond,
			Timeout:     200 * time.Millisecond,
			MaxFailures: 3,
		}.Run(ctx)
	}()

	// Two failures (count 2), one success (reset), then two more failures
	// (count 2) must not reach MaxFailures.
	waitAttempts(t, attempts, 5, result)
	select {
	case err := <-result:
		t.Fatalf("Run() returned before cancel: %v", err)
	default:
	}
	cancel()

	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Run() error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run() did not return after context cancel")
	}
}

func TestPingRejectsBadResponseAndTimeout(t *testing.T) {
	t.Run("non-pong response", func(t *testing.T) {
		socketPath, attempts := startFakeHerdrSocket(t, func(conn net.Conn, _ int) {
			defer conn.Close()
			_, _ = bufio.NewReader(conn).ReadString('\n')
			_, _ = conn.Write([]byte("{\"id\":\"watchdog\",\"result\":{\"type\":\"unexpected\"}}\n"))
		})
		err := Ping(context.Background(), socketPath, time.Second)
		if err == nil {
			t.Fatal("Ping() error = nil, want error for non-pong response")
		}
		<-attempts
	})

	t.Run("hung socket", func(t *testing.T) {
		done := make(chan struct{})
		t.Cleanup(func() { close(done) })
		socketPath, attempts := startFakeHerdrSocket(t, func(conn net.Conn, _ int) {
			defer conn.Close()
			<-done
		})
		start := time.Now()
		err := Ping(context.Background(), socketPath, 50*time.Millisecond)
		elapsed := time.Since(start)
		if err == nil {
			t.Fatal("Ping() error = nil, want timeout error")
		}
		if elapsed > time.Second {
			t.Errorf("Ping() took %v, want release near 50ms timeout", elapsed)
		}
		<-attempts
	})
}
