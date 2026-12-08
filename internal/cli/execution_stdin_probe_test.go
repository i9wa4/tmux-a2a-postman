package cli

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestStdinHasDataReturnsForOpenSilentPipe(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	t.Cleanup(func() { _ = w.Close() }) // not closed before the probe returns: stdin stays open and silent

	start := time.Now()
	got, err := stdinHasData(context.Background(), r, 50*time.Millisecond)
	if err != nil || got {
		t.Fatalf("silent open pipe = (%v, %v), want (false, nil)", got, err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("probe blocked for %v", elapsed)
	}
}

func TestStdinHasDataStopsAtContextDeadline(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	t.Cleanup(func() { _ = w.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	got, err := stdinHasData(ctx, r, time.Minute)
	if got || err == nil {
		t.Fatalf("expired context = (%v, %v), want (false, error)", got, err)
	}
}

func TestStdinHasDataDetectsPipedInput(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	if _, err := w.WriteString("x"); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := stdinHasData(context.Background(), r, time.Minute)
	if err != nil || !got {
		t.Fatalf("piped byte = (%v, %v), want (true, nil)", got, err)
	}
}

func TestStdinHasDataEmptyClosedPipe(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := stdinHasData(context.Background(), r, time.Minute)
	if err != nil || got {
		t.Fatalf("closed empty pipe = (%v, %v), want (false, nil)", got, err)
	}
}
