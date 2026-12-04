package cnpg

import (
	"context"
	"net/http"
	"unicode"
)

// A database's content is read as its owner and as nothing more (sql.go,
// contentRoute). Reading a table may run what the database holds: a view's
// query, a policy, an index's expression, a partition key, a check, a range
// type's subtype_diff while the plan is estimated, a cast when a cell is
// shown, an operator when a filter compares. All of it runs with the
// reader's rights, even a view's or a policy's call of a pg_catalog
// function, and a relation or function named in a string (query_to_xml) or
// in a function's body leaves no dependency the catalogue records. The
// owner's own objects can do nothing its credential could not. Another
// role's would act with the owner's rights, and no walk of dependencies
// finds them all: so a database where any other role owns an object - a
// schema, a relation, a type, an operator, a function, a procedure or an
// aggregate, an operator class or family, a collation, a conversion, a text
// search configuration or dictionary, an extended statistics - is not read
// at all. Another role is any role but the owner (or pg_database_owner,
// which stands for it: the public schema's, from PostgreSQL 15) and the
// superusers; an
// extension's objects are its installing script's, run as the bootstrap
// superuser, even for a trusted extension a role creates.
//
// Names here resolve in pg_catalog only (sqlconn.go), so another role's
// operator or function is never called by name.

// sqlForeign counts the objects of the database another role owns.
const sqlForeign = `WITH others AS (
  SELECT r.oid FROM pg_catalog.pg_roles r JOIN pg_catalog.pg_database d ON d.datname OPERATOR(pg_catalog.=) pg_catalog.current_database()
  WHERE r.oid OPERATOR(pg_catalog.<>) d.datdba AND NOT r.rolsuper AND r.rolname OPERATOR(pg_catalog.<>) 'pg_database_owner'),
owned(owner) AS (
  SELECT nspowner FROM pg_catalog.pg_namespace
  UNION ALL SELECT relowner FROM pg_catalog.pg_class
  UNION ALL SELECT typowner FROM pg_catalog.pg_type
  UNION ALL SELECT oprowner FROM pg_catalog.pg_operator
  UNION ALL SELECT proowner FROM pg_catalog.pg_proc
  UNION ALL SELECT opcowner FROM pg_catalog.pg_opclass
  UNION ALL SELECT opfowner FROM pg_catalog.pg_opfamily
  UNION ALL SELECT collowner FROM pg_catalog.pg_collation
  UNION ALL SELECT conowner FROM pg_catalog.pg_conversion
  UNION ALL SELECT cfgowner FROM pg_catalog.pg_ts_config
  UNION ALL SELECT dictowner FROM pg_catalog.pg_ts_dict
  UNION ALL SELECT stxowner FROM pg_catalog.pg_statistic_ext)
SELECT pg_catalog.count(*)::pg_catalog.text FROM owned WHERE owner IN (SELECT oid FROM others)`

// foreignObjects counts the objects another role owns in the database read.
func foreignObjects(ctx context.Context, s *sqlSession) (int, error) {
	n := 0
	err := s.q.query(ctx, sqlForeign, nil, func(_ []column, row [][]byte) error {
		n = int(integer(row, 0))
		return errEnough
	})
	return n, err
}

// errForeign refuses a database where another role owns objects.
var errForeign = &sqlProblem{http.StatusForbidden, CodeForeign, "Another role owns objects in this database: not read as the owner."}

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
