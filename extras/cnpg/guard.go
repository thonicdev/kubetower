package cnpg

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

// The statement's guard: an allow-list of the functions a statement may
// call, held to the statement as Postgres reads it and to the plan Postgres
// makes of it, before it runs. Read-only alone is not enough: a function can
// act outside the transaction (end a backend, take a lock that outlives it,
// reset statistics, summarize an index) and a function can run a query it is
// given as a string, where no name can be seen.
//
//  1. **The statement's own calls**, read by a lexer that follows Postgres'
//     (strings, dollar quotes, quoted names, nested comments): every name
//     followed by `(` is a function this list holds, unqualified or in
//     pg_catalog, and no function of the database's own goes by that name.
//     Refused as well: `OPERATOR(...)`, an operator the database defines, a
//     field taken from an expression `(...).name`, and `.name` where the
//     database has a function of that name (Postgres calls `f(t)` for `t.f`).
//  2. **The database's own reach**: a cast through a function in a language
//     other than C or internal, which a statement can reach without naming
//     it, refuses statements in that database.
//  3. **The plan**, `EXPLAIN (VERBOSE, FORMAT JSON)`, which plans and runs
//     nothing: the views read, the calls Postgres adds, every function a scan
//     runs, each held to the same list; a foreign or custom scan is refused.
//
// Then the statement runs, wrapped so that it stops at its row ceiling, in
// the read-only transaction.

// minServerVersion is the oldest Postgres the statement route runs on: the
// versions its guard has been checked against are 16, 17 and 18.
const minServerVersion = 160000

