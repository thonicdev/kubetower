package resources

import (
	"net/netip"
	"sort"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Matcher is the search box and the filter control, applied to rows.
//
// The search matches, case-insensitively by substring, the name, what the row
// shows, and label keys and values (what an operator selects on). Three
// exclusions:
//
//   - A Numeric column's text is not searched: `m` would match every CPU cell,
//     and a live figure would make rows flicker in and out of a filtered list.
//     Its Hint still is, since a hint holds words the number hides (a node's
//     taints).
//   - The namespace is not searched: it has a control of its own, and the box
//     must not widen what that control narrowed.
//   - A key Kubernetes stamps on every object of a kind (stampedKeys: a
//     controller's on its pods, a Node's, a Namespace's) is not searched by its
//     name; its value still is.
//
// A filter is a column and a value, equal rather than contained (a link to
// node `ip-10-0-1-7` must not include `ip-10-0-1-70`), case-insensitively. It
// arrives as its own repeatable `filter` parameter, `<column title>:<value>`,
// not as a grammar in the box. Only a Filterable column can be filtered; a
// filter on any other column narrows nothing and is not echoed (Applied).
// Values of one column are OR-ed, columns are AND-ed, and filters apply on
// top of the search.
//
// An address typed in the box (#491), IPv4 or IPv6, is compared rather than
// contained: on a kind that has addresses (carried), a row matches when one of
// its addresses equals it, so `10.0.1.7` does not find `10.0.1.70`. A range in
// CIDR notation matches every address inside it. Every address of the object
// is compared, not only those a cell draws, and nothing else is: not the name,
// not a cell, not a tooltip, whose text may hold an address of something else
// (a node's, a selector's). On a kind with no addresses, an address is
// searched as words, as before. The start of an address (`10.244.1.`) also
// finds the objects with an address starting with it, any of them, not only
// those a cell draws (#628). Anything that is not an address is searched as
// words, and a workload's or a pod's images are among them, in full. An image
// is also compared written out in full, registry, `library/` and tag included,
// so `nginx:1.27` and `docker.io/library/nginx:1.27` find each other (#627);
// a pod is also found by the digest each container runs, from its status,
// when the box reads as a digest (digestOf) and only then.
//
// The values offered per column (Offered) come from the rows the search and
// every *other* column's filters leave, so a second value of an OR can still
// be chosen.
//
// internal/customresources uses this matcher too, so the box behaves the same
// on CRDs.
type Matcher struct {
	needle string
	// skip is the Namespace column's index, or -1. Found by title, so a CRD's
	// printer columns are covered too.
	skip int
	// numeric marks the columns whose text is a figure. Parallel to the column
	// list rather than to the cells, which can be shorter.
	numeric []bool
	// titles and filterable are what WithFilters resolves a filter against.
	titles     []string
	filterable []bool
	// wanted is the filters, by column index: a set of lowered values, any one
	// of which the cell may equal. Every column in it has to be satisfied.
	wanted map[int]map[string]bool
	// applied is the same filters as they will be echoed, in the order given.
	applied []Applied
	// within is a selection of several namespaces, or nil. See Within.
	within map[string]bool
	// address is the box read as an address range when it holds an address
	// (a single one is a range of one) and isAddress says it does.
	address   netip.Prefix
	isAddress bool
	// partial is the box when it is the start of an address and not a whole
	// one (`10.244.1.`, `fd00:10:`): see partialAddress.
	partial bool
	// image is the box read as an image reference (imageReference, with no
	// default tag), or "" when it holds no `/`, `:` or `@` or is not one.
	image string
	// digest and digestRef are the box read as a digest (digestOf): the
	// digest a pod's status must carry, and the reference typed before an
	// `@`, if any, that one of its images must be.
	digest, digestRef string
}

// Filter is one value of the list's `filter` parameter: a column, by its title,
// and a value that column's cell must equal.
type Filter struct {
	Column string
	Value  string
}

// ParseFilter reads one `filter` parameter, `<column title>:<value>`.
//
// Split at the first colon: a title never holds one and a value may. Spaces
// around either half are trimmed. No colon or an empty half is not a filter.
func ParseFilter(raw string) (Filter, bool) {
	column, value, found := strings.Cut(raw, ":")
	column, value = strings.TrimSpace(column), strings.TrimSpace(value)
	if !found || column == "" || value == "" {
		return Filter{}, false
	}
	return Filter{Column: column, Value: value}, true
}

// Applied is a filter that narrowed this table, resolved to a column index:
// what a page echoes back, so a client draws a chip only for a filter that took
// effect.
type Applied struct {
	Column int
	Value  string
}

// NewMatcher reads the query and locates the namespace column once, rather
// than per row.
func NewMatcher(query string, columns []Column) Matcher {
	m := Matcher{
		needle:     strings.ToLower(strings.TrimSpace(query)),
		skip:       -1,
		numeric:    make([]bool, len(columns)),
		titles:     make([]string, len(columns)),
		filterable: make([]bool, len(columns)),
	}
	m.address, m.isAddress = addressOf(m.needle)
	m.partial = !m.isAddress && partialAddress(m.needle)
	if strings.ContainsAny(m.needle, "/:@") && !m.isAddress {
		m.image = imageReference(m.needle, false)
	}
	m.digestRef, m.digest = digestOf(m.needle)
	for i, c := range columns {
		m.numeric[i] = c.Numeric
		m.titles[i] = c.Title
		m.filterable[i] = c.Filterable
		if m.skip < 0 && strings.EqualFold(c.Title, "Namespace") {
			m.skip = i
		}
	}
	return m
}

// Within narrows the matcher to a selection of namespaces, before anything is
// matched or offered. A selection of several namespaces is read as one list of
// the whole cluster, so narrowing first keeps the offered values to the rows
// actually listed.
//
// An empty selection is every namespace. A row with no namespace (a
// cluster-scoped kind) is in no selection.
func (m Matcher) Within(namespaces []string) Matcher {
	m.within = nil
	if len(namespaces) == 0 {
		return m
	}
	m.within = make(map[string]bool, len(namespaces))
	for _, name := range namespaces {
		m.within[name] = true
	}
	return m
}

// InScope reports whether a row in namespace is inside the selection Within
// was given. Asked before Keep, so a row outside it neither lists nor offers.
func (m Matcher) InScope(namespace string) bool {
	return m.within == nil || (namespace != "" && m.within[namespace])
}

// filters reports whether column i may be filtered. The namespace and figures
// never are, checked here too in case a descriptor got it wrong.
func (m Matcher) filters(i int) bool {
	return m.filterable[i] && i != m.skip && !m.numeric[i]
}

// WithFilters adds the filter control's choices to the search. A filter on a
// column that is not Filterable, or a repeat, is dropped and absent from
// Applied.
func (m Matcher) WithFilters(filters []Filter) Matcher {
	m.wanted, m.applied = nil, nil
	for _, f := range filters {
		at := -1
		for i, title := range m.titles {
			if m.filters(i) && strings.EqualFold(title, strings.TrimSpace(f.Column)) {
				at = i
				break
			}
		}
		value := strings.TrimSpace(f.Value)
		if at < 0 || value == "" {
			continue
		}
		if m.wanted == nil {
			m.wanted = map[int]map[string]bool{}
		}
		if m.wanted[at] == nil {
			m.wanted[at] = map[string]bool{}
		}
		if m.wanted[at][strings.ToLower(value)] {
			continue
		}
		m.wanted[at][strings.ToLower(value)] = true
		m.applied = append(m.applied, Applied{Column: at, Value: value})
	}
	return m
}

// Applied is the filters that narrow this table, in the order they were given.
func (m Matcher) Applied() []Applied { return m.applied }

// Offered is, per Filterable column, the values a filter control can offer:
// lowered value to the spelling first seen. Started by Offer, filled by Keep.
type Offered map[int]map[string]string

// Offer starts an Offered with an entry for every Filterable column, so a
// column whose rows were all filtered away reads as no values.
func (m Matcher) Offer() Offered {
	offered := Offered{}
	for i := range m.filterable {
		if m.filters(i) {
			offered[i] = map[string]string{}
		}
	}
	return offered
}

// Lists is every column's Values, keyed as Offered is.
func (o Offered) Lists() map[int][]string {
	out := make(map[int][]string, len(o))
	for column := range o {
		out[column] = o.Values(column)
	}
	return out
}

// Values is one column's offered values, sorted case-insensitively. Never nil
// for a column Offer started, so "no values" is an empty list on the wire.
func (o Offered) Values(column int) []string {
	seen, ok := o[column]
	if !ok {
		return nil
	}
	out := make([]string, 0, len(seen))
	for _, value := range seen {
		out = append(out, value)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i]), strings.ToLower(out[j])
		if a != b {
			return a < b
		}
		return out[i] < out[j]
	})
	return out
}

