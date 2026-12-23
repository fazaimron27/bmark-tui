package platform

import (
	"os"
	"testing"
)

func TestIsTTYRequiresBothStdinAndStdoutTerminals(t *testing.T) {
	origIn, origOut := os.Stdin, os.Stdout
	t.Cleanup(func() {
		os.Stdin = origIn
		os.Stdout = origOut
	})

	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe() error = %v", err)
	}
	t.Cleanup(func() { _ = inR.Close(); _ = inW.Close() })

	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe() error = %v", err)
	}
	t.Cleanup(func() { _ = outR.Close(); _ = outW.Close() })

	inFile, err := os.CreateTemp(t.TempDir(), "stdin")
	if err != nil {
		t.Fatalf("CreateTemp(stdin) error = %v", err)
	}
	t.Cleanup(func() { _ = inFile.Close() })

	outFile, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatalf("CreateTemp(stdout) error = %v", err)
	}
	t.Cleanup(func() { _ = outFile.Close() })

	tests := []struct {
		name   string
		stdin  *os.File
		stdout *os.File
	}{
		{name: "both pipes", stdin: inR, stdout: outW},
		{name: "pipe stdin, file stdout", stdin: inR, stdout: outFile},
		{name: "file stdin, pipe stdout", stdin: inFile, stdout: outW},
		{name: "both files", stdin: inFile, stdout: outFile},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			os.Stdin = tt.stdin
			os.Stdout = tt.stdout
			if IsTTY() {
				t.Fatal("IsTTY() = true, want false")
			}
		})
	}
}
