package cnpg

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/thonicdev/kubetower/extension"
)

// One statement the person writes, read-only. `POST /clusters/{namespace}/
// {name}/statement` with `{"database", "statement"}`; `GET` on the same
// address with `?db=` answers whether the database takes one. The door is
// the rows' own (sqlconn.go, sql.go contentRoute, owner.go): the tunnel
// first, so a read-only cluster refuses before any Secret is read; read as
// the database's owner only, never a superuser or a server role; a database
// where another role owns an object, or can create one, is not read; one
// `REPEATABLE READ READ ONLY` transaction, names resolved in pg_catalog
// only, with statement, lock and idle timeouts. On top of it:
//
//   - **One statement.** It goes through the extended protocol, which takes
//     one: `a; b` is refused by Postgres itself.
//   - **A read's first word**: SELECT, TABLE or VALUES. Anything else
//     is refused before it is sent: a transaction's own commands (COMMIT,
//     SET TRANSACTION) included.
//   - **A flat query** (guard.go guardShape): no subquery in FROM and no
//     WITH, which Postgres would copy into the query around them while
//     planning, and at most 8 levels of parentheses, brackets and CASE. A
//     scalar, IN or EXISTS subquery runs. The left side of an IN list or a
//     BETWEEN, which Postgres copies per item, is a column, a value or a
//     cast of one, except in a window frame; no BETWEEN SYMMETRIC.
//   - **Only the functions an allow-list holds** (guard.go), checked on the
//     statement as Postgres reads it and on the plan Postgres makes of it,
//     before it runs. PostgreSQL 16 or later.
//   - **It stops at its ceiling**: wrapped in a query with a LIMIT, so
//     Postgres stops at MaxResultRows, and a row larger than MaxAnswer is
//     refused by the protocol before it is read.
//   - **A snapshot first.** A `SELECT 1` runs before the statement, so the
//     transaction can no longer be made read-write, and its read-only flag
//     is read back after.
//
// The connection is closed at the end of the request, as every read's.

// The ceilings on one statement.
const (
	// maxStatement bounds the statement's text, in bytes.
	maxStatement = 64 << 10
	// MaxResultRows is how many rows of a statement's result are kept.
	MaxResultRows = 1000
)

// Codes of the statement route.
const (
	// CodeNotARead: the statement is not one this route runs.
	CodeNotARead = "not_a_read"
	// CodeStatementFailed: Postgres refused or failed the statement; its
	// own message is in the answer.
	CodeStatementFailed = "statement_failed"
	// CodeSQLUnavailable: no statement runs on this database (its server
	// is older than PostgreSQL 16, or it has casts, domains or operators
	// of its own); its tables' rows still read.
	CodeSQLUnavailable = "sql_unavailable"
)

const (
	sqlSnapshot = `SELECT 1`
	sqlReadOnly = `SELECT current_setting('transaction_read_only')`
	sqlTypeName = `SELECT oid::text, format_type(oid, NULL) FROM pg_type WHERE oid = ANY($1::oid[])`
	sqlExplain  = `EXPLAIN (VERBOSE, FORMAT JSON) `
)

// readWords are the first words of a read.
var readWords = map[string]bool{"select": true, "with": true, "table": true, "values": true}

// Result is `POST /clusters/{namespace}/{name}/statement`.
type Result struct {
	Database string `json:"database"`
	Role     string `json:"role"`
	Verified bool   `json:"verified"`
	// Command is Postgres' tag for the statement, `SELECT 12` or `EXPLAIN`.
	Command string   `json:"command"`
	Columns []Column `json:"columns"`
	Rows    [][]Cell `json:"rows"`
	// More is true when the result held rows past MaxResultRows, or past
	// MaxAnswer (Bounded).
	More    bool `json:"more"`
	Bounded bool `json:"clipped,omitempty"`
}