// Empty reports that nothing was typed or chosen, so a caller can skip
// matching.
func (m Matcher) Empty() bool { return m.needle == "" && len(m.wanted) == 0 }

// Match reports whether this row answers what was typed and what was chosen.
//
// cells may be shorter than the column list (a CRD builds only the columns it
// shows); a short row is not an error.
func (m Matcher) Match(name string, cells []Cell, labels map[string]string) bool {
	return m.Keep(name, cells, labels, nil)
}

// Keep is Match, and on the way it records into offered (when not nil) the
// values this row contributes to each Filterable column's menu: a row the
// search keeps offers its value of a column when every *other* column's filter
// accepts it, whatever that column's own filter says.
func (m Matcher) Keep(name string, cells []Cell, labels map[string]string, offered Offered) bool {
	return m.keep(name, cells, labels, carried{}, offered)
}

// carriedBy is what the object carries (see carried), read only when
// something was typed: an empty box searches nothing and needs none of it.
func (m Matcher) carriedBy(object metav1.Object) carried {
	if m.needle == "" {
		return carried{}
	}
	return carriedBy(object)
}

// keep is Keep with what the row's object carries (carriedBy), which only a
// built-in kind's list can read.
func (m Matcher) keep(name string, cells []Cell, labels map[string]string, with carried, offered Offered) bool {
	if !m.searched(name, cells, labels, with) {
		return false
	}
	misses, missed := 0, -1
	for column, values := range m.wanted {
		// A row without the filtered column does not match it.
		if column >= len(cells) || !values[strings.ToLower(strings.TrimSpace(cells[column].Text))] {
			misses++
			missed = column
		}
	}
	for column, seen := range offered {
		if column >= len(cells) || misses > 1 || (misses == 1 && missed != column) {
			continue
		}
		value := strings.TrimSpace(cells[column].Text)
		if _, ok := seen[strings.ToLower(value)]; !ok {
			seen[strings.ToLower(value)] = value
		}
	}
	return misses == 0
}

