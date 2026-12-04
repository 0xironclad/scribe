package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

type response struct {
	status int
	body   string
	err    error
}

func startServe(t *testing.T, handler http.HandlerFunc, timeout time.Duration) (addr string, stop context.CancelFunc, done chan error) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done = make(chan error, 1)
	go func() { done <- serve(ctx, ln, handler, timeout, slog.New(slog.DiscardHandler)) }()
	return ln.Addr().String(), cancel, done
}

func get(addr string) chan response {
	ch := make(chan response, 1)
	go func() {
		resp, err := http.Get("http://" + addr)
		if err != nil {
			ch <- response{err: err}
			return
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		ch <- response{resp.StatusCode, string(body), err}
	}()
	return ch
}

func TestServeFinishesInFlightRequests(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	addr, stop, done := startServe(t, func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		io.WriteString(w, "finished")
	}, 5*time.Second)

	result := get(addr)
	<-started
	stop()

	select {
	case err := <-done:
		t.Fatalf("serve returned while a request was still running: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	if conn, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		conn.Close()
		t.Fatal("new connections must be refused during shutdown")
	}

	close(release)

	got := <-result
	if got.err != nil || got.status != http.StatusOK || got.body != "finished" {
		t.Fatalf("in-flight request got status %d body %q err %v", got.status, got.body, got.err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serve returned %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve did not return after the request finished")
	}
}

func TestServeGivesUpAfterTimeout(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(release) })
	addr, stop, done := startServe(t, func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
	}, 100*time.Millisecond)

	result := get(addr)
	<-started
	stop()

	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "shutdown") {
			t.Fatalf("serve returned %v, want a shutdown timeout error", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("serve ignored the shutdown timeout")
	}
	if got := <-result; got.err == nil {
		t.Fatalf("stuck request should have been cut off, got status %d", got.status)
	}
}
