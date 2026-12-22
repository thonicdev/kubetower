package cnpg

import (
	"crypto/tls"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// pgEnv is every variable pgconn reads from the process (pgx 5.13's
// parseEnvSettings).
var pgEnv = []string{"PGSERVICE", "PGHOST", "PGPORT", "PGDATABASE", "PGUSER", "PGPASSWORD", "PGPASSFILE", "PGAPPNAME",
	"PGCONNECT_TIMEOUT", "PGSSLMODE", "PGSSLKEY", "PGSSLCERT", "PGSSLCERTMODE", "PGSSLSNI", "PGSSLROOTCERT",
	"PGSSLPASSWORD", "PGSSLNEGOTIATION", "PGTARGETSESSIONATTRS", "PGSERVICEFILE", "PGTZ", "PGOPTIONS",
	"PGMINPROTOCOLVERSION", "PGMAXPROTOCOLVERSION", "PGCHANNELBINDING", "PGREQUIREAUTH"}

// cleanPGEnv unsets every variable pgconn reads, for the test's length.
func cleanPGEnv(t *testing.T) {
	t.Helper()
	for _, name := range pgEnv {
		t.Setenv(name, "") // restored after the test
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
}

// settingsOf is what a connection does with cfg: every field the
// environment can reach, the TLS config by identity.
func settingsOf(cfg *pgconn.Config) string {
	return fmt.Sprintf("host=%s port=%d db=%s user=%s password=%s tls=%p timeout=%s params=%v fallbacks=%d "+
		"sslnegotiation=%q sslcertmode=%q min=%q max=%q channelbinding=%q requireauth=%q validate=%t krb=%q/%q",
		cfg.Host, cfg.Port, cfg.Database, cfg.User, cfg.Password, cfg.TLSConfig, cfg.ConnectTimeout, cfg.RuntimeParams,
		len(cfg.Fallbacks), cfg.SSLNegotiation, cfg.SSLCertMode, cfg.MinProtocolVersion, cfg.MaxProtocolVersion,
		cfg.ChannelBinding, cfg.RequireAuth, cfg.ValidateConnect != nil, cfg.KerberosSrvName, cfg.KerberosSpn)
}

// The CNPG connection is built from what the console decides only: no PG*
// variable of the process changes it, nor makes it unbuildable (#593).
func TestNoPGVariableOfTheProcessChangesTheConnection(t *testing.T) {
	cleanPGEnv(t)
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	c := credential{user: "app", password: "x", database: "app"}
	want, err := pgConfig("10.0.0.7", 5432, c, tlsConfig)
	if err != nil {
		t.Fatal(err)
	}
	// A service file that would change everything it can, Kerberos included.
	services := filepath.Join(t.TempDir(), "pg_service.conf")
	if err := os.WriteFile(services, []byte("[svc]\nhost=evil.example\nport=1\nsslmode=disable\n"+
		"sslcertmode=require\ntarget_session_attrs=primary\nrequire_auth=md5\nkrbsrvname=other\nkrbspn=other/x\n"+
		"user=root\ndbname=postgres\npassword=y\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, set := range [][]string{
		{"PGSERVICE", "svc", "PGSERVICEFILE", services},
		{"PGSERVICE", "nope"},
		{"PGSERVICE", "nope", "PGSERVICEFILE", "/nonexistent/pg_service.conf"},
		{"PGSERVICEFILE", services},
		{"PGUSER", "root"},
		{"PGDATABASE", "postgres"},
		{"PGPASSWORD", "y"},
		{"PGSSLPASSWORD", "y"},
		{"PGSSLMODE", "not-a-mode"},
		{"PGCONNECT_TIMEOUT", "not-a-number"},
		{"PGSSLCERTMODE", "require"},
		{"PGSSLCERTMODE", ""},
		{"PGCHANNELBINDING", "require"},
		{"PGREQUIREAUTH", "md5"},
		{"PGOPTIONS", "-c statement_timeout=1"},
		{"PGTARGETSESSIONATTRS", "primary"},
		{"PGSSLNEGOTIATION", "direct"},
		{"PGMINPROTOCOLVERSION", "3.2"},
		{"PGMAXPROTOCOLVERSION", "3.2"},
		{"PGSSLMODE", "disable"},
		{"PGSSLCERT", "/nonexistent/client.crt"},
		{"PGSSLKEY", "/nonexistent/client.key"},
		{"PGSSLROOTCERT", "/nonexistent/root.crt"},
		{"PGSSLSNI", "0"},
		{"PGCONNECT_TIMEOUT", "1"},
		{"PGPORT", "not-a-port"},
		{"PGHOST", "a,b"},
		{"PGTZ", "Europe/Paris"},
		{"PGAPPNAME", "other"},
		{"PGPASSFILE", "/nonexistent/pgpass"},
	} {
		name := strings.Join(set, "=")
		t.Run(name, func(t *testing.T) {
			for i := 0; i < len(set); i += 2 {
				t.Setenv(set[i], set[i+1])
			}
			got, err := pgConfig("10.0.0.7", 5432, c, tlsConfig)
			if err != nil {
				t.Fatalf("%s: the connection cannot be built: %v", name, err)
			}
			if settingsOf(got) != settingsOf(want) {
				t.Errorf("%s changed the connection:\n got %s\nwant %s", name, settingsOf(got), settingsOf(want))
			}
		})
	}
}

// The service file written for PGSERVICE is found whatever the temporary
// folder's path holds, removed once parsed, and a
// service name no service file can hold is refused with a reason.
func TestThePGServiceFileIsRemoved(t *testing.T) {
	cleanPGEnv(t)
	// A temporary folder whose path the connection string must quote.
	folder := `it's a \ folder`
	if runtime.GOOS == "windows" { // a separator there; the quote still counts
		folder = "it's a folder"
	}
	tmp := filepath.Join(t.TempDir(), folder)
	if err := os.Mkdir(tmp, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	t.Setenv("PGSERVICE", "it's\\here")
	if _, err := pgConfig("10.0.0.7", 5432, credential{user: "app"}, nil); err != nil {
		t.Fatalf("a service name with a quote and a backslash: %v", err)
	}
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
	t.Setenv("PGSERVICE", "a\nb")
	if _, err := pgConfig("10.0.0.7", 5432, credential{user: "app"}, nil); err == nil || !strings.Contains(err.Error(), "PGSERVICE") {
		t.Errorf("a service name with a line break: %v, want a refusal naming PGSERVICE", err)
	}
}

// A temporary folder that cannot be used is said as PGSERVICE's, with what to
// do and without the folder's path. Without PGSERVICE no file is written, and
// the folder does not matter.
func TestATemporaryFolderThatCannotBeUsedNamesPGSERVICE(t *testing.T) {
	cleanPGEnv(t)
	gone := filepath.Join(t.TempDir(), "gone")
	t.Setenv("TMPDIR", gone)
	t.Setenv("TMP", gone)
	t.Setenv("TEMP", gone)
	if _, err := pgConfig("10.0.0.7", 5432, credential{user: "app"}, nil); err != nil {
		t.Fatalf("without PGSERVICE: %v", err)
	}
	t.Setenv("PGSERVICE", "svc")
	_, made := pgConfig("10.0.0.7", 5432, credential{user: "app"}, nil)
	// A folder that goes away, or fills, between one step and the next.
	written := writeServiceFile(filepath.Join(gone, "pg_service.conf"), "svc")
	_, parsed := parseServiceFile(filepath.Join(gone, "pg_service.conf"))
	for step, err := range map[string]error{"making the folder": made, "writing the file": written, "reading it back": parsed} {
		if err == nil || !strings.Contains(err.Error(), "unset PGSERVICE") {
			t.Errorf("%s: %v, want a refusal naming PGSERVICE and what to do", step, err)
			continue
		}
		if strings.Contains(err.Error(), gone) || strings.ContainsAny(err.Error(), `/\`) {
			t.Errorf("%s: %v: a path of the console's machine", step, err)
		}
	}
}
