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

// One read-only statement the person writes, held to the guard (guard.go).

func TestOnlyAReadIsRun(t *testing.T) {
	for _, ok := range []string{
		"select 1", " -- a note\n SELECT 1", "-- a note\rSELECT 1", "/* a /* nested */ note */ select x from orders",
		"(select 1)", "TABLE orders", "VALUES (1)", "select 'pg_' || 'x'", "select count(*), lower(title) from orders;",
		"select x::numeric(5,2), y::character varying(3), z::timestamp(3) with time zone from t",
		"select extract(year from at), substring(title from 2 for 3), trim(both 'x' from title) from orders",
		"select row_number() over (partition by a order by b), sum(c) filter (where d) from t group by a, b, c, d",
		"select * from unnest(array[1, 2, 3]) as g(n) where n in (select 1) and exists (select 1)",
		"select * from orders where id in (select 1) union all select * from orders where exists (select 1)",
		"select 'pg_terminate_backend(1)', $$query_to_xml($q$)$$, e'\\'' || 'x', /* dblink( */ 1 -- set_config(",
		"select cast(a as varchar(3)), pg_catalog.lower('A'), \"t\".\"x\" from t",
		"select g from unnest(array[1, 2, 3]) a(g)", "select * from t tablesample system (10) repeatable (1)",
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
			sqlReadOnly: rowsOf([]string{"on"}),
			sqlReach:    rowsOf([]string{"v", "180001"}),
			sqlExplain:  rowsOf([]string{`[{"Plan": {"Node Type": "Seq Scan", "Relation Name": "orders", "Schema": "public", "Alias": "orders", "Output": ["orders.id", "orders.title"]}}]`}),
			sqlTypeName: rowsOf([]string{"20", "bigint"}, []string{"25", "text"}),
		},
		result: &fakeResult{cols: []column{{"id", 20}, {"title", 25}}, rows: [][]string{{"1", "a"}, {"2", "\x00null"}}, tag: "SELECT 2"},
	}
}

func runSQL(t *testing.T, h *fakeHost, db *fakeDB, statement string) (int, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"database": "notes", "statement": statement})
	rec := servePage(t, withDB(db, nil), h, "/x/kind/cnpg/clusters/db/pg/statement", string(body))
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
	order := []string{sqlTrust, sqlForeign, sqlSnapshot, sqlReach, sqlViews, sqlExplain + wrapped("select id, title from orders"),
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
	code, body := runSQL(t, sqlHost(), db, "select title from orders where id = 1")
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, CodeStatementFailed) || !strings.Contains(body, `"message":"cannot execute INSERT in a read-only transaction"`) ||
		!strings.Contains(body, `"position":3`) || !strings.Contains(body, `"detail":"SQLSTATE 25006"`) {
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
		{"/x/kind/cnpg/clusters/db/pg/statement", `{"database":"notes","statement":"select 1"}`},
		{"/x/kind/cnpg/clusters/db/pg/statement?db=notes", ""},
	} {
		db := statementDB()
		for k, v := range ordersDB().answers {
			db.answers[k] = v
		}
		db.answers[sqlTrust] = rowsOf([]string{"true", "app", "true"})
		var rec *httptest.ResponseRecorder
		if c.body == "" {
			rec = serveWith(t, withDB(db, nil), sqlHost(), c.path)
		} else {
			rec = servePage(t, withDB(db, nil), sqlHost(), c.path, c.body)
		}
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), CodeSuperuser) {
			t.Errorf("%s: answered %d %s", c.path, rec.Code, rec.Body.String())
		}
		if len(db.asked) != 1 || !strings.HasPrefix(db.asked[0], sqlTrust) || !db.closed {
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
		{`[{"Plan": {"Node Type": "Function Scan", "Function Name": "unnest", "Schema": "pg_catalog", "Function Call": "unnest('{1,2,3}'::integer[])"}}]`, true},
		{`[{"Plan": {"Node Type": "Function Scan", "Function Name": "generate_series", "Schema": "pg_catalog", "Function Call": "generate_series(1, 3)"}}]`, false},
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
	if got := positionOf(e, "select 1 from", wrapOffset); got != 8 {
		t.Errorf("position %d", got)
	}
	if got := positionOf(&pgconn.PgError{Position: 2}, "select 1", wrapOffset); got != 0 {
		t.Errorf("a position in the wrapper: %d", got)
	}
}

