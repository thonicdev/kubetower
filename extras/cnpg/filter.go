package cnpg

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

// A table's rows, narrowed: filters on its columns and one column to sort
// by, sent in the page's body. A column is named as the catalog names it and
// reaches the statement only quoted; a value is only ever a bound parameter,
// cast to the column's type as the catalog spells it, or compared as text for
// `contains` and `starts`. A narrowed read follows an offset (page.go).

// The ceilings on a narrowing.
const (
	// maxFilters is how many filters one read holds.
	maxFilters = 10
	// maxFilterValue bounds one filter's value, in bytes.
	maxFilterValue = 1024
)

// CodeBadFilter: a filter names no column of the table, or its value does
// not read as its column's type.
const CodeBadFilter = "bad_filter"

// filterAsk is one filter as the page sends it.
type filterAsk struct {
	Column string `json:"column"`
	// Op is eq, ne, lt, gt, le, ge, contains, starts, null or notnull.
	Op    string `json:"op"`
	Value string `json:"value,omitempty"`
}

// sortAsk is the column to sort by, "" for the table's own order.
type sortAsk struct {
	Column string `json:"column,omitempty"`
	Desc   bool   `json:"desc,omitempty"`
}

// comparisons are the operators that compare the column with a value of its
// own type.
var comparisons = map[string]string{"eq": "=", "ne": "<>", "lt": "<", "gt": ">", "le": "<=", "ge": ">="}

// checkNarrowing refuses a narrowing before anything is opened: too many
// filters, an unknown operator, a name or a value past its bounds.
func checkNarrowing(filters []filterAsk, sort sortAsk) error {
	if len(filters) > maxFilters {
		return errors.New("more filters than this console sends")
	}
	for _, f := range filters {
		if !nameFits(f.Column) {
			return errors.New("a filter does not name a column")
		}
		switch _, compares := comparisons[f.Op]; {
		case compares, f.Op == "contains", f.Op == "starts":
		case f.Op == "null", f.Op == "notnull":
			if f.Value != "" {
				return errors.New("a null filter carries no value")
			}
		default:
			return errors.New("a filter's operator is not one this console sends")
		}
		if len(f.Value) > maxFilterValue || !utf8.ValidString(f.Value) || strings.ContainsRune(f.Value, 0) {
			return errors.New("a filter's value is longer than this console sends")
		}
	}
	if sort.Column != "" && !nameFits(sort.Column) {
		return errors.New("the sort does not name a column")
	}
	return nil
}

func nameFits(name string) bool {
	return name != "" && len(name) <= maxIdentifier && utf8.ValidString(name) && !strings.ContainsRune(name, 0)
}

// narrowed is a narrowing turned into SQL: its WHERE and ORDER BY clauses
// (either may be ""), and the WHERE's parameters.
type narrowed struct {
	where, order string
	args         []string
}

// narrowing builds the clauses for the table from, whose columns' types the
// catalog gave (types, by name). A column the catalog does not name is
// refused. The order ends on the primary key, else the ctid where the
// relation has one, so that an offset walks the same rows twice the same way.
func narrowing(from string, types map[string]string, filters []filterAsk, sort sortAsk, keys []keyColumn, relkind string) (narrowed, error) {
	var n narrowed
	var where []string
	for _, f := range filters {
		typ, ok := types[f.Column]
		if !ok {
			return n, &sqlProblem{http.StatusBadRequest, CodeBadFilter, "The table has no column " + f.Column + "."}
		}
		col := from + "." + quoteIdent(f.Column)
		param := func(v string) string {
			n.args = append(n.args, v)
			return "$" + strconv.Itoa(len(n.args))
		}
		switch f.Op {
		case "null":
			where = append(where, col+" IS NULL")
		case "notnull":
			where = append(where, col+" IS NOT NULL")
		case "contains":
			where = append(where, "("+col+")::text ILIKE "+param("%"+escapeLike(f.Value)+"%"))
		case "starts":
			where = append(where, "("+col+")::text ILIKE "+param(escapeLike(f.Value)+"%"))
		default:
			// The type is the catalog's own spelling, never the request's.
			where = append(where, col+" "+comparisons[f.Op]+" "+param(f.Value)+"::"+typ)
		}
	}
	if len(where) > 0 {
		n.where = " WHERE " + strings.Join(where, " AND ")
	}
	var order []string
	if sort.Column != "" {
		if _, ok := types[sort.Column]; !ok {
			return n, &sqlProblem{http.StatusBadRequest, CodeBadFilter, "The table has no column " + sort.Column + "."}
		}
		dir := " ASC NULLS LAST"
		if sort.Desc {
			dir = " DESC NULLS LAST"
		}
		order = append(order, from+"."+quoteIdent(sort.Column)+dir)
	}
	switch {
	case len(keys) > 0:
		for _, k := range keys {
			order = append(order, from+"."+quoteIdent(k.name))
		}
	case relkind == "r" || relkind == "m":
		order = append(order, from+".ctid")
	}
	if len(order) > 0 {
		n.order = " ORDER BY " + strings.Join(order, ", ")
	}
	return n, nil
}

// escapeLike makes a value match itself in a LIKE pattern, its `\`, `%` and
// `_` escaped with Postgres' default escape character.
func escapeLike(v string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(v)
}

// narrowedStatement is one page of a narrowed read: MaxRows + 1 rows past
// the cursor's offset.
func narrowedStatement(exprs []string, from string, n narrowed, c pageCursor) (string, []string) {
	statement := sqlRowsPrefix + strings.Join(exprs, ", ") + " FROM " + from + n.where + n.order + sqlRowsSuffix
	if c.Start > 0 {
		statement += " OFFSET " + strconv.Itoa(c.Start)
	}
	return statement, n.args
}
