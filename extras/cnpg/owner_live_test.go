package cnpg

import (
	"context"
	"crypto/tls"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// A database's content is read as its owner and nothing more, against a real
// Postgres (KT_TEST_POSTGRES, as in sql_live_test.go): a role that is not the
// owner, or holds a server role, is refused; another role's relations and
// code are refused, a partition key and a range's subtype_diff included,
// while the owner's own tables read. Each function here takes an advisory
// lock, so a run of one shows as a lock held. Run on PostgreSQL 16, 17 and 18.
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
		cfg.Host, cfg.Port, cfg.User, cfg.Password, cfg.Database, cfg.TLSConfig, cfg.Fallbacks = host, uint16(port), user, user, database, insecure, nil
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
	dbs := []string{"ktown", "ktalien", "ktrange", "ktpriv"}
	for _, db := range dbs {
		exec(admin, "DROP DATABASE IF EXISTS "+db+" WITH (FORCE)")
	}
	for _, role := range []string{"kt_owner", "kt_other", "kt_priv"} {
		exec(admin, "DROP ROLE IF EXISTS "+role)
		exec(admin, "CREATE ROLE "+role+" LOGIN PASSWORD '"+role+"'")
	}
	exec(admin, "GRANT pg_signal_backend TO kt_priv")
	for _, db := range dbs[:3] {
		exec(admin, "CREATE DATABASE "+db+" OWNER kt_owner")
	}
	exec(admin, "CREATE DATABASE ktpriv OWNER kt_priv")

	// The owner's own: a partition key through an immutable function.
	in("kt_owner", "ktown", `GRANT CREATE ON SCHEMA public TO kt_other;
		CREATE FUNCTION kt_imm(int) RETURNS int LANGUAGE plpgsql IMMUTABLE AS $$BEGIN PERFORM pg_advisory_lock(4270); RETURN $1; END$$;
		CREATE TABLE tpk (a int) PARTITION BY RANGE ((a + kt_imm(3)));
		CREATE TABLE tpk1 PARTITION OF tpk FOR VALUES FROM (0) TO (100);
		INSERT INTO tpk VALUES (1);
		CREATE TABLE mine AS SELECT 1 AS a`)
	// Another role's, in the owner's database: a function, a view on it, a
	// table with an index expression through it, all readable by the owner,
	// and the owner's own table partitioned by that role's function.
	in("kt_other", "ktown", `CREATE FUNCTION kt_theirs(int) RETURNS int LANGUAGE plpgsql IMMUTABLE AS $$BEGIN PERFORM pg_advisory_lock(4272); RETURN $1; END$$;
		CREATE VIEW their_view AS SELECT kt_theirs(1) AS x;
		CREATE TABLE their_table (a int); CREATE INDEX ON their_table ((a + kt_theirs(2)));
		CREATE TABLE their_plain AS SELECT 1 AS a;
		GRANT SELECT ON their_view, their_table, their_plain TO kt_owner`)
	in("kt_owner", "ktown", `CREATE TABLE tpo (a int) PARTITION BY RANGE ((a + kt_theirs(3)));
		CREATE TABLE tpo1 PARTITION OF tpo FOR VALUES FROM (0) TO (100);
		CREATE VIEW my_view AS SELECT * FROM their_view`)
	// Another role's type in a table of the owner's: its cast to text runs
	// that role's code when a cell is read.
	in("kt_owner", "ktalien", "GRANT CREATE ON SCHEMA public TO kt_other")
	in("kt_other", "ktalien", `CREATE TYPE their_t AS (a int);
		CREATE FUNCTION their_text(their_t) RETURNS text LANGUAGE plpgsql AS $$BEGIN PERFORM pg_advisory_lock(4273); RETURN 'x'; END$$;
		CREATE CAST (their_t AS text) WITH FUNCTION their_text(their_t)`)
	in("kt_owner", "ktalien", "CREATE TABLE mine (a int, t their_t); INSERT INTO mine VALUES (1, ROW(1))")
	// A range whose subtype_diff is another role's: run while estimating.
	in("kt_owner", "ktrange", "GRANT CREATE ON SCHEMA public TO kt_other; CREATE TABLE tr AS SELECT 1 AS a")
	in("kt_other", "ktrange", `CREATE FUNCTION kt_diff(float8, float8) RETURNS float8 LANGUAGE plpgsql IMMUTABLE AS $$BEGIN PERFORM pg_advisory_lock(4274); RETURN $1 - $2; END$$;
		CREATE TYPE kt_r AS RANGE (subtype = float8, subtype_diff = kt_diff)`)
	in("kt_priv", "ktpriv", "CREATE TABLE mine AS SELECT 1 AS a")

	route := func(user, database, path, body string) (int, string) {
		t.Helper()
		x := testExtra()
		x.dial = func(ctx context.Context, _ string, _ credential, _ *tls.Config) (querier, error) {
			return dialPostgres(ctx, addr, credential{user: user, password: user, database: database}, insecure)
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
	check("a member of pg_signal_backend", code, body, http.StatusForbidden, CodeSuperuser)
	code, body = rows("postgres", "ktown", "mine")
	check("a superuser", code, body, http.StatusForbidden, CodeSuperuser)

	// Another role's relations and code.
	for _, table := range []string{"their_plain", "their_view", "their_table", "tpo", "tpo1", "my_view"} {
		code, body = rows("kt_owner", "ktown", table)
		check("rows of "+table, code, body, http.StatusForbidden, CodeForeign)
	}
	code, body = rows("kt_owner", "ktalien", "mine")
	check("rows through another role's cast", code, body, http.StatusForbidden, CodeForeign)
	code, body = rows("kt_owner", "ktrange", "tr")
	check("a range's subtype_diff of another role's", code, body, http.StatusForbidden, CodeForeign)
	code, body = route("kt_owner", "ktown", "/tables/public/mi%E2%80%8Bne", `{"database":"notes"}`)
	check("a zero-width space", code, body, http.StatusBadRequest, CodeInvisible)

	// The owner's own tables read, a partition key of its own included.
	code, body = rows("kt_owner", "ktown", "mine")
	check("the owner's table", code, body, http.StatusOK, `"text":"1"`)
	code, body = rows("kt_owner", "ktown", "tpk")
	check("the owner's partitioned table", code, body, http.StatusOK, `"text":"1"`)
	if n := string(exec(admin, "SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND objid <> 4270")[0].Rows[0][0]); n != "0" {
		t.Errorf("%s advisory locks of another role's code are held: it ran", n)
	}
	exec(admin, "SELECT pg_terminate_backend(pid) FROM pg_locks WHERE locktype = 'advisory'")
}