// A row past the protocol's ceiling is named, not read.
func TestARowTooLargeIsNamed(t *testing.T) {
	db := statementDB()
	db.result = &fakeResult{err: fmt.Errorf("read: %w", errRowTooLarge)}
	code, body := runSQL(t, sqlHost(), db, "select body from documents")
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

// Another role's object, or another role able to create one, refuses the
// statement and the check before anything of the database is read
// (owner.go): read as the owner, its code would run with the owner's rights.
func TestAnotherRolesObjectRefusesTheStatementAndTheCheck(t *testing.T) {
	for _, c := range []struct{ path, body string }{
		{"/x/kind/cnpg/clusters/db/pg/statement", `{"database":"notes","statement":"select 1"}`},
		{"/x/kind/cnpg/clusters/db/pg/statement?db=notes", ""},
	} {
		db := statementDB()
		db.answers[sqlForeign] = rowsOf([]string{"1"})
		var rec *httptest.ResponseRecorder
		if c.body == "" {
			rec = serveWith(t, withDB(db, nil), sqlHost(), c.path)
		} else {
			rec = servePage(t, withDB(db, nil), sqlHost(), c.path, c.body)
		}
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), CodeForeign) {
			t.Errorf("%s: answered %d %s", c.path, rec.Code, rec.Body.String())
		}
		for _, q := range db.asked {
			if strings.HasPrefix(q, sqlReach) || strings.HasPrefix(q, sqlViews) || strings.HasPrefix(q, sqlSnapshot) || strings.HasPrefix(q, "RUN ") {
				t.Errorf("%s: asked %q after the refusal", c.path, q)
			}
		}
	}
}

// The check answers available, or the refusal a statement would get: an
// older server, a database with casts, domains or operators of its own.
func TestTheCheckAnswersAvailableOrTheStatementsRefusal(t *testing.T) {
	for _, c := range []struct {
		reach [][]string
		code  int
		want  string
	}{
		{[][]string{{"v", "180001"}}, http.StatusOK, `{"available":true}`},
		{[][]string{{"v", "160000"}}, http.StatusOK, `{"available":true}`},
		{[][]string{{"v", "150008"}}, http.StatusConflict, CodeSQLUnavailable},
		{[][]string{{"v", "170000"}, {"d", "1"}}, http.StatusConflict, CodeSQLUnavailable},
		{[][]string{{"v", "170000"}, {"c", "2"}}, http.StatusConflict, CodeSQLUnavailable},
		{[][]string{{"v", "170000"}, {"o", "1"}}, http.StatusConflict, CodeSQLUnavailable},
	} {
		db := statementDB()
		db.answers[sqlReach] = rowsOf(c.reach...)
		rec := serveWith(t, withDB(db, nil), sqlHost(), "/x/kind/cnpg/clusters/db/pg/statement?db=notes")
		if rec.Code != c.code || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%v: answered %d %s", c.reach, rec.Code, rec.Body.String())
		}
		if !db.closed {
			t.Errorf("%v: the connection was left open", c.reach)
		}
	}
}

// lpad, rpad, repeat and string_agg each build a value of up to about 1 GB
// from a short statement: none is on the list, in the statement or its plan.
func TestAFunctionThatBuildsAHugeValueIsRefused(t *testing.T) {
	for _, f := range []string{"lpad", "rpad", "repeat", "string_agg"} {
		if allowedFunctions[f] {
			t.Errorf("%s is on the allow-list", f)
		}
		if msg := checkStatement("select " + f + "('x', 1000000000)"); !strings.Contains(msg, f) {
			t.Errorf("%s: refused as %q", f, msg)
		}
		plan := `[{"Plan": {"Node Type": "Result", "Output": ["pg_catalog.` + f + `('x'::text, 1000000000)"]}}]`
		if msg := guardPlan([]byte(plan), reach{}); !strings.Contains(msg, f) {
			t.Errorf("%s in the plan: refused as %q", f, msg)
		}
	}
}