// searched is the box: an address against the object's addresses, or the
// words against the name, the cells, the labels and the images, each image
// also compared written out in full (imageReference).
func (m Matcher) searched(name string, cells []Cell, labels map[string]string, with carried) bool {
	if m.needle == "" {
		return true
	}
	if m.isAddress && with.addressed {
		return m.addressed(with.addresses)
	}
	// The start of an address finds every address the object carries that
	// starts with it, a second one or one no cell draws included; it is still
	// searched as words below (#628).
	if m.partial && with.addressed && m.startsAnAddress(with.addresses) {
		return true
	}
	if strings.Contains(strings.ToLower(name), m.needle) {
		return true
	}
	for _, image := range with.images {
		if strings.Contains(strings.ToLower(image), m.needle) {
			return true
		}
		// Both written out in full: `docker.io/library/nginx:1.27` finds
		// `nginx:1.27` and the reverse, and a digest finds the pod that runs it.
		if m.image != "" && strings.Contains(imageReference(image, true), m.image) {
			return true
		}
	}
	if m.digest != "" && m.runs(with) {
		return true
	}
	for i := range cells {
		if i == m.skip {
			continue
		}
		// A figure's text is not searched (see Matcher). A CRD may hand fewer
		// cells than columns, hence the bounds check.
		if !(i < len(m.numeric) && m.numeric[i]) &&
			strings.Contains(strings.ToLower(cells[i].Text), m.needle) {
			return true
		}
		// The hint always, numeric or not: a node's taints live there.
		if cells[i].Hint != "" && strings.Contains(strings.ToLower(cells[i].Hint), m.needle) {
			return true
		}
	}
	// A label's value and its key, except the keys Kubernetes stamps on every
	// object of a kind (stampedKeys): `pod-template-hash` holds a `p`,
	// an `m` and a `t`, so most first keystrokes would match the whole
	// cluster through a word nobody typed and nothing draws. `key=value` as
	// typed matches too, so a selector-shaped search still finds its row.
	pair := strings.Contains(m.needle, "=")
	for key, value := range labels {
		if strings.Contains(strings.ToLower(value), m.needle) {
			return true
		}
		if pair && strings.Contains(strings.ToLower(key+"="+value), m.needle) {
			return true
		}
		if !stampedKeys[key] && strings.Contains(strings.ToLower(key), m.needle) {
			return true
		}
	}
	return false
}

