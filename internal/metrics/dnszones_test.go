package metrics

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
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

// manyZones answers the zone query with n zones, the busiest first by name,
// as a Prometheus that did not take the top would: the cap has to hold here.
func manyZones(n, counted int) string {
	var rows []string
	for i := range n {
		zone := fmt.Sprintf(`"zone":"z%04d.example."`, i)
		rows = append(rows,
			vec(`"kt":"qps",`+zone, fmt.Sprint(n-i)),
			vec(`"kt":"answers","rcode":"NOERROR",`+zone, fmt.Sprint(n-i)),
			vec(`"kt":"answers","rcode":"NXDOMAIN",`+zone, "1"),
			vec(`"kt":"answers","rcode":"SERVFAIL",`+zone, "1"),
			vec(`"kt":"answers","rcode":"REFUSED",`+zone, "0"),
			vec(`"kt":"answers","rcode":"FORMERR",`+zone, "0"),
			vec(`"kt":"p99",`+zone, "0.004"))
	}
	if counted > 0 {
		rows = append(rows, vec(`"kt":"zones"`, fmt.Sprint(counted)))
	}
	return strings.Join(rows, ",")
}

func TestZonesAreCappedAtFiftyAndTheRestCounted(t *testing.T) {
	for _, c := range []struct {
		name           string
		rows, counted  int
		zones, leftOut int
	}{
		{"fifty", 50, 50, 50, 0},
		{"fifty-one", 51, 51, 50, 1},
		{"Prometheus took the top and counted the rest", 50, 130, 50, 80},
		{"Prometheus did not take the top", 120, 120, 50, 70},
		{"no count", 120, 0, 50, 70},
	} {
		t.Run(c.name, func(t *testing.T) {
			prom := healthyDNS()
			prom.rules[0].rows = manyZones(c.rows, c.counted)
			got := readDNS(t, prom, DNSSpan1h, dnsPods)
			if len(got.Zones) != c.zones || got.ZonesLeftOut != c.leftOut {
				t.Fatalf("%d zones, %d left out; want %d and %d", len(got.Zones), got.ZonesLeftOut, c.zones, c.leftOut)
			}
			// The busiest are the ones kept.
			if got.Zones[0].Zone != "z0000.example." || got.Zones[49].Zone != "z0049.example." {
				t.Errorf("kept %s .. %s", got.Zones[0].Zone, got.Zones[49].Zone)
			}
		})
	}
}

func TestTheZoneQueryTakesTheTopInPrometheusThenAsksThoseZonesOnly(t *testing.T) {
	prom := healthyDNS()
	readDNS(t, prom, DNSSpan15m, dnsPods)
	var rank, detail string
	for _, q := range prom.queries() {
		switch {
		case strings.Contains(q, `"kt", "qps"`):
			if rank != "" {
				t.Fatalf("two ranking queries:\n%s\n%s", rank, q)
			}
			rank = q
		case strings.Contains(q, `"kt", "answers"`):
			if detail != "" {
				t.Fatalf("two detail queries:\n%s\n%s", detail, q)
			}
			detail = q
		}
	}
	if rank == "" || detail == "" {
		t.Fatalf("ranking %q, detail %q: both are asked", rank, detail)
	}
	// The ranking: the top once, taken in Prometheus, and the count.
	top := fmt.Sprintf("topk(%d, sum by (zone) (rate(coredns_dns_requests_total{", DNSMaxZones)
	if n := strings.Count(rank, "topk("); n != 1 || !strings.Contains(rank, top) {
		t.Errorf("the ranking takes the top %d times, want once as %s:\n%s", n, top, rank)
	}
	for _, part := range []string{`"kt", "zones"`, `count(sum by (zone) (rate(coredns_dns_requests_total{`} {
		if !strings.Contains(rank, part) {
			t.Errorf("the ranking lacks %s:\n%s", part, rank)
		}
	}
	if strings.Contains(rank, `"kt", "answers"`) || strings.Contains(rank, `"kt", "p99"`) {
		t.Errorf("the ranking asks the answers or the p99 itself:\n%s", rank)
	}
	// The detail: no top of its own, the ranked zones by name, escaped.
	if strings.Contains(detail, "topk(") || !strings.Contains(detail, `"kt", "p99"`) {
		t.Errorf("the detail is not the answers and p99 of named zones:\n%s", detail)
	}
	zones := `zone=~"cluster\\.local\\.|\\.|example\\.internal\\."`
	if n := strings.Count(detail, zones); n != 2 {
		t.Errorf("the detail names the ranked zones %d times, want 2 (answers, p99) as %s:\n%s", n, zones, detail)
	}
	// Every metric either reads carries the pods' selector: the top and the
	// count, then the answers and the p99.
	for name, q := range map[string]string{"ranking": rank, "detail": detail} {
		if n := strings.Count(q, `{namespace="kube-system",instance=~`); n != 2 {
			t.Errorf("the %s carries the selector %d times, want 2:\n%s", name, n, q)
		}
	}
}

