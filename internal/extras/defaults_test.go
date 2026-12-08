package extras

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every extra is off by default, on every profile. This file is about what that
// means for the store - a choice and its absence, a file written in an earlier
// format, and what KT_EXTRAS means under the server profile.

func writeFile(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, dir string) stored {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatalf("reading the file: %v", err)
	}
	var doc stored
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parsing the file: %v\n%s", err, raw)
	}
	return doc
}

// **A fresh context has every extra off, on every profile** - one assertion per
// extra the build carries, on the desktop's store and the server profile's,
// including a cluster the kubeconfig did not hold when the store opened.
func TestAFreshContextHasEveryExtraOffOnEveryProfile(t *testing.T) {
	for name, opts := range map[string][]Option{"desktop and container": nil, "server": {InCluster()}} {
		t.Run(name, func(t *testing.T) {
			// Under the server profile the values name nothing here.
			t.Setenv(EnvExtras, "")
			s := New(t.TempDir(), threeClusters(), nil, opts...)
			for _, cluster := range append(threeClusters(), "added-later") {
				for _, e := range Catalogue() {
					if s.Enabled(e.Key) {
						t.Errorf("%s is on on %s, where nobody chose anything", e.Key, cluster)
					}
				}
			}
			for _, e := range Catalogue() {
				if s.Enabled(e.Key) {
					t.Errorf("Enabled(%s) is true with nothing chosen anywhere", e.Key)
				}
			}
			if s.Any() {
				t.Error("Any is true with nothing chosen anywhere")
			}
			// And a fresh store writes nothing: the default is not a choice.
			if _, err := os.Stat(s.Path()); !os.IsNotExist(err) {
				t.Errorf("a fresh store wrote %s before anybody chose anything (%v)", s.Path(), err)
			}
		})
	}
}

// **A written false** stays a choice, and so does a true: a file of the current
// format reads exactly as it says.
func TestAFileWrittenUnderD51ReadsAsItSays(t *testing.T) {
	t.Setenv(EnvExtras, "")
	dir := t.TempDir()
	writeFile(t, dir, `{"format":3,"extensions":{"alfa":true,"bravo":false}}`)
	s := New(dir, threeClusters(), nil)
	if !s.Enabled(Alfa) || s.Enabled(Bravo) || s.Enabled(Charlie) {
		t.Error("a file of the current format does not read as it says")
	}
}

// On the desktop KT_EXTRAS pins, in both directions.
func TestOnTheDesktopThePinStillWins(t *testing.T) {
	t.Setenv(EnvExtras, Alfa+",bravo=off")
	dir := t.TempDir()
	writeFile(t, dir, `{"format":2,"on":{"alpha":{"bravo":true}}}`)
	s := New(dir, threeClusters(), nil)
	if !s.Enabled(Alfa) || !s.Enabled(Alfa) || !s.Pinned(Alfa) {
		t.Error("an extra the deployment pinned on is off")
	}
	if s.Enabled(Bravo) || s.Enabled(Bravo) {
		t.Error("an extra the deployment pinned off is on because of a choice")
	}
	if !s.Allowed(Charlie) {
		t.Error("on the desktop an extra KT_EXTRAS does not name is not allowed")
	}
	if err := s.Set(Alfa, false); !errors.Is(err, ErrPinned) {
		t.Errorf("turning a pinned extra off: %v, want ErrPinned", err)
	}
}

// **Existing saved choices are honored**: a file in the ticks-only format holds
// only ticks, and a tick on any cluster is On, for every cluster. It is
// rewritten in the current format at once.
func TestATicksOnlyFileIsReadByItsTicks(t *testing.T) {
	t.Setenv(EnvExtras, "")
	dir := t.TempDir()
	// The old spelling of Delta, too: an alias is folded on read.
	body := `{"on":{"alpha":{"alfa":true,"golf":true,"bravo":false}}}`
	writeFile(t, dir, body)

	s := New(dir, threeClusters(), nil)
	for key, want := range map[string]bool{Alfa: true, Delta: true, Bravo: false, Charlie: false, Echo: false, Foxtrot: false} {
		if got := s.Enabled(key); got != want {
			t.Errorf("on %s, %s = %v; the file had it %v", alpha, key, got, want)
		}
	}
	if doc := readFile(t, dir); doc.Format != formatGlobal || !doc.Extensions[Delta] || doc.On != nil {
		t.Errorf("the file was not rewritten in the current format: %+v", doc)
	}
}

