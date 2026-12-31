package metrics

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestReadDNSZones(t *testing.T) {
	got := readDNS(t, healthyDNS(), DNSSpan15m, dnsPods)
	if got.ZonesLeftOut != 0 || len(got.Zones) != 3 {
		t.Fatalf("zones = %+v, left out %d", got.Zones, got.ZonesLeftOut)
	}
	local, root, internal := got.Zones[0], got.Zones[1], got.Zones[2]
	// Busiest first.
	if local.Zone != "cluster.local." || root.Zone != "." || internal.Zone != "example.internal." {
		t.Fatalf("order = %s %s %s", local.Zone, root.Zone, internal.Zone)
	}
	if local.QPS != 125 || !local.HasShares || local.ServFail != 0.1 || !local.HasLatency || local.P99 != 0.002 {
		t.Errorf("cluster.local. = %+v", local)
	}
	// A NaN p99 is absent, never zero; no SERVFAIL is a share of 0.
	if root.HasLatency || !root.HasShares || root.ServFail != 0 {
		t.Errorf(". = %+v", root)
	}
	if internal.ServFail != 1 || internal.P99 != 1.9 {
		t.Errorf("example.internal. = %+v", internal)
	}
}

// zonesProm is a Prometheus with zones. It answers the first zone query in
// another order each time, as nothing promises one, and the second for the
// zones it names, or for all where it names none.
type zonesProm struct {
	*dnsProm
	qps  map[string]string
	turn atomic.Int64
}

func (p *zonesProm) Query(ctx context.Context, cluster, promQL string) ([]byte, error) {
	names := slices.Sorted(maps.Keys(p.qps))
	var rows []string
	switch {
	case strings.HasPrefix(promQL, "sum by (zone) ("):
		if p.turn.Add(1)%2 == 0 {
			slices.Reverse(names)
		}
		for _, z := range names {
			rows = append(rows, vec(fmt.Sprintf(`"zone":%q`, z), p.qps[z]))
		}
	case strings.HasPrefix(promQL, "label_replace("):
		only := regexp.MustCompile("")
		if named := zoneMatcher.FindStringSubmatch(promQL); named != nil {
			re, err := strconv.Unquote(named[1])
			if err != nil {
				return nil, err
			}
			only = regexp.MustCompile("^(?:" + re + ")$")
		}
		for _, z := range names {
			if !only.MatchString(z) {
				continue
			}
			zone := fmt.Sprintf(`"zone":%q`, z)
			rows = append(rows, vec(`"kt":"answers","rcode":"NOERROR",`+zone, "3"),
				vec(`"kt":"answers","rcode":"SERVFAIL",`+zone, "1"), vec(`"kt":"p99",`+zone, "0.004"))
		}
	default:
		return p.dnsProm.Query(ctx, cluster, promQL)
	}
	p.mu.Lock()
	p.asked = append(p.asked, promQL)
	p.mu.Unlock()
	return fmt.Appendf(nil, `{"status":"success","data":{"resultType":"vector","result":[%s]}}`, strings.Join(rows, ",")), nil
}

var zoneMatcher = regexp.MustCompile(`,zone=~("(?:[^"\\]|\\.)*")}`)

// withZones is a healthy CoreDNS with n zones, each with the figure qps gives.
func withZones(n int, qps func(i int) string) *zonesProm {
	p := &zonesProm{dnsProm: healthyDNS(), qps: map[string]string{}}
	for i := range n {
		p.qps[fmt.Sprintf("z%04d.example.", i)] = qps(i)
	}
	return p
}

func (p *zonesProm) zoneQueries() (out []string) {
	for _, q := range p.queries() {
		if strings.HasPrefix(q, "sum by (zone) (") || strings.HasPrefix(q, "label_replace(") {
			out = append(out, q)
		}
	}
	return out
}

