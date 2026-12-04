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

// A filter's value is cast to the column's type without its modifier, so
// `abcdef` is not cut to `abc` before it is compared with a varchar(3).
func TestAFilterIsCastToTheTypeWithoutItsModifier(t *testing.T) {
	db := ordersDB()
	db.answers[sqlColumns] = rowsOf([]string{"id", "bigint", "false", "bigint"}, []string{"code", "character varying(3)", "false", "character varying"},
		[]string{"price", "numeric(5,2)", "false", "numeric"})
	for column, cast := range map[string]string{"code": "$1::character varying", "price": "$1::numeric"} {
		_, code, body := narrow(t, db, `{"filters":[{"column":"`+column+`","op":"eq","value":"abcdef"}]}`)
		if code != http.StatusOK {
			t.Fatalf("answered %d %s", code, body)
		}
		if got := lastAsked(db); !strings.Contains(got, `"public"."orders"."`+column+`" = `+cast+" ") {
			t.Errorf("%s: statement %q, want a cast to %s", column, got, cast)
		}
	}
	// The column still reads with its modifier.
	if _, _, body := narrow(t, db, `{}`); !strings.Contains(body, `"type":"character varying(3)"`) {
		t.Errorf("answer %s", body)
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
		"(select 1)", "TABLE orders", "VALUES (1)", "select 'pg_' || 'x'", "select count(*), lower(title) from orders;",
		"select x::numeric(5,2), y::character varying(3), z::timestamp(3) with time zone from t",
		"select extract(year from at), substring(title from 2 for 3), trim(both 'x' from title) from orders",
		"select row_number() over (partition by a order by b), sum(c) filter (where d) from t group by a, b, c, d",
		"select * from generate_series(1, 3) as g(n) where n in (select 1) and exists (select 1)",
		"with recursive r(n) as (values (1) union all select n + 1 from r where n < 3) select * from r",
		"select 'pg_terminate_backend(1)', $$query_to_xml($q$)$$, e'\\'' || 'x', /* dblink( */ 1 -- set_config(",
		"select cast(a as varchar(3)), pg_catalog.lower('A'), \"t\".\"x\" from t",
		"select g from generate_series(1, 3) a(g)", "select * from t tablesample system (10) repeatable (1)",
		"select * from t tablesample bernoulli (5)",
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
		"EXPLAIN select 1", "show server_version", "explain analyze delete from t",
		// Each way past a denylist the review reproduced: a name built at
		// run time inside a query that runs a string, and functions that act
		// outside the read-only transaction.
		"select query_to_xml('select pg_' || 'terminate_backend(pid) from pg_stat_activity', true, true, '')",
		"select query_to_xml_and_xmlschema('select 1', true, true, '')", "select cursor_to_xml('c', 1, true, true, '')",
		"select * from ts_stat('select to_tsvector(''x'')')", "select table_to_xml('t', true, true, '')",
		"select pg_advisory_lock(1)", "select pg_try_advisory_xact_lock(1)", "select set_config('statement_timeout', '0', true)",
		"select pg_switch_wal()", "select pg_create_restore_point('x')", "select pg_read_file('postgresql.conf')",
		"select brin_summarize_new_values('t_brin')", "select gin_clean_pending_list('t_gin')", "select pg_stat_reset()",
		"select pg_copy_logical_replication_slot('a', 'b')", "select pg_replication_slot_advance('a', '0/0')",
		"select * from pg_logical_slot_get_changes('a', null, null)", "select lo_from_bytea(0, 'x')", "select pg_notify('c', 'x')",
		"select current_setting('x')", "select xmlelement(name a)", "select public.lower('A')", "select myfunc()",
		"select pg_catalog.pg_sleep(1)", "select subconninfo from pg_subscription", "select * from t tablesample kt_method (5)",
		"select * from t a(x)", `select pg_catalog."pg_sleep"(1)`, "select * from pg_catalog.pg_authid", `select * from "pg_shadow"`,
		"select 1 OPERATOR(pg_catalog.+) 1", "select (t).x from t", "select 1) as a, (select 2",
		"select 1 ) union (select 2", "select \u212aelvin_unknown(1)", "select \u212a_lock() from t",
		"select pg_advisory_loc\u212a(1)", "\u212aELECT 1", "select 'x", "select 1 /* not closed", "select $tag$ not closed",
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
			sqlReach:     rowsOf([]string{"v", "180001"}),
			sqlExplain:   rowsOf([]string{`[{"Plan": {"Node Type": "Seq Scan", "Relation Name": "orders", "Schema": "public", "Alias": "orders", "Output": ["orders.id", "orders.title"]}}]`}),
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
		got.Columns[1].Type != "text" || got.Role != "app" || got.Database != "notes" {
		t.Fatalf("result %+v", got)
	}
	order := []string{sqlSuperuser, sqlSnapshot, sqlReach, sqlExplain + wrapped("select id, title from orders"),
		"RUN " + wrapped("select id, title from orders"), sqlReadOnly, sqlTypeName}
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
	db.result = &fakeResult{err: &pgconn.PgError{Code: "25006", Message: "cannot execute INSERT in a read-only transaction", Position: int32(wrapOffset) + 3}}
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

// A superuser's credential reads no database content: tables, rows or a
// statement. Refused before any of it is asked.
func TestASuperusersCredentialReadsNoContent(t *testing.T) {
	for _, c := range []struct{ path, body string }{
		{"/x/kind/cnpg/clusters/db/pg/tables", ""},
		{"/x/kind/cnpg/clusters/db/pg/tables/public/orders", `{}`},
		{"/x/kind/cnpg/clusters/db/pg/sql", `{"database":"notes","sql":"select 1"}`},
	} {
		db := statementDB()
		for k, v := range ordersDB().answers {
			db.answers[k] = v
		}
		db.answers[sqlSuperuser] = rowsOf([]string{"true"})
		var rec *httptest.ResponseRecorder
		if c.body == "" {
			rec = serveWith(t, withDB(db, nil), sqlHost(), c.path)
		} else {
			rec = servePage(t, withDB(db, nil), sqlHost(), c.path, c.body)
		}
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), CodeSuperuser) {
			t.Errorf("%s: answered %d %s", c.path, rec.Code, rec.Body.String())
		}
		if len(db.asked) != 1 || !strings.HasPrefix(db.asked[0], sqlSuperuser) || !db.closed {
			t.Errorf("%s: asked %q, closed %v", c.path, db.asked, db.closed)
		}
	}
}

