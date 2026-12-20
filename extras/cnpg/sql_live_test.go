package cnpg

import (
	"context"
	"crypto/tls"
	"os"
	"strconv"
	"strings"
	"testing"
)

// livePassword is user's password on the live Postgres, the one a role is
// created with and the one it logs in with. Where KT_TEST_POSTGRES_PASSWORD
// is set (CI draws one per job), the superuser's is that value and every role
// the suites create takes it with its own name added: a role whose password
// is its name, as kt_su a superuser, would be a door anyone on the runner
// could open while the suites run. Unset, for a local run, the superuser's is
// `postgres` and each role's is its own name.
func livePassword(user string) string {
	drawn := os.Getenv("KT_TEST_POSTGRES_PASSWORD")
	switch {
	case drawn == "" && user == "postgres":
		return "postgres"
	case drawn == "":
		return user
	case user == "postgres":
		return drawn
	default:
		return drawn + "-" + user
	}
}

// Against a real Postgres, when KT_TEST_POSTGRES names one (host:port, the
// superuser `postgres` with the password KT_TEST_POSTGRES_PASSWORD, or
// `postgres` when that is unset; TLS on): the read-only transaction, the
// timeout, and the statements as Postgres parses them. Skipped otherwise; CI's
// go job starts one (ci.yml, "start postgres on the host network") and fails
// when a live suite skips there.
//
// The image and flags are that step's: TLS for this suite, `wal_level=logical`
// for guard_live_test.go's slot, `track_functions=pl` for owner_live_test.go,
// and `--auth-host=scram-sha-256`, without which the image trusts every
// connection from 127.0.0.1 whatever the password. The image is read from
// ci.yml rather than written here, so the two cannot disagree. Bound to
// 127.0.0.1 only, from the repository's root:
//
//	POSTGRES_IMAGE=$(grep -oE 'postgres:[^ ]+@sha256:[0-9a-f]{64}' .github/workflows/ci.yml)
//	docker run -d --rm --name kt-pg --memory=1g -p 127.0.0.1:55439:5432 \
//	  -e POSTGRES_PASSWORD=postgres -e POSTGRES_INITDB_ARGS=--auth-host=scram-sha-256 "$POSTGRES_IMAGE" \
//	  -c ssl=on -c ssl_cert_file=/etc/ssl/certs/ssl-cert-snakeoil.pem \
//	  -c ssl_key_file=/etc/ssl/private/ssl-cert-snakeoil.key \
//	  -c wal_level=logical -c track_functions=pl
//	KT_TEST_POSTGRES=127.0.0.1:55439 go test ./extras/cnpg/ -run Live
func TestLivePostgres(t *testing.T) {
	addr := os.Getenv("KT_TEST_POSTGRES")
	if addr == "" {
		t.Skip("KT_TEST_POSTGRES names no Postgres")
	}
	ctx := context.Background()
	cred := credential{user: "postgres", password: livePassword("postgres"), database: "postgres"}
	insecure := &tls.Config{InsecureSkipVerify: true} //nolint:gosec // a local test server's snakeoil certificate

	q, err := dialPostgres(ctx, addr, cred, insecure)
	if err != nil {
		t.Fatal(err)
	}
	defer q.close()
	// UTC, whatever the server's own time zone.
	zone := ""
	if err := q.query(ctx, "SELECT current_setting('TimeZone'), now()::text", nil, func(_ []column, row [][]byte) error {
		zone = string(row[0]) + " " + string(row[1])
		return nil
	}); err != nil || !strings.HasPrefix(zone, "UTC ") || !strings.HasSuffix(zone, "+00") {
		t.Errorf("the session's time zone: %q %v", zone, err)
	}
	// Read-only: a write in the door's transaction is refused by Postgres.
	err = q.query(ctx, "CREATE TABLE kt_should_not_exist (id int)", nil, func([]column, [][]byte) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("a write in the door: %v", err)
	}
}

