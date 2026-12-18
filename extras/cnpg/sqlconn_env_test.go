package cnpg

import (
	"crypto/tls"
	"fmt"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// pgEnv is every variable pgconn reads from the process (pgx 5.13's
// parseEnvSettings) but PGSERVICE, whose lookup a connection string cannot
// switch off.
var pgEnv = []string{"PGHOST", "PGPORT", "PGDATABASE", "PGUSER", "PGPASSWORD", "PGPASSFILE", "PGAPPNAME",
	"PGCONNECT_TIMEOUT", "PGSSLMODE", "PGSSLKEY", "PGSSLCERT", "PGSSLCERTMODE", "PGSSLSNI", "PGSSLROOTCERT",
	"PGSSLPASSWORD", "PGSSLNEGOTIATION", "PGTARGETSESSIONATTRS", "PGSERVICEFILE", "PGTZ", "PGOPTIONS",
	"PGMINPROTOCOLVERSION", "PGMAXPROTOCOLVERSION", "PGCHANNELBINDING", "PGREQUIREAUTH"}

// cleanPGEnv unsets every variable pgconn reads, for the test's length.
func cleanPGEnv(t *testing.T) {
	t.Helper()
	for _, name := range append(pgEnv, "PGSERVICE") {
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
	for _, set := range [][2]string{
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
		t.Run(set[0]+"="+set[1], func(t *testing.T) {
			t.Setenv(set[0], set[1])
			got, err := pgConfig("10.0.0.7", 5432, c, tlsConfig)
			if err != nil {
				t.Fatalf("%s=%q: the connection cannot be built: %v", set[0], set[1], err)
			}
			if settingsOf(got) != settingsOf(want) {
				t.Errorf("%s=%q changed the connection:\n got %s\nwant %s", set[0], set[1], settingsOf(got), settingsOf(want))
			}
		})
	}
}