// What the database adds is read once its door is open: a function, an
// operator or a relation of its own, a hidden cast, an older server.
func TestTheDatabasesOwnReachIsRefused(t *testing.T) {
	for _, c := range []struct {
		reach     [][]string
		statement string
		code      int
		problem   string
	}{
		{[][]string{{"f", "lower"}}, "select lower(title) from orders", http.StatusBadRequest, CodeNotARead},
		{[][]string{{"f", "sum"}}, "select sum(title) from orders", http.StatusBadRequest, CodeNotARead},
		{[][]string{{"f", "total"}}, "select o.total from orders o", http.StatusBadRequest, CodeNotARead},
		{[][]string{{"r", "evil_view"}}, "select * from evil_view", http.StatusBadRequest, CodeNotARead},
		{[][]string{{"r", "Evil"}}, `select * from public."Evil"`, http.StatusBadRequest, CodeNotARead},
		{[][]string{{"o", "1"}}, "select 1", http.StatusConflict, CodeSQLUnavailable},
		{[][]string{{"c", "1"}}, "select 1", http.StatusConflict, CodeSQLUnavailable},
		{[][]string{{"d", "2"}}, "select 1", http.StatusConflict, CodeSQLUnavailable},
		{[][]string{{"v", "150008"}}, "select 1", http.StatusConflict, CodeSQLUnavailable},
	} {
		db := statementDB()
		if c.reach[0][0] != "v" {
			c.reach = append(c.reach, []string{"v", "160004"})
		}
		db.answers[sqlReach] = rowsOf(c.reach...)
		code, body := runSQL(t, sqlHost(), db, c.statement)
		if code != c.code || !strings.Contains(body, c.problem) {
			t.Errorf("%v %q: answered %d %s", c.reach, c.statement, code, body)
		}
		for _, q := range db.asked {
			if strings.HasPrefix(q, sqlExplain) || strings.HasPrefix(q, "RUN") {
				t.Errorf("%v %q: %q was sent", c.reach, c.statement, q)
			}
		}
	}
}

// Postgres' plan shows what the statement's text does not: a view's calls,
// a foreign scan, a view on the roles' passwords.
func TestThePlanIsHeldToTheAllowList(t *testing.T) {
	for _, c := range []struct {
		plan string
		ok   bool
	}{
		{`[{"Plan": {"Node Type": "Result", "Output": ["count(*)", "lower((t.title)::text)", "(InitPlan 1).col1", "$0", "'pg_terminate_backend(1)'::text"]}}]`, true},
		{`[{"Plan": {"Node Type": "Seq Scan", "Relation Name": "v", "Alias": "pg_sleep(", "Output": ["pg_terminate_backend(a.pid)"]}}]`, false},
		{`[{"Plan": {"Node Type": "Seq Scan", "Filter": "(public.f(t.a) > 0)"}}]`, false},
		{`[{"Plan": {"Node Type": "Function Scan", "Function Name": "evil", "Schema": "public", "Function Call": "x"}}]`, false},
		{`[{"Plan": {"Node Type": "Function Scan", "Function Name": "generate_series", "Schema": "pg_catalog", "Function Call": "generate_series(1, 3)"}}]`, true},
		{`[{"Plan": {"Node Type": "Foreign Scan", "Relation Name": "remote"}}]`, false},
		{`[{"Plan": {"Node Type": "Seq Scan", "Relation Name": "pg_authid"}}]`, false},
		{`[{"Plan": {"Node Type": "Limit", "Plans": [{"Node Type": "Seq Scan", "Output": ["dblink('x'::text, 'y'::text)"]}]}}]`, false},
		{`not json`, false},
	} {
		if got := guardPlan([]byte(c.plan), reach{}) == ""; got != c.ok {
			t.Errorf("%s: passed %v, want %v", c.plan, got, c.ok)
		}
	}
}