// Every statement of the door parses and runs on a real Postgres.
func TestLiveStatementsRun(t *testing.T) {
	addr := os.Getenv("KT_TEST_POSTGRES")
	if addr == "" {
		t.Skip("KT_TEST_POSTGRES names no Postgres")
	}
	ctx := context.Background()
	cred := credential{user: "postgres", password: livePassword("postgres"), database: "postgres"}
	insecure := &tls.Config{InsecureSkipVerify: true} //nolint:gosec // a local test server's snakeoil certificate
	for _, statement := range []string{sqlVersion, sqlTotals, sqlDatabases, sqlReplicas, sqlSchemas, sqlTables} {
		q, err := dialPostgres(ctx, addr, cred, insecure)
		if err != nil {
			t.Fatal(err)
		}
		rows := 0
		err = q.query(ctx, statement, nil, func(_ []column, _ [][]byte) error { rows++; return nil })
		q.close()
		if err != nil {
			t.Errorf("%.60s…: %v", statement, err)
		}
	}
	q, err := dialPostgres(ctx, addr, cred, insecure)
	if err != nil {
		t.Fatal(err)
	}
	defer q.close()
	oid := ""
	if err := q.query(ctx, sqlTableOID, []string{"pg_catalog", "pg_class"}, func(_ []column, row [][]byte) error { oid = string(row[0]); return nil }); err != nil || oid == "" {
		t.Fatalf("pg_class's oid: %q %v", oid, err)
	}
	n := 0
	if err := q.query(ctx, sqlColumns, []string{oid}, func(_ []column, _ [][]byte) error { n++; return nil }); err != nil || n == 0 {
		t.Fatalf("pg_class's columns: %d %v", n, err)
	}
	cut := 0
	statement := sqlRowsPrefix + strings.Replace(sqlCellText, "%s", quoteIdent("relname"), 1) + ", " + strings.ReplaceAll(sqlCellBinary, "%s", "'\\x00ff'::bytea") + " FROM " + quoteIdent("pg_catalog") + "." + quoteIdent("pg_class") + sqlRowsSuffix
	if err := q.query(ctx, statement, nil, func(_ []column, row [][]byte) error {
		cut++
		if string(row[1]) != "2:00ff" {
			t.Errorf("bytea %q, want 2:00ff", row[1])
		}
		return nil
	}); err != nil || cut == 0 || cut > 101 {
		t.Fatalf("rows: %d %v", cut, err)
	}
}

