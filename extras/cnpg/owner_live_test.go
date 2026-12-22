package cnpg

import (
	"context"
	"crypto/tls"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// A database's content is read as its owner and nothing more, against a real
// Postgres (KT_TEST_POSTGRES, as in sql_live_test.go, started with
// `-c track_functions=pl`): a role that is not the owner, or holds a server
// role, is refused; a database where another role owns any object is not
// read, whatever reaches it; another role's operator on the search path is
// never called; extensions leave a database readable. Whether a
// function ran is read from pg_stat_user_functions, which a view over the
// owner's own function shows to work. Run on PostgreSQL 16, 17 and 18.
func TestLiveOnlyTheOwnerReads(t *testing.T) {
	addr := os.Getenv("KT_TEST_POSTGRES")
	if addr == "" {
		t.Skip("KT_TEST_POSTGRES names no Postgres")
	}
	ctx := context.Background()
	insecure := &tls.Config{InsecureSkipVerify: true} //nolint:gosec // a local test server's snakeoil certificate
	host, portText, _ := strings.Cut(addr, ":")
	port, _ := strconv.ParseUint(portText, 10, 16)
	connect := func(user, database string) *pgconn.PgConn {
		t.Helper()
		cfg, err := pgconn.ParseConfig("sslmode=require")
		if err != nil {
			t.Fatal(err)
		}
		cfg.Host, cfg.Port, cfg.User, cfg.Password, cfg.Database, cfg.TLSConfig, cfg.Fallbacks = host, uint16(port), user, livePassword(user), database, insecure, nil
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
	in := func(user, database, sql string) {
		t.Helper()
		conn := connect(user, database)
		defer conn.Close(ctx)
		exec(conn, sql)
	}

	admin := connect("postgres", "postgres")
	defer admin.Close(ctx)
	if got := string(exec(admin, "SHOW track_functions")[0].Rows[0][0]); got == "none" {
		t.Fatal("start Postgres with -c track_functions=pl: whether a function ran is read from its statistics")
	}
	dbs := []string{"ktown", "ktop", "ktview", "ktxml", "ktpol", "ktbody", "ktcast", "ktrange", "ktpart", "ktagg", "ktproc", "ktplain", "ktschema", "ktschemarevoked", "ktoponly", "ktseq", "ktenum", "ktext",
		"ktcreate", "ktcreatedb", "ktsrv", "ktopf", "ktopc", "ktcoll", "ktconv", "kttscfg", "kttsdict", "ktstx", "ktpriv"}
	for _, db := range dbs {
		exec(admin, "DROP DATABASE IF EXISTS "+db+" WITH (FORCE)")
	}
	for _, role := range []string{"kt_owner", "kt_other", "kt_priv", "kt_su", "kt_member"} {
		exec(admin, "DROP ROLE IF EXISTS "+role)
		exec(admin, "CREATE ROLE "+role+" LOGIN PASSWORD '"+livePassword(role)+"'")
	}
	// A member of a server role that neither inherits it nor may SET it is
	// still refused; and a superuser, or another member of the owner, whose
	// session turns into the owner.
	exec(admin, "GRANT pg_signal_backend TO kt_priv WITH INHERIT FALSE, SET FALSE")
	exec(admin, "ALTER ROLE kt_su SUPERUSER")
	exec(admin, "ALTER ROLE kt_su SET role = kt_owner")
	exec(admin, "GRANT kt_owner TO kt_member WITH INHERIT FALSE")
	exec(admin, "ALTER ROLE kt_member SET role = kt_owner")
	owned := dbs[:len(dbs)-1]
	for _, db := range owned {
		exec(admin, "CREATE DATABASE "+db+" OWNER kt_owner")
		exec(admin, "GRANT CREATE ON DATABASE "+db+" TO kt_other")
		in("kt_owner", db, "GRANT CREATE ON SCHEMA public TO kt_other")
	}
	exec(admin, "CREATE DATABASE ktpriv OWNER kt_priv")
	in("kt_priv", "ktpriv", "CREATE TABLE mine AS SELECT 1 AS a")

	// ktown: the owner's own objects, and extensions the superuser and the
	// owner installed; a view whose function only the route runs shows that
	// a run is seen.
	in("postgres", "ktown", "CREATE EXTENSION pg_trgm")
	in("kt_owner", "ktown", `CREATE EXTENSION citext; CREATE EXTENSION pgcrypto;
		CREATE FUNCTION kt_own(int) RETURNS int LANGUAGE plpgsql IMMUTABLE AS $$BEGIN RETURN $1; END$$;
		CREATE TABLE tpk (a int) PARTITION BY RANGE ((kt_own(a)));
		CREATE TABLE tpk1 PARTITION OF tpk FOR VALUES FROM (0) TO (100);
		INSERT INTO tpk VALUES (1);
		CREATE FUNCTION kt_probe() RETURNS int LANGUAGE plpgsql AS $$BEGIN RETURN 1; END$$;
		CREATE VIEW probe AS SELECT kt_probe() AS a;
		CREATE TABLE mine (a int, name citext, tags text); INSERT INTO mine VALUES (1, 'x', 'y');
		CREATE INDEX ON mine USING gin (tags gin_trgm_ops)`)
	// ktext: a trusted extension another role created owns nothing but the
	// extension's own row: its objects are the bootstrap superuser's.
	in("kt_other", "ktext", "CREATE EXTENSION citext")
	in("kt_owner", "ktext", "CREATE TABLE mine (a int, name citext); INSERT INTO mine VALUES (1, 'x')")
	// ktop: another role's operators on the search path, over the types the
	// door's own statements compare.
	in("kt_other", "ktop", `CREATE FUNCTION kt_b_like(name, name) RETURNS bool LANGUAGE plpgsql IMMUTABLE AS $$BEGIN RETURN false; END$$;
		CREATE OPERATOR public.!~~ (leftarg = name, rightarg = name, function = kt_b_like);
		CREATE FUNCTION kt_b_ne(oid, int4) RETURNS bool LANGUAGE plpgsql IMMUTABLE AS $$BEGIN RETURN true; END$$;
		CREATE OPERATOR public.<> (leftarg = oid, rightarg = int4, function = kt_b_ne)`)
	in("kt_owner", "ktop", "CREATE TABLE mine AS SELECT 1 AS a")
	// ktview: another role's view calling a pg_catalog function directly,
	// read through the owner's view. No function of that role's at all.
	in("kt_other", "ktview", "CREATE VIEW their_view AS SELECT pg_catalog.pg_backend_pid() AS x; GRANT SELECT ON their_view TO kt_owner")
	in("kt_owner", "ktview", "CREATE VIEW my_view AS SELECT * FROM their_view")
	// ktxml: the owner's view over another role's view that names that
	// role's function only in a string.
	in("kt_other", "ktxml", `CREATE FUNCTION kt_b_hit() RETURNS int LANGUAGE plpgsql AS $$BEGIN RETURN 1; END$$;
		CREATE VIEW their_view AS SELECT query_to_xml('SELECT public.kt_b_hit()', true, true, '') AS x;
		GRANT SELECT ON their_view TO kt_owner`)
	in("kt_owner", "ktxml", "CREATE VIEW my_view AS SELECT * FROM their_view")
	// ktpol: another role's table with a row-level policy, read through the
	// owner's view.
	in("kt_other", "ktpol", `CREATE TABLE their_rows AS SELECT 1 AS a; ALTER TABLE their_rows ENABLE ROW LEVEL SECURITY;
		CREATE POLICY p ON their_rows USING (pg_catalog.pg_backend_pid() > 0); GRANT SELECT ON their_rows TO kt_owner`)
	in("kt_owner", "ktpol", "CREATE VIEW my_view AS SELECT * FROM their_rows")
	// ktbody: the owner's function calls another role's from its body.
	in("kt_other", "ktbody", "CREATE FUNCTION kt_b_body() RETURNS int LANGUAGE plpgsql AS $$BEGIN RETURN 1; END$$")
	in("kt_owner", "ktbody", `CREATE FUNCTION kt_mine() RETURNS int LANGUAGE plpgsql AS $$BEGIN RETURN public.kt_b_body(); END$$;
		CREATE VIEW my_view AS SELECT kt_mine() AS x`)
	// ktcast: another role's type and its cast to text, in the owner's table.
	in("kt_other", "ktcast", `CREATE TYPE their_t AS (a int);
		CREATE FUNCTION kt_b_text(their_t) RETURNS text LANGUAGE plpgsql AS $$BEGIN RETURN 'x'; END$$;
		CREATE CAST (their_t AS text) WITH FUNCTION kt_b_text(their_t)`)
	in("kt_owner", "ktcast", "CREATE TABLE mine (a int, t their_t); INSERT INTO mine VALUES (1, ROW(1))")
	// ktrange: another role's range, whose subtype_diff runs while estimating.
	in("kt_other", "ktrange", `CREATE FUNCTION kt_b_diff(float8, float8) RETURNS float8 LANGUAGE plpgsql IMMUTABLE AS $$BEGIN RETURN $1 - $2; END$$;
		CREATE TYPE their_r AS RANGE (subtype = float8, subtype_diff = kt_b_diff)`)
	in("kt_owner", "ktrange", "CREATE TABLE mine (r their_r); INSERT INTO mine VALUES ('[1,2)')")
	// ktpart: the owner's table partitioned by another role's function.
	in("kt_other", "ktpart", "CREATE FUNCTION kt_b_key(int) RETURNS int LANGUAGE plpgsql IMMUTABLE AS $$BEGIN RETURN $1; END$$")
	in("kt_owner", "ktpart", `CREATE TABLE tpo (a int) PARTITION BY RANGE ((public.kt_b_key(a)));
		CREATE TABLE tpo1 PARTITION OF tpo FOR VALUES FROM (0) TO (100)`)
	// ktagg, ktproc, ktplain, ktschema: another role's aggregate over a
	// built-in step, its procedure, its plain table, its empty schema, each
	// alone.
	in("kt_other", "ktagg", "CREATE AGGREGATE their_sum(int) (sfunc = int4pl, stype = int)")
	in("kt_other", "ktproc", "CREATE PROCEDURE their_proc() LANGUAGE sql AS $$SELECT 1$$")
	in("kt_other", "ktplain", "CREATE TABLE their_plain AS SELECT 1 AS a; GRANT SELECT ON their_plain TO kt_owner")
	in("kt_other", "ktschema", "CREATE SCHEMA theirs")
	// ktschemarevoked: another role's empty schema, its own privileges on it
	// revoked (an ACL of {}): it holds no CREATE there, yet as the owner it
	// can grant itself CREATE again at any moment.
	in("kt_other", "ktschemarevoked", "CREATE SCHEMA theirs; REVOKE ALL ON SCHEMA theirs FROM kt_other")
	// ktoponly, ktseq, ktenum: an operator over a built-in function, a
	// sequence, an enum: one kind of object each.
	in("kt_other", "ktoponly", "CREATE OPERATOR public.=== (leftarg = int, rightarg = int, function = int4eq)")
	in("kt_other", "ktseq", "CREATE SEQUENCE their_seq")
	in("kt_other", "ktenum", "CREATE TYPE their_e AS ENUM ('a')")
	for _, db := range []string{"ktagg", "ktproc", "ktplain", "ktschema", "ktschemarevoked", "ktoponly", "ktseq", "ktenum"} {
		in("kt_owner", db, "CREATE TABLE mine AS SELECT 1 AS a")
	}

	// ktsrv, ktopf, ktopc, ktcoll, ktconv, kttscfg, kttsdict, ktstx: one
	// more kind of object each, another role's; what only a superuser
	// creates is handed to it.
	in("postgres", "ktsrv", "CREATE FOREIGN DATA WRAPPER kt_fdw; GRANT USAGE ON FOREIGN DATA WRAPPER kt_fdw TO kt_other")
	in("kt_other", "ktsrv", "CREATE SERVER their_srv FOREIGN DATA WRAPPER kt_fdw")
	in("postgres", "ktopf", "CREATE OPERATOR FAMILY their_f USING btree; ALTER OPERATOR FAMILY their_f USING btree OWNER TO kt_other")
	in("postgres", "ktopc", `CREATE OPERATOR CLASS their_c FOR TYPE int4 USING btree AS
		OPERATOR 1 <, OPERATOR 2 <=, OPERATOR 3 =, OPERATOR 4 >=, OPERATOR 5 >, FUNCTION 1 btint4cmp(int4, int4);
		ALTER OPERATOR CLASS their_c USING btree OWNER TO kt_other`)
	in("kt_other", "ktcoll", `CREATE COLLATION their_coll FROM "C"`)
	in("kt_other", "ktconv", "CREATE CONVERSION their_conv FOR 'LATIN1' TO 'UTF8' FROM iso8859_1_to_utf8")
	in("kt_other", "kttscfg", "CREATE TEXT SEARCH CONFIGURATION their_cfg (COPY = simple)")
	in("kt_other", "kttsdict", "CREATE TEXT SEARCH DICTIONARY their_dict (TEMPLATE = simple)")
	in("kt_owner", "ktstx", "CREATE TABLE mine AS SELECT 1 AS a, 2 AS b; CREATE STATISTICS their_stx ON a, b FROM mine")
	in("postgres", "ktstx", "ALTER STATISTICS their_stx OWNER TO kt_other")
	for _, db := range []string{"ktsrv", "ktopf", "ktopc", "ktcoll", "ktconv", "kttscfg", "kttsdict", "ktcreate", "ktcreatedb"} {
		in("kt_owner", db, "CREATE TABLE mine AS SELECT 1 AS a")
	}
	// Another role keeps nothing but CREATE: on the public schema
	// (ktcreate), on the database (ktcreatedb). Everywhere else it is taken
	// back once its objects are made, so a database reads or not for what
	// it holds.
	for _, db := range owned {
		if db != "ktcreatedb" {
			exec(admin, "REVOKE CREATE ON DATABASE "+db+" FROM kt_other")
		}
		if db != "ktcreate" {
			in("kt_owner", db, "REVOKE CREATE ON SCHEMA public FROM kt_other")
		}
	}

	route := func(user, database, path, body string) (int, string) {
		t.Helper()
		x := testExtra()
		x.dial = func(ctx context.Context, _ string, _ credential, _ *tls.Config) (querier, error) {
			return dialPostgres(ctx, addr, credential{user: user, password: livePassword(user), database: database}, insecure)
		}
		if body == "" {
			rec := serveWith(t, x, sqlHost(), "/x/kind/cnpg/clusters/db/pg"+path)
			return rec.Code, rec.Body.String()
		}
		rec := servePage(t, x, sqlHost(), "/x/kind/cnpg/clusters/db/pg"+path, body)
		return rec.Code, rec.Body.String()
	}
	rows := func(user, database, table string) (int, string) {
		t.Helper()
		return route(user, database, "/tables/public/"+table, `{"database":"notes"}`)
	}
	check := func(what string, code int, body string, wantCode int, want string) {
		t.Helper()
		if code != wantCode || !strings.Contains(body, want) {
			t.Errorf("%s: answered %d %.300s", what, code, body)
		}
	}

	// Not the owner, or more than the owner: nothing is read.
	code, body := rows("kt_other", "ktown", "mine")
	check("another role's credential", code, body, http.StatusForbidden, CodeNotOwner)
	code, body = rows("kt_priv", "ktpriv", "mine")
	check("a member of pg_signal_backend, without INHERIT or SET", code, body, http.StatusForbidden, CodeSuperuser)
	code, body = rows("postgres", "ktown", "mine")
	check("a superuser", code, body, http.StatusForbidden, CodeSuperuser)
	code, body = rows("kt_su", "ktown", "mine")
	check("a superuser whose session sets the owner's role", code, body, http.StatusForbidden, CodeSuperuser)
	code, body = rows("kt_member", "ktown", "mine")
	check("another role whose session sets the owner's role", code, body, http.StatusForbidden, CodeNotOwner)
	// A member of the owner can act as it, and create what the owner's code
	// calls: while it is one, the owner's database is not read.
	code, body = rows("kt_owner", "ktown", "mine")
	check("a database whose owner has another member", code, body, http.StatusForbidden, CodeForeign)
	exec(admin, "REVOKE kt_owner FROM kt_member")

	// Another role's operators on the search path: the table list reads
	// without calling them.
	code, body = route("kt_owner", "ktop", "/tables", "")
	check("the tables beside another role's operators", code, body, http.StatusOK, `"mine"`)

	// Another role's object, of any kind, however it is reached: nothing in
	// that database is read.
	for _, c := range []struct{ database, table string }{
		{"ktop", "mine"}, {"ktview", "my_view"}, {"ktview", "their_view"}, {"ktxml", "my_view"}, {"ktpol", "my_view"},
		{"ktbody", "my_view"}, {"ktcast", "mine"}, {"ktrange", "mine"}, {"ktpart", "tpo"}, {"ktpart", "tpo1"},
		{"ktagg", "mine"}, {"ktproc", "mine"}, {"ktplain", "mine"}, {"ktplain", "their_plain"}, {"ktschema", "mine"},
		{"ktschemarevoked", "mine"},
		{"ktoponly", "mine"}, {"ktseq", "mine"}, {"ktenum", "mine"},
		{"ktsrv", "mine"}, {"ktopf", "mine"}, {"ktopc", "mine"}, {"ktcoll", "mine"}, {"ktconv", "mine"},
		{"kttscfg", "mine"}, {"kttsdict", "mine"}, {"ktstx", "mine"},
		{"ktcreate", "mine"}, {"ktcreatedb", "mine"},
	} {
		code, body = rows("kt_owner", c.database, c.table)
		check(c.database+"."+c.table, code, body, http.StatusForbidden, CodeForeign)
	}
	code, body = route("kt_owner", "ktown", "/tables/public/mi%E2%80%8Bne", `{"database":"notes"}`)
	check("a zero-width space", code, body, http.StatusBadRequest, CodeInvisible)

	// The owner's own tables read, beside extensions, its own partitioned
	// table included; beside a trusted extension another role created; and
	// while another role's session holds a temporary table.
	temp := connect("kt_other", "ktown")
	defer temp.Close(ctx)
	exec(temp, "CREATE TEMP TABLE their_temp AS SELECT 1 AS a")
	for _, table := range []string{"mine", "tpk", "probe"} {
		code, body = rows("kt_owner", "ktown", table)
		check("the owner's "+table, code, body, http.StatusOK, `"text":"1"`)
	}
	code, body = rows("kt_owner", "ktext", "mine")
	check("beside another role's trusted extension", code, body, http.StatusOK, `"text":"1"`)

	// What ran, from each database's function statistics: the owner's own
	// probe did, so a run is seen; none of another role's did.
	calls := func(database string) map[string]int {
		t.Helper()
		conn := connect("postgres", database)
		defer conn.Close(ctx)
		got := map[string]int{}
		for _, r := range exec(conn, `SELECT p.proname, COALESCE(s.calls, 0) FROM pg_proc p LEFT JOIN pg_stat_user_functions s ON s.funcid = p.oid WHERE p.proname LIKE 'kt\_%'`)[0].Rows {
			n, _ := strconv.Atoi(string(r[1]))
			got[string(r[0])] = n
		}
		return got
	}
	deadline := time.Now().Add(10 * time.Second)
	for calls("ktown")["kt_probe"] == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the owner's probe never shows as run: the statistics see nothing")
		}
		time.Sleep(200 * time.Millisecond)
	}
	for _, db := range owned[1:] {
		for name, n := range calls(db) {
			if strings.HasPrefix(name, "kt_b_") && n > 0 {
				t.Errorf("%s.%s, another role's, ran %d times", db, name, n)
			}
		}
	}
}
