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
// search configuration or dictionary, an extended statistics, a foreign
// server - or where another role can create one, is not read at all. Another role is any role but the owner (or pg_database_owner,
// which stands for it: the public schema's, from PostgreSQL 15) and the
// superusers; an
// extension's objects are its installing script's, run as the bootstrap
// superuser, even for a trusted extension a role creates.
//
// Names here resolve in pg_catalog only (sqlconn.go), so another role's
// operator or function is never called by name.

// sqlForeign counts what makes the database another role's: the objects
// another role owns, outside the other sessions' temporary schemas (no name
// the owner writes reaches them unless spelled pg_temp_<n>), and the other
// roles that could add one while the rows are read - a function overloading
// one the owner's code calls, in a schema on that code's search_path - by
// holding CREATE on the database or on one of its schemas, or by being a
// member of the owner, which lets a session act as it.
const sqlForeign = `WITH db AS (
  SELECT d.oid, d.datdba FROM pg_catalog.pg_database d WHERE d.datname OPERATOR(pg_catalog.=) pg_catalog.current_database()),
others AS (
  SELECT r.oid FROM pg_catalog.pg_roles r, db
  WHERE r.oid OPERATOR(pg_catalog.<>) db.datdba AND NOT r.rolsuper AND r.rolname OPERATOR(pg_catalog.<>) 'pg_database_owner'),
owned(owner, ns) AS (
  SELECT nspowner, oid FROM pg_catalog.pg_namespace
  UNION ALL SELECT relowner, relnamespace FROM pg_catalog.pg_class
  UNION ALL SELECT typowner, typnamespace FROM pg_catalog.pg_type
  UNION ALL SELECT oprowner, oprnamespace FROM pg_catalog.pg_operator
  UNION ALL SELECT proowner, pronamespace FROM pg_catalog.pg_proc
  UNION ALL SELECT opcowner, opcnamespace FROM pg_catalog.pg_opclass
  UNION ALL SELECT opfowner, opfnamespace FROM pg_catalog.pg_opfamily
  UNION ALL SELECT collowner, collnamespace FROM pg_catalog.pg_collation
  UNION ALL SELECT conowner, connamespace FROM pg_catalog.pg_conversion
  UNION ALL SELECT cfgowner, cfgnamespace FROM pg_catalog.pg_ts_config
  UNION ALL SELECT dictowner, dictnamespace FROM pg_catalog.pg_ts_dict
  UNION ALL SELECT stxowner, stxnamespace FROM pg_catalog.pg_statistic_ext
  UNION ALL SELECT srvowner, NULL FROM pg_catalog.pg_foreign_server)
SELECT ((SELECT pg_catalog.count(*) FROM owned
         WHERE owner IN (SELECT oid FROM others) AND NOT COALESCE(pg_catalog.pg_is_other_temp_schema(ns), false))
  OPERATOR(pg_catalog.+) (SELECT pg_catalog.count(*) FROM others o, db
         WHERE pg_catalog.has_database_privilege(o.oid, db.oid, 'CREATE')
            OR pg_catalog.pg_has_role(o.oid, db.datdba, 'MEMBER')
            OR EXISTS (SELECT 1 FROM pg_catalog.pg_namespace n WHERE pg_catalog.has_schema_privilege(o.oid, n.oid, 'CREATE'))))::pg_catalog.text`

// foreignObjects counts what makes the database read another role's (sqlForeign).
func foreignObjects(ctx context.Context, s *sqlSession) (int, error) {
	n := 0
	err := s.q.query(ctx, sqlForeign, nil, func(_ []column, row [][]byte) error {
		n = int(integer(row, 0))
		return errEnough
	})
	return n, err
}

// errForeign refuses a database where another role owns objects.
var errForeign = &sqlProblem{http.StatusForbidden, CodeForeign, "Another role owns objects in this database, or can create them: not read as the owner."}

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
