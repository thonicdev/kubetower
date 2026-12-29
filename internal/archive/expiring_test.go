package archive

import (
	"errors"
	"os"
	"slices"
	"testing"
	"time"
)

// tenDays is an archive holding one event a day for ten days, today included.
func tenDays(t *testing.T, s Settings) *Archive {
	t.Helper()
	a, _ := tenDaysAt(t, s)
	return a
}

func tenDaysAt(t *testing.T, s Settings) (*Archive, *clock) {
	t.Helper()
	a, c := newArchive(t, Settings{Enabled: true, RetentionDays: 30})
	c.add(-9 * 24 * time.Hour)
	for i := range 10 {
		if n, _ := a.RecordEvents("prod", []Event{sampleEvent("api-0", 1, c.now())}); n != 1 {
			t.Fatalf("day %d stored nothing", i)
		}
		if i < 9 {
			c.add(24 * time.Hour)
		}
	}
	if _, err := a.SetSettings(s); err != nil {
		t.Fatal(err)
	}
	return a, c
}

// A change saved shortly before midnight is pruned the day after: the days said
// are the ones that prune deletes, one more than the asking's own day has.
func TestTheDaysCountedAreThoseOfTheNextPrune(t *testing.T) {
	a, c := tenDaysAt(t, Settings{Enabled: true, RetentionDays: 30})
	now := c.now().UTC()
	c.add(time.Date(now.Year(), now.Month(), now.Day(), 23, 30, 0, 0, time.UTC).Sub(now))
	a.noteNextPrune()
	c.add(20 * time.Minute)
	for _, one := range []struct{ days, want int }{{9, 1}, {3, 7}} {
		to := Settings{Enabled: true, RetentionDays: one.days}
		if said, _, err := a.Expiring(to); err != nil || len(said) != one.want {
			t.Errorf("a retention of %d days said %v (%v), want %d", one.days, said, err, one.want)
		}
	}
	said, _, err := a.Expiring(Settings{Enabled: true, RetentionDays: 3})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetSettings(Settings{Enabled: true, RetentionDays: 3}); err != nil {
		t.Fatal(err)
	}
	c.add(40 * time.Minute)
	if pruned, err := a.Prune(); err != nil || !slices.Equal(pruned.Days, said) {
		t.Errorf("the prune deleted %v (%v), and %v had been said", pruned.Days, err, said)
	}
}

// What a person agrees to is what goes: the days Expiring counts, before the
// settings are saved, are the ones the next prune removes.
func TestTheDaysCountedAreTheOnesThePruneDeletes(t *testing.T) {
	for name, one := range map[string]struct {
		from, to Settings
		want     int
	}{
		"a shorter retention":           {Settings{Enabled: true, RetentionDays: 30}, Settings{Enabled: true, RetentionDays: 3}, 6},
		"one that still covers it all":  {Settings{Enabled: true, RetentionDays: 30}, Settings{Enabled: true, RetentionDays: 14}, 0},
		"a longer retention":            {Settings{Enabled: true, RetentionDays: 14}, Settings{Enabled: true, RetentionDays: 30}, 0},
		"the archive turned back on":    {Settings{RetentionDays: 7}, Settings{Enabled: true, RetentionDays: 7}, 2},
		"turned off, which keeps all":   {Settings{Enabled: true, RetentionDays: 30}, Settings{RetentionDays: 1}, 0},
		"a shorter retention while off": {Settings{RetentionDays: 30}, Settings{RetentionDays: 1}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			a := tenDays(t, one.from)
			before, err := a.days()
			if err != nil || len(before) != 10 {
				t.Fatalf("%d days on disk (%v), want 10", len(before), err)
			}
			said, size, err := a.Expiring(one.to)
			if err != nil {
				t.Fatal(err)
			}
			if len(said) != one.want {
				t.Fatalf("Expiring said %v, want %d days", said, one.want)
			}
			if (size > 0) != (one.want > 0) {
				t.Errorf("Expiring said %d bytes for %d days", size, one.want)
			}
			if still, _ := a.days(); !slices.Equal(still, before) {
				t.Fatalf("asking removed something: %v", still)
			}
			if _, err := a.SetSettings(one.to); err != nil {
				t.Fatal(err)
			}
			pruned, err := a.Prune()
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(pruned.Days, said) {
				t.Errorf("the prune deleted %v, and %v had been said", pruned.Days, said)
			}
		})
	}
}

// Days the settings in force already let go are not this change's to ask about,
// and are counted with the others when there is something to ask.
func TestDaysAlreadyExpiredAskNothing(t *testing.T) {
	a := tenDays(t, Settings{Enabled: true, RetentionDays: 7})
	if said, _, err := a.Expiring(Settings{Enabled: true, Logs: true, RetentionDays: 7}); err != nil || len(said) != 0 {
		t.Errorf("a change that deletes nothing more said %v (%v)", said, err)
	}
	if said, _, err := a.Expiring(Settings{Enabled: true, RetentionDays: 3}); err != nil || len(said) != 6 {
		t.Errorf("a shorter retention said %v (%v), want the 6 the prune deletes", said, err)
	}

	// Shorter by a day nothing was written on: no further day would go.
	if err := os.RemoveAll(a.dayDir(a.day(a.now().Add(-7 * 24 * time.Hour)))); err != nil {
		t.Fatal(err)
	}
	if said, _, err := a.Expiring(Settings{Enabled: true, RetentionDays: 6}); err != nil || len(said) != 0 {
		t.Errorf("a shorter retention that lets no further day go said %v (%v)", said, err)
	}
}

// An archive that cannot be listed is an error, never "nothing would go".
func TestExpiringOverAnUnlistableRootIsAnError(t *testing.T) {
	a := tenDays(t, Settings{Enabled: true, RetentionDays: 30})
	a.readDir = func(string) ([]os.DirEntry, error) { return nil, errors.New("input/output error") }
	if said, _, err := a.Expiring(Settings{Enabled: true, RetentionDays: 1}); err == nil {
		t.Errorf("Expiring said %v and no error over a root it could not read", said)
	}
}
