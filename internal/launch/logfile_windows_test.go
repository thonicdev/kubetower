//go:build windows

package launch

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestAReadHoldingThePreviousGenerationHoldsTheRotation. On Windows a file
// is not set aside over a previous generation that Settings › Audit holds
// open. The audit file is strict: the write that asked for the rotation is
// refused and the file keeps every record it held, never emptied; once the
// read lets go, the next write rotates and lands. No record is lost.
func TestAReadHoldingThePreviousGenerationHoldsTheRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), auditFileName)
	if err := os.WriteFile(path+".1", []byte("older\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	strict, err := openLogFile(path, 16)
	if err != nil {
		t.Fatal(err)
	}
	strict.strict = true
	t.Cleanup(func() { _ = strict.Close() })
	if _, err := strict.Write([]byte("0123456789\n")); err != nil {
		t.Fatal(err)
	}

	reader, err := openShared(path + ".1")
	if err != nil {
		t.Fatal(err)
	}
	n, err := strict.Write([]byte("abcdefghij\n"))
	var renamed *os.LinkError
	if err == nil || n != 0 || !errors.As(err, &renamed) {
		t.Errorf("a write whose rotation a read held answered %d, %v, want it refused, the file not set aside", n, err)
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "0123456789\n" {
		t.Errorf("the held rotation left the audit file holding %q (%v), want its record kept", raw, err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}

	if n, err := strict.Write([]byte("abcdefghij\n")); err != nil || n != 11 {
		t.Fatalf("the write after the read let go answered %d, %v, want it written", n, err)
	}
	for name, want := range map[string]string{path + ".1": "0123456789\n", path: "abcdefghij\n"} {
		if raw, err := os.ReadFile(name); err != nil || string(raw) != want {
			t.Errorf("%s holds %q (%v), want %q", filepath.Base(name), raw, err, want)
		}
	}
}