func TestZonesAreCappedAtFiftyAndTheRestCounted(t *testing.T) {
	for _, c := range []struct{ there, zones, leftOut int }{{1, 1, 0}, {50, 50, 0}, {51, 50, 1}, {130, 50, 80}} {
		t.Run(strconv.Itoa(c.there), func(t *testing.T) {
			prom := withZones(c.there, func(i int) string { return strconv.Itoa(c.there - i) })
			got := readDNS(t, prom, DNSSpan1h, dnsPods)
			if len(got.Zones) != c.zones || got.ZonesLeftOut != c.leftOut {
				t.Fatalf("%d zones, %d left out; want %d and %d", len(got.Zones), got.ZonesLeftOut, c.zones, c.leftOut)
			}
			for i, z := range got.Zones {
				if z.Zone != fmt.Sprintf("z%04d.example.", i) {
					t.Fatalf("zone %d is %s: the busiest are not the ones kept", i, z.Zone)
				}
			}
			// The zones are named only where some are left out.
			if named := zoneMatcher.MatchString(prom.zoneQueries()[1]); named != (c.leftOut > 0) {
				t.Errorf("zones named in the second query: %v, with %d left out", named, c.leftOut)
			}
		})
	}
}

// Ten busy zones, and ninety that tie at the cut: two reads of the same figures
// keep the same zones whatever the order they came in, by name, and every zone
// kept has its three figures.
func TestZonesThatTieAtTheCutAreKeptByName(t *testing.T) {
	prom := withZones(100, func(i int) string {
		if i >= 90 {
			return "7"
		}
		return "1"
	})
	first := readDNS(t, prom, DNSSpan15m, dnsPods)
	second := readDNS(t, prom, DNSSpan15m, dnsPods)
	if !slices.Equal(first.Zones, second.Zones) {
		t.Fatalf("two reads of the same figures keep\n%v\nthen\n%v", first.Zones, second.Zones)
	}
	if len(first.Zones) != DNSMaxZones || first.ZonesLeftOut != 50 {
		t.Fatalf("%d zones, %d left out", len(first.Zones), first.ZonesLeftOut)
	}
	for i, z := range first.Zones {
		want := DNSZone{Zone: fmt.Sprintf("z%04d.example.", (i+90)%100), QPS: 1, ServFail: 0.25, P99: 0.004, HasShares: true, HasLatency: true}
		if i < 10 {
			want.QPS = 7
		}
		if z != want {
			t.Errorf("zone %d = %+v, want %+v", i, z, want)
		}
	}
}

// The door's ceilings, with many zones: 200 CoreDNS pods and 2 000 zones. The read stays under a
// second, carries the 50 busiest zones, and is small enough for the cache to
// keep, which also bounds the extra's answer.
func TestLoadManyZonesStayWithinTheDoorsCeilings(t *testing.T) {
	const pods, zones = 200, 2000
	var refs []DNSPodRef
	var perPod []string
	for i := range pods {
		ip := fmt.Sprintf("10.244.%d.%d", i/250, i%250+1)
		refs = append(refs, DNSPodRef{Name: fmt.Sprintf("coredns-%03d", i), Node: "n", IP: ip})
		perPod = append(perPod, vec(fmt.Sprintf(`"instance":"%s:9153"`, ip), "12"))
	}
	prom := withZones(zones, func(i int) string { return strconv.Itoa(zones - i) })
	prom.rules = append([]dnsRule{{`sum by (instance) (rate(coredns_dns_requests_total`, strings.Join(perPod, ",")}}, prom.rules...)
	body, err := prom.Query(context.Background(), "prod", dnsZoneLoadQuery("{}", "3m").ql)
	if err != nil || len(body) > maxPromResponse {
		t.Fatalf("every zone's queries per second is %d bytes (%v), over the %d the transport reads", len(body), err, maxPromResponse)
	}

	cache := NewDNSCache(nil)
	start := time.Now()
	got, err := cache.Read(context.Background(), prom, "prod", DNSSpan6h, "kube-system", refs)
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > time.Second {
		t.Fatalf("a read of %d zones took %v, want under a second", zones, took)
	}
	if got.State != WindowRead || len(got.Zones) != DNSMaxZones || got.ZonesLeftOut != zones-DNSMaxZones || len(got.Pods) != pods {
		t.Fatalf("state %s, %d zones, %d left out, %d pods", got.State, len(got.Zones), got.ZonesLeftOut, len(got.Pods))
	}
	size := dnsSize(got)
	without := got
	without.Zones = nil
	if size-dnsSize(without) < DNSMaxZones*96 {
		t.Errorf("the zones weigh %d bytes in the cache's count, want at least %d", size-dnsSize(without), DNSMaxZones*96)
	}
	if size > DNSCacheBytes || cache.Len() != 1 {
		t.Errorf("the answer weighs %d bytes (cache bound %d), kept %d", size, DNSCacheBytes, cache.Len())
	}
	t.Logf("%d pods, %d zones: %d bytes counted, read in %v", pods, zones, size, time.Since(start))
}