// Sixty zones tied at 0 QPS, answered whole and in another order on each run,
// as a Prometheus picking among ties may: the read keeps the same 50, the
// name breaking the tie, asks the detail of exactly those, and draws each
// with its SERVFAIL share and its p99.
func TestTiedZonesAreKeptWholeAndTheSameOnEveryRun(t *testing.T) {
	const tied = 60
	var detailRows []string
	for i := range tied {
		zone := fmt.Sprintf(`"zone":"z%04d.example."`, i)
		detailRows = append(detailRows,
			vec(`"kt":"answers","rcode":"NOERROR",`+zone, "3"),
			vec(`"kt":"answers","rcode":"SERVFAIL",`+zone, "1"),
			vec(`"kt":"p99",`+zone, "0.004"))
	}
	var first []string
	for run := range 3 {
		order := rand.Perm(tied)
		rankRows := []string{vec(`"kt":"zones"`, fmt.Sprint(tied))}
		for _, i := range order {
			rankRows = append(rankRows, vec(fmt.Sprintf(`"kt":"qps","zone":"z%04d.example."`, i), "0"))
		}
		prom := healthyDNS()
		prom.rules = append([]dnsRule{
			{`"kt", "qps"`, strings.Join(rankRows, ",")},
			{`"kt", "answers"`, strings.Join(detailRows, ",")},
		}, prom.rules...)
		got := readDNS(t, prom, DNSSpan15m, dnsPods)
		if len(got.Zones) != DNSMaxZones || got.ZonesLeftOut != tied-DNSMaxZones || got.ZonesFailed != "" {
			t.Fatalf("run %d: %d zones, %d left out, failed %q", run, len(got.Zones), got.ZonesLeftOut, got.ZonesFailed)
		}
		var names []string
		for _, z := range got.Zones {
			if !z.HasShares || z.ServFail != 0.25 || !z.HasLatency || z.P99 != 0.004 {
				t.Errorf("run %d: %s is not whole: %+v", run, z.Zone, z)
			}
			names = append(names, z.Zone)
		}
		if run == 0 {
			first = names
			if names[0] != "z0000.example." || names[DNSMaxZones-1] != "z0049.example." {
				t.Errorf("kept %s .. %s, want z0000 .. z0049", names[0], names[DNSMaxZones-1])
			}
		} else if strings.Join(names, " ") != strings.Join(first, " ") {
			t.Errorf("run %d kept other zones:\n%v\nthen\n%v", run, first, names)
		}
		for _, q := range prom.queries() {
			if !strings.Contains(q, `"kt", "answers"`) {
				continue
			}
			for i := range tied {
				name := fmt.Sprintf(`z%04d\\.example\\.`, i)
				if asked := strings.Contains(q, name); asked != (i < DNSMaxZones) {
					t.Errorf("run %d: the detail asks z%04d: %v", run, i, asked)
				}
			}
		}
	}
}