// The statement's text alone refuses a quoted function name and a U& name,
// before the plan is asked: the plan's check behind it is a second wall,
// not the first.
func TestTheTextAloneRefusesAQuotedCallAndAUnicodeName(t *testing.T) {
	for _, c := range []struct{ statement, want string }{
		{`select "lower"('A')`, `The function "lower" is not one this route runs.`},
		{`select "pg_advisory_lock"(1)`, `The function "pg_advisory_lock" is not one this route runs.`},
		{`select * from U&"pg_\0061uthid"`, "U& string or name"},
		{`select u&'\0041'`, "U& string or name"},
	} {
		if got := checkStatement(c.statement); !strings.Contains(got, c.want) {
			t.Errorf("%s: refused as %q, want %q", c.statement, got, c.want)
		}
	}
}

// Postgres reads every byte at or above 0x80 as part of a name: a
// zero-width space, a combining mark, a currency sign. The lexer does too,
// so `x​$a$` is a name, not a dollar quote hiding what follows, and
// `f€(` is a call of `f€`.
func TestANameTakesEveryByteAbove0x80AsPostgresDoes(t *testing.T) {
	toks, err := lex("select x​$a$ from t")
	if err != nil {
		t.Fatal(err)
	}
	if toks[1].kind != 'w' || toks[1].text != "x​$a$" {
		t.Errorf("tokens %+v", toks)
	}
	for _, c := range []struct{ statement, want string }{
		{"values ((select 1 as x​$a$), pg_terminate_backend(42), '$a$'), (1, true, 'b') --'))", "pg_terminate_backend"},
		{"select public.f€(1)", "public.f€"},
		{"select public.f́(1)", "public.f́"},
		{"select ​(1)", "​"},
		{"select * from public.t€", "t€"},
	} {
		r := reach{functions: map[string]bool{}, relations: map[string]bool{"t€": true}}
		toks, err := lex(c.statement)
		if err != nil {
			t.Fatalf("%q: %v", c.statement, err)
		}
		if got := guardCalls(toks, r, false); !strings.Contains(got, c.want) {
			t.Errorf("%q: refused as %q, want %q named", c.statement, got, c.want)
		}
	}
}

// A call in a schema other than pg_catalog is refused whatever its name, a
// keyword's included: the plan prints an unreserved keyword unquoted.
func TestAQualifiedCallIsRefusedEvenUnderAKeywordsName(t *testing.T) {
	for _, name := range []string{"first", "rows", "zone", "next", "last", "exists", "coalesce", "lower"} {
		for _, plan := range []bool{false, true} {
			toks, err := lex("select public." + name + "(1)")
			if err != nil {
				t.Fatal(err)
			}
			if got := guardCalls(toks, reach{}, plan); !strings.Contains(got, "public."+name) {
				t.Errorf("public.%s (plan %v): refused as %q", name, plan, got)
			}
		}
	}
	if got := checkStatement("select pg_catalog.lower('A'), coalesce(null, 1), exists(select 1)"); got != "" {
		t.Errorf("pg_catalog and keywords refused: %q", got)
	}
}

// What the plan shows nothing of is refused from the plan: a VALUES list of
// several rows, a recursive union; and a relation reaching the owner's code.
func TestThePlanRefusesWhatItCannotShow(t *testing.T) {
	for plan, want := range map[string]string{
		`[{"Plan": {"Node Type": "Values Scan", "Output": ["\"*VALUES*\".column1"]}}]`:                   "VALUES list",
		`[{"Plan": {"Node Type": "Recursive Union", "Plans": []}}]`:                                      "WITH RECURSIVE",
		`[{"Plan": {"Node Type": "Seq Scan", "Relation Name": "t€", "Schema": "public", "Alias": "x"}}]`: "t€ runs a function",
	} {
		r := reach{relations: map[string]bool{"t€": true}}
		if got := guardPlan([]byte(plan), r); !strings.Contains(got, want) {
			t.Errorf("%s: refused as %q, want %q", plan, got, want)
		}
	}
}

