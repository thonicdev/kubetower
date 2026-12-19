package web

import (
	"testing"
	"time"

	"github.com/thonicdev/kubetower/internal/archive"
)

// The archive's note is a label and a value, never a sentence, and a refused
// write still comes first.
func TestTheArchiveNoteIsALabelAndAValue(t *testing.T) {
	at := time.Date(2026, 12, 19, 14, 5, 9, 0, time.UTC)
	usage := archive.Usage{Approximate: true, ComputedAt: at}
	if got, want := archiveNote(archive.Status{Writable: true}, usage), "approximate · measured 14:05:09, adjusted by writes since"; got != want {
		t.Errorf("approximate: %q, want %q", got, want)
	}
	if got := archiveNote(archive.Status{Note: "read-only volume"}, usage); got != "read-only volume" {
		t.Errorf("a refused write: %q, want its note first", got)
	}
	if got := archiveNote(archive.Status{Writable: true}, archive.Usage{}); got != "" {
		t.Errorf("an exact figure: %q, want no note", got)
	}
}
