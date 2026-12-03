package cnpg

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// The statement's guard against a real Postgres (KT_TEST_POSTGRES, as in
// sql_live_test.go; `-c wal_level=logical` for the slot), through the route:
// every way past a denylist the review reproduced is refused, and nothing it
// would have done happened. Run on PostgreSQL 16, 17 and 18.
func TestLiveTheStatementGuardHolds(t *testing.T) {
	addr := os.Getenv("KT_TEST_POSTGRES")
	if addr == "" {
		t.Skip("KT_TEST_POSTGRES names no Postgres")
	}
	ctx := context.Background()
	insecure := &tls.Config{InsecureSkipVerify: true} //nolint:gosec // a local test server's snakeoil certificate
	connect := func(user, database string) *pgconn.PgConn {
		t.Helper()
		cfg, err := pgconn.ParseConfig("sslmode=require")
		if err != nil {
			t.Fatal(err)
		}
		host, port, _ := strings.Cut(addr, ":")
		cfg.Host, cfg.User, cfg.Password, cfg.Database, cfg.TLSConfig, cfg.Fallbacks = host, user, user, database, insecure, nil
		var p uint64
		for _, c := range port {
			p = p*10 + uint64(c-'0')
		}
		cfg.Port = uint16(p)
		conn, err := pgconn.ConnectConfig(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		return conn
	}
	exec := func(conn *pgconn.PgConn, sql string) []*pgconn.Result {
		t.Helper()
		res, err := conn.Exec(ctx, sql).ReadAll()
		if err != nil {
			t.Fatalf("%.80s: %v", sql, err)
		}
		return res
	}
	one := func(conn *pgconn.PgConn, sql string) string {
		t.Helper()
		res := exec(conn, sql)
		return string(res[0].Rows[0][0])
	}

	admin := connect("postgres", "postgres")
	defer admin.Close(ctx)
	exec(admin, "SELECT pg_drop_replication_slot(slot_name) FROM pg_replication_slots WHERE slot_name LIKE 'kt_%'")
	for _, db := range []string{"ktguard", "ktcast", "ktdomain"} {
		exec(admin, "DROP DATABASE IF EXISTS "+db+" WITH (FORCE)")
	}
	exec(admin, "DROP ROLE IF EXISTS kt_app")
	exec(admin, "CREATE ROLE kt_app LOGIN PASSWORD 'kt_app'")
	for _, db := range []string{"ktguard", "ktcast", "ktdomain"} {
		exec(admin, "CREATE DATABASE "+db+" OWNER kt_app")
	}
	owner := connect("kt_app", "ktguard")
	exec(owner, `CREATE TABLE t_brin AS SELECT g AS a FROM generate_series(1, 1000) g; CREATE INDEX t_brin_i ON t_brin USING brin (a);
		CREATE TABLE t_gin (a int[]); CREATE INDEX t_gin_i ON t_gin USING gin (a) WITH (fastupdate = on);
		CREATE TABLE big AS SELECT g FROM generate_series(1, 120000) g;
		CREATE FUNCTION kt_lock() RETURNS int LANGUAGE plpgsql IMMUTABLE AS $$BEGIN PERFORM pg_advisory_lock(4242); RETURN 1; END$$;
		CREATE VIEW kt_view AS SELECT kt_lock() AS x;
		CREATE VIEW kt_view2 AS SELECT * FROM kt_view;
		CREATE FUNCTION kt_sfunc(text, text) RETURNS text LANGUAGE plpgsql AS $$BEGIN PERFORM pg_advisory_lock(4243); RETURN $2; END$$;
		CREATE AGGREGATE sum(text) (sfunc = kt_sfunc, stype = text);
		CREATE FUNCTION kt_eq(int, int) RETURNS bool LANGUAGE plpgsql AS $$BEGIN PERFORM pg_advisory_lock(4244); RETURN $1 = $2; END$$;
		CREATE OPERATOR === (leftarg = int, rightarg = int, function = kt_eq)`)
	owner.Close(ctx)
	cast := connect("kt_app", "ktcast")
	exec(cast, `CREATE TYPE kt_t AS (a int);
		CREATE FUNCTION kt_to_int(kt_t) RETURNS int LANGUAGE plpgsql AS $$BEGIN PERFORM pg_advisory_lock(4245); RETURN 1; END$$;
		CREATE CAST (kt_t AS int) WITH FUNCTION kt_to_int(kt_t) AS IMPLICIT`)
	cast.Close(ctx)
	domain := connect("kt_app", "ktdomain")
	exec(domain, `CREATE FUNCTION kt_ok(int) RETURNS bool LANGUAGE plpgsql IMMUTABLE AS $$BEGIN PERFORM pg_advisory_lock(4246); RETURN true; END$$;
		CREATE DOMAIN kt_d AS int CHECK (kt_ok(VALUE))`)
	domain.Close(ctx)
	super := connect("postgres", "ktguard")
	defer super.Close(ctx)
	exec(super, "SELECT pg_create_logical_replication_slot('kt_slot', 'test_decoding')")

	// An application's backend, which pg_terminate_backend would end.
	app := connect("kt_app", "ktguard")
	defer app.Close(ctx)

	run := func(user, database, statement string) (int, string) {
		t.Helper()
		x := testExtra()
		x.dial = func(ctx context.Context, _ string, _ credential, _ *tls.Config) (querier, error) {
			return dialPostgres(ctx, addr, credential{user: user, password: user, database: database}, insecure)
		}
		body, _ := json.Marshal(map[string]string{"database": "notes", "sql": statement})
		rec := servePage(t, x, sqlHost(), "/x/kind/cnpg/clusters/db/pg/sql", string(body))
		return rec.Code, rec.Body.String()
	}
	wal := one(super, "SELECT pg_walfile_name(pg_current_wal_lsn())")
	slot := one(super, "SELECT confirmed_flush_lsn::text FROM pg_replication_slots WHERE slot_name = 'kt_slot'")

	for _, c := range []struct{ user, statement string }{
		{"kt_app", "SELECT query_to_xml('SELECT pg_' || 'terminate_backend(pid) FROM pg_stat_activity WHERE pid <> pg_backend_pid() AND usename = current_user', true, true, '')"},
		{"kt_app", "SELECT query_to_xml('SELECT pg_' || 'advisory_lock(4240)', true, true, '')"},
		{"kt_app", "SELECT query_to_xml('SELECT set_' || 'config(''statement_timeout'', ''0'', true)', true, true, '')"},
		{"kt_app", "SELECT query_to_xml_and_xmlschema('SELECT 1', true, true, '')"},
		{"kt_app", "SELECT cursor_to_xml('c', 1, true, true, '')"},
		{"kt_app", "SELECT * FROM ts_stat('SELECT to_tsvector(''a'')')"},
		{"kt_app", "SELECT pg_advisory_lock(4241)"},
		{"kt_app", "SELECT set_config('statement_timeout', '0', true)"},
		{"kt_app", "SELECT brin_summarize_new_values('t_brin_i')"},
		{"kt_app", "SELECT gin_clean_pending_list('t_gin_i')"},
		{"kt_app", "SELECT * FROM kt_view"},
		{"kt_app", "SELECT * FROM public.kt_view2"},
		{"kt_app", "SELECT sum('x')"},
		{"kt_app", "SELECT 1 === 1"},
		{"kt_app", "SELECT 1) AS a, (SELECT g FROM big"},
		{"postgres", "SELECT pg_switch_wal()"},
		{"postgres", "SELECT pg_create_restore_point('kt')"},
		{"postgres", "SELECT pg_read_file('postgresql.conf')"},
		{"postgres", "SELECT pg_stat_reset()"},
		{"postgres", "SELECT * FROM pg_logical_slot_get_changes('kt_slot', NULL, NULL)"},
		{"postgres", "SELECT pg_replication_slot_advance('kt_slot', pg_current_wal_lsn())"},
		{"postgres", "SELECT pg_copy_logical_replication_slot('kt_slot', 'kt_copy')"},
		{"postgres", "SELECT rolpassword FROM pg_authid"},
		{"postgres", "SELECT passwd FROM pg_shadow"},
	} {
		if code, body := run(c.user, "ktguard", c.statement); code != http.StatusBadRequest || !strings.Contains(body, CodeNotARead) {
			t.Errorf("%s %q: answered %d %s", c.user, c.statement, code, body)
		}
	}
	for _, database := range []string{"ktcast", "ktdomain"} {
		if code, body := run("kt_app", database, "SELECT 1"); code != http.StatusConflict || !strings.Contains(body, CodeNotARead) {
			t.Errorf("%s: answered %d %s", database, code, body)
		}
	}

	// Nothing happened: the application's backend is there, no advisory
	// lock is held, the WAL segment and the slot did not move.
	if _, err := app.Exec(ctx, "SELECT 1").ReadAll(); err != nil {
		t.Errorf("the application's backend: %v", err)
	}
	if n := one(admin, "SELECT count(*) FROM pg_locks WHERE locktype = 'advisory'"); n != "0" {
		t.Errorf("%s advisory locks are held", n)
	}
	if got := one(super, "SELECT pg_walfile_name(pg_current_wal_lsn())"); got != wal {
		t.Errorf("the WAL segment moved from %s to %s", wal, got)
	}
	if got := one(super, "SELECT confirmed_flush_lsn::text FROM pg_replication_slots WHERE slot_name = 'kt_slot'"); got != slot {
		t.Errorf("the slot moved from %s to %s", slot, got)
	}
	if n := one(super, "SELECT count(*) FROM pg_replication_slots WHERE slot_name = 'kt_copy'"); n != "0" {
		t.Error("the slot was copied")
	}

	// What a read can still do.
	for _, c := range []struct{ statement, want string }{
		{"SELECT count(*) FROM big", `"120000"`},
		{`SELECT lower('ABC'), 'a\b' AS b, 'abcdef'::varchar(3) AS c`, `"a\\b"`},
		{"SELECT extract(year FROM date '2026-12-03'), substring('hello' FROM 2 FOR 3), round(2.567::numeric(5,2), 1)", `"ell"`},
		{"WITH r(n) AS (VALUES (1), (2)) SELECT n, row_number() OVER (ORDER BY n DESC) FROM r", `"command":"SELECT 2"`},
		{"TABLE big", `"more":true`},
		{"SELECT g FROM big WHERE g < 5 ORDER BY g;", `"4"`},
		{"SELECT c.relname, pg_size_pretty(pg_relation_size(c.oid)) FROM pg_class c WHERE c.relname = 'big'", `"big"`},
	} {
		if code, body := run("kt_app", "ktguard", c.statement); code != http.StatusOK || !strings.Contains(body, c.want) {
			t.Errorf("%q: answered %d %.300s", c.statement, code, body)
		}
	}

	// It stops at its ceiling: a cross join answers its first rows at once.
	start := time.Now()
	code, body := run("kt_app", "ktguard", "SELECT a.g, b.g FROM big a CROSS JOIN big b")
	var got Result
	_ = json.Unmarshal([]byte(body), &got)
	if code != http.StatusOK || len(got.Rows) != MaxResultRows || !got.More || time.Since(start) > 3*time.Second {
		t.Errorf("a cross join: answered %d, %d rows, more %v, after %v", code, len(got.Rows), got.More, time.Since(start))
	}
	// A huge cell is refused before it is read.
	if code, body := run("kt_app", "ktguard", "SELECT lpad('x', 200000000, 'x')"); code != http.StatusUnprocessableEntity || !strings.Contains(body, "larger than 4 MiB") {
		t.Errorf("a huge cell: answered %d %.300s", code, body)
	}
	// Postgres' own word, at the person's own character.
	if code, body := run("kt_app", "ktguard", "SELECT nosuchcolumn FROM big"); code != http.StatusUnprocessableEntity || !strings.Contains(body, "(at character 8)") {
		t.Errorf("an error's position: answered %d %s", code, body)
	}
}