// runs reports whether a pod runs the digest typed: one of its statuses
// carries it, and, when a reference was typed before the `@`, one of its
// images, from its spec or its status, is that reference written out in full.
// `nginx:1.27@sha256:…` finds the pod whose spec says `nginx:1.27` and whose
// status says the digest.
func (m Matcher) runs(with carried) bool {
	found := false
	for _, image := range with.running {
		if strings.Contains(strings.ToLower(image), m.digest) {
			found = true
			break
		}
	}
	if !found || m.digestRef == "" {
		return found
	}
	ref := imageReference(m.digestRef, false)
	if ref == "" {
		return false
	}
	for _, image := range append(append([]string{}, with.images...), with.running...) {
		if full := imageReference(image, true); full != "" && strings.Contains(full, ref) {
			return true
		}
	}
	return false
}

// digestOf reads the box as a digest, and the reference typed before it: after
// an `@`, `sha256:` and a hexadecimal digit or more (`nginx:1.27@sha256:…`), or
// at least 12 of them; with no `@`, from `sha256:` on, or a box of at least 12
// hexadecimal digits and nothing else (a digest's start, as `crictl` and
// `docker images` shorten it). Anything else is no digest, so a pod's running
// digests are not searched: `db`, `docker` or `@d` must not find every pod
// through 64 characters no row draws.
func digestOf(needle string) (ref, digest string) {
	if before, after, found := strings.Cut(needle, "@"); found {
		if start, prefixed := strings.CutPrefix(after, "sha256:"); hexadecimal(start) && (prefixed || len(start) >= 12) {
			return before, after
		}
		return "", ""
	}
	if i := strings.Index(needle, "sha256:"); i >= 0 && len(needle) > i+len("sha256:") {
		return "", needle[i:]
	}
	if len(needle) >= 12 && hexadecimal(needle) {
		return "", needle
	}
	return "", ""
}

// hexadecimal reports whether s is lower-case hexadecimal digits, one at least.
func hexadecimal(s string) bool {
	return s != "" && strings.Trim(s, "0123456789abcdef") == ""
}

// addressed reports whether one of addresses is inside the range typed. An
// address the API wrote that does not parse (empty, a hostname) is none.
func (m Matcher) addressed(addresses []string) bool {
	for _, raw := range addresses {
		address, err := netip.ParseAddr(strings.TrimSpace(raw))
		if err != nil {
			continue
		}
		if m.address.Contains(address.Unmap()) {
			return true
		}
	}
	return false
}

