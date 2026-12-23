package helpers

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestFakeClock(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	clock := NewFakeClock(start)

	if got := clock.Now(); !got.Equal(start) {
		t.Fatalf("Now() = %v, want %v", got, start)
	}

	clock.Advance(time.Minute)
	if got := clock.Now(); !got.Equal(start.Add(time.Minute)) {
		t.Fatalf("Now() after Advance = %v, want %v", got, start.Add(time.Minute))
	}

	clock.Set(start.Add(2 * time.Minute))
	if got := clock.Now(); !got.Equal(start.Add(2 * time.Minute)) {
		t.Fatalf("Now() after Set = %v, want %v", got, start.Add(2*time.Minute))
	}

	queued := start.Add(3 * time.Minute)
	clock.Queue(queued)
	if got := clock.Func()(); !got.Equal(queued) {
		t.Fatalf("Func()() = %v, want %v", got, queued)
	}
	if got := clock.Now(); !got.Equal(queued) {
		t.Fatalf("Now() after queued call = %v, want %v", got, queued)
	}
}

func TestFakeOpener(t *testing.T) {
	t.Parallel()

	fake := &FakeOpener{}
	if err := fake.Open(context.Background(), "https://example.com", true); err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	if len(fake.Calls) != 1 || fake.Calls[0].URL != "https://example.com" || !fake.Calls[0].Incognito {
		t.Fatalf("Calls = %#v, want one incognito call", fake.Calls)
	}

	wantErr := errors.New("boom")
	fake.Err = wantErr
	if err := fake.Open(context.Background(), "https://example.org", false); !errors.Is(err, wantErr) {
		t.Fatalf("Open() error = %v, want %v", err, wantErr)
	}
}

func TestFakeClipboard(t *testing.T) {
	t.Parallel()

	fake := &FakeClipboard{}
	if err := fake.Copy(context.Background(), "hello"); err != nil {
		t.Fatalf("Copy() error = %v", err)
	}
	if len(fake.Calls) != 1 || fake.Calls[0].Text != "hello" {
		t.Fatalf("Calls = %#v, want one call with hello", fake.Calls)
	}

	wantErr := errors.New("clipboard failed")
	fake.OnCopy = func(context.Context, string) error { return wantErr }
	if err := fake.Copy(context.Background(), "world"); !errors.Is(err, wantErr) {
		t.Fatalf("Copy() error = %v, want %v", err, wantErr)
	}
}

func TestOutput(t *testing.T) {
	t.Parallel()

	output := NewOutput()
	_, _ = output.Stdout.WriteString("out")
	_, _ = output.Stderr.WriteString("err")
	if output.Stdout.String() != "out" || output.Stderr.String() != "err" {
		t.Fatalf("output = (%q, %q), want (out, err)", output.Stdout.String(), output.Stderr.String())
	}
}