// A page by primary key and by ctid, and the next one from its cursor, as
// Postgres runs them: pg_class has a primary key (oid) since Postgres 14.
func TestLivePagesFollow(t *testing.T) {
	addr := os.Getenv("KT_TEST_POSTGRES")
	if addr == "" {
		t.Skip("KT_TEST_POSTGRES names no Postgres")
	}
	ctx := context.Background()
	cred := credential{user: "postgres", password: livePassword("postgres"), database: "postgres"}
	insecure := &tls.Config{InsecureSkipVerify: true} //nolint:gosec // a local test server's snakeoil certificate
	q, err := dialPostgres(ctx, addr, cred, insecure)
	if err != nil {
		t.Fatal(err)
	}
	defer q.close()
	oid, relkind := "", ""
	if err := q.query(ctx, sqlTableOID, []string{"pg_catalog", "pg_class"}, func(_ []column, row [][]byte) error {
		oid, relkind = string(row[0]), string(row[1])
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var keys []keyColumn
	if err := q.query(ctx, sqlPrimaryKey, []string{oid}, func(_ []column, row [][]byte) error {
		keys = append(keys, keyColumn{name: string(row[0]), typ: string(row[1])})
		return nil
	}); err != nil || len(keys) != 1 || keys[0].name != "oid" || keys[0].typ != "oid" || relkind != "r" {
		t.Fatalf("pg_class's key: %+v %q %v", keys, relkind, err)
	}
	exprs := []string{strings.ReplaceAll(sqlCellText, "%s", quoteIdent("relname"))}
	from := quoteIdent("pg_catalog") + "." + quoteIdent("pg_class")
	for _, key := range []string{keyPrimary, keyCtid} {
		var lastValue string
		var read []string
		pages := map[string]bool{}
		for page := 0; page < 2; page++ {
			c := pageCursor{Key: key}
			if lastValue != "" {
				c.Values = []string{lastValue}
			}
			statement, args := pageStatement(exprs, from, key, keys, c)
			n := 0
			if err := q.query(ctx, statement, args, func(_ []column, row [][]byte) error {
				n++
				if pages[string(row[0])+string(row[1])] {
					t.Errorf("%s: %s read twice", key, row[0])
				}
				pages[string(row[0])+string(row[1])] = true
				lastValue = string(row[1])
				read = append(read, lastValue)
				return nil
			}); err != nil || n == 0 {
				t.Fatalf("%s page %d: %d rows, %v\n%s", key, page, n, err, statement)
			}
		}
		// The two pages are the first rows in the column's own order, not
		// in its text's.
		keyed := "ctid"
		if key == keyPrimary {
			keyed = quoteIdent(keys[0].name)
		}
		var want []string
		if err := q.query(ctx, "SELECT "+keyed+"::text FROM "+from+" ORDER BY "+from+"."+keyed+" LIMIT "+strconv.Itoa(len(read)), nil, func(_ []column, row [][]byte) error {
			want = append(want, string(row[0]))
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if strings.Join(read, " ") != strings.Join(want, " ") {
			t.Errorf("%s: read\n%v\nwant\n%v", key, read, want)
		}
	}
}

// The rows route's own statements, against Postgres: the owner check, what
// another role holds, and a narrowed read.
func TestLiveTheRowsStatementsRun(t *testing.T) {
	addr := os.Getenv("KT_TEST_POSTGRES")
	if addr == "" {
		t.Skip("KT_TEST_POSTGRES names no Postgres")
	}
	ctx := context.Background()
	cred := credential{user: "postgres", password: livePassword("postgres"), database: "postgres"}
	insecure := &tls.Config{InsecureSkipVerify: true} //nolint:gosec // a local test server's snakeoil certificate
	q, err := dialPostgres(ctx, addr, cred, insecure)
	if err != nil {
		t.Fatal(err)
	}
	defer q.close()
	for _, statement := range []string{sqlTrust, sqlForeign, sqlUnreadable} {
		if err := q.query(ctx, statement, nil, func([]column, [][]byte) error { return nil }); err != nil {
			t.Errorf("%s: %v", statement, err)
		}
	}
	// Every read of the request in one snapshot, read-only, names resolved
	// in pg_catalog.
	var settings []string
	if err := q.query(ctx, `SELECT pg_catalog.current_setting('transaction_isolation'), pg_catalog.current_setting('transaction_read_only'), pg_catalog.current_setting('search_path')`, nil,
		func(_ []column, row [][]byte) error {
			for _, v := range row {
				settings = append(settings, string(v))
			}
			return nil
		}); err != nil || strings.Join(settings, "|") != "repeatable read|on|pg_catalog, pg_temp" {
		t.Errorf("the transaction: %q, %v", settings, err)
	}
	from := quoteIdent("pg_catalog") + "." + quoteIdent("pg_class")
	n, err := narrowing(from, map[string]string{"relname": "name", "relpages": "integer"},
		[]filterAsk{{Column: "relname", Op: "starts", Value: "pg_"}, {Column: "relpages", Op: "ge", Value: "0"}}, sortAsk{Column: "relname", Desc: true}, nil, "r")
	if err != nil {
		t.Fatal(err)
	}
	statement, args := narrowedStatement([]string{`left(("relname")::text, 513)`}, from, n, pageCursor{Start: 5})
	got := 0
	if err := q.query(ctx, statement, args, func(_ []column, row [][]byte) error { got++; return nil }); err != nil || got == 0 {
		t.Errorf("a narrowed read: %d rows, %v\n%s %v", got, err, statement, args)
	}
}