// allowedFunctions are the functions a statement may call: pg_catalog's,
// none volatile, none that runs SQL it is handed, reads a file, signals a
// backend, takes a lock or writes anything. Left out as well, with WITH
// RECURSIVE (guardCalls): what builds a value of up to about 1 GB, or
// billions of rows, on the server from a short statement - lpad, rpad,
// repeat, string_agg, format, overlay, regexp_replace, generate_series -
// and what multiplies a value by a factor its arguments choose, so that a
// few nested calls reach it: replace, array_replace, array_to_string,
// concat_ws, encode, the quote_ functions, and the JSON builders that escape
// a text's quotes (to_json, to_jsonb, json(b)_build_object and _array,
// json(b)_object, row_to_json, array_to_json).
// The 5 s statement timeout bounds time, not memory or temporary disk, and
// temp_file_limit takes a superuser to set.
var allowedFunctions = setOf(
	// aggregates
	"count", "sum", "avg", "min", "max", "array_agg", "bool_and", "bool_or", "every",
	"json_agg", "jsonb_agg", "json_object_agg", "jsonb_object_agg", "stddev", "stddev_pop", "stddev_samp",
	"variance", "var_pop", "var_samp", "percentile_cont", "percentile_disc", "mode", "corr", "covar_pop",
	"covar_samp", "regr_slope", "regr_intercept", "regr_count", "regr_r2", "bit_and", "bit_or", "bit_xor", "any_value",
	// window
	"row_number", "rank", "dense_rank", "percent_rank", "cume_dist", "ntile", "lag", "lead",
	"first_value", "last_value", "nth_value", "grouping",
	// text
	"lower", "upper", "initcap", "length", "char_length", "character_length", "octet_length", "bit_length",
	"substr", "substring", "left", "right", "trim", "btrim", "ltrim", "rtrim", "translate",
	"concat", "position", "strpos", "split_part", "starts_with", "reverse",
	"regexp_match", "regexp_matches", "regexp_like", "regexp_count", "regexp_instr",
	"regexp_substr", "regexp_split_to_array", "regexp_split_to_table", "md5", "sha224", "sha256", "sha384",
	"sha512", "decode", "chr", "ascii",
	"to_hex", "normalize", "unistr", "like_escape", "similar_to_escape", "string_to_array",
	"string_to_table", "to_char", "to_number", "to_date", "to_timestamp",
	// numbers
	"abs", "round", "ceil", "ceiling", "floor", "trunc", "mod", "power", "pow", "sqrt", "cbrt", "exp", "ln",
	"log", "log10", "sign", "div", "gcd", "lcm", "width_bucket", "scale", "min_scale", "trim_scale", "pi",
	"degrees", "radians", "sin", "cos", "tan", "asin", "acos", "atan", "atan2", "factorial",
	// dates and times
	"now", "date_trunc", "date_part", "date_bin", "extract", "age", "make_date", "make_time",
	"make_timestamp", "make_timestamptz", "make_interval", "justify_days", "justify_hours", "justify_interval",
	"isfinite", "timezone", "transaction_timestamp", "statement_timestamp", "date_add", "date_subtract",
	// json

	"json_array_length", "jsonb_array_length", "json_typeof", "jsonb_typeof",
	"json_extract_path", "jsonb_extract_path", "json_extract_path_text", "jsonb_extract_path_text",
	"json_each", "jsonb_each", "json_each_text", "jsonb_each_text", "json_array_elements",
	"jsonb_array_elements", "json_array_elements_text", "jsonb_array_elements_text", "json_object_keys",
	"jsonb_object_keys", "jsonb_pretty", "jsonb_strip_nulls", "json_strip_nulls", "jsonb_set", "jsonb_insert",
	"jsonb_path_exists", "jsonb_path_match", "jsonb_path_query", "jsonb_path_query_array",
	"jsonb_path_query_first",
	// arrays and ranges
	"array_length", "array_lower", "array_upper", "array_ndims", "array_dims", "cardinality", "unnest",
	"array_position", "array_positions", "array_append", "array_prepend", "array_cat", "array_remove",
	"trim_array", "lower_inc", "upper_inc", "lower_inf", "upper_inf", "isempty",
	"range_merge", "int4range", "int8range", "numrange", "daterange", "tsrange", "tstzrange",
	"generate_subscripts",
	// text search
	"to_tsvector", "to_tsquery", "plainto_tsquery", "phraseto_tsquery", "websearch_to_tsquery", "ts_rank",
	"ts_rank_cd", "ts_headline", "setweight", "strip", "numnode", "querytree", "tsvector_to_array",
	// network, uuid, bytes
	"host", "hostmask", "masklen", "netmask", "network", "broadcast", "family", "abbrev", "inet_same_family",
	"get_byte", "get_bit", "set_byte", "set_bit", "bit_count",
	// about the database, read-only
	"pg_size_pretty", "pg_size_bytes", "pg_typeof", "format_type", "pg_column_size", "pg_relation_size",
	"pg_total_relation_size", "pg_table_size", "pg_indexes_size", "pg_database_size", "has_table_privilege",
	"has_column_privilege", "has_schema_privilege", "has_database_privilege", "has_any_column_privilege",
	"has_sequence_privilege", "has_function_privilege", "pg_has_role", "obj_description", "col_description",
	"pg_get_viewdef", "pg_get_indexdef", "pg_get_constraintdef", "pg_get_expr", "pg_get_userbyid",
	"pg_get_triggerdef", "pg_get_functiondef", "pg_get_function_arguments", "pg_get_function_result",
	"pg_get_serial_sequence", "pg_table_is_visible", "pg_type_is_visible", "pg_function_is_visible",
	"current_database", "current_schema", "current_schemas", "version", "inet_server_addr", "inet_server_port",
	"pg_backend_pid", "pg_postmaster_start_time", "pg_conf_load_time", "pg_is_in_recovery",
	"pg_last_wal_replay_lsn", "pg_last_wal_receive_lsn", "pg_current_wal_lsn", "pg_wal_lsn_diff",
	"pg_last_xact_replay_timestamp", "pg_encoding_to_char", "pg_char_to_encoding", "num_nulls", "num_nonnulls",
)

// refusedRelations hold the roles' passwords and other servers' secrets: no
// statement names one, and no plan reads one, through a view or not.
var refusedRelations = setOf("pg_authid", "pg_shadow", "pg_user_mapping", "pg_user_mappings", "pg_subscription")

// sqlKeywords are words that stand before `(` without being a function, or
// are SQL's own syntax for one in the list.
var sqlKeywords = setOf(
	"and", "or", "not", "in", "any", "all", "some", "array", "row", "exists", "case", "when", "then", "else",
	"end", "as", "on", "using", "from", "where", "select", "by", "over", "filter", "within", "values", "with",
	"join", "union", "intersect", "except", "distinct", "having", "limit", "offset", "is", "between", "like",
	"ilike", "similar", "lateral", "recursive", "only", "cast", "coalesce", "nullif", "greatest", "least",
	"collate", "escape", "asc", "desc", "nulls", "first", "last", "order", "group", "partition", "rows",
	"range", "groups", "sets", "cube", "rollup", "natural", "inner", "outer", "full", "cross", "into",
	"fetch", "next", "ties", "returning", "materialized", "zone", "time", "at", "for", "of", "to", "do",
	"repeatable",
)

// typeContinuations are the words a type's name goes on with after its
// first: `character varying`, `double precision`, `timestamp with time zone`.
var typeContinuations = setOf("varying", "precision", "with", "without", "time", "zone")

