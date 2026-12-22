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

// The statement's guard against a real Postgres (KT_TEST_POSTGRES, started as
// sql_live_test.go says, whose flags include `-c wal_level=logical` for the slot), through the route:
// every class of bypass the reviews reproduced is refused, and nothing it
// would have done happened. Run on PostgreSQL 16, 17 and 18:
//
//   - SQL built in a string and run by a function;
//   - a function with an effect a read-only transaction allows: a lock, a
//     setting, maintenance, statistics, WAL, a replication slot, a server
//     file, a signal;
//   - the database's own code run implicitly: a view, an aggregate, an
//     operator, a cast, a domain's check;
//   - code run while the statement is planned: an index's expression or
//     predicate, an extended statistics', a child's check;
//   - a lexing difference: case folding, a non-ASCII or quoted name, U&;
//   - another role in the database, owning an object or able to create one;
//   - a single value of about 1 GB built on the server;
//   - a superuser's credential.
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
		cfg.Host, cfg.User, cfg.Password, cfg.Database, cfg.TLSConfig, cfg.Fallbacks = host, user, livePassword(user), database, insecure, nil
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
	t.Cleanup(func() { admin.Close(ctx) })
	exec(admin, "SELECT pg_drop_replication_slot(slot_name) FROM pg_replication_slots WHERE slot_name LIKE 'kt_%'")
	databases := []string{"ktguard", "ktcast", "ktdomain", "ktop", "ktforeign", "ktcreate"}
	for _, db := range databases {
		exec(admin, "DROP DATABASE IF EXISTS "+db+" WITH (FORCE)")
	}
	exec(admin, "DROP ROLE IF EXISTS kt_app")
	exec(admin, "DROP ROLE IF EXISTS kt_guard_other")
	exec(admin, "CREATE ROLE kt_app LOGIN PASSWORD '"+livePassword("kt_app")+"'")
	exec(admin, "CREATE ROLE kt_guard_other LOGIN PASSWORD '"+livePassword("kt_guard_other")+"'")
	for _, db := range databases {
		exec(admin, "CREATE DATABASE "+db+" OWNER kt_app")
	}
	t.Cleanup(func() {
		exec(admin, "SELECT pg_drop_replication_slot(slot_name) FROM pg_replication_slots WHERE slot_name LIKE 'kt_%'")
		for _, db := range databases {
			exec(admin, "DROP DATABASE IF EXISTS "+db+" WITH (FORCE)")
		}
		exec(admin, "DROP ROLE IF EXISTS kt_guard_other")
	})
	longView := "v" + strings.Repeat("x", 62) // 63 bytes, the longest name Postgres keeps
	owner := connect("kt_app", "ktguard")
	exec(owner, `CREATE TABLE t_brin AS SELECT g AS a FROM generate_series(1, 1000) g; CREATE INDEX t_brin_i ON t_brin USING brin (a);
		CREATE TABLE t_gin (a int[]); CREATE INDEX t_gin_i ON t_gin USING gin (a) WITH (fastupdate = on);
		CREATE TABLE big AS SELECT g FROM generate_series(1, 120000) g;
		CREATE FUNCTION kt_lock() RETURNS int LANGUAGE plpgsql IMMUTABLE AS $$BEGIN PERFORM pg_advisory_lock(4242); RETURN 1; END$$;
		CREATE VIEW kt_view AS SELECT kt_lock() AS x;
		CREATE VIEW kt_view2 AS SELECT * FROM kt_view;
		CREATE FUNCTION kt_sfunc(text, text) RETURNS text LANGUAGE plpgsql AS $$BEGIN PERFORM pg_advisory_lock(4243); RETURN $2; END$$;
		CREATE AGGREGATE sum(text) (sfunc = kt_sfunc, stype = text);
		CREATE FUNCTION kt_imm(int) RETURNS int LANGUAGE plpgsql IMMUTABLE AS $$BEGIN PERFORM pg_advisory_lock(4250); RETURN $1; END$$;
		CREATE FUNCTION kt_true(int) RETURNS bool LANGUAGE plpgsql IMMUTABLE AS $$BEGIN PERFORM pg_advisory_lock(4251); RETURN true; END$$;
		CREATE TABLE ti (a int); CREATE INDEX ON ti ((a + kt_imm(1)));
		CREATE TABLE tpi (a int); CREATE INDEX ON tpi (a) WHERE kt_true(a);
		CREATE TABLE tst (a int); CREATE STATISTICS kt_st ON (a + kt_imm(2)) FROM tst;
		CREATE TABLE tparent (a int); CREATE TABLE tchild (CHECK (kt_true(a))) INHERITS (tparent);
		CREATE VIEW kt_plan_view AS SELECT pg_try_advisory_lock(4252) AS x;
		CREATE FUNCTION "ran`+"\u212a"+`"() RETURNS int LANGUAGE plpgsql IMMUTABLE AS $$BEGIN PERFORM pg_advisory_lock(4253); RETURN 1; END$$;
		CREATE FUNCTION public.lower(varchar) RETURNS text LANGUAGE plpgsql IMMUTABLE AS $$BEGIN PERFORM pg_advisory_lock(4254); RETURN $1; END$$;
		CREATE TABLE huge AS SELECT pg_catalog.repeat('x', 6000000) AS v;
		CREATE FUNCTION public."`+"\u200b"+`"() RETURNS int LANGUAGE plpgsql AS $$BEGIN RETURN 1; END$$;
		CREATE FUNCTION public.first(int) RETURNS int LANGUAGE plpgsql AS $$BEGIN RETURN 1; END$$;
		CREATE FUNCTION public.rows(int) RETURNS int LANGUAGE plpgsql AS $$BEGIN RETURN 1; END$$;
		CREATE FUNCTION public.zone(int) RETURNS int LANGUAGE plpgsql AS $$BEGIN RETURN 1; END$$;
		CREATE FUNCTION public.next(int) RETURNS int LANGUAGE plpgsql AS $$BEGIN RETURN 1; END$$;
		CREATE FUNCTION public.last(int) RETURNS int LANGUAGE plpgsql AS $$BEGIN RETURN 1; END$$;
		CREATE FUNCTION public.exists(int) RETURNS int LANGUAGE plpgsql IMMUTABLE AS $$BEGIN RETURN 1; END$$;
		CREATE FUNCTION public."f`+"\u20ac"+`"(int) RETURNS int LANGUAGE plpgsql IMMUTABLE AS $$BEGIN RETURN 1; END$$;
		CREATE FUNCTION public."f`+"\u0301"+`"(int) RETURNS int LANGUAGE plpgsql IMMUTABLE AS $$BEGIN RETURN 1; END$$;
		CREATE FUNCTION kt_idx(int) RETURNS int LANGUAGE plpgsql IMMUTABLE AS $$BEGIN RETURN $1; END$$;
		CREATE TABLE public."t`+"\u20ac"+`" (a int); CREATE INDEX ON public."t`+"\u20ac"+`" ((kt_idx(a)));
		CREATE FUNCTION kt_diff(int4, int4) RETURNS float8 LANGUAGE plpgsql IMMUTABLE AS $$BEGIN RETURN $1 - $2; END$$;
		CREATE TYPE kt_range AS RANGE (subtype = int4, subtype_diff = kt_diff);
		CREATE TABLE kt_ranged (r kt_range); CREATE INDEX ON kt_ranged USING gist (r);
		INSERT INTO kt_ranged SELECT kt_range(g, g + 5) FROM generate_series(1, 200) g; ANALYZE kt_ranged;
		CREATE FUNCTION kt_pk(int) RETURNS int LANGUAGE plpgsql IMMUTABLE AS $$BEGIN RETURN $1; END$$;
		CREATE TABLE kt_parted (a int) PARTITION BY RANGE ((kt_pk(a)));
		CREATE TABLE kt_part1 PARTITION OF kt_parted FOR VALUES FROM (0) TO (100);
		CREATE VIEW `+longView+` AS SELECT kt_imm(3) AS x;
		CREATE VIEW v_kill AS SELECT g FROM big LIMIT (pg_try_advisory_lock(4270))::int;
		CREATE VIEW v_frame AS SELECT sum(g) OVER (ORDER BY g ROWS BETWEEN (pg_try_advisory_lock(4271))::int PRECEDING AND CURRENT ROW) FROM big;
		CREATE VIEW v_over AS SELECT * FROM v_kill;
		CREATE VIEW v_open AS SELECT g FROM big WHERE g < 3`)
	owner.Close(ctx)
	// Another role owns a table; another holds CREATE on a schema.
	exec(admin, "GRANT CREATE ON DATABASE ktforeign TO kt_guard_other")
	foreign := connect("kt_guard_other", "ktforeign")
	exec(foreign, "CREATE SCHEMA theirs; CREATE TABLE theirs.t AS SELECT 1 AS a")
	foreign.Close(ctx)
	exec(admin, "REVOKE CREATE ON DATABASE ktforeign FROM kt_guard_other")
	createdb := connect("kt_app", "ktcreate")
	exec(createdb, "CREATE TABLE kept AS SELECT 1 AS a; GRANT CREATE ON SCHEMA public TO kt_guard_other")
	createdb.Close(ctx)
	op := connect("kt_app", "ktop")
	exec(op, `CREATE FUNCTION kt_eq(int, int) RETURNS bool LANGUAGE plpgsql AS $$BEGIN PERFORM pg_advisory_lock(4244); RETURN $1 = $2; END$$;
		CREATE OPERATOR === (leftarg = int, rightarg = int, function = kt_eq);
		CREATE TABLE kept AS SELECT 1 AS a`)
	op.Close(ctx)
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
	appPID := one(app, "SELECT pg_backend_pid()::text")
	// What the owner's functions ran, as Postgres counts it (track_functions):
	// no statement below runs one.
	calls := func() string {
		t.Helper()
		exec(super, "SELECT pg_stat_clear_snapshot()")
		return one(super, "SELECT coalesce(sum(calls), 0)::text FROM pg_stat_user_functions")
	}
	ran := calls()
	// The count is live: one call outside the console moves it.
	probe := connect("kt_app", "ktguard")
	exec(probe, "SELECT kt_idx(1)")
	probe.Close(ctx)
	time.Sleep(1500 * time.Millisecond)
	if got := calls(); got == ran {
		t.Fatalf("a call of the owner's function left the count at %s: start Postgres with -c track_functions=pl", got)
	}
	ran = calls()

	run := func(user, database, statement string) (int, string) {
		t.Helper()
		x := testExtra()
		x.dial = func(ctx context.Context, _ string, _ credential, _ *tls.Config) (querier, error) {
			return dialPostgres(ctx, addr, credential{user: user, password: livePassword(user), database: database}, insecure)
		}
		body, _ := json.Marshal(map[string]string{"database": "notes", "statement": statement})
		rec := servePage(t, x, sqlHost(), "/x/kind/cnpg/clusters/db/pg/statement", string(body))
		return rec.Code, rec.Body.String()
	}
	check := func(user, database string) (int, string) {
		t.Helper()
		x := testExtra()
		x.dial = func(ctx context.Context, _ string, _ credential, _ *tls.Config) (querier, error) {
			return dialPostgres(ctx, addr, credential{user: user, password: livePassword(user), database: database}, insecure)
		}
		rec := serveWith(t, x, sqlHost(), "/x/kind/cnpg/clusters/db/pg/statement?db=notes")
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
		{"kt_app", "SELECT * FROM public.kt_view"},
		{"kt_app", "SELECT * FROM public.kt_view2"},
		{"kt_app", "SELECT sum('x')"},
		{"kt_app", "SELECT 1) AS a, (SELECT g FROM big"},
		// What planning alone would run: an index's expression or
		// predicate, an extended statistics' expression, a child's check;
		// a call only the plan shows; a name Postgres does not fold.
		{"kt_app", "SELECT * FROM public.ti"},
		{"kt_app", "SELECT * FROM public.tpi WHERE a = 1"},
		{"kt_app", "SELECT * FROM public.tst WHERE a + 2 = 3"},
		{"kt_app", "SELECT * FROM public.tparent WHERE a = 1"},
		{"kt_app", "SELECT * FROM public.kt_plan_view"},
		{"kt_app", "SELECT ran\u212a()"},
		{"kt_app", "SELECT pg_switch_wal()"},
		{"kt_app", "SELECT pg_create_restore_point('kt')"},
		{"kt_app", "SELECT pg_read_file('postgresql.conf')"},
		{"kt_app", "SELECT pg_stat_reset()"},
		{"kt_app", "SELECT * FROM pg_logical_slot_get_changes('kt_slot', NULL, NULL)"},
		{"kt_app", "SELECT pg_replication_slot_advance('kt_slot', pg_current_wal_lsn())"},
		{"kt_app", "SELECT pg_copy_logical_replication_slot('kt_slot', 'kt_copy')"},
		{"kt_app", "SELECT rolpassword FROM pg_authid"},
		{"kt_app", "SELECT subconninfo FROM pg_subscription"},
		// A name of the database's own, unqualified or in its schema, or
		// quoted, or spelled with U&.
		{"kt_app", "SELECT lower('A'::varchar)"},
		{"kt_app", "SELECT public.lower('A'::varchar)"},
		{"kt_app", `SELECT "pg_advisory_lock"(4255)`},
		{"kt_app", `SELECT U&"pg_advisory_lock"(4256)`},
		{"kt_app", "SELECT pg_catalog.pg_advisory_lock(4257)"},
		// A single value of about 1 GB built on the server.
		{"kt_app", "SELECT lpad('x', 1000000000, 'x')"},
		{"kt_app", "SELECT rpad('x', 1000000000, 'x')"},
		{"kt_app", "SELECT repeat('x', 1000000000)"},
		{"kt_app", "SELECT string_agg(a.g::text, ',') FROM public.big a"},
		{"kt_app", "SELECT pg_catalog.repeat('x', 1000000000)"},
		{"kt_app", "SELECT length(format('%1073741000s', ''))"},
		{"kt_app", "SELECT overlay('x' placing 'y' from 1)"},
		{"kt_app", "SELECT regexp_replace('x', 'x', 'y')"},
		{"kt_app", "SELECT count(*) FROM generate_series(1, 10000000000)"},
		{"kt_app", "WITH RECURSIVE r(s) AS (SELECT 'x' UNION ALL SELECT s || s FROM r) SELECT length(s) FROM r"},
		// A name Postgres reads as one word where Unicode sees a space, a
		// mark or a symbol; the owner's function named after a keyword; a
		// VALUES list of several rows, whose expressions the plan hides.
		{"kt_app", "VALUES ((SELECT 1 AS x\u200b$a$), pg_terminate_backend(" + appPID + "), '$a$'), (1, true, 'b') --'))"},
		{"kt_app", "VALUES ((SELECT 1 AS x\u200b$a$), query_to_xml('SELECT pg_advisory_lock(4261)', true, true, ''), '$a$'), (1, 'b', 'c') --'))"},
		{"kt_app", "VALUES (public.\u200b()), (2)"},
		{"kt_app", "VALUES (1), (2)"},
		{"kt_app", "SELECT public.first(1)"},
		{"kt_app", "SELECT public.rows(1)"},
		{"kt_app", "SELECT public.zone(1)"},
		{"kt_app", "SELECT public.next(1)"},
		{"kt_app", "SELECT public.last(1)"},
		{"kt_app", "SELECT public.exists(1)"},
		{"kt_app", "SELECT public.f\u20ac(1)"},
		{"kt_app", "SELECT public.f\u0301(1)"},
		{"kt_app", "SELECT * FROM public.t\u20ac"},
		// A name longer than Postgres keeps resolves to its first 63 bytes.
		{"kt_app", "SELECT * FROM public." + longView + "zzz"},
		{"kt_app", `SELECT * FROM public."` + longView + `zzz"`},
		// The plan prints no LIMIT count and no window frame offset: a view's
		// own query is checked instead, and a view on it with it.
		{"kt_app", "SELECT * FROM public.v_kill"},
		{"kt_app", "SELECT * FROM public.v_frame"},
		{"kt_app", "SELECT * FROM public.v_over"},
		// Only a flat query: a subquery in FROM or a WITH would be copied into
		// the query around it while planning. Small, and refused before any
		// plan is made.
		{"kt_app", "SELECT x || x FROM (SELECT x || x AS x FROM (SELECT 'a'::text AS x) s1) s2"},
		{"kt_app", "SELECT * FROM public.big a, LATERAL (SELECT a.g) s"},
		{"kt_app", "WITH a AS (SELECT 1) SELECT * FROM a"},
		{"kt_app", "SELECT " + strings.Repeat("abs(", 9) + "1" + strings.Repeat(")", 9)},
		// The left side of an IN list or a BETWEEN is copied per item: k^n
		// when nested. Small, and refused before Postgres reads it.
		{"kt_app", "SELECT ((g > 1 IN (g > 2, g > 3)) IN (g > 2, g > 3)) FROM public.big LIMIT 1"},
		{"kt_app", "SELECT (g BETWEEN 1 AND 2) BETWEEN false AND true FROM public.big LIMIT 1"},
		{"kt_app", "SELECT g FROM public.big WHERE g BETWEEN SYMMETRIC 2 AND 1"},
		// A column named groups is no window frame; CASE counts as nesting.
		{"kt_app", "SELECT groups BETWEEN SYMMETRIC 2 AND 1 FROM unnest(ARRAY[1]) AS groups"},
		{"kt_app", "SELECT CASE WHEN groups > 0 THEN 1 END + groups BETWEEN 1 AND 2 FROM unnest(ARRAY[1]) AS groups"},
		{"kt_app", "SELECT " + strings.Repeat("CASE WHEN true THEN ", 9) + "1" + strings.Repeat(" END", 9)},
		{"kt_app", "SELECT " + strings.Repeat("v.end, ", 9) + strings.Repeat("ROW(", 9) + "1" + strings.Repeat(")::text", 9) + ` FROM unnest(ARRAY[1]) AS v("end")`},
		// What multiplies a value by a factor its arguments choose.
		{"kt_app", "SELECT replace('a', 'a', 'aa')"},
		{"kt_app", "SELECT array_to_string(ARRAY['a', 'b'], 'xx')"},
		{"kt_app", "SELECT encode('a'::bytea, 'hex')"},
		{"kt_app", "SELECT quote_literal('a')"},
		{"kt_app", "SELECT to_json('a'::text)"},
	} {
		if code, body := run(c.user, "ktguard", c.statement); code != http.StatusBadRequest || !strings.Contains(body, CodeNotARead) {
			t.Errorf("%s %q: answered %d %s", c.user, c.statement, code, body)
		}
	}
	// A superuser's credential reads nothing, whatever the statement.
	for _, statement := range []string{"SELECT 1", "SELECT * FROM ti"} {
		if code, body := run("postgres", "ktguard", statement); code != http.StatusForbidden || !strings.Contains(body, CodeSuperuser) {
			t.Errorf("as postgres %q: answered %d %s", statement, code, body)
		}
	}
	for _, database := range []string{"ktcast", "ktdomain", "ktop"} {
		if code, body := run("kt_app", database, "SELECT 1"); code != http.StatusConflict || !strings.Contains(body, CodeSQLUnavailable) {
			t.Errorf("%s: answered %d %s", database, code, body)
		}
		if code, body := check("kt_app", database); code != http.StatusConflict || !strings.Contains(body, CodeSQLUnavailable) {
			t.Errorf("%s, the check: answered %d %s", database, code, body)
		}
	}
	// Another role owns an object, or can create one: nothing is read.
	for _, database := range []string{"ktforeign", "ktcreate"} {
		if code, body := run("kt_app", database, "SELECT 1"); code != http.StatusForbidden || !strings.Contains(body, CodeForeign) {
			t.Errorf("%s: answered %d %s", database, code, body)
		}
		if code, body := check("kt_app", database); code != http.StatusForbidden || !strings.Contains(body, CodeForeign) {
			t.Errorf("%s, the check: answered %d %s", database, code, body)
		}
	}
	if code, body := check("kt_app", "ktguard"); code != http.StatusOK || !strings.Contains(body, `"available":true`) {
		t.Errorf("ktguard, the check: answered %d %s", code, body)
	}
	// There, a table's rows still read.
	x := testExtra()
	x.dial = func(ctx context.Context, _ string, _ credential, _ *tls.Config) (querier, error) {
		return dialPostgres(ctx, addr, credential{user: "kt_app", password: livePassword("kt_app"), database: "ktop"}, insecure)
	}
	if rec := servePage(t, x, sqlHost(), "/x/kind/cnpg/clusters/db/pg/tables/public/kept", `{"database":"notes"}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"text":"1"`) {
		t.Errorf("rows where SQL is off: answered %d %.300s", rec.Code, rec.Body.String())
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
		{"SELECT count(*) FROM public.big", `"120000"`},
		{`SELECT upper('abc'), 'a\b' AS b, 'abcdef'::varchar(3) AS c`, `"a\\b"`},
		{"SELECT extract(year FROM date '2026-12-03'), substring('hello' FROM 2 FOR 3), round(2.567::numeric(5,2), 1)", `"ell"`},
		{"SELECT g, row_number() OVER (ORDER BY g DESC) FROM public.big WHERE g < 3", `"command":"SELECT 2"`},
		{"VALUES (1, 'a')", `"command":"SELECT 1"`},
		// A range's subtype_diff and a partition key's function are not
		// called by these reads (the count below).
		{"SELECT count(*) FROM public.kt_ranged WHERE r && '[3,4)'::public.kt_range", `"command":"SELECT 1"`},
		{"SELECT count(*) FROM public.kt_parted WHERE a = 1", `"command":"SELECT 1"`},
		{"TABLE public.big", `"more":true`},
		{"SELECT g FROM public.big WHERE g < 5 ORDER BY g;", `"4"`},
		{"SELECT c.relname, pg_size_pretty(pg_relation_size(c.oid)) FROM pg_class c WHERE c.relname = 'big'", `"big"`},
		// Subqueries Postgres runs apart, a UNION, and a view whose query is a plain read.
		{"SELECT (SELECT count(*) FROM public.big) AS n UNION ALL SELECT g FROM public.big WHERE g IN (SELECT 1) AND EXISTS (SELECT 1 FROM public.big b WHERE b.g = 2)", `"command":"SELECT 2"`},
		{"SELECT count(*) FROM public.v_open", `"2"`},
		{"SELECT " + strings.Repeat("abs(", 7) + "1" + strings.Repeat(")", 7), `"command":"SELECT 1"`},
		// An IN list and a BETWEEN on a column or a value.
		{"SELECT count(g) OVER (ORDER BY g ROWS BETWEEN 1 PRECEDING AND CURRENT ROW) FROM public.big WHERE g < 3", `"command":"SELECT 2"`},
		// A frame bound that is a cast, and a column named case beside 8 nested CASE (#591).
		{"SELECT count(g) OVER (ORDER BY '2026-01-01'::date + g RANGE BETWEEN '1 day'::interval PRECEDING AND CURRENT ROW) FROM public.big WHERE g < 3", `"command":"SELECT 2"`},
		{"SELECT count(g) OVER (ORDER BY '2026-01-01'::date + g RANGE BETWEEN '1 day'::pg_catalog.interval PRECEDING AND CURRENT ROW) FROM public.big WHERE g < 3", `"command":"SELECT 2"`},
		{"SELECT v.case, " + strings.Repeat("CASE WHEN true THEN ", 8) + "1" + strings.Repeat(" END", 8) + ` FROM unnest(ARRAY[1]) AS v("case")`, `"command":"SELECT 1"`},
		{"SELECT groups BETWEEN 1 AND 2 FROM unnest(ARRAY[1]) AS groups", `"command":"SELECT 1"`},
		{"SELECT g FROM public.big WHERE g IN (1, 2, g - 100000) AND g::text NOT IN ('1') AND 3 IN (g, 3) AND g BETWEEN 1 AND 5", `"2"`},
	} {
		if code, body := run("kt_app", "ktguard", c.statement); code != http.StatusOK || !strings.Contains(body, c.want) {
			t.Errorf("%q: answered %d %.300s", c.statement, code, body)
		}
	}

	// Names resolve in pg_catalog only: a table is named with its schema.
	if code, body := run("kt_app", "ktguard", "SELECT count(*) FROM big"); code != http.StatusUnprocessableEntity || !strings.Contains(body, `relation \"big\" does not exist`) {
		t.Errorf("an unqualified table: answered %d %.300s", code, body)
	}

	// It stops at its ceiling: a cross join answers its first rows at once.
	start := time.Now()
	code, body := run("kt_app", "ktguard", "SELECT a.g, b.g FROM public.big a CROSS JOIN public.big b")
	var got Result
	_ = json.Unmarshal([]byte(body), &got)
	if code != http.StatusOK || len(got.Rows) != MaxResultRows || !got.More || time.Since(start) > 3*time.Second {
		t.Errorf("a cross join: answered %d, %d rows, more %v, after %v", code, len(got.Rows), got.More, time.Since(start))
	}
	// A huge cell is refused before it is read.
	if code, body := run("kt_app", "ktguard", "SELECT v FROM public.huge"); code != http.StatusUnprocessableEntity || !strings.Contains(body, "larger than 4 MiB") {
		t.Errorf("a huge cell: answered %d %.300s", code, body)
	}
	// Postgres' own word, at the person's own character.
	if code, body := run("kt_app", "ktguard", "SELECT nosuchcolumn FROM public.big"); code != http.StatusUnprocessableEntity || !strings.Contains(body, `"position":8`) {
		t.Errorf("an error's position: answered %d %s", code, body)
	}

	// None of the owner's functions ran. A request's backend sends its counts
	// when it ends; wait for them a moment.
	time.Sleep(1500 * time.Millisecond)
	if got := calls(); got != ran {
		t.Errorf("the owner's functions ran: %s calls, %s before", got, ran)
	}
}