// The zone queries, whole: what they group by is the point, so a change to any
// grouping (p99 per pod rather than per zone, say) fails here.
func TestTheZoneQueriesAreExactly(t *testing.T) {
	sel := `{namespace="kube-system",instance=~"(10\\.244\\.0\\.7):[0-9]+"}`
	if got, want := dnsZoneLoadQuery(sel, "3m").ql, `sum by (zone) (rate(coredns_dns_requests_total`+sel+`[3m]))`; got != want {
		t.Errorf("first query\n got %s\nwant %s", got, want)
	}
	figures := func(sel string) string {
		return `label_replace(sum by (zone, rcode) (rate(coredns_dns_responses_total` + sel + `[3m])), "kt", "answers", "zone", "(.*)")` +
			` or label_replace(histogram_quantile(0.99, sum by (le, zone) (rate(coredns_dns_request_duration_seconds_bucket` +
			sel + `[3m]))), "kt", "p99", "zone", "(.*)")`
	}
	// A name is matched as it is written: its dots, and a quote in it.
	zones := []DNSZone{{Zone: "."}, {Zone: `a"b.example.`}}
	if got, want := dnsZoneFiguresQuery(sel, "3m", zones, true).ql, figures(sel); got != want {
		t.Errorf("second query, every zone\n got %s\nwant %s", got, want)
	}
	named := strings.TrimSuffix(sel, "}") + `,zone=~"\\.|a\"b\\.example\\."}`
	if got, want := dnsZoneFiguresQuery(sel, "3m", zones, false).ql, figures(named); got != want {
		t.Errorf("second query, some zones\n got %s\nwant %s", got, want)
	}
}

// A zone query that failed while the others read is said, not drawn as a
// cluster with no zones.
func TestOnlyAFailedZoneQueryIsAFailureNotAnEmptyList(t *testing.T) {
	for _, which := range []string{"sum by (zone) (", "label_replace("} {
		prom := healthyDNS()
		prom.err = func(q string) error {
			if strings.HasPrefix(q, which) {
				return errors.New("query timed out")
			}
			return nil
		}
		got := readDNS(t, prom, DNSSpan15m, dnsPods)
		if got.State != WindowRead || len(got.Zones) != 0 || got.ZonesLeftOut != 0 || got.ZonesFailed != "query timed out" {
			t.Fatalf("%s: state %s, zones %+v, left out %d, failed %q", which, got.State, got.Zones, got.ZonesLeftOut, got.ZonesFailed)
		}
	}
	if ok := readDNS(t, healthyDNS(), DNSSpan15m, dnsPods); ok.ZonesFailed != "" {
		t.Errorf("a read zone query is not a failure: %q", ok.ZonesFailed)
	}
	empty := healthyDNS()
	empty.rules[0].rows = ""
	if none := readDNS(t, empty, DNSSpan15m, dnsPods); none.ZonesFailed != "" || len(none.Zones) != 0 {
		t.Errorf("no zones is not a failure: %+v, %q", none.Zones, none.ZonesFailed)
	}
}