// --- Settings (extension.Configurable) -------------------------------------------

func TestSetSettingRefusesWhatItCannotDo(t *testing.T) {
	t.Setenv(EnvExtras, Echo+"=off")
	s := New("", threeClusters(), nil)

	if err := s.SetSetting(alpha, "kafka", echoColumn, true); !errors.Is(err, ErrUnknown) {
		t.Errorf("a key that is not an extra: %v, want ErrUnknown", err)
	}
	if err := s.SetSetting(alpha, Echo, "nope", true); !errors.Is(err, ErrUnknownSetting) {
		t.Errorf("a setting Echo does not declare: %v, want ErrUnknownSetting", err)
	} else if !strings.Contains(err.Error(), echoColumn) {
		t.Errorf("the refusal does not name what Echo offers: %v", err)
	}
	if err := s.SetSetting(alpha, Alfa, echoColumn, true); !errors.Is(err, ErrUnknownSetting) {
		t.Errorf("a setting on an extra that offers none: %v, want ErrUnknownSetting", err)
	}
	if err := s.SetSetting("", Echo, echoCompact, true); err == nil {
		t.Error("a per-cluster setting with no cluster was accepted")
	}
	// Pinned off is not a refusal: the pin decides whether the page is there,
	// the setting how it is drawn.
	if err := s.SetSetting(alpha, Echo, echoColumn, false); err != nil {
		t.Errorf("a setting of a pinned extra was refused: %v", err)
	}
}

func TestASettingTheBuildDoesNotDeclareIsDroppedOutLoud(t *testing.T) {
	t.Setenv(EnvExtras, "")
	dir := t.TempDir()
	writeFile(t, dir, `{"format":2,"settings":{"alpha":{"echo":{"list-column":false,"gone":true},"alfa":{"x":true}}}}`)

	var said []string
	s := New(dir, threeClusters(), func(format string, args ...any) { said = append(said, format) })
	if s.Setting(alpha, Echo, echoColumn) {
		t.Error("a declared setting in the file was not read")
	}
	complaints := 0
	for _, one := range said {
		if strings.Contains(one, "ignoring it") {
			complaints++
		}
	}
	if got := complaints; got != 2 {
		t.Errorf("%d complaints for two undeclared settings: %v", got, said)
	}
}

// **What this build does not carry is kept, never honored**: a binary that no
// longer carries an extra keeps the operator's choices for the build that does
// again - through a ticks-only later write.
func TestChoicesAboutAnExtensionThisBuildDoesNotCarryAreKept(t *testing.T) {
	t.Setenv(EnvExtras, "")
	dir := t.TempDir()
	writeFile(t, dir, `{"on":{"alpha":{"alfa":true,"kafka":true}},"settings":{"alpha":{"kafka":{"wide":false}}}}`)

	s := New(dir, threeClusters(), nil)
	if s.Enabled("kafka") || s.Enabled("kafka") {
		t.Error("a key this build does not carry was honored")
	}
	if err := s.Set(Bravo, false); err != nil {
		t.Fatal(err)
	}
	doc := readFile(t, dir)
	if on, kept := doc.Extensions["kafka"]; !kept || !on {
		t.Errorf("the tick for an extension this build does not carry was dropped: %+v", doc.Extensions)
	}
	if v, kept := doc.Settings[alpha]["kafka"]["wide"]; !kept || v {
		t.Errorf("the setting of an extension this build does not carry was dropped: %+v", doc.Settings)
	}
	if on, chosen := doc.Extensions[Alfa]; !chosen || !on {
		t.Errorf("keeping the unknown key cost the known one: %+v", doc.Extensions)
	}
	if on, chosen := doc.Extensions[Bravo]; !chosen || on {
		t.Errorf("the write itself was lost: %+v", doc.Extensions)
	}
}