// What builds a value of about 1 GB, or billions of rows, from a short
// statement is refused: the timeout bounds time, not memory or disk.
func TestAValueOrRowBuilderIsRefused(t *testing.T) {
	for _, statement := range []string{
		"select length(format('%1073741000s', ''))",
		"select overlay('x' placing 'y' from 1)",
		"select regexp_replace('x', 'x', 'y')",
		"select count(*) from generate_series(1, 10000000000)",
		"with recursive r(s) as (select 'x' union all select s || s from r) select length(s) from r",
		"WITH\nRECURSIVE r(n) as (select 1) select * from r",
	} {
		if got := checkStatement(statement); got == "" {
			t.Errorf("%q was not refused", statement)
		}
	}
}

func TestANameLongerThan63BytesIsCutAsPostgresCutsIt(t *testing.T) {
	long := "v" + strings.Repeat("x", 62)
	if got := truncName(long + "zzz"); got != long {
		t.Fatalf("truncName cut to %q, want %q", got, long)
	}
	// A character of two bytes across byte 63 is dropped whole.
	if got := truncName(strings.Repeat("x", 62) + "é" + "z"); got != strings.Repeat("x", 62) {
		t.Fatalf("truncName split a character: %q", got)
	}
	if got := truncName("short"); got != "short" {
		t.Fatalf("truncName changed a short name: %q", got)
	}
	r := reach{functions: map[string]bool{}, relations: map[string]bool{long: true}}
	for _, s := range []string{
		"SELECT * FROM public." + long + "zzz",
		`SELECT * FROM public."` + long + `zzz"`,
		"SELECT * FROM public." + strings.ToUpper(long) + "ZZZ",
	} {
		toks, err := lex(s)
		if err != nil {
			t.Fatal(err)
		}
		if msg := guardCalls(toks, r, false); !strings.Contains(msg, long) {
			t.Errorf("%q: refused as %q, want the relation named", s, msg)
		}
	}
}

func TestAViewWhoseQueryTheTextCheckRefusesTaintsItAndTheViewsOnIt(t *testing.T) {
	// Map order changes from run to run: repeat so that a single pass over
	// the views, which taints v_far only when it comes after v_over, fails.
	for range 64 {
		taintViewsOnce(t)
	}
}

func taintViewsOnce(t *testing.T) {
	t.Helper()
	r := reach{functions: map[string]bool{}, relations: map[string]bool{}}
	taintViews(map[string]string{
		"v_kill":  " SELECT t.a FROM public.t LIMIT ((pg_terminate_backend(42))::integer);",
		"v_frame": " SELECT sum(t.a) OVER (ORDER BY t.a ROWS BETWEEN (pg_terminate_backend(42))::integer PRECEDING AND CURRENT ROW) AS sum FROM public.t;",
		"v_over":  " SELECT v_kill.a FROM public.v_kill;",
		"v_far":   " SELECT v_over.a FROM public.v_over;",
		"v_open":  " SELECT t.a FROM public.t;",
		"v_bad":   " SELECT 'a",
	}, r)
	for _, name := range []string{"v_kill", "v_frame", "v_over", "v_far", "v_bad"} {
		if !r.relations[name] {
			t.Fatalf("%s: not tainted", name)
		}
	}
	if r.relations["v_open"] {
		t.Fatal("v_open: tainted, its query is a plain read")
	}
}

func TestAViewThatLimitsByACallIsRefusedBeforeThePlan(t *testing.T) {
	db := statementDB()
	db.answers[sqlReach] = rowsOf([]string{"v", "170004"})
	db.answers[sqlViews] = rowsOf([]string{"v_kill", " SELECT t.a FROM public.t LIMIT ((pg_terminate_backend(42))::integer);"})
	code, body := runSQL(t, sqlHost(), db, "select * from public.v_kill")
	if code != http.StatusBadRequest || !strings.Contains(body, CodeNotARead) || !strings.Contains(body, "v_kill") {
		t.Fatalf("answered %d %s", code, body)
	}
	for _, q := range db.asked {
		if strings.HasPrefix(q, sqlExplain) || strings.HasPrefix(q, "RUN") {
			t.Errorf("%q was sent", q)
		}
	}
}

