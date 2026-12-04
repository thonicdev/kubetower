package cnpg

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// The table window's reads: filters and a sort on a table's rows, read as
// the database's owner only.

func ordersDB() *fakeDB {
	return &fakeDB{answers: map[string]func([]string, func([]column, [][]byte) error) error{
		sqlTrust:      rowsOf([]string{"true", "app", "false"}),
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

// A credential that is not the owner's, or holds more than the owner's
// rights, reads no database content: tables or rows. Refused
// before any of it is asked.
func TestOnlyTheOwnersCredentialReadsContent(t *testing.T) {
	for _, trust := range []struct {
		row  []string
		code string
	}{
		{[]string{"true", "app", "true"}, CodeSuperuser},
		{[]string{"false", "owner", "false"}, CodeNotOwner},
		{[]string{"false", "owner", "true"}, CodeSuperuser},
	} {
		for _, c := range []struct{ path, body string }{
			{"/x/kind/cnpg/clusters/db/pg/tables", ""},
			{"/x/kind/cnpg/clusters/db/pg/tables/public/orders", `{}`},
		} {
			db := ordersDB()
			db.answers[sqlTrust] = rowsOf(trust.row)
			var rec *httptest.ResponseRecorder
			if c.body == "" {
				rec = serveWith(t, withDB(db, nil), sqlHost(), c.path)
			} else {
				rec = servePage(t, withDB(db, nil), sqlHost(), c.path, c.body)
			}
			if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), trust.code) {
				t.Errorf("%v %s: answered %d %s", trust.row, c.path, rec.Code, rec.Body.String())
			}
			if len(db.asked) != 1 || !strings.HasPrefix(db.asked[0], sqlTrust) || !db.closed {
				t.Errorf("%v %s: asked %q, closed %v", trust.row, c.path, db.asked, db.closed)
			}
		}
	}
}

// Another role's table, or any table of a database where another role owns
// a function: no rows are read.
func TestAnotherRolesCodeIsNotReadAsTheOwner(t *testing.T) {
	for _, reach := range [][][]string{
		{{"x", "16384"}, {"f", "0"}},
		{{"f", "1"}},
	} {
		db := ordersDB()
		db.answers[sqlForeign] = rowsOf(reach...)
		_, code, body := narrow(t, db, `{}`)
		if code != http.StatusForbidden || !strings.Contains(body, CodeForeign) {
			t.Errorf("%v: answered %d %s", reach, code, body)
		}
		for _, q := range db.asked {
			if strings.HasPrefix(q, sqlColumns) || strings.Contains(q, "LIMIT") {
				t.Errorf("%v: %q was asked", reach, q)
			}
		}
	}
	// Another table of that role's, and another role's code elsewhere, do
	// not stop this one.
	db := ordersDB()
	db.answers[sqlForeign] = rowsOf([]string{"x", "16999"}, []string{"f", "0"})
	if _, code, body := narrow(t, db, `{}`); code != http.StatusOK {
		t.Errorf("answered %d %s", code, body)
	}
}

// A table whose name holds a character that draws nothing, or passes for
// another, is not opened: nothing is asked.
func TestATableNamedWithAnInvisibleCharacterIsNotOpened(t *testing.T) {
	for _, name := range []string{"ord\u200bers", "\u0301orders", "orders\u00a0", "ord\u2066ers", "\u3164"} {
		db := ordersDB()
		rec := servePage(t, withDB(db, nil), sqlHost(), "/x/kind/cnpg/clusters/db/pg/tables/public/"+url.PathEscape(name), `{}`)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), CodeInvisible) || len(db.asked) != 0 {
			t.Errorf("%q: answered %d %s, asked %q", name, rec.Code, rec.Body.String(), db.asked)
		}
	}
	for _, name := range []string{"orders", "commandes_été", "заказы", "注文"} {
		if invisible(name) {
			t.Errorf("%q is invisible", name)
		}
	}
}

// A function another role creates while the rows are read refuses them:
// the foreign-code read after the rows differs from the one before.
func TestAFunctionAppearingDuringTheReadRefusesTheRows(t *testing.T) {
	db := ordersDB()
	reads := 0
	db.answers[sqlForeign] = func(_ []string, each func([]column, [][]byte) error) error {
		reads++
		n := "0"
		if reads > 1 {
			n = "1"
		}
		return each(nil, [][]byte{[]byte("f"), []byte(n)})
	}
	_, code, body := narrow(t, db, `{}`)
	if code != http.StatusConflict || !strings.Contains(body, CodeForeign) || reads != 2 {
		t.Errorf("answered %d %s after %d reads", code, body, reads)
	}
}
