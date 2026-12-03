package cnpg

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/thonicdev/kubetower/extension"
)

// The table window's reads: filters and a sort on a table's rows, and one
// read-only statement the person writes.

func ordersDB() *fakeDB {
	return &fakeDB{answers: map[string]func([]string, func([]column, [][]byte) error) error{
		sqlSuperuser:  rowsOf([]string{"false"}),
		sqlTableOID:   rowsOf([]string{"16384", "r"}),
		sqlPrimaryKey: rowsOf([]string{"id", "bigint"}),
		sqlColumns:    rowsOf([]string{"id", "bigint", "false"}, []string{"title", "text", "false"}, []string{"at", "timestamp with time zone", "false"}),
		sqlRowsPrefix: rowsOf([]string{"1", "a", "2026-01-01"}),
	}}
}

func narrow(t *testing.T, db *fakeDB, body string) (*fakeDB, int, string) {
	t.Helper()
	rec := servePage(t, withDB(db, nil), sqlHost(), "/x/kind/cnpg/clusters/db/pg/tables/public/orders", body)
	return db, rec.Code, rec.Body.String()
}

func TestEachFilterIsABoundParameterOnACatalogColumn(t *testing.T) {
	for _, c := range []struct {
		op, value, where, args string
	}{
		{"eq", "7", `WHERE "public"."orders"."id" = $1::bigint`, "7"},
		{"ne", "7", `WHERE "public"."orders"."id" <> $1::bigint`, "7"},
		{"lt", "7", `WHERE "public"."orders"."id" < $1::bigint`, "7"},
		{"gt", "7", `WHERE "public"."orders"."id" > $1::bigint`, "7"},
		{"le", "7", `WHERE "public"."orders"."id" <= $1::bigint`, "7"},
		{"ge", "7", `WHERE "public"."orders"."id" >= $1::bigint`, "7"},
		{"contains", `5%_\`, `WHERE ("public"."orders"."id")::text ILIKE $1`, `%5\%\_\\%`},
		{"starts", "5", `WHERE ("public"."orders"."id")::text ILIKE $1`, `5%`},
		{"null", "", `WHERE "public"."orders"."id" IS NULL ORDER`, ""},
		{"notnull", "", `WHERE "public"."orders"."id" IS NOT NULL ORDER`, ""},
	} {
		t.Run(c.op, func(t *testing.T) {
			v, _ := json.Marshal(c.value)
			db, code, body := narrow(t, ordersDB(), `{"filters":[{"column":"id","op":"`+c.op+`","value":`+string(v)+`}]}`)
			if code != http.StatusOK {
				t.Fatalf("answered %d %s", code, body)
			}
			got := lastAsked(db)
			if !strings.Contains(got, c.where) || !strings.HasSuffix(got, " "+c.args) {
				t.Errorf("statement %q, want %q with %q", got, c.where, c.args)
			}
			if !strings.Contains(body, `"key":"offset"`) || !strings.Contains(body, `"filtered":true`) {
				t.Errorf("answer %s", body)
			}
		})
	}
}

func TestFiltersAndSortCombineAndPageByOffset(t *testing.T) {
	db := ordersDB()
	rows := make([][]string, MaxRows+1)
	for i := range rows {
		rows[i] = []string{"1", "a", "b"}
	}
	db.answers[sqlRowsPrefix] = rowsOf(rows...)
	_, code, body := narrow(t, db, `{"filters":[{"column":"title","op":"contains","value":"x"},{"column":"at","op":"notnull"}],"sort":{"column":"at","desc":true}}`)
	if code != http.StatusOK {
		t.Fatalf("answered %d %s", code, body)
	}
	got := lastAsked(db)
	want := `FROM "public"."orders" WHERE ("public"."orders"."title")::text ILIKE $1 AND "public"."orders"."at" IS NOT NULL ORDER BY "public"."orders"."at" DESC NULLS LAST, "public"."orders"."id" LIMIT 101 %x%`
	if !strings.HasSuffix(got, want) {
		t.Fatalf("statement\n%s\nwant suffix\n%s", got, want)
	}
	page := decode[Rows](t, servePageRec(t, db, `{"filters":[{"column":"title","op":"contains","value":"x"}]}`))
	if !page.More || page.Next == "" {
		t.Fatalf("no next page: %+v", page.Next)
	}
	_, code, body = narrow(t, db, `{"filters":[{"column":"title","op":"contains","value":"x"}],"cursor":"`+page.Next+`"}`)
	if code != http.StatusOK || !strings.Contains(lastAsked(db), "LIMIT 101 OFFSET 100") {
		t.Fatalf("second page: %d %s, statement %s", code, body, lastAsked(db))
	}
}

func servePageRec(t *testing.T, db *fakeDB, body string) *httptest.ResponseRecorder {
	t.Helper()
	return servePage(t, withDB(db, nil), sqlHost(), "/x/kind/cnpg/clusters/db/pg/tables/public/orders", body)
}

func TestASortAloneOrdersOnTheKeyAfterIt(t *testing.T) {
	db, code, body := narrow(t, ordersDB(), `{"sort":{"column":"title"}}`)
	if code != http.StatusOK || !strings.Contains(lastAsked(db), `ORDER BY "public"."orders"."title" ASC NULLS LAST, "public"."orders"."id" LIMIT 101`) {
		t.Fatalf("answered %d %s, statement %s", code, body, lastAsked(db))
	}
}

func TestANarrowingIsRefusedWhenItNamesNoColumnOrNoOperator(t *testing.T) {
	many := strings.Repeat(`{"column":"id","op":"null"},`, maxFilters+1)
	for _, c := range []struct {
		name, body, code string
	}{
		{"unknown column", `{"filters":[{"column":"nope","op":"eq","value":"1"}]}`, CodeBadFilter},
		{"unknown sort column", `{"sort":{"column":"nope"}}`, CodeBadFilter},
		{"unknown operator", `{"filters":[{"column":"id","op":"; drop","value":"1"}]}`, CodeBadRequest},
		{"a value on a null filter", `{"filters":[{"column":"id","op":"null","value":"1"}]}`, CodeBadRequest},
		{"too many", `{"filters":[` + strings.TrimSuffix(many, ",") + `]}`, CodeBadRequest},
		{"a long value", `{"filters":[{"column":"id","op":"eq","value":"` + strings.Repeat("9", maxFilterValue+1) + `"}]}`, CodeBadRequest},
	} {
		t.Run(c.name, func(t *testing.T) {
			db := ordersDB()
			_, code, body := narrow(t, db, c.body)
			if code != http.StatusBadRequest || !strings.Contains(body, `"code":"`+c.code+`"`) {
				t.Fatalf("answered %d %s", code, body)
			}
			for _, q := range db.asked {
				if strings.HasPrefix(q, sqlRowsPrefix+"left") {
					t.Fatalf("rows were read: %s", q)
				}
			}
		})
	}
}

func TestAValueThatIsNotTheColumnsTypeIsABadFilter(t *testing.T) {
	db := ordersDB()
	db.answers[sqlRowsPrefix] = func([]string, func([]column, [][]byte) error) error {
		return &pgconn.PgError{Code: "22P02", Message: `invalid input syntax for type bigint: "x"`}
	}
	_, code, body := narrow(t, db, `{"filters":[{"column":"id","op":"eq","value":"x"}]}`)
	if code != http.StatusBadRequest || !strings.Contains(body, CodeBadFilter) || !strings.Contains(body, "bigint") {
		t.Fatalf("answered %d %s", code, body)
	}
}

// The statement route.

func TestOnlyAReadIsRun(t *testing.T) {
	for _, ok := range []string{
		"select 1", " -- a note\n SELECT 1", "-- a note\rSELECT 1", "/* a /* nested */ note */ with x as (select 1) select * from x",
		"(select 1)", "EXPLAIN select 1", "show server_version", "TABLE orders", "VALUES (1)", "select 'pg_' || 'x'",
	} {
		if msg := checkStatement(ok); msg != "" {
			t.Errorf("%q refused: %s", ok, msg)
		}
	}
	for _, refused := range []string{
		"", "-- only a note", "insert into t values (1)", "update t set a = 1", "delete from t", "commit", "rollback",
		"begin", "set transaction read write", "set default_transaction_read_only = off", "do $$ begin end $$",
		"copy t to stdout", "call p()", "vacuum t", "lock t", "listen x", "notify x", "prepare p as select 1",
		"select pg_terminate_backend(1)", "SELECT PG_CANCEL_BACKEND(1)", "select * from pg_authid", "select * from pg_shadow",
		`select "pg_sleep"(10)`, "select dblink('host=x', 'select 1')", "select pg_read_file('/etc/passwd')",
		"select set_config('default_transaction_read_only', 'off', true)", "select pg_advisory_lock(1)",
		"select nextval('s')", `select U&"\0070g_sleep"(1)`, "select * from pg_ls_dir('.')", "select lo_import('/x')",
		"select 1 /* pg_terminate_backend */",
	} {
		if checkStatement(refused) == "" {
			t.Errorf("%q was not refused", refused)
		}
	}
}

func statementDB() *fakeDB {
	return &fakeDB{
		answers: map[string]func([]string, func([]column, [][]byte) error) error{
			sqlSuperuser: rowsOf([]string{"false"}),
			sqlReadOnly:  rowsOf([]string{"on"}),
			sqlTypeName:  rowsOf([]string{"20", "bigint"}, []string{"25", "text"}),
		},
		result: &fakeResult{cols: []column{{"id", 20}, {"title", 25}}, rows: [][]string{{"1", "a"}, {"2", "\x00null"}}, tag: "SELECT 2"},
	}
}

func runSQL(t *testing.T, h *fakeHost, db *fakeDB, statement string) (int, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"database": "notes", "sql": statement})
	rec := servePage(t, withDB(db, nil), h, "/x/kind/cnpg/clusters/db/pg/sql", string(body))
	return rec.Code, rec.Body.String()
}

func TestAStatementRunsAfterASnapshotAndIsCheckedReadOnly(t *testing.T) {
	db := statementDB()
	code, body := runSQL(t, sqlHost(), db, "select id, title from orders")
	if code != http.StatusOK {
		t.Fatalf("answered %d %s", code, body)
	}
	var got Result
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if got.Command != "SELECT 2" || len(got.Rows) != 2 || !got.Rows[1][1].Null || got.Columns[0] != (Column{Name: "id", Type: "bigint"}) ||
		got.Columns[1].Type != "text" || got.Role != "app" || got.Database != "notes" || got.Superuser {
		t.Fatalf("result %+v", got)
	}
	order := []string{sqlSuperuser, sqlSnapshot, "RUN select id, title from orders", sqlReadOnly, sqlTypeName}
	at := 0
	for _, q := range db.asked {
		if at < len(order) && strings.HasPrefix(q, order[at]) {
			at++
		}
	}
	if at != len(order) {
		t.Fatalf("asked %q, want in order %q", db.asked, order)
	}
	if !db.closed {
		t.Error("the connection was left open")
	}
}

func TestAStatementThatLeftItsTransactionWritableIsNotShown(t *testing.T) {
	db := statementDB()
	db.answers[sqlReadOnly] = rowsOf([]string{"off"})
	code, body := runSQL(t, sqlHost(), db, "select 1")
	if code != http.StatusConflict || !strings.Contains(body, CodeNotARead) || strings.Contains(body, `"rows"`) {
		t.Fatalf("answered %d %s", code, body)
	}
}

func TestPostgresRefusalIsItsOwnWord(t *testing.T) {
	db := statementDB()
	db.result = &fakeResult{err: &pgconn.PgError{Code: "25006", Message: "cannot execute INSERT in a read-only transaction", Position: 3}}
	code, body := runSQL(t, sqlHost(), db, "with x as (insert into t values (1) returning 1) select * from x")
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, CodeStatementFailed) || !strings.Contains(body, "read-only transaction (at character 3)") {
		t.Fatalf("answered %d %s", code, body)
	}
}

func TestAResultIsCappedAtItsRows(t *testing.T) {
	db := statementDB()
	rows := make([][]string, MaxResultRows+5)
	for i := range rows {
		rows[i] = []string{fmt.Sprint(i), "x"}
	}
	db.result.rows = rows
	code, body := runSQL(t, sqlHost(), db, "select * from big")
	var got Result
	_ = json.Unmarshal([]byte(body), &got)
	if code != http.StatusOK || len(got.Rows) != MaxResultRows || !got.More {
		t.Fatalf("answered %d, %d rows, more %v", code, len(got.Rows), got.More)
	}
}

func TestARefusedStatementOpensNothing(t *testing.T) {
	h := sqlHost()
	code, body := runSQL(t, h, statementDB(), "select pg_terminate_backend(42)")
	if code != http.StatusBadRequest || !strings.Contains(body, CodeNotARead) || len(h.forwarded) != 0 || len(h.revealed) != 0 {
		t.Fatalf("answered %d %s, forwarded %v, revealed %v", code, body, h.forwarded, h.revealed)
	}
}

func TestAReadOnlyClusterRefusesBeforeAnySecret(t *testing.T) {
	h := sqlHost()
	h.forwardErr = fmt.Errorf("%w: prod is marked read-only", extension.ErrReadOnly)
	db := statementDB()
	code, body := runSQL(t, h, db, "select 1")
	if code != http.StatusForbidden || !strings.Contains(body, CodeReadOnly) || len(h.revealed) != 0 || len(db.asked) != 0 {
		t.Fatalf("answered %d %s, revealed %v, asked %v", code, body, h.revealed, db.asked)
	}
}

func TestARowsAnswerSaysWhenItsRoleIsASuperuser(t *testing.T) {
	db := ordersDB()
	db.answers[sqlSuperuser] = rowsOf([]string{"true"})
	_, code, body := narrow(t, db, `{}`)
	if code != http.StatusOK || !strings.Contains(body, `"superuser":true`) {
		t.Fatalf("answered %d %s", code, body)
	}
}
