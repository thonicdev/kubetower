package metrics

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// The zone queries on a real Prometheus: 200 zones on 2 CoreDNS pods, 13 600
// series, 40 zones busy, 100 that tie at the cut and 60 with no query. Off by
// default, because it runs a container, held to 1 GB of memory:
//
//	KT_DNS_PROMETHEUS=prom/prometheus:latest go test ./internal/metrics/ -run ZonesOnARealPrometheus -v
//
// The samples are written as a block, so nothing is scraped and nobody waits.
func TestZonesOnARealPrometheus(t *testing.T) {
	image := os.Getenv("KT_DNS_PROMETHEUS")
	if image == "" {
		t.Skip("set KT_DNS_PROMETHEUS to a Prometheus image to run this")
	}
	if exec.Command("docker", "image", "inspect", image).Run() != nil {
		if out, err := exec.Command("docker", "pull", image).CombinedOutput(); err != nil {
			t.Skipf("%s is not here and could not be pulled: %v\n%s", image, err, out)
		}
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	const zones = 200
	write := func(name string, content []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("samples.om", zoneSamples(zones, time.Now()))
	write("prometheus.yml", []byte("global: {}\n"))

	docker := func(args ...string) string {
		var stderr bytes.Buffer
		cmd := exec.Command("docker", args...)
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("docker %s: %v\n%s", args[0], err, stderr.String())
		}
		return strings.TrimSpace(string(out))
	}
	// The name is known before the container is, so it is removed whatever fails;
	// where the test itself is killed, it ends after ten minutes.
	name := fmt.Sprintf("kt-dns-zones-%d-%d", os.Getpid(), time.Now().UnixNano())
	t.Cleanup(func() {
		if out, err := exec.Command("docker", "rm", "-f", name).CombinedOutput(); err != nil && !strings.Contains(string(out), "No such container") {
			t.Errorf("the container %s may be left behind: %v\n%s", name, err, out)
		}
	})
	docker("run", "-d", "--rm", "--name", name, "--memory=1g", "--memory-swap=1g", "-p", "127.0.0.1::9090", "-v", dir+":/in:ro",
		"--entrypoint", "/bin/sh", image, "-c", "promtool tsdb create-blocks-from openmetrics /in/samples.om /prometheus && "+
			"exec timeout 600 prometheus --config.file=/in/prometheus.yml --storage.tsdb.path=/prometheus")
	prom := &realProm{base: "http://" + docker("port", name, "9090/tcp")}
	for ready := time.Now().Add(time.Minute); ; time.Sleep(500 * time.Millisecond) {
		if _, err := prom.Query(t.Context(), "", "vector(1)"); err == nil {
			break
		} else if time.Now().After(ready) {
			logs, _ := exec.Command("docker", "logs", name).CombinedOutput()
			t.Fatalf("Prometheus is not ready: %v\n%s", err, logs)
		}
	}
	prom.costs = nil

	pods := []DNSPodRef{{Name: "coredns-0", IP: "10.244.0.10"}, {Name: "coredns-1", IP: "10.244.0.11"}}
	first := readDNS(t, prom, DNSSpan15m, pods)
	costs := prom.costs
	if first.State != WindowRead || first.Partial != "" || len(first.Zones) != DNSMaxZones || first.ZonesLeftOut != zones-DNSMaxZones {
		t.Fatalf("state %s, partial %q, %d zones, %d left out, failed %q", first.State, first.Partial, len(first.Zones),
			first.ZonesLeftOut, first.ZonesFailed)
	}
	for i, z := range first.Zones {
		if !z.HasShares || !z.HasLatency || z.ServFail == 0 {
			t.Errorf("%s was kept without its figures: %+v", z.Zone, z)
		}
		if i >= 40 && z.Zone != fmt.Sprintf("z%03d.example.internal.", i) {
			t.Errorf("zone %d is %s: a tie is not broken by name", i, z.Zone)
		}
	}
	names := func(zones []DNSZone) (out []string) {
		for _, z := range zones {
			out = append(out, z.Zone)
		}
		return out
	}
	for range 5 {
		if again := readDNS(t, prom, DNSSpan15m, pods); !slices.Equal(names(again.Zones), names(first.Zones)) {
			t.Fatalf("another read keeps\n%v\nnot\n%v", names(again.Zones), names(first.Zones))
		}
	}
	for _, c := range costs {
		t.Logf("%7.1f ms %8d samples, %7d at once  %s", c.ms, c.samples, c.peak, c.ql[:min(len(c.ql), 90)])
	}
}

// zonesBefore covers the 15 minutes read and the rate window of its first point.
const zonesBefore = 1200

// zoneSamples is CoreDNS's metrics for n zones on two pods, a sample every 15 s
// from zonesBefore seconds before now to an hour after, in OpenMetrics.
func zoneSamples(n int, now time.Time) []byte {
	buckets := []string{"0.00025", "0.0005", "0.001", "0.002", "0.004", "0.008", "0.016", "0.032", "0.064", "0.128",
		"0.256", "0.512", "1.024", "2.048", "4.096", "+Inf"}
	perSecond := func(zone int) int {
		switch {
		case zone < 40:
			return 240 - zone
		case zone < 140:
			return 4
		}
		return 0
	}
	var out bytes.Buffer
	family := func(name, typ, suffix string, series func(each func(labels string, share float64))) {
		fmt.Fprintf(&out, "# TYPE %s %s\n", name, typ)
		for zone := range n {
			for pod := range 2 {
				series(func(labels string, share float64) {
					for at := -zonesBefore; at <= 3600; at += 15 {
						fmt.Fprintf(&out, "%s%s{namespace=\"kube-system\",instance=\"10.244.0.%d:9153\",server=\"dns://:53\",zone=\"z%03d.example.internal.\",%s} %g %d\n",
							name, suffix, 10+pod, zone, labels, float64(perSecond(zone)*(at+zonesBefore))*share, now.Unix()+int64(at))
					}
				})
			}
		}
	}
	family("coredns_dns_requests", "counter", "_total", func(each func(string, float64)) {
		for _, kind := range []string{"A", "AAAA", "HTTPS", "other"} {
			for _, proto := range []string{"udp", "tcp"} {
				each(fmt.Sprintf(`family="1",proto=%q,type=%q`, proto, kind), 0.125)
			}
		}
	})
	family("coredns_dns_responses", "counter", "_total", func(each func(string, float64)) {
		for _, plugin := range []string{"forward", "cache"} {
			for code, share := range map[string]float64{"NOERROR": 0.25, "NXDOMAIN": 0.125, "SERVFAIL": 0.0625, "REFUSED": 0.0625, "FORMERR": 0} {
				each(fmt.Sprintf(`plugin=%q,rcode=%q`, plugin, code), share)
			}
		}
	})
	family("coredns_dns_request_duration_seconds", "histogram", "_bucket", func(each func(string, float64)) {
		for i, le := range buckets {
			each(fmt.Sprintf(`le=%q`, le), float64(i+1)/float64(len(buckets)))
		}
	})
	out.WriteString("# EOF\n")
	return out.Bytes()
}

// realProm asks a Prometheus over HTTP, and keeps what each question cost it.
type realProm struct {
	base  string
	mu    sync.Mutex
	costs []promCost
}

type promCost struct {
	ql            string
	ms            float64
	samples, peak int
}

func (p *realProm) ask(ctx context.Context, path, promQL string, params url.Values) ([]byte, error) {
	params.Set("query", promQL)
	params.Set("stats", "all")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+path+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	var got struct {
		Data struct {
			Stats struct {
				Timings struct {
					ExecTotalTime float64 `json:"execTotalTime"`
				} `json:"timings"`
				Samples struct {
					Total int `json:"totalQueryableSamples"`
					Peak  int `json:"peakSamples"`
				} `json:"samples"`
			} `json:"stats"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		return nil, fmt.Errorf("%s: %w", res.Status, err)
	}
	stats := got.Data.Stats
	p.mu.Lock()
	p.costs = append(p.costs, promCost{promQL, stats.Timings.ExecTotalTime * 1000, stats.Samples.Total, stats.Samples.Peak})
	p.mu.Unlock()
	return body, nil
}

func (p *realProm) Query(ctx context.Context, _, promQL string) ([]byte, error) {
	return p.ask(ctx, "/api/v1/query", promQL, url.Values{})
}

func (p *realProm) QueryRange(ctx context.Context, _, promQL string, start, end time.Time, step time.Duration) ([]byte, error) {
	return p.ask(ctx, "/api/v1/query_range", promQL, url.Values{"start": {start.Format(time.RFC3339)},
		"end": {end.Format(time.RFC3339)}, "step": {step.String()}})
}
