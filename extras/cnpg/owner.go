package cnpg

import (
	"context"
	"net/http"
	"unicode"
)

// A database's content is read as its owner and as nothing more (sql.go,
// contentRoute). Reading a table may run code the database holds: a view's
// query, an index's expression, a partition key, a policy, a check, a range
// type's subtype_diff while the plan is estimated, a cast when a cell is
// shown, an operator when a filter compares - and through any of them, a
// function named in a string (query_to_xml) or in a function's body, which
// no catalogue records. The owner's own code then runs with no right its
// credential lacks. Another role's would run with the owner's: so a
// database where another role owns a function is not read at all, and a
// table another role owns is not read. Another role is any role but the
// owner and the superusers; a function in C is a superuser's to create.
//
// Names here resolve in pg_catalog only (sqlconn.go), so another role's
// operator or function is never called by name.

// foreignCode is what a database holds of another role's.
type foreignCode struct {
	// owned are the oids of the relations another role owns.
	owned map[string]bool
	// functions counts the functions another role owns.
	functions int
}

// sqlForeign reads it: 'x' rows name a relation's oid, 'f' counts.
const sqlForeign = `WITH others AS (
  SELECT r.oid FROM pg_catalog.pg_roles r JOIN pg_catalog.pg_database d ON d.datname OPERATOR(pg_catalog.=) pg_catalog.current_database()
  WHERE r.oid OPERATOR(pg_catalog.<>) d.datdba AND NOT r.rolsuper)
SELECT 'x', c.oid::pg_catalog.text FROM pg_catalog.pg_class c WHERE c.relowner IN (SELECT oid FROM others)
UNION ALL SELECT 'f', pg_catalog.count(*)::pg_catalog.text FROM pg_catalog.pg_proc p WHERE p.proowner IN (SELECT oid FROM others)`

// readForeign reads what the database holds of another role's.
func readForeign(ctx context.Context, s *sqlSession) (foreignCode, error) {
	f := foreignCode{owned: map[string]bool{}}
	err := s.q.query(ctx, sqlForeign, nil, func(_ []column, row [][]byte) error {
		switch text(row, 0) {
		case "x":
			f.owned[text(row, 1)] = true
		case "f":
			f.functions = int(integer(row, 1))
		}
		return nil
	})
	return f, err
}

// refuses is the refusal of reading the relation oid, or nil.
func (f foreignCode) refuses(oid, name string) error {
	switch {
	case f.functions > 0:
		return &sqlProblem{http.StatusForbidden, CodeForeign, "Another role owns functions in this database: not read as the owner."}
	case f.owned[oid]:
		return &sqlProblem{http.StatusForbidden, CodeForeign, name + " is another role's: not read as the owner."}
	}
	return nil
}

// invisible is whether a name holds a character that draws nothing or
// passes for another: a format or control character, a combining mark, a
// space other than the ASCII one. Such a table is not opened: its name on
// screen is not the name read.
func invisible(name string) bool {
	for _, r := range name {
		if unicode.In(r, unicode.Cf, unicode.Cc, unicode.Mn, unicode.Me, unicode.Zl, unicode.Zp) ||
			r > unicode.MaxASCII && unicode.IsSpace(r) || r == '\u3164' || r == '\u115f' || r == '\u1160' || r == '\uffa0' {
			return true
		}
	}
	return false
}
