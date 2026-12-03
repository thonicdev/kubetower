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
// {name}/sql` with `{"database", "sql"}`. The door is the tables' own
// (sqlconn.go): the tunnel first, so a read-only cluster refuses before any
// Secret is read, the session read-only from its startup message, inside a
// `BEGIN READ ONLY` transaction with a statement timeout. On top of it:
//
//   - **One statement.** It goes through the extended protocol, which takes
//     one: `a; b` is refused by Postgres itself.
//   - **A read's first word**: SELECT, WITH, TABLE or VALUES. Anything else
//     is refused before it is sent: a transaction's own commands (COMMIT,
//     SET TRANSACTION) included.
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
)

const (
	sqlSnapshot = `SELECT 1`
	sqlReadOnly = `SELECT current_setting('transaction_read_only')`
	sqlTypeName = `SELECT oid::text, format_type(oid, NULL) FROM pg_type WHERE oid = ANY($1::oid[])`
	sqlExplain  = `EXPLAIN (VERBOSE, FORMAT JSON) `
)

// readWords are the first words of a read.
var readWords = map[string]bool{"select": true, "with": true, "table": true, "values": true}

// Result is `POST /clusters/{namespace}/{name}/sql`.
type Result struct {
	Database  string `json:"database"`
	Role      string `json:"role"`
	Superuser bool   `json:"superuser,omitempty"`
	Verified  bool   `json:"verified"`
	// Command is Postgres' tag for the statement, `SELECT 12` or `EXPLAIN`.
	Command string   `json:"command"`
	Columns []Column `json:"columns"`
	Rows    [][]Cell `json:"rows"`
	// More is true when the result held rows past MaxResultRows, or past
	// MaxAnswer (Bounded).
	More    bool `json:"more"`
	Bounded bool `json:"bounded,omitempty"`
}

// checkStatement refuses a statement this route does not run, before any
// door is opened: what it is, and the functions it names, against the
// allow-list alone; what the database adds is read once its door is open
// (guard.go). It answers with the problem's message, or "".
func checkStatement(statement string) string {
	body := stripComments(statement)
	word := strings.ToLower(firstWord(body))
	switch {
	case strings.TrimSpace(body) == "":
		return "There is no statement to run."
	case !readWords[word]:
		return "Only a read runs here: a statement that starts with SELECT, WITH, TABLE or VALUES."
	}
	toks, err := lex(statement)
	if err != nil {
		return "The statement could not be read: " + err.Error() + "."
	}
	return guardCalls(toks, reach{}, false)
}

// readReach reads what the database adds to what a statement can call.
func readReach(ctx context.Context, s *sqlSession) (reach, error) {
	r := reach{functions: map[string]bool{}, operators: map[string]bool{}, relations: map[string]bool{}}
	err := s.q.query(ctx, sqlReach, nil, func(_ []column, row [][]byte) error {
		switch text(row, 0) {
		case "f":
			r.functions[text(row, 1)] = true
		case "r":
			r.relations[text(row, 1)] = true
		case "o":
			r.operators[text(row, 1)] = true
		case "c", "d":
			r.hidden = r.hidden || integer(row, 1) > 0
		case "v":
			r.version = int(integer(row, 1))
		}
		return nil
	})
	return r, err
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
	switch {
	case reached.version < minServerVersion:
		return "", &sqlProblem{http.StatusConflict, CodeNotARead, "A statement runs here on PostgreSQL 16 or later."}
	case reached.hidden:
		return "", &sqlProblem{http.StatusConflict, CodeNotARead,
			"This database casts or checks a type through a function of its own, which any statement could run unnamed: no statement runs here."}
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
		// not read.
		return &sqlProblem{http.StatusUnprocessableEntity, CodeStatementFailed, pgErr.Message + positionOf(pgErr, statement, offset)}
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
	run := x.sqlRoute(h, func(ctx context.Context, s *sqlSession, ask sqlAsk) (any, error) {
		out := Result{Database: s.database, Role: s.role, Verified: s.verified, Columns: []Column{}, Rows: [][]Cell{}}
		var err error
		if out.Superuser, err = superuser(ctx, s); err != nil {
			return nil, err
		}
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

// positionOf is where Postgres says the error is, as text, counted in the
// person's statement rather than in what it was sent within.
func positionOf(e *pgconn.PgError, statement string, offset int) string {
	at := int(e.Position) - offset
	if e.Position <= 0 || at <= 0 || at > len([]rune(statement))+1 {
		return ""
	}
	return " (at character " + strconv.Itoa(at) + ")"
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