// startsAnAddress reports whether one of addresses starts with the box, as the
// API wrote it or in its shortest form (`fd00:0:0::7` is also `fd00::7`).
func (m Matcher) startsAnAddress(addresses []string) bool {
	for _, raw := range addresses {
		written := strings.ToLower(strings.TrimSpace(raw))
		if written == "" {
			continue
		}
		if strings.HasPrefix(written, m.needle) {
			return true
		}
		if address, err := netip.ParseAddr(written); err == nil && strings.HasPrefix(address.Unmap().String(), m.needle) {
			return true
		}
	}
	return false
}

// partialAddress reports whether the box is how an address starts: digits and
// at least one dot (`10.244.1.`), or hexadecimal digits and at least one
// colon (`fd00:10:`). A bare number is not one: `10` is a word, and an
// address-only prefix match on it would find every 10.x object.
func partialAddress(needle string) bool {
	if needle == "" {
		return false
	}
	if strings.Contains(needle, ".") && strings.Trim(needle, "0123456789.") == "" {
		return true
	}
	return strings.Contains(needle, ":") && strings.Trim(needle, "0123456789abcdef:") == ""
}

// addressOf reads the box as an address range: `10.0.1.7` or `fd00::7` is a
// range of that one address, `10.0.0.0/16` or `fd00::/64` every address in it
// (host bits past the mask are dropped, as `10.0.1.7/16` means the /16). An
// IPv4 address written as IPv6 (`::ffff:10.0.1.7`) is the IPv4 one, and a zone
// is ignored. Anything else is not an address.
func addressOf(needle string) (netip.Prefix, bool) {
	if strings.Contains(needle, "/") {
		prefix, err := netip.ParsePrefix(needle)
		if err != nil {
			return netip.Prefix{}, false
		}
		if prefix.Addr().Is4In6() && prefix.Bits() >= 96 {
			prefix = netip.PrefixFrom(prefix.Addr().Unmap(), prefix.Bits()-96)
		}
		return prefix.Masked(), true
	}
	address, err := netip.ParseAddr(needle)
	if err != nil {
		return netip.Prefix{}, false
	}
	// PrefixFrom drops a zone.
	address = address.Unmap()
	return netip.PrefixFrom(address, address.BitLen()), true
}

// stampedKeys are the label keys Kubernetes writes itself on every object of
// a kind: a controller on what it makes (a Deployment's pods, a Job's pods),
// the kubelet and cloud provider on every Node, the API server on every
// Namespace. Their names say nothing an operator chose and are on nearly every
// row of their list, so a search matching them would return the whole list for
// one letter. Their values are still searched, and a selector still selects on
// them.
var stampedKeys = map[string]bool{
	// Workload controllers, on the pods and revisions they make.
	"pod-template-hash":                        true,
	"controller-revision-hash":                 true,
	"pod-template-generation":                  true,
	"statefulset.kubernetes.io/pod-name":       true,
	"apps.kubernetes.io/pod-index":             true,
	"controller-uid":                           true,
	"job-name":                                 true,
	"batch.kubernetes.io/controller-uid":       true,
	"batch.kubernetes.io/job-name":             true,
	"batch.kubernetes.io/job-completion-index": true,
	// The kubelet and the cloud provider, on every Node.
	"kubernetes.io/hostname":                   true,
	"kubernetes.io/os":                         true,
	"kubernetes.io/arch":                       true,
	"beta.kubernetes.io/os":                    true,
	"beta.kubernetes.io/arch":                  true,
	"node.kubernetes.io/instance-type":         true,
	"beta.kubernetes.io/instance-type":         true,
	"topology.kubernetes.io/region":            true,
	"topology.kubernetes.io/zone":              true,
	"failure-domain.beta.kubernetes.io/region": true,
	"failure-domain.beta.kubernetes.io/zone":   true,
	// The API server, on every Namespace.
	"kubernetes.io/metadata.name": true,
}