// Availability is `GET /clusters/{namespace}/{name}/statement`: a database
// that takes a statement; one that does not answers the refusal a statement
// would get.
type Availability struct {
	Available bool `json:"available"`
}

// statementFailure is Postgres' refusal of the statement, with where in it
// Postgres placed the error (a character, from 1; 0 when it said nowhere).
type statementFailure struct {
	message, detail string
	position        int
}

func (f *statementFailure) Error() string { return f.message }

// checkStatement refuses a statement this route does not run, before any
// door is opened: what it is, and the functions it names, against the
// allow-list alone; what the database adds is read once its door is open
// (guard.go). It answers with the problem's message, or "".
func checkStatement(statement string) string {
	body := stripComments(statement)
	word := foldIdent(firstWord(body))
	switch {
	case strings.TrimSpace(body) == "":
		return "There is no statement to run."
	case !readWords[word]:
		return "Only a read runs here: a statement that starts with SELECT, TABLE or VALUES."
	}
	toks, err := lex(statement)
	if err != nil {
		return "The statement could not be read: " + err.Error() + "."
	}
	if msg := guardShape(toks); msg != "" {
		return msg
	}
	return guardCalls(toks, reach{}, false)
}

// readReach reads what the database adds to what a statement can call.
func readReach(ctx context.Context, s *sqlSession) (reach, error) {
	r := reach{functions: map[string]bool{}, relations: map[string]bool{}}
	err := s.q.query(ctx, sqlReach, nil, func(_ []column, row [][]byte) error {
		switch text(row, 0) {
		case "f":
			r.functions[text(row, 1)] = true
		case "r":
			r.relations[text(row, 1)] = true
		case "c", "d", "o":
			r.hidden = r.hidden || integer(row, 1) > 0
		case "v":
			r.version = int(integer(row, 1))
		}
		return nil
	})
	if err != nil {
		return r, err
	}
	views := map[string]string{}
	err = s.q.query(ctx, sqlViews, nil, func(_ []column, row [][]byte) error {
		views[text(row, 0)] = text(row, 1)
		return nil
	})
	if err != nil {
		return r, err
	}
	taintViews(views, r)
	return r, nil
}

// sqlViews reads the query of every view of the database's own. Postgres'
// plan of a statement shows neither a LIMIT's count or offset nor a window
// frame's offsets, and a view's query is not in the statement's text: so
// each view's query is held to the statement's own text check instead.
const sqlViews = `SELECT c.relname, pg_get_viewdef(c.oid) FROM pg_class c
WHERE c.relkind = 'v' AND c.relnamespace NOT IN ('pg_catalog'::regnamespace, 'information_schema'::regnamespace)`

// taintViews adds to r's relations every view whose query the text check
// refuses, until no other view names one of them.
func taintViews(views map[string]string, r reach) {
	for changed := true; changed; {
		changed = false
		for name, query := range views {
			if r.relations[name] {
				continue
			}
			toks, err := lex(query)
			if err != nil || guardCalls(toks, r, false) != "" {
				r.relations[name] = true
				changed = true
			}
		}
	}
}

// sqlUnavailable is the refusal of a database where no statement runs: the
// rows of its tables still read.
func sqlUnavailable(msg string) error {
	return &sqlProblem{http.StatusConflict, CodeSQLUnavailable, msg}
}

// guardStatement holds the statement to the allow-list with what the
// database adds, then to Postgres' plan of it, and answers the statement as
// it runs: wrapped at its ceiling.
func guardStatement(ctx context.Context, s *sqlSession, statement string) (string, error) {
	reached, err := readReach(ctx, s)
	if err != nil {
		return "", err
	}
	refused := func(msg string) (string, error) {
		return "", &sqlProblem{http.StatusBadRequest, CodeNotARead, msg}
	}
	if err := refusedReach(reached); err != nil {
		return "", err
	}
	toks, err := lex(statement)
	if err != nil {
		return refused("The statement could not be read: " + err.Error() + ".")
	}
	if msg := guardCalls(toks, reached, false); msg != "" {
		return refused(msg)
	}
	run := wrapped(statement)
	var plan []byte
	if err := s.q.query(ctx, sqlExplain+run, nil, func(_ []column, row [][]byte) error {
		plan = append(plan, text(row, 0)...)
		return nil
	}); err != nil {
		return "", failed(err, statement, len(sqlExplain)+wrapOffset)
	}
	if msg := guardPlan(plan, reached); msg != "" {
		return refused(msg)
	}
	return run, nil
}