// What the cache keeps of a read is the zones kept, not every zone there was:
// its bound is a count, and holds only if the count is what the heap holds.
func TestTheCacheHoldsNoMoreThanItCountsWithManyZones(t *testing.T) {
	const zones = 2000
	cache := NewDNSCache(nil)
	held := func() int64 {
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc)
	}
	before := held()
	for i := range DNSCacheEntries {
		prom := withZones(zones, func(i int) string { return strconv.Itoa(zones - i) })
		if _, err := cache.Read(t.Context(), prom, "prod", DNSSpan15m, fmt.Sprintf("dns-%d", i), dnsPods); err != nil {
			t.Fatal(err)
		}
	}
	got := held() - before
	if cache.Len() != DNSCacheEntries {
		t.Fatalf("%d reads kept, want %d", cache.Len(), DNSCacheEntries)
	}
	if got > DNSCacheBytes {
		t.Errorf("%d reads hold %d bytes, over the bound of %d", cache.Len(), got, DNSCacheBytes)
	}
	t.Logf("%d reads of %d zones hold %d bytes", cache.Len(), zones, got)
	runtime.KeepAlive(cache)
}

// A zone with no answers has no share, rather than 0 %; one with no figure is
// not a zone; and one seen first by the second query is nobody's figures.
func TestAZoneKeepsOnlyItsOwnFigures(t *testing.T) {
	prom := &dnsProm{rules: []dnsRule{
		{`sum by (zone) (rate(`, strings.Join([]string{
			vec(`"zone":"a.example."`, "9"), vec(`"zone":"silent.example."`, "5"), vec(`"zone":"nan.example."`, "NaN")}, ",")},
		{`label_replace(`, strings.Join([]string{
			vec(`"kt":"answers","zone":"a.example.","rcode":"NOERROR"`, "9"),
			vec(`"kt":"answers","zone":"new.example.","rcode":"SERVFAIL"`, "9"),
			vec(`"kt":"p99","zone":"new.example."`, "3"),
			vec(`"kt":"p99","zone":"silent.example."`, "0.004")}, ",")},
	}}
	got := readDNS(t, prom, DNSSpan15m, dnsPods)
	want := []DNSZone{{Zone: "a.example.", QPS: 9, HasShares: true}, {Zone: "silent.example.", QPS: 5, P99: 0.004, HasLatency: true}}
	if !slices.Equal(got.Zones, want) || got.ZonesLeftOut != 0 {
		t.Errorf("zones\n got %+v, %d left out\nwant %+v", got.Zones, got.ZonesLeftOut, want)
	}
}

// crowdProm counts how many queries are asked at once.
type crowdProm struct {
	*dnsProm
	now, most atomic.Int64
}

func (p *crowdProm) enter() func() {
	n := p.now.Add(1)
	for most := p.most.Load(); n > most && !p.most.CompareAndSwap(most, n); most = p.most.Load() {
	}
	return func() { p.now.Add(-1) }
}

func (p *crowdProm) Query(ctx context.Context, cluster, promQL string) ([]byte, error) {
	defer p.enter()()
	return p.dnsProm.Query(ctx, cluster, promQL)
}

func (p *crowdProm) QueryRange(ctx context.Context, cluster, promQL string, start, end time.Time, step time.Duration) ([]byte, error) {
	defer p.enter()()
	return p.dnsProm.QueryRange(ctx, cluster, promQL, start, end, step)
}

// The two queries of the zones hold one place among those in flight. Each query
// lasts long enough for a fifth to be seen beside the four.
func TestTheZonesTakeOnePlaceAmongTheQueriesInFlight(t *testing.T) {
	prom := &crowdProm{dnsProm: healthyDNS()}
	prom.delay = 20 * time.Millisecond
	readDNS(t, prom, DNSSpan15m, dnsPods)
	if most := prom.most.Load(); most != dnsParallel {
		t.Errorf("%d queries at once, want %d", most, dnsParallel)
	}
}
