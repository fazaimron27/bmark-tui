package sync

import (
	"context"
	"errors"
	"testing"

	"github.com/fazaimron27/bmark-tui/internal/errs"
)

func TestDefaultRunnerNotConfigured(t *testing.T) {
	t.Parallel()

	result, err := DefaultRunner{}.Run(context.Background(), Options{})
	if !errors.Is(err, errs.ErrNotConfigured) {
		t.Fatalf("DefaultRunner.Run() error = %v, want ErrNotConfigured", err)
	}
	if result != (Result{}) {
		t.Fatalf("DefaultRunner.Run() result = %#v, want zero", result)
	}

	result, err = Run(context.Background(), Options{})
	if !errors.Is(err, errs.ErrNotConfigured) {
		t.Fatalf("Run() error = %v, want ErrNotConfigured", err)
	}
	if result != (Result{}) {
		t.Fatalf("Run() result = %#v, want zero", result)
	}
}

func TestRunnerFunc(t *testing.T) {
	t.Parallel()

	var got Options
	want := Result{Pulled: 1, Pushed: 2, Unchanged: 3, DryRun: true}
	runner := RunnerFunc(func(_ context.Context, opts Options) (Result, error) {
		got = opts
		return want, nil
	})

	opts := Options{DryRun: true}
	gotResult, err := runner.Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("RunnerFunc.Run() error = %v", err)
	}
	if gotResult != want {
		t.Fatalf("RunnerFunc.Run() result = %#v, want %#v", gotResult, want)
	}
	if got.DryRun != true {
		t.Fatalf("options = %#v, want DryRun true", got)
	}
}