func setOf(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

// token is one lexeme of a statement: a word (an unquoted name, lower-cased),
// a quoted name, an operator, or one character of punctuation. Strings,
// numbers, parameters and comments are dropped: none can call anything.
type token struct {
	kind  byte // 'w' word, 'q' quoted name, 'o' operator, 'p' punctuation
	text  string
	space bool // whitespace or a comment came before it
	lit   bool // a string, a number or a parameter came right before it
}

// lex reads s as Postgres' scanner does, enough to find every name and
// operator outside strings and comments. It refuses what it cannot read: an
// unterminated string, quoted name or comment.
func lex(s string) ([]token, error) {
	var out []token
	space, lit := false, false
	push := func(kind byte, text string) {
		out = append(out, token{kind: kind, text: text, space: space, lit: lit})
		space, lit = false, false
	}
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
			space = true
			i++
		case strings.HasPrefix(s[i:], "--"):
			for i < len(s) && s[i] != '\n' && s[i] != '\r' {
				i++
			}
			space = true
		case strings.HasPrefix(s[i:], "/*"):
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
			if depth > 0 {
				return nil, fmt.Errorf("a comment is not closed")
			}
			i, space = j, true
		case c == '\'':
			j, err := endOfString(s, i+1, false)
			if err != nil {
				return nil, err
			}
			i = j
			space, lit = true, true
		case (c == 'e' || c == 'E') && i+1 < len(s) && s[i+1] == '\'':
			j, err := endOfString(s, i+2, true)
			if err != nil {
				return nil, err
			}
			i = j
			space, lit = true, true
		case (c == 'b' || c == 'B' || c == 'x' || c == 'X' || c == 'n' || c == 'N') && i+1 < len(s) && s[i+1] == '\'':
			j, err := endOfString(s, i+2, false)
			if err != nil {
				return nil, err
			}
			i = j
			space, lit = true, true
		case (c == 'u' || c == 'U') && i+1 < len(s) && s[i+1] == '&':
			return nil, fmt.Errorf("a U& string or name is not run here")
		case c == '"':
			j := i + 1
			var name strings.Builder
			for {
				if j >= len(s) {
					return nil, fmt.Errorf("a quoted name is not closed")
				}
				if s[j] == '"' {
					if j+1 < len(s) && s[j+1] == '"' {
						name.WriteByte('"')
						j += 2
						continue
					}
					break
				}
				name.WriteByte(s[j])
				j++
			}
			push('q', truncName(name.String()))
			i = j + 1
		case c == '$':
			// A parameter `$1`, or a dollar-quoted string `$tag$...$tag$`.
			j := i + 1
			for j < len(s) && (s[j] >= '0' && s[j] <= '9') {
				j++
			}
			if j > i+1 {
				i, space, lit = j, true, true
				break
			}
			for j < len(s) && isWordByte(s[j]) {
				j++
			}
			if j >= len(s) || s[j] != '$' {
				return nil, fmt.Errorf("a $ that starts nothing Postgres reads")
			}
			tag := s[i : j+1]
			end := strings.Index(s[j+1:], tag)
			if end < 0 {
				return nil, fmt.Errorf("a dollar-quoted string is not closed")
			}
			i, space, lit = j+1+end+len(tag), true, true
		case c >= '0' && c <= '9' || c == '.' && i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '9':
			j := i
			for j < len(s) && (isWordByte(s[j]) || s[j] == '.' ||
				(s[j] == '+' || s[j] == '-') && j > i && (s[j-1] == 'e' || s[j-1] == 'E')) {
				j++
			}
			i, space, lit = j, true, true
		case isWordStart(s, i):
			// It goes on with the same bytes, a digit or a dollar sign.
			j := i
			for j < len(s) && (isWordByte(s[j]) || s[j] == '$') {
				j++
			}
			push('w', truncName(foldIdent(s[i:j])))
			i = j
		case strings.ContainsRune("+-*/<>=~!@#%^&|`?", rune(c)):
			j := i
			for j < len(s) && strings.ContainsRune("+-*/<>=~!@#%^&|`?", rune(s[j])) &&
				!strings.HasPrefix(s[j:], "--") && !strings.HasPrefix(s[j:], "/*") {
				j++
			}
			push('o', s[i:j])
			i = j
		case c == ':' && i+1 < len(s) && s[i+1] == ':':
			push('p', "::")
			i += 2
		default:
			r, n := utf8.DecodeRuneInString(s[i:])
			push('p', string(r))
			i += n
		}
	}
	return out, nil
}

