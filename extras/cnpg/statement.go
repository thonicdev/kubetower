package cnpg

import (
	"context"
	"errors"
	"net/http"
	"regexp"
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
//   - **A read's first word**: SELECT, WITH, TABLE, VALUES, EXPLAIN or SHOW.
//     Anything else is refused before it is sent: a transaction's own
//     commands (COMMIT, SET TRANSACTION) included.
//   - **No function that acts outside the transaction**, read-only or not:
//     ending or signalling a backend, reaching another server, reading the
//     server's files, the roles' passwords, a setting, a lock or a notice
//     that outlives the read. Refused by name, wherever the name appears.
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
)

// readWords are the first words of a read.
var readWords = map[string]bool{"select": true, "with": true, "table": true, "values": true, "explain": true, "show": true}

// refusedNames are functions and relations no statement may name: they act
// outside the transaction, or reveal what the role's own reads should not.
var refusedNames = regexp.MustCompile(`(?i)(pg_terminate_backend|pg_cancel_backend|pg_signal_backend|dblink|postgres_fdw|pg_authid|pg_shadow|pg_auth_members|pg_user_mappings|pg_read_file|pg_read_binary_file|pg_ls_|pg_stat_file|lo_import|lo_export|lo_from_bytea|lo_put|lo_create|lo_unlink|pg_reload_conf|pg_rotate_logfile|set_config|pg_advisory|pg_try_advisory|pg_notify|pg_logical_emit_message|pg_switch_wal|pg_create_restore_point|pg_promote|pg_wal_replay|pg_backup_|pg_sleep|pg_log_backend_memory_contexts|pg_replication_origin|pg_create_logical_replication_slot|pg_create_physical_replication_slot|pg_drop_replication_slot|pg_import_system_collations|txid_current|pg_current_xact_id|nextval|setval)`)

// unicodeEscape is a `U&` string or identifier, which spells a name with
// escapes the refusal above would not see.
var unicodeEscape = regexp.MustCompile(`(?i)u&['"]`)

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
// door is opened. It answers with the problem's message, or "".
func checkStatement(statement string) string {
	body := stripComments(statement)
	word := strings.ToLower(firstWord(body))
	switch {
	case strings.TrimSpace(body) == "":
		return "There is no statement to run."
	case !readWords[word]:
		return "Only a read runs here: a statement that starts with SELECT, WITH, TABLE, VALUES, EXPLAIN or SHOW."
	case unicodeEscape.MatchString(statement):
		return "A U& string or name is not run here."
	}
	if m := refusedNames.FindString(statement); m != "" {
		return strings.ToLower(m) + " is not run here: it acts outside the read, or reveals what the role's reads should not."
	}
	return ""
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
		size := 512
		var oids []uint32
		tag, err := s.q.run(ctx, ask.statement, func(cols []column) {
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
		var pgErr *pgconn.PgError
		switch {
		case err != nil && errors.As(err, &pgErr) && pgErr.Code != "57014":
			// Postgres' own word: a syntax error, a missing table, a write
			// refused by the read-only transaction. Its message names
			// nothing the role could not read.
			return nil, &sqlProblem{http.StatusUnprocessableEntity, CodeStatementFailed, pgErr.Message + positionOf(pgErr)}
		case err != nil:
			return nil, err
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

// positionOf is where Postgres says the error is, as text.
func positionOf(e *pgconn.PgError) string {
	if e.Position <= 0 {
		return ""
	}
	return " (at character " + strconv.Itoa(int(e.Position)) + ")"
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
