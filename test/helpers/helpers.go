// Package helpers provides test doubles and small utilities shared by bmark-tui
// tests. It must never perform real network, browser, or clipboard actions.
package helpers

import (
	"bytes"
	"context"
	"sync"
	"time"
)

// FakeClock is a concurrency-safe controllable clock.
type FakeClock struct {
	mu      sync.Mutex
	current time.Time
	queue   []time.Time
}

// NewFakeClock returns a clock set to start.
func NewFakeClock(start time.Time) *FakeClock {
	return &FakeClock{current: start}
}

// Now returns the next queued time if one exists, otherwise the current time.
func (c *FakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.queue) > 0 {
		next := c.queue[0]
		c.queue = c.queue[1:]
		c.current = next
		return next
	}

	return c.current
}

// Func returns a clock function suitable for config.Config.Now.
func (c *FakeClock) Func() func() time.Time {
	return c.Now
}

// Set changes the current time.
func (c *FakeClock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.current = t
}

// Advance moves the current time forward by d.
func (c *FakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.current = c.current.Add(d)
}

// Queue makes future Now calls return the given times in order.
func (c *FakeClock) Queue(times ...time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.queue = append(c.queue, times...)
}

// OpenCall records one Opener.Open invocation.
type OpenCall struct {
	URL       string
	Incognito bool
}

// FakeOpener records calls and returns Err (or OnOpen's result).
type FakeOpener struct {
	mu     sync.Mutex
	Calls  []OpenCall
	Err    error
	OnOpen func(ctx context.Context, url string, incognito bool) error
}

// Open records the call and returns the configured result.
func (f *FakeOpener) Open(ctx context.Context, url string, incognito bool) error {
	f.mu.Lock()
	f.Calls = append(f.Calls, OpenCall{URL: url, Incognito: incognito})
	onOpen := f.OnOpen
	err := f.Err
	f.mu.Unlock()

	if onOpen != nil {
		return onOpen(ctx, url, incognito)
	}
	return err
}

// CopyCall records one Clipboard.Copy invocation.
type CopyCall struct {
	Text string
}

// FakeClipboard records calls and returns Err (or OnCopy's result).
type FakeClipboard struct {
	mu     sync.Mutex
	Calls  []CopyCall
	Err    error
	OnCopy func(ctx context.Context, text string) error
}

// Copy records the call and returns the configured result.
func (f *FakeClipboard) Copy(ctx context.Context, text string) error {
	f.mu.Lock()
	f.Calls = append(f.Calls, CopyCall{Text: text})
	onCopy := f.OnCopy
	err := f.Err
	f.mu.Unlock()

	if onCopy != nil {
		return onCopy(ctx, text)
	}
	return err
}

// Output is an in-memory stdout/stderr capture for CLI tests.
type Output struct {
	Stdout bytes.Buffer
	Stderr bytes.Buffer
}

// NewOutput returns an empty Output capture.
func NewOutput() *Output {
	return &Output{}
}