// foldIdent folds an unquoted name as Postgres does: A to Z only. Unicode's
// own lower-casing would read the Kelvin sign as k, and a name Postgres
// keeps as written would then match the allow-list.
func foldIdent(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// maxName is the longest name Postgres keeps, in bytes (NAMEDATALEN - 1).
const maxName = 63

// truncName cuts a name as Postgres' scanner does: to its first 63 bytes,
// without splitting a character. A longer name then resolves to the same
// object as its first 63 bytes, so it is compared as such.
func truncName(s string) string {
	if len(s) <= maxName {
		return s
	}
	n := maxName
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func isWordByte(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80
}

// isWordStart is whether an identifier starts at s[i], as Postgres' scanner
// reads one: an ASCII letter, an underscore, or any byte at or above 0x80 -
// a zero-width space, a combining mark or a currency sign included, whatever
// Unicode calls them.
func isWordStart(s string, i int) bool {
	c := s[i]
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// endOfString returns the index after the string that starts at i, its
// opening quote already read; with escapes, a backslash takes the next byte.
func endOfString(s string, i int, escapes bool) (int, error) {
	for i < len(s) {
		switch {
		case escapes && s[i] == '\\':
			i += 2
		case s[i] == '\'' && i+1 < len(s) && s[i+1] == '\'':
			i += 2
		case s[i] == '\'':
			return i + 1, nil
		default:
			i++
		}
	}
	return 0, fmt.Errorf("a string is not closed")
}

// reach is what the database adds to what a statement can call: the names of
// its own functions, the relations that reach one of them when read, whether
// a cast, a domain's check or an operator reaches one (a statement would run
// it without naming it), and the server's version.
//
// It is read once, in the request's snapshot (REPEATABLE READ, sqlconn.go),
// and a second read in the same transaction would see the same: what the
// owner's own sessions create while the statement is planned is not in it,
// while Postgres' lookups see it. Only the owner can create anything there by
// then (owner.go), and a name the statement writes still resolves in
// pg_catalog only; that residual is the owner's own code, with the owner's
// rights.
type reach struct {
	functions, relations map[string]bool
	hidden               bool
	version              int
}

// sqlReach reads it. A function of the database's own is one outside
// pg_catalog written in a language other than C or internal - what a role
// can write; a C function was installed by a superuser, as an extension's
// are - or an aggregate outside pg_catalog one of whose steps is one. A relation reaches one through a view's query, a
// policy, a column's expression, an index's expression or predicate, an
// extended statistics' expression or a check constraint, or through a view
// on such a relation or a partition or child of one: planning may run its
// immutable functions before the plan is read, so a statement naming one is
// refused before it is planned.
const sqlReach = `WITH RECURSIVE written AS (
  SELECT p.oid, p.proname FROM pg_proc p JOIN pg_language l ON l.oid = p.prolang
  WHERE p.pronamespace NOT IN ('pg_catalog'::regnamespace, 'information_schema'::regnamespace)
    AND l.lanname NOT IN ('c', 'internal')),
own AS (
  SELECT oid, proname FROM written
  UNION SELECT p.oid, p.proname FROM pg_proc p JOIN pg_aggregate a ON a.aggfnoid = p.oid
  WHERE p.pronamespace NOT IN ('pg_catalog'::regnamespace, 'information_schema'::regnamespace)
    AND ARRAY[a.aggtransfn, a.aggfinalfn, a.aggcombinefn, a.aggserialfn, a.aggdeserialfn, a.aggmtransfn,
      a.aggminvtransfn, a.aggmfinalfn]::oid[] && ARRAY(SELECT oid FROM written)),
holder AS (
  SELECT d.refclassid, d.refobjid, COALESCE(r.ev_class, pol.polrelid, ad.adrelid, i.indrelid, se.stxrelid, con.conrelid) AS rel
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
tainted(rel) AS (
  SELECT h.rel FROM holder h JOIN own ON h.refclassid = 'pg_proc'::regclass AND h.refobjid = own.oid WHERE h.rel IS NOT NULL
  UNION SELECT e.rel FROM edge e JOIN tainted t ON e.ref = t.rel)
SELECT 'f', proname FROM own
UNION SELECT 'r', c.relname FROM pg_class c JOIN tainted t ON t.rel = c.oid
UNION SELECT 'o', count(*)::text FROM pg_operator o JOIN own ON own.oid = o.oprcode
UNION SELECT 'c', count(*)::text FROM pg_cast c JOIN own ON own.oid = c.castfunc
UNION SELECT 'd', count(*)::text FROM pg_constraint c JOIN pg_depend d ON d.classid = 'pg_constraint'::regclass AND d.objid = c.oid AND d.refclassid = 'pg_proc'::regclass JOIN own ON own.oid = d.refobjid WHERE c.contypid <> 0
UNION SELECT 'v', current_setting('server_version_num')`

// guardCalls holds the lexemes to the allow-list. plan says they are
// Postgres' own deparsed plan rather than the person's statement.
func guardCalls(toks []token, r reach, plan bool) string {
	depth := 0
	for _, t := range toks {
		if t.kind != 'p' {
			continue
		}
		switch t.text {
		case "(":
			depth++
		case ")":
			depth--
		}
		if depth < 0 {
			break
		}
	}
	if depth != 0 && !plan {
		// The statement is wrapped in a query of the console's: it closes
		// every parenthesis it opens, and no more.
		return "The statement's parentheses do not match."
	}
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		next := func(k int) token {
			if i+k < len(toks) {
				return toks[i+k]
			}
			return token{}
		}
		prev := func(k int) token {
			if i-k >= 0 {
				return toks[i-k]
			}
			return token{}
		}
		switch {
		case t.kind == 'p' && t.text == "::":
			// A type: its name, the words it goes on with, its modifier.
			j := i + 1
			if j < len(toks) && (toks[j].kind == 'w' || toks[j].kind == 'q') {
				j++
				for j+1 < len(toks) && toks[j].kind == 'p' && toks[j].text == "." && (toks[j+1].kind == 'w' || toks[j+1].kind == 'q') {
					j += 2
				}
				for j < len(toks) && toks[j].kind == 'w' && typeContinuations[toks[j].text] {
					j++
				}
				if j < len(toks) && toks[j].kind == 'p' && toks[j].text == "(" {
					j = skipParens(toks, j)
				}
			}
			i = j - 1
		case t.kind == 'p' && t.text == ")" && next(1).text == "." && next(1).kind == 'p' && !plan:
			return "A field taken from an expression, (…).name, is not run here."
		case t.kind == 'w' && t.text == "operator" && next(1).text == "(":
			return "OPERATOR(…) is not run here."
		case !plan && t.kind == 'w' && t.text == "recursive" && prev(1).kind == 'w' && prev(1).text == "with":
			return "WITH RECURSIVE is not run here."
		case (t.kind == 'w' || t.kind == 'q') && next(1).kind == 'p' && next(1).text == "(" &&
			prev(1).kind == 'p' && prev(1).text == "." && prev(2).text != "pg_catalog":
			// A call in a schema other than pg_catalog is never one of the
			// list, whatever its name: a keyword's included, which the plan
			// prints unquoted.
			return "The function " + prev(2).text + "." + t.text + " is not one this route runs."
		case (t.kind == 'w' || t.kind == 'q') && next(1).kind == 'p' && next(1).text == "(":
			if t.kind == 'w' && sqlKeywords[t.text] && !allowedFunctions[t.text] {
				break
			}
			if t.kind == 'w' && prev(1).kind == 'w' && prev(1).text == "as" {
				// `AS alias(column, …)`, or a type with its modifier.
				break
			}
			if t.kind == 'w' && !plan && prev(1).kind == 'p' && prev(1).text == ")" {
				// `FROM f(…) alias(column, …)`: no call follows a parenthesis.
				break
			}
			if t.kind == 'w' && prev(1).kind == 'w' && prev(1).text == "tablesample" && (t.text == "system" || t.text == "bernoulli") {
				break // the sampling methods Postgres ships
			}
			if t.kind == 'w' && prev(1).kind == 'w' && (prev(1).text == "with" || prev(1).text == "recursive") {
				break // a CTE's name and its columns
			}
			schema := ""
			if prev(1).kind == 'p' && prev(1).text == "." {
				schema = prev(2).text
			}
			name := t.text
			switch {
			case t.kind == 'q':
				return fmt.Sprintf("The function %q is not one this route runs.", name)
			case schema != "" && schema != "pg_catalog":
				return "The function " + schema + "." + name + " is not one this route runs."
			case !allowedFunctions[name] && !sqlKeywords[name]:
				return "The function " + name + " is not one this route runs."
			case r.functions[name] && schema == "":
				return "This database has a function of its own named " + name + ", so the name is not run here."
			}
		case (t.kind == 'w' || t.kind == 'q') && refusedRelations[t.text]:
			return t.text + " holds the roles' passwords or another server's, and is not read here."
		case !plan && (t.kind == 'w' || t.kind == 'q') && r.relations[t.text]:
			return t.text + " runs a function of this database's own when it is read, and is not read here."
		case (t.kind == 'w' || t.kind == 'q') && prev(1).kind == 'p' && prev(1).text == "." && r.functions[t.text]:
			// `t.f` is `f(t)` when f takes t's row.
			return "This database has a function named " + t.text + ", which .name would call."
		}
	}
	return ""
}

// maxNesting is how deep parentheses, brackets and CASE may nest in a
// statement.
const maxNesting = 8

// guardShape holds the person's statement to a flat query. Postgres pulls a
// subquery in FROM, and a WITH query, up into the query around it by copying
// its expressions: a column used k times on each of n levels becomes k^n
// copies while planning, a size no timeout bounds. So neither is run; a
// scalar, IN or EXISTS subquery, which Postgres runs apart, is. Nesting is
// held to 8 levels, so an expression that doubles a value at each level, a
// row or an array written out as text, stays within 2^8 of the statement.
// Postgres also copies the left side of an IN list once per item, and of a
// BETWEEN twice, while it reads the statement: nested, k items on n levels
// are k^n copies. So that left side is a column, a value or a cast of one,
// which holds no IN or BETWEEN, and BETWEEN SYMMETRIC, which copies its
// bounds as well, is not run.
// A view's query is the owner's own, and is not held to this.
func guardShape(toks []token) string {
	// cases counts the CASEs open at a level: only an END that closes one
	// gives its level back, so a column named end counts nothing.
	type level struct {
		from  bool
		cases int
	}
	stack := []level{{}}
	depth := 0
	for i, t := range toks {
		top := &stack[len(stack)-1]
		prev := token{}
		if i > 0 {
			prev = toks[i-1]
		}
		switch {
		case t.kind == 'p' && (t.text == "(" || t.text == "["):
			depth++
			if depth > maxNesting {
				return fmt.Sprintf("The statement nests more than %d levels of parentheses.", maxNesting)
			}
			// Where a FROM item may start, a query opens a subquery in FROM.
			item := top.from && (prev.kind == 'w' && (prev.text == "from" || prev.text == "join" || prev.text == "lateral") ||
				prev.kind == 'p' && (prev.text == "," || prev.text == "("))
			if item {
				j := i
				for j < len(toks) && toks[j].kind == 'p' && toks[j].text == "(" {
					j++
				}
				if j < len(toks) && toks[j].kind == 'w' && (toks[j].text == "select" || toks[j].text == "values" || toks[j].text == "table" || toks[j].text == "with") {
					return "A subquery in FROM is not run here: name the tables in FROM and put a subquery in WHERE or the column list."
				}
			}
			stack = append(stack, level{from: item})
		case t.kind == 'p' && (t.text == ")" || t.text == "]"):
			if len(stack) > 1 {
				depth--
				stack = stack[:len(stack)-1]
			}
		case t.kind == 'w' && t.text == "with":
			if n := i + 1; n < len(toks) && toks[n].kind == 'w' && (toks[n].text == "time" || toks[n].text == "ordinality" || toks[n].text == "ties") {
				break
			}
			return "WITH is not run here: write the query without it."
		case t.kind == 'w' && t.text == "case":
			// `v.case` names a column, as `v.end` does.
			if prev.kind == 'p' && prev.text == "." {
				break
			}
			depth++
			top.cases++
			if depth > maxNesting {
				return fmt.Sprintf("The statement nests more than %d levels of parentheses.", maxNesting)
			}
		case t.kind == 'w' && t.text == "end":
			// `v.end` names a column; END closes a CASE only.
			if prev.kind == 'p' && prev.text == "." || top.cases == 0 {
				break
			}
			top.cases--
			depth--
		case t.kind == 'w' && t.text == "between":
			if n := i + 1; n < len(toks) && toks[n].kind == 'w' && toks[n].text == "symmetric" {
				return "BETWEEN SYMMETRIC is not run here: write the two bounds in order."
			}
			if prev.kind == 'w' && frameUnits[prev.text] && frameStart(toks, i-1) && frameBound(toks, i+1) {
				break
			}
			if !plainLeft(toks, i) {
				return "BETWEEN takes a column or a value on its left here."
			}
		case t.kind == 'w' && t.text == "in" && i+1 < len(toks) && toks[i+1].kind == 'p' && toks[i+1].text == "(":
			if n := i + 2; n < len(toks) && toks[n].kind == 'w' && (toks[n].text == "select" || toks[n].text == "values" || toks[n].text == "table") {
				break
			}
			if !plainLeft(toks, i) {
				return "IN (…) takes a column or a value on its left here."
			}
		case t.kind == 'w' && t.text == "from":
			top.from = true
		case t.kind == 'w' && fromEnds[t.text]:
			top.from = false
		}
	}
	return ""
}

// frameUnits start a window frame, whose BETWEEN copies nothing.
var frameUnits = setOf("rows", "range", "groups")

// frameStart reports whether the ROWS, RANGE or GROUPS at r follows the end
// of an operand, so Postgres can only read it as a frame's first word and
// not as a column that ends a BETWEEN's left side.
func frameStart(toks []token, r int) bool {
	if toks[r].lit {
		return true
	}
	if r == 0 {
		return false
	}
	t := toks[r-1]
	switch t.kind {
	case 'q':
		return true
	case 'p':
		if t.text == "]" {
			return true
		}
		if t.text != ")" {
			return false
		}
		// The parenthesis of OPERATOR(…) closes an operator, not an operand.
		for k, d := r-2, 1; k >= 0; k-- {
			if u := toks[k]; u.kind == 'p' && u.text == ")" {
				d++
			} else if u.kind == 'p' && u.text == "(" {
				if d--; d == 0 {
					return k == 0 || toks[k-1].kind != 'w' || toks[k-1].text != "operator"
				}
			}
		}
		return false
	case 'w':
		// A type a cast names ends its operand, whatever word it is
		// (`'1 day'::interval`, `::pg_catalog.interval`).
		if castType(toks, r-1) {
			return true
		}
		return !leftEnds[t.text] && !takesOperand[t.text]
	}
	return false
}

// castType reports whether the word at k is the type of a cast: right after
// `::`, or the name after `::schema.`. The `::` may carry the literal it casts
// (lit): `'1 day'::interval`.
func castType(toks []token, k int) bool {
	isP := func(k int, text string) bool {
		return k >= 0 && toks[k].kind == 'p' && toks[k].text == text
	}
	if isP(k-1, "::") {
		return true
	}
	return isP(k-1, ".") && k-2 >= 0 && (toks[k-2].kind == 'w' || toks[k-2].kind == 'q') && !toks[k-2].lit && isP(k-3, "::")
}

// takesOperand are words an operand may follow, besides leftEnds.
var takesOperand = setOf("is", "like", "ilike", "similar", "to", "escape", "collate", "zone", "from",
	"in", "between", "symmetric", "asymmetric", "array", "any", "some", "exists", "interval", "overlaps",
	"using", "operator", "partition", "order", "as", "row", "rows", "range", "groups")

// frameBound reports whether the tokens from i up to the AND at their own
// level are a window frame's bound: CURRENT ROW, or an operand followed by
// PRECEDING or FOLLOWING. An expression ends so only with an operator before
// a column of that name (`- preceding`), so a column named rows before a
// BETWEEN that is not a frame is still checked.
func frameBound(toks []token, i int) bool {
	depth, j := 0, i
	for ; j < len(toks); j++ {
		t := toks[j]
		if t.kind == 'p' && (t.text == "(" || t.text == "[") {
			depth++
		} else if t.kind == 'p' && (t.text == ")" || t.text == "]") {
			depth--
		} else if depth == 0 && t.kind == 'w' && t.text == "and" {
			break
		}
	}
	if j >= len(toks) || j == i {
		return false
	}
	last := toks[j-1]
	if j-i == 2 && toks[i].kind == 'w' && toks[i].text == "current" && last.kind == 'w' && last.text == "row" {
		return true
	}
	return last.kind == 'w' && (last.text == "preceding" || last.text == "following") && frameStart(toks, j-1)
}

// plainLeft reports whether what stands left of the IN or BETWEEN at i
// (after an optional NOT) is a column, a value, or a cast of one to a named
// type, preceded by a token that ends nothing it could belong to: so the
// left side Postgres copies holds no parenthesis, call or operator.
func plainLeft(toks []token, i int) bool {
	isName := func(k int) bool { return k >= 0 && (toks[k].kind == 'w' || toks[k].kind == 'q') }
	isP := func(k int, text string) bool { return k >= 0 && toks[k].kind == 'p' && toks[k].text == text }
	j := i // toks[j] is the token right after the left side
	if j > 0 && !toks[j].lit && toks[j-1].kind == 'w' && toks[j-1].text == "not" {
		j--
	}
	// Casts: `::type` or `::schema.type`, any number of them.
	for !toks[j].lit {
		k := j - 1
		if !isName(k) || toks[k].lit {
			break
		}
		if isP(k-1, ".") && !toks[k-1].lit && isName(k-2) && !toks[k-2].lit {
			k -= 2
		}
		if !isP(k-1, "::") {
			break
		}
		j = k - 1
	}
	if toks[j].lit {
		// A value; a single word before it is its type (`date '…'`).
		b := j - 1
		if b >= 0 && toks[b].kind == 'w' && !toks[b].lit && !leftEnds[toks[b].text] {
			b--
		}
		return endsLeft(toks, b)
	}
	k := j - 1
	if !isName(k) {
		return false
	}
	for !toks[k].lit && isP(k-1, ".") && !toks[k-1].lit && isName(k-2) {
		k -= 2
	}
	return !toks[k].lit && endsLeft(toks, k-1)
}

// endsLeft reports whether the token at b, before a left side, leaves that
// side alone: the start, an opening, a comma, a comparison (which binds
// looser than IN and BETWEEN) or a keyword that starts an expression.
func endsLeft(toks []token, b int) bool {
	if b < 0 {
		return true
	}
	t := toks[b]
	switch t.kind {
	case 'p':
		return t.text == "(" || t.text == "," || t.text == "["
	case 'o':
		return comparisonOps[t.text]
	case 'w':
		return leftEnds[t.text]
	}
	return false
}

var comparisonOps = setOf("=", "<", ">", "<=", ">=", "<>", "!=")

var leftEnds = setOf("select", "where", "and", "or", "not", "when", "then", "else", "on",
	"having", "case", "distinct", "all", "by")

// fromEnds are the words that end a FROM list at their own level.
var fromEnds = setOf("where", "group", "having", "window", "order", "limit", "offset", "fetch",
	"union", "intersect", "except", "for", "select")

// skipParens returns the index after the parenthesis that closes the one at i.
func skipParens(toks []token, i int) int {
	depth := 0
	for ; i < len(toks); i++ {
		switch toks[i].text {
		case "(":
			depth++
		case ")":
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return i
}

// planNames are the plan's fields that hold names, not expressions.
var planNames = setOf("Node Type", "Strategy", "Partial Mode", "Parent Relationship", "Subplan Name",
	"Relation Name", "Schema", "Alias", "Index Name", "Join Type", "Scan Direction", "Command", "Sort Method",
	"Operation", "CTE Name", "Function Name", "Async Capable", "Inner Unique", "Single Copy",
	"Sort Space Type", "Workers Planned", "Parallel Aware")

// guardPlan holds Postgres' plan of the statement to the allow-list: every
// expression it shows, every function a scan runs, and no foreign or custom
// scan.
func guardPlan(raw []byte, r reach) string {
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return "Postgres' plan of the statement could not be read, so it is not run."
	}
	var walk func(v any) string
	walk = func(v any) string {
		switch v := v.(type) {
		case map[string]any:
			if node, _ := v["Node Type"].(string); node == "Foreign Scan" || node == "Custom Scan" {
				return "A " + strings.ToLower(node) + " reaches outside this database, and is not run here."
			} else if node == "Recursive Union" {
				return "WITH RECURSIVE is not run here."
			} else if node == "Values Scan" {
				// Postgres prints no expression of a VALUES list of several
				// rows: what it would run could not be checked here.
				return "A VALUES list of several rows is not run here."
			}
			if rel, _ := v["Relation Name"].(string); refusedRelations[rel] {
				return rel + " holds the roles' passwords or another server's, and is not read here."
			} else if r.relations[rel] {
				return rel + " runs a function of this database's own when it is read, and is not read here."
			}
			if fn, ok := v["Function Name"].(string); ok {
				schema, _ := v["Schema"].(string)
				if (schema != "" && schema != "pg_catalog") || !allowedFunctions[fn] || r.functions[fn] {
					return "The function " + fn + " is not one this route runs."
				}
			}
			for k, field := range v {
				if planNames[k] {
					continue
				}
				if msg := walk(field); msg != "" {
					return msg
				}
			}
		case []any:
			for _, field := range v {
				if msg := walk(field); msg != "" {
					return msg
				}
			}
		case string:
			toks, err := lex(v)
			if err != nil {
				return "Postgres' plan of the statement could not be read, so it is not run."
			}
			return guardCalls(toks, r, true)
		}
		return ""
	}
	return walk(doc)
}

// wrapped is the statement as it runs: inside a query that stops at its row
// ceiling, so Postgres stops rather than the console reading on. The line
// breaks keep a closing line comment from swallowing the parenthesis.
func wrapped(statement string) string {
	s := strings.TrimRight(statement, " \t\r\n\f;")
	return fmt.Sprintf("%s%s\n) AS kubetower_statement LIMIT %d", wrapHead, s, MaxResultRows+1)
}

// wrapHead opens the wrapping query; wrapOffset is its length in characters,
// which Postgres counts an error's position from.
const wrapHead = "SELECT * FROM (\n"

var wrapOffset = len(wrapHead)