// The statement runs wrapped at its ceiling, and an error's position is the
// person's own.
func TestAStatementRunsWrappedAtItsCeiling(t *testing.T) {
	if got := wrapped("select 1 -- a note;\n;"); got != "SELECT * FROM (\nselect 1 -- a note\n) AS kubetower_statement LIMIT 1001" {
		t.Errorf("wrapped as %q", got)
	}
	e := &pgconn.PgError{Position: int32(wrapOffset) + 8}
	if got := positionOf(e, "select 1 from", wrapOffset); got != " (at character 8)" {
		t.Errorf("position %q", got)
	}
	if got := positionOf(&pgconn.PgError{Position: 2}, "select 1", wrapOffset); got != "" {
		t.Errorf("a position in the wrapper: %q", got)
	}
}

// A row past the protocol's ceiling is named, not read.
func TestARowTooLargeIsNamed(t *testing.T) {
	db := statementDB()
	db.result = &fakeResult{err: fmt.Errorf("read: %w", errRowTooLarge)}
	code, body := runSQL(t, sqlHost(), db, "select lpad('x', 200000000)")
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, "larger than 4 MiB") {
		t.Fatalf("answered %d %s", code, body)
	}
}

// A call the text does not show - a view's - is refused from the plan, and
// the statement never runs.
func TestACallOnlyThePlanShowsIsRefusedBeforeItRuns(t *testing.T) {
	db := statementDB()
	db.answers[sqlExplain] = rowsOf([]string{`[{"Plan": {"Node Type": "Subquery Scan", "Output": ["pg_terminate_backend(a.pid)"]}}]`})
	code, body := runSQL(t, sqlHost(), db, "select * from harmless_looking_view")
	if code != http.StatusBadRequest || !strings.Contains(body, "pg_terminate_backend") {
		t.Fatalf("answered %d %s", code, body)
	}
	for _, q := range db.asked {
		if strings.HasPrefix(q, "RUN") {
			t.Fatalf("the statement ran: %q", db.asked)
		}
	}
}

// An unquoted name folds as Postgres folds it: A to Z only, so a Kelvin sign
// stays itself and is not an allowed name.
func TestANameFoldsAsPostgresFoldsIt(t *testing.T) {
	if got := foldIdent("LoWeR\u212a"); got != "lower\u212a" {
		t.Errorf("folded as %q", got)
	}
	// The database may own a function so named, and Postgres calls it.
	for _, statement := range []string{"select ran\u212a() over ()", "select ma\u212ae_date(2026, 1, 1)"} {
		if msg := checkStatement(statement); msg == "" {
			t.Errorf("%q passed as an allowed name", statement)
		}
	}
}

// What the database adds is read again once the plan has locked the
// statement's relations, and again after the statement: a function, cast or
// index made meanwhile refuses the statement, or its result.
func TestAChangeDuringTheReadIsRefused(t *testing.T) {
	for _, changedAt := range []int{2, 3} {
		db := statementDB()
		reads := 0
		db.answers[sqlReach] = func(args []string, each func([]column, [][]byte) error) error {
			reads++
			rows := [][]string{{"v", "180001"}}
			if reads >= changedAt {
				rows = append(rows, []string{"f", "lower"})
			}
			return rowsOf(rows...)(args, each)
		}
		code, body := runSQL(t, sqlHost(), db, "select 1")
		if code != http.StatusConflict || !strings.Contains(body, "changed during the read") || strings.Contains(body, `"rows"`) {
			t.Errorf("changed at read %d: answered %d %s", changedAt, code, body)
		}
		ran := false
		for _, q := range db.asked {
			ran = ran || strings.HasPrefix(q, "RUN")
		}
		if ran != (changedAt == 3) {
			t.Errorf("changed at read %d: ran %v (%q)", changedAt, ran, db.asked)
		}
	}
}
