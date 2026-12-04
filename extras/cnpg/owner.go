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
// shown, an operator when a filter compares. The owner's own code then runs
// with no right its credential lacks. Another role's would run with the
// owner's: so a table another role owns, or that reaches another role's code,
// is not read, and neither is any table of a database where a cast, an
// operator, a range or a domain's check goes through another role's code.
// Another role is any role but the owner and the superusers.

// foreignCode is what a database holds of another role's.
type foreignCode struct {
	// owned are the oids of the relations another role owns; reaching are
	// those whose reading reaches another role's code, through a view, an
	// index, a partition key, a policy, a column's expression, an extended
	// statistics' expression or a check, or through a view, partition or
	// child of such a relation.
	owned, reaching map[string]bool
	// hidden counts the casts, operators, ranges and domain checks that go
	// through another role's code: a read runs them without naming them.
	hidden int
}

// sqlForeign reads it: 'x' and 'a' rows name a relation's oid, 'h' counts.
const sqlForeign = `WITH RECURSIVE others AS (
  SELECT r.oid FROM pg_roles r JOIN pg_database d ON d.datname = current_database() WHERE r.oid <> d.datdba AND NOT r.rolsuper),
theirs AS (
  SELECT p.oid FROM pg_proc p WHERE p.proowner IN (SELECT oid FROM others)
  UNION SELECT a.aggfnoid FROM pg_aggregate a JOIN pg_proc p ON p.oid = ANY (ARRAY[a.aggtransfn, a.aggfinalfn, a.aggcombinefn,
    a.aggserialfn, a.aggdeserialfn, a.aggmtransfn, a.aggminvtransfn, a.aggmfinalfn]::oid[]) WHERE p.proowner IN (SELECT oid FROM others)),
holder AS (
  SELECT d.refclassid, d.refobjid,
    CASE WHEN d.classid = 'pg_class'::regclass THEN COALESCE(i.indrelid, d.objid)
      ELSE COALESCE(r.ev_class, pol.polrelid, ad.adrelid, se.stxrelid, con.conrelid) END AS rel
  FROM pg_depend d
  LEFT JOIN pg_rewrite r ON d.classid = 'pg_rewrite'::regclass AND r.oid = d.objid
  LEFT JOIN pg_policy pol ON d.classid = 'pg_policy'::regclass AND pol.oid = d.objid
  LEFT JOIN pg_attrdef ad ON d.classid = 'pg_attrdef'::regclass AND ad.oid = d.objid
  LEFT JOIN pg_index i ON d.classid = 'pg_class'::regclass AND i.indexrelid = d.objid
  LEFT JOIN pg_statistic_ext se ON d.classid = 'pg_statistic_ext'::regclass AND se.oid = d.objid
  LEFT JOIN pg_constraint con ON d.classid = 'pg_constraint'::regclass AND con.oid = d.objid AND con.conrelid <> 0
  WHERE d.classid IN ('pg_rewrite'::regclass, 'pg_policy'::regclass, 'pg_attrdef'::regclass, 'pg_class'::regclass,
    'pg_statistic_ext'::regclass, 'pg_constraint'::regclass)),
edge AS (
  SELECT h.refobjid AS ref, h.rel FROM holder h WHERE h.refclassid = 'pg_class'::regclass AND h.rel IS NOT NULL
  UNION SELECT inh.inhrelid, inh.inhparent FROM pg_inherits inh),
reaching(rel) AS (
  SELECT h.rel FROM holder h JOIN theirs t ON h.refclassid = 'pg_proc'::regclass AND h.refobjid = t.oid WHERE h.rel IS NOT NULL
  UNION SELECT e.rel FROM edge e JOIN reaching r ON e.ref = r.rel),
hidden AS (
  SELECT c.oid FROM pg_cast c JOIN theirs t ON t.oid = c.castfunc
  UNION ALL SELECT o.oid FROM pg_operator o JOIN theirs t ON t.oid IN (o.oprcode, o.oprrest, o.oprjoin)
  UNION ALL SELECT g.rngtypid FROM pg_range g JOIN theirs t ON t.oid IN (g.rngsubdiff, g.rngcanonical)
  UNION ALL SELECT c.oid FROM pg_constraint c JOIN pg_depend d ON d.classid = 'pg_constraint'::regclass AND d.objid = c.oid
    AND d.refclassid = 'pg_proc'::regclass JOIN theirs t ON t.oid = d.refobjid WHERE c.contypid <> 0)
SELECT 'x', c.oid::text FROM pg_class c WHERE c.relowner IN (SELECT oid FROM others)
UNION SELECT 'a', rel::text FROM reaching
UNION SELECT 'h', count(*)::text FROM hidden`

// readForeign reads what the database holds of another role's.
func readForeign(ctx context.Context, s *sqlSession) (foreignCode, error) {
	f := foreignCode{owned: map[string]bool{}, reaching: map[string]bool{}}
	err := s.q.query(ctx, sqlForeign, nil, func(_ []column, row [][]byte) error {
		switch text(row, 0) {
		case "x":
			f.owned[text(row, 1)] = true
		case "a":
			f.reaching[text(row, 1)] = true
		case "h":
			f.hidden = int(integer(row, 1))
		}
		return nil
	})
	return f, err
}

// refuses is the refusal of reading the relation oid, or nil.
func (f foreignCode) refuses(oid, name string) error {
	switch {
	case f.owned[oid]:
		return &sqlProblem{http.StatusForbidden, CodeForeign, name + " is another role's: not read as the owner."}
	case f.reaching[oid]:
		return &sqlProblem{http.StatusForbidden, CodeForeign, name + " runs another role's code when read: not read."}
	case f.hidden > 0:
		return &sqlProblem{http.StatusForbidden, CodeForeign, "A cast, operator, range or domain here runs another role's code: not read."}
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