func TestOnlyAFlatQueryIsRun(t *testing.T) {
	deep := "select " + strings.Repeat("abs(", 9) + "1" + strings.Repeat(")", 9)
	eight := "select " + strings.Repeat("abs(", 7) + "1" + strings.Repeat(")", 7) + ", array[1]"
	for _, c := range []struct {
		statement, want string
	}{
		{"select x from (select 1 as x) s", "subquery in FROM"},
		{"select x from ((select 1 as x)) s", "subquery in FROM"},
		{"select * from public.t, (select 1) s", "subquery in FROM"},
		{"select * from public.t a join (select 1 as x) s on true", "subquery in FROM"},
		{"select * from public.t a cross join lateral (select a.x) s", "subquery in FROM"},
		{"select * from public.t a, lateral (select a.x) s", "subquery in FROM"},
		{"select * from (values (1)) v(x)", "subquery in FROM"},
		{"select * from (table public.t) s", "subquery in FROM"},
		{"select * from (public.t join (select 1 as x) s on true)", "subquery in FROM"},
		{"select * from public.t a join public.u b on a.x = b.x, (select 1) s", "subquery in FROM"},
		{"select * from public.t where x in (select y from (select 1 as y) s)", "subquery in FROM"},
		{"with a as (select 1) select * from a", "WITH is not run"},
		{"with recursive a(x) as (select 1) select * from a", "WITH is not run"},
		{"select * from public.t where exists (with a as (select 1) select * from a)", "WITH is not run"},
		{deep, "more than 8 levels"},
		{"select " + strings.Repeat("array[", 9) + "1" + strings.Repeat("]", 9), "more than 8 levels"},
	} {
		toks, err := lex(c.statement)
		if err != nil {
			t.Fatal(err)
		}
		if msg := guardShape(toks); !strings.Contains(msg, c.want) {
			t.Errorf("%q: refused as %q, want %q", c.statement, msg, c.want)
		}
		if msg := checkStatement(c.statement); msg == "" {
			t.Errorf("%q: checkStatement let it through", c.statement)
		}
	}
	for _, s := range []string{
		"select * from public.t where x in (select y from public.u)",
		"select (select count(*) from public.u), x from public.t",
		"select * from public.t where exists (select 1 from public.u where u.x = t.x)",
		"select x from public.t union all select y from public.u",
		"(select x from public.t) union (select y from public.u)",
		"select * from public.t a join public.u b on a.x in (select 1)",
		"select * from (public.t a join public.u b on a.x = b.x)",
		"select * from unnest(array[1, 2]) with ordinality as u(x, n)",
		"select now()::timestamp with time zone",
		"select x from public.t order by x fetch first 1 rows with ties",
		"select percentile_cont(0.5) within group (order by x) from public.t",
		"select * from public.t as a(x, y), public.u",
		eight,
	} {
		toks, err := lex(s)
		if err != nil {
			t.Fatal(err)
		}
		if msg := guardShape(toks); msg != "" {
			t.Errorf("%q: refused as %q", s, msg)
		}
	}
}

