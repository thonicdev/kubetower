package metrics

import (
	"context"
	"fmt"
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

func TestTheZoneQueryTakesTheTopInPrometheus(t *testing.T) {
	prom := healthyDNS()
	readDNS(t, prom, DNSSpan15m, dnsPods)
	var zq string
	for _, q := range prom.queries() {
		if strings.Contains(q, "label_replace(") {
			if zq != "" {
				t.Fatalf("two zone queries:\n%s\n%s", zq, q)
			}
			zq = q
		}
	}
	if zq == "" {
		t.Fatal("no zone query was asked")
	}
	top := fmt.Sprintf("topk(%d, sum by (zone) (rate(coredns_dns_requests_total{", DNSMaxZones)
	if n := strings.Count(zq, top); n != 3 {
		t.Errorf("the top is taken %d times, want 3 (queries, answers, p99):\n%s", n, zq)
	}
	if n := strings.Count(zq, "and on (zone) topk("); n != 2 {
		t.Errorf("answers and p99 are narrowed to the top %d times, want 2:\n%s", n, zq)
	}
	for _, part := range []string{`"kt", "qps"`, `"kt", "answers"`, `"kt", "p99"`, `"kt", "zones"`,
		`count(sum by (zone) (rate(coredns_dns_requests_total{`} {
		if !strings.Contains(zq, part) {
			t.Errorf("the zone query lacks %s:\n%s", part, zq)
		}
	}
	// Every metric it reads carries the pods' selector: the top three times, answers, p99 and the count.
	if n := strings.Count(zq, `{namespace="kube-system",instance=~`); n != 6 {
		t.Errorf("the selector is carried %d times, want 6:\n%s", n, zq)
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
	prom.rules = append([]dnsRule{{`sum by (instance) (rate(coredns_dns_requests_total`, strings.Join(perPod, ",")}}, prom.rules...)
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