// The detail failing is the zones' failure too: none is drawn without its
// answers and p99, and the read says one query more could not be read.
func TestAFailedZoneDetailIsAFailureNotHalfAZone(t *testing.T) {
	prom := healthyDNS()
	prom.err = func(q string) error {
		if strings.Contains(q, `"kt", "answers"`) {
			return errors.New("query timed out")
		}
		return nil
	}
	got := readDNS(t, prom, DNSSpan15m, dnsPods)
	if got.State != WindowRead || len(got.Zones) != 0 || got.ZonesLeftOut != 0 || got.ZonesFailed != "query timed out" {
		t.Fatalf("state %s, zones %+v, left out %d, failed %q", got.State, got.Zones, got.ZonesLeftOut, got.ZonesFailed)
	}
	if !strings.Contains(got.Partial, "1 of 16 queries could not be read") {
		t.Errorf("partial %q", got.Partial)
	}
}

// The door's ceilings, with many zones: 200 CoreDNS pods and 2 000 zones
// answered whole by a Prometheus that took no top. The read stays under a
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
	prom := healthyDNS()
	prom.rules[0].rows = manyZones(zones, zones)
	// The detail names the 50 zones ranked: even a Prometheus that takes no
	// top applies a label matcher, so it answers those 50.
	prom.rules = append([]dnsRule{
		{`sum by (instance) (rate(coredns_dns_requests_total`, strings.Join(perPod, ",")},
		{`"kt", "answers"`, manyZones(DNSMaxZones, 0)},
	}, prom.rules...)
	if body := len(manyZones(zones, zones)); body > maxPromResponse {
		t.Fatalf("the fixture's zone answer is %d bytes, over the %d the transport reads", body, maxPromResponse)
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

// The zone queries, whole: what they group by is the point, so a change to
// any grouping (p99 per pod rather than per zone, say) fails here.
func TestTheZoneQueriesAreExactly(t *testing.T) {
	sel := `{namespace="kube-system",instance=~"(10\\.244\\.0\\.7):[0-9]+"}`
	req := `rate(coredns_dns_requests_total` + sel + `[3m])`
	want := `label_replace(topk(50, sum by (zone) (` + req + `)), "kt", "qps", "zone", "(.*)")` +
		` or label_replace(count(sum by (zone) (` + req + `)), "kt", "zones", "zone", "(.*)")`
	if got := dnsZoneQuery(sel, "3m").ql; got != want {
		t.Fatalf("zone query\n got %s\nwant %s", got, want)
	}
	named := `{namespace="kube-system",instance=~"(10\\.244\\.0\\.7):[0-9]+",zone=~"cluster\\.local\\.|\\."}`
	want = `label_replace(sum by (zone, rcode) (rate(coredns_dns_responses_total` + named + `[3m])), "kt", "answers", "zone", "(.*)")` +
		` or label_replace(histogram_quantile(0.99, sum by (le, zone) (rate(coredns_dns_request_duration_seconds_bucket` +
		named + `[3m]))), "kt", "p99", "zone", "(.*)")`
	if got := dnsZoneDetailQuery(sel, "3m", []DNSZone{{Zone: "cluster.local."}, {Zone: "."}}).ql; got != want {
		t.Fatalf("detail query\n got %s\nwant %s", got, want)
	}
}

// A zone query that failed while the others read is said, not drawn as a
// cluster with no zones.
func TestOnlyAFailedZoneQueryIsAFailureNotAnEmptyList(t *testing.T) {
	prom := healthyDNS()
	prom.err = func(q string) error {
		if strings.HasPrefix(q, "label_replace(") {
			return errors.New("query timed out")
		}
		return nil
	}
	got := readDNS(t, prom, DNSSpan15m, dnsPods)
	if got.State != WindowRead || len(got.Zones) != 0 || got.ZonesFailed != "query timed out" {
		t.Fatalf("state %s, zones %+v, failed %q", got.State, got.Zones, got.ZonesFailed)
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