func TestTheLeftOfAnINListOrBETWEENIsAColumnOrAValue(t *testing.T) {
	for _, c := range []struct {
		statement, want string
	}{
		{"select ((true in (a, b)) in (a, b)) from public.t", "IN (…) takes"},
		{"select (x in (a, b)) in (a, b) from public.t", "IN (…) takes"},
		{"select x from public.t where f(x) in (a, b)", "IN (…) takes"},
		{"select x from public.t where x || y in (a, b)", "IN (…) takes"},
		{"select x from public.t where x + 1 not in (a, b)", "IN (…) takes"},
		{"select x from public.t where (x)::text in (a, b)", "IN (…) takes"},
		{"select x from public.t where (x, y) in ((1, 2), (3, 4))", "IN (…) takes"},
		{"select x from public.t where a[1] in (a, b)", "IN (…) takes"},
		{"select x from public.t where - x in (a, b)", "IN (…) takes"},
		{"select x from public.t where 'a' || x in (a, b)", "IN (…) takes"},
		{"select x from public.t where f(y) 'a' in (a, b)", "IN (…) takes"},
		{"select x from public.t where 'a' x in (a, b)", "IN (…) takes"},
		{"select x from public.t where (x between a and b) between a and b", "BETWEEN takes"},
		{"select x from public.t where f(x) not between 1 and 2", "BETWEEN takes"},
		{"select x from public.t where x between symmetric 1 and 2", "BETWEEN SYMMETRIC"},
		{"select x from public.t where x not between symmetric 1 and 2", "BETWEEN SYMMETRIC"},
		// A column named rows, range or groups is no window frame.
		{"select rows between symmetric 1 and 2 from unnest(array[1]) as rows", "BETWEEN SYMMETRIC"},
		{"select x || rows between 1 and 2 from unnest(array[1]) as rows", "BETWEEN takes"},
		{"select case when x then 1 end || rows between 1 and 2 from unnest(array[1]) as rows", "BETWEEN takes"},
		{"select sum(x) over (order by a || rows between 1 preceding and current row) from public.t", "BETWEEN takes"},
		{"select x || rows between x || preceding and 2 from unnest(array[1]) as rows", "BETWEEN takes"},
		{"select x from public.t where (x between a and b) || range between 1 and 2", "BETWEEN takes"},
		{"select x from public.t where (x between a and b) at time zone rows between x || preceding and 2", "BETWEEN takes"},
		{"select x from public.t where (x between a and b) collate rows between 1 preceding and 2", "BETWEEN takes"},
		{"select x operator(pg_catalog.||) rows between 1 and 2 from unnest(array['a']) as rows", "BETWEEN takes"},
		{"select sum(x) over (order by a operator(pg_catalog.+) rows between 1 and 2) from public.t", "BETWEEN takes"},
		{"select " + strings.Repeat("case when true then ", 9) + "1" + strings.Repeat(" end", 9), "more than 8 levels"},
		{"select (" + strings.Repeat("case when true then ", 8) + "1" + strings.Repeat(" end", 8) + ")", "more than 8 levels"},
		// A column named end closes no CASE, and a stray ) opens no room.
		{"select " + strings.Repeat("v.end, ", 9) + strings.Repeat("row(", 9) + "1" + strings.Repeat(")::text", 9) + " from unnest(array[1]) as v(\"end\")", "more than 8 levels"},
		{"select " + strings.Repeat("1 as end, ", 9) + strings.Repeat("(", 9) + "1" + strings.Repeat(")", 9), "more than 8 levels"},
		{"select " + strings.Repeat("1 end, ", 9) + strings.Repeat("(", 9) + "1" + strings.Repeat(")", 9), "more than 8 levels"},
		{"select " + strings.Repeat("case when v.end then ", 9) + "1" + strings.Repeat(" end", 9) + " from unnest(array[true]) as v(\"end\")", "more than 8 levels"},
		{"select v.case, " + strings.Repeat("case when true then ", 9) + "1" + strings.Repeat(" end", 9) + " from unnest(array[1]) as v(\"case\")", "more than 8 levels"},
		{"select 1)))))))))" + strings.Repeat("(", 9) + "1" + strings.Repeat(")", 9), "more than 8 levels"},
		{"select x operator(pg_catalog.||) rows between 1 preceding and 2 from unnest(array['a']) as rows", "BETWEEN takes"},
		{"select (x) rows between - preceding and 2 from unnest(array[1]) as rows", "BETWEEN takes"},
		{"select (x) rows between x || preceding and 2 from unnest(array[1]) as rows", "BETWEEN takes"},
		// A name after a dot is a cast's type only after `::schema.`: not
		// after a column, a punctuation mark or a word a literal stood
		// before (#591).
		{"select sum(x) over (order by a || v.interval rows between 1 preceding and current row) from public.t", "BETWEEN takes"},
		{"select sum(x) over (order by a::*.interval rows between 1 preceding and current row) from public.t", "BETWEEN takes"},
		{"select sum(x) over (order by a::'s' v.interval rows between 1 preceding and current row) from public.t", "BETWEEN takes"},
	} {
		toks, err := lex(c.statement)
		if err != nil {
			t.Fatal(err)
		}
		if msg := guardShape(toks); !strings.Contains(msg, c.want) {
			t.Errorf("%q: refused as %q, want %q", c.statement, msg, c.want)
		}
		if msg := checkStatement(c.statement); msg == "" {
			t.Errorf("%q: checkStatement let it through", c.statement)
		}
	}
	for _, s := range []string{
		"select x from public.t where x in (1, 2, y)",
		"select x from public.t where t.x not in (a, b) and y = 1",
		"select x from public.t where public.t.x in (a, b)",
		"select x from public.t where \"X\" in (a, b)",
		"select x from public.t where 'a' in (x, y)",
		"select x from public.t where 3 in (x, y) or 4.5e1 in (x, y)",
		"select x from public.t where $1 in (x, y)",
		"select x from public.t where date '2026-01-01' in (x, y)",
		"select x from public.t where x::text in ('a', 'b')",
		"select x from public.t where x::pg_catalog.int8 in (1, 2)",
		"select x from public.t where '1'::int in (x, y)",
		"select x = y in (a, b) from public.t",
		"select x, y in (a, b), z from public.t",
		"select case when x in (1, 2) then 1 else 0 end from public.t",
		"select f(x in (1, 2)) from public.t",
		"select position('a' in x) from public.t",
		"select position(f(x) in y) from public.t",
		"select x from public.t where x in (select y from public.u)",
		"select x from public.t where (x + 1) in (select y from public.u)",
		"select x from public.t where x between 1 and y + 2",
		"select x from public.t where x not between f(y) and 2",
		"select x from public.t where x between asymmetric 1 and 2",
		"select sum(x) over (order by x rows between 1 preceding and current row) from public.t",
		"select sum(x) over (order by x range between unbounded preceding and current row) from public.t",
		"select sum(x) over (partition by y order by x desc rows between current row and 2 following) from public.t",
		"select sum(x) over (order by x nulls last groups between 1 preceding and current row) from public.t",
		"select sum(x) over (order by x range between interval '1 day' preceding and current row) from public.t",
		// A bound that is a cast: its type ends the operand (#591).
		"select sum(x) over (order by d range between '1 day'::interval preceding and current row) from public.t",
		"select sum(x) over (order by d range between '1 day'::pg_catalog.interval preceding and current row) from public.t",
		"select sum(x) over (order by d range between '1 day'::\"pg_catalog\".interval preceding and current row) from public.t",
		"select sum(x) over (order by x rows between 1::int preceding and 2::bigint following) from public.t",
		"select sum(x) over (order by f(x) rows between 1 preceding and current row) from public.t",
		"select sum(x) over (order by \"x\" rows between unbounded preceding and unbounded following) from public.t",
		"select sum(x) over w from public.t window w as (order by x rows between 1 preceding and 1 following)",
		"select rows between 1 and 2 from unnest(array[1]) as rows",
		"select " + strings.Repeat("case when true then ", 8) + "1" + strings.Repeat(" end", 8),
		"select " + strings.Repeat("case when v.end then ", 8) + "1" + strings.Repeat(" end", 8) + " as end from unnest(array[true]) as v(\"end\")",
		// A column named case opens no CASE (#591).
		"select v.case, " + strings.Repeat("case when true then ", 8) + "1" + strings.Repeat(" end", 8) + " from unnest(array[1]) as v(\"case\")",
		"select " + strings.Repeat("(case when true then 1 end) + ", 20) + "1",
		"select sum(x) over (order by x rows between (1) preceding and current row) from public.t",
	} {
		toks, err := lex(s)
		if err != nil {
			t.Fatal(err)
		}
		if msg := guardShape(toks); msg != "" {
			t.Errorf("%q: refused as %q", s, msg)
		}
	}
}

func TestAFunctionThatMultipliesAValueIsRefused(t *testing.T) {
	for _, fn := range []string{"replace", "array_replace", "array_to_string", "concat_ws", "encode", "quote_ident",
		"quote_literal", "quote_nullable", "to_json", "to_jsonb", "json_build_object", "jsonb_build_object",
		"json_build_array", "jsonb_build_array", "json_object", "jsonb_object", "row_to_json", "array_to_json"} {
		if allowedFunctions[fn] {
			t.Errorf("%s is on the list", fn)
		}
		if msg := checkStatement("select " + fn + "('a', 'b', 'c')"); !strings.Contains(msg, fn) {
			t.Errorf("%s: refused as %q", fn, msg)
		}
		plan := `[{"Plan": {"Node Type": "Result", "Output": ["` + fn + `('a'::text)"]}}]`
		if msg := guardPlan([]byte(plan), reach{}); !strings.Contains(msg, fn) {
			t.Errorf("%s in the plan: refused as %q", fn, msg)
		}
	}
}