// failed is a statement's failure as the route answers it: Postgres' own
// word, a row past the protocol's ceiling, or the error itself. offset is
// how many characters of what was sent come before the person's statement.
func failed(err error, statement string, offset int) error {
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &pgErr) && pgErr.Code != "57014":
		// A syntax error, a missing table, a write refused by the
		// read-only transaction. Its message names nothing the role could
		// not read; its detail and its where are left out, they may quote
		// a row.
		detail := "SQLSTATE " + pgErr.Code
		if pgErr.Hint != "" {
			detail += " · " + pgErr.Hint
		}
		return &statementFailure{message: pgErr.Message, detail: detail, position: positionOf(pgErr, statement, offset)}
	case errors.Is(err, errRowTooLarge):
		return &sqlProblem{http.StatusUnprocessableEntity, CodeStatementFailed,
			fmt.Sprintf("A row of the result is larger than %d MiB, and is not read.", MaxAnswer>>20)}
	}
	return err
}

// stripComments is the statement without its comments, so that its first
// word is the one Postgres reads. A comment's text stays refused by name: the
// check of names reads the statement as it was sent.
func stripComments(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		switch {
		case strings.HasPrefix(s[i:], "--"):
			// A line comment ends at a line break, a carriage return
			// included, as Postgres' scanner reads it.
			for i < len(s) && s[i] != '\n' && s[i] != '\r' {
				i++
			}
		case strings.HasPrefix(s[i:], "/*"):
			// Postgres nests block comments.
			depth, j := 1, i+2
			for j < len(s) && depth > 0 {
				switch {
				case strings.HasPrefix(s[j:], "/*"):
					depth++
					j += 2
				case strings.HasPrefix(s[j:], "*/"):
					depth--
					j += 2
				default:
					j++
				}
			}
			b.WriteByte(' ')
			i = j
		default:
			b.WriteByte(s[i])
			i++
		}
	}
	return b.String()
}

// firstWord is the statement's first word, an opening parenthesis skipped:
// `(SELECT 1)` is a read.
func firstWord(s string) string {
	s = strings.TrimLeft(s, " \t\r\n\f(")
	end := strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_')
	})
	if end < 0 {
		return s
	}
	return s[:end]
}

func (x CNPG) statement(h extension.Host) http.Handler {
	run := x.contentRoute(h, func(ctx context.Context, s *sqlSession, ask sqlAsk) (any, error) {
		if err := structural(ctx, s); err != nil {
			return nil, err
		}
		out := Result{Database: s.database, Role: s.role, Verified: s.verified, Columns: []Column{}, Rows: [][]Cell{}}
		// The snapshot: from here on, the transaction cannot be made
		// read-write.
		if err := s.q.query(ctx, sqlSnapshot, nil, func([]column, [][]byte) error { return errEnough }); err != nil {
			return nil, err
		}
		statement, err := guardStatement(ctx, s, ask.statement)
		if err != nil {
			return nil, err
		}
		size := 512
		var oids []uint32
		tag, err := s.q.run(ctx, statement, func(cols []column) {
			for _, c := range cols {
				out.Columns = append(out.Columns, Column{Name: c.name})
				oids = append(oids, c.oid)
			}
		}, func(row [][]byte) error {
			if len(out.Rows) == MaxResultRows {
				out.More = true
				return errEnough
			}
			cells := make([]Cell, len(row))
			grows := 2
			for i := range row {
				cells[i] = cellOf(row[i], false)
				grows += cellSize(cells[i])
			}
			if len(out.Rows) > 0 && size+grows > MaxAnswer {
				out.More, out.Bounded = true, true
				return errEnough
			}
			size += grows
			out.Rows = append(out.Rows, cells)
			return nil
		})
		if err != nil {
			return nil, failed(err, ask.statement, wrapOffset)
		}
		out.Command = tag
		readOnly := ""
		if err := s.q.query(ctx, sqlReadOnly, nil, func(_ []column, row [][]byte) error {
			readOnly = text(row, 0)
			return errEnough
		}); err != nil || readOnly != "on" {
			return nil, &sqlProblem{http.StatusConflict, CodeNotARead, "The statement left its transaction no longer read-only, so its result is not shown."}
		}
		names := typeNames(ctx, s, oids)
		for i := range out.Columns {
			out.Columns[i].Type = names[oids[i]]
		}
		return out, nil
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Refused before the door opens: no tunnel, no Secret, for a
		// statement this route does not run.
		ask, err := readAsk(r)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, CodeBadRequest, err.Error(), nil)
			return
		}
		if msg := checkStatement(ask.statement); msg != "" {
			writeProblem(w, http.StatusBadRequest, CodeNotARead, msg, nil)
			return
		}
		run.ServeHTTP(w, withAsk(r, ask))
	})
}

// positionOf is where Postgres says the error is, counted in characters of
// the person's statement rather than of what it was sent within; 0 when it
// falls outside the statement.
func positionOf(e *pgconn.PgError, statement string, offset int) int {
	at := int(e.Position) - offset
	if e.Position <= 0 || at <= 0 || at > len([]rune(statement))+1 {
		return 0
	}
	return at
}

// typeNames are the result's types as Postgres spells them; a type it does
// not answer for is left unnamed.
func typeNames(ctx context.Context, s *sqlSession, oids []uint32) map[uint32]string {
	names := map[uint32]string{}
	if len(oids) == 0 {
		return names
	}
	list := make([]string, len(oids))
	for i, o := range oids {
		list[i] = strconv.FormatUint(uint64(o), 10)
	}
	_ = s.q.query(ctx, sqlTypeName, []string{"{" + strings.Join(list, ",") + "}"}, func(_ []column, row [][]byte) error {
		o, err := strconv.ParseUint(text(row, 0), 10, 32)
		if err == nil {
			names[uint32(o)] = text(row, 1)
		}
		return nil
	})
	return names
}

// structural refuses a database another role could act in (owner.go): read
// as the owner, its code would run with the owner's rights.
func structural(ctx context.Context, s *sqlSession) error {
	n, err := foreignObjects(ctx, s)
	switch {
	case err != nil:
		return err
	case n > 0:
		return errForeign
	}
	return nil
}

// available answers whether a database takes a statement: the owner's door,
// the structural guard, then the server's version and what the database adds
// (guard.go), each refused as a statement would be.
func available(ctx context.Context, s *sqlSession) error {
	if err := structural(ctx, s); err != nil {
		return err
	}
	reached, err := readReach(ctx, s)
	if err != nil {
		return err
	}
	return refusedReach(reached)
}

// refusedReach is the refusal of a database where no statement runs.
func refusedReach(r reach) error {
	switch {
	case r.version < minServerVersion:
		return sqlUnavailable("SQL needs PostgreSQL 16 or later.")
	case r.hidden:
		return sqlUnavailable("SQL is off: this database has its own casts, domains or operators.")
	}
	return nil
}

func (x CNPG) statementCheck(h extension.Host) http.Handler {
	return x.contentRoute(h, func(ctx context.Context, s *sqlSession, _ sqlAsk) (any, error) {
		if err := available(ctx, s); err != nil {
			return nil, err
		}
		return Availability{Available: true}, nil
	})
}
