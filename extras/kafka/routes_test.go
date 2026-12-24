package kafka

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"github.com/thonicdev/kubetower/extension"
)

func TestTheOverviewOpensNoTunnel(t *testing.T) {
	h := strimzi(3, []string{"", "", ""})
	paused := kafkaDoc("shop", "asleep", nil, map[string]any{"conditions": []any{condition("Ready"), condition("ReconciliationPaused")}})
	broken := kafkaDoc("shop", "broken", nil, map[string]any{"conditions": []any{
		map[string]any{"type": "NotReady", "status": "True", "message": "no storage"},
		map[string]any{"type": "Warning", "status": "True", "message": "old version"}}})
	h.objects["kafkas"] = append(h.objects["kafkas"], paused, broken, kafkaDoc("shop", "new", nil, nil))
	out := decode[Overview](t, serve(h, http.MethodGet, "/", ""))
	want := []struct {
		name   string
		health Health
	}{{"broken", HealthNotReady}, {"new", HealthUnknown}, {"asleep", HealthPaused}, {"demo", HealthReady}}
	for i, w := range want {
		if out.Clusters[i].Name != w.name || out.Clusters[i].Health != w.health {
			t.Errorf("%d is %s %s, want %s %s", i, out.Clusters[i].Name, out.Clusters[i].Health, w.name, w.health)
		}
	}
	if b := out.Clusters[0]; b.Reason != "no storage" || len(b.Warnings) != 1 {
		t.Errorf("broken says %q %v", b.Reason, b.Warnings)
	}
	if n := out.Clusters[3].Brokers; n == nil || *n != 3 {
		t.Errorf("demo has %v brokers", n)
	}
	h.listErr["kafkanodepools"] = extension.ErrDenied
	out = decode[Overview](t, serve(h, http.MethodGet, "/", ""))
	if out.Clusters[3].Brokers != nil || out.Pools.State != "refused" {
		t.Errorf("unread pools count %v brokers, %s", out.Clusters[3].Brokers, out.Pools.State)
	}
	if len(h.opened) != 0 {
		t.Errorf("opened %v", h.opened)
	}
}

// Not installed, not readable, not told and empty are four answers.
func TestAbsentRefusedFailedAndEmptyAreFourAnswers(t *testing.T) {
	h := strimzi(0, nil)
	h.reg.served = nil
	refusedWith(t, serve(h, http.MethodGet, "/", ""), http.StatusNotFound, CodeKindUnknown)

	h = strimzi(0, nil)
	h.listErr["kafkas"] = extension.ErrDenied
	refusedWith(t, serve(h, http.MethodGet, "/", ""), http.StatusForbidden, CodeListForbidden)

	h = strimzi(0, nil)
	h.reg.err = errors.New("discovery timed out")
	refusedWith(t, serve(h, http.MethodGet, "/", ""), http.StatusBadGateway, CodeCatalogueUnreadable)

	h = strimzi(0, nil)
	h.objects["kafkas"] = nil
	if out := decode[Overview](t, serve(h, http.MethodGet, "/", "")); out.Clusters == nil || len(out.Clusters) != 0 {
		t.Errorf("an empty cluster answered %v", out.Clusters)
	}
	refusedWith(t, serve(h, http.MethodGet, demo, ""), http.StatusNotFound, CodeNotFound)
}

func TestWhatStopsTheBrokersFromBeingAsked(t *testing.T) {
	ask := func(h extension.Host) func(int, string) {
		return func(status int, code string) {
			t.Helper()
			refusedWith(t, serve(h, http.MethodPost, demo+"/brokers", ""), status, code)
		}
	}
	h := strimzi(2, []string{"127.0.0.1:1", "127.0.0.1:1"})
	ask(h)(http.StatusBadGateway, CodeUnreachable)

	h = strimzi(2, []string{"", ""})
	h.refuse["demo-main-0"] = extension.ErrReadOnly
	ask(h)(http.StatusForbidden, CodeReadOnly)
	if len(h.opened) != 1 {
		t.Errorf("a read-only cluster was asked for %d tunnels, want 1", len(h.opened))
	}

	h = strimzi(1, []string{""})
	h.refuse["demo-main-0"] = extension.ErrDenied
	ask(h)(http.StatusForbidden, CodeTunnelForbidden)

	h = strimzi(1, []string{""})
	h.objects["pods"] = nil
	ask(h)(http.StatusConflict, CodeNoBroker)

	h = strimzi(1, []string{""})
	h.objects["kafkas"][0] = kafkaDoc("shop", "demo", []any{listener("scram", 9094, true, "scram-sha-512")}, nil)
	ask(h)(http.StatusConflict, CodeNoOpenListener)
	if len(h.opened) != 0 {
		t.Errorf("opened %v with no listener to use", h.opened)
	}
	ask(struct{ extension.Host }{strimzi(1, []string{""})})(http.StatusNotImplemented, CodeNoTunnel)
	for _, body := range []string{"", "{", `{"topic":""}`, `{"topic":"a b"}`, `{"topic":"../x"}`} {
		refusedWith(t, serve(strimzi(1, []string{""}), http.MethodPost, demo+"/topic", body), http.StatusBadRequest, CodeBadRequest)
	}
}

func TestATopicAndItsPartitions(t *testing.T) {
	g := openRig(t, 3)
	g.fill(t)
	state := readBrokers(t, g.host)
	leaders := 0
	for _, b := range state.Brokers {
		leaders += b.Leaders
		if !b.Registered || b.Disk == nil || b.Disk.Total == nil {
			t.Errorf("broker %d: %+v", b.ID, b)
		}
	}
	if leaders != 16 {
		t.Errorf("%d leaders for 16 partitions", leaders)
	}
	byName := map[string]Topic{}
	for _, x := range state.Topics {
		byName[x.Name] = x
	}
	if x := byName["orders"]; x.Bytes == nil || *x.Bytes == 0 || *x.Disk < *x.Bytes || x.Declared == nil || !x.Declared.Ready || x.Internal {
		t.Errorf("orders is %+v", x)
	}
	if x := byName["empty"]; x.Bytes == nil || *x.Bytes != 0 || x.Declared != nil {
		t.Errorf("empty is %+v", x)
	}
	if !byName["__consumer_offsets"].Internal {
		t.Error("the offsets topic is not said internal")
	}
	d := readOne(t, g.host, "orders")
	if d.PartitionCount != 14 || len(d.Partitions) != 14 || len(d.Config) == 0 || d.ConfigUnread != nil || len(d.Unread) != 0 {
		t.Fatalf("%d of %d partitions, %d settings, unread %v", len(d.Partitions), d.PartitionCount, len(d.Config), d.Unread)
	}
	for _, p := range d.Partitions {
		if p.Begin == nil || p.End == nil || *p.Begin != 0 || *p.End != 1 || p.Bytes == nil || *p.Bytes == 0 {
			t.Errorf("partition %+v", p)
		}
	}
}

// A sensitive setting is named and its value never leaves, even from a broker
// that sent it.
func TestASensitiveSettingHasNoValue(t *testing.T) {
	g := openRig(t, 1)
	g.fake.ControlKey(32, func(r kmsg.Request) (kmsg.Response, error, bool) {
		g.fake.KeepControl()
		resp := r.ResponseKind().(*kmsg.DescribeConfigsResponse)
		res := kmsg.NewDescribeConfigsResponseResource()
		for name, sensitive := range map[string]bool{"a.password": true, "retention.ms": false} {
			c := kmsg.NewDescribeConfigsResponseResourceConfig()
			c.Name, c.Value, c.IsSensitive = name, kmsg.StringPtr("marker-"+name), sensitive
			res.Configs = append(res.Configs, c)
		}
		resp.Resources = append(resp.Resources, res)
		return resp, nil, true
	})
	rec := serve(g.host, http.MethodPost, demo+"/topic", `{"topic":"orders"}`)
	if body := rec.Body.String(); strings.Contains(body, "marker-a.password") || !strings.Contains(body, "marker-retention.ms") || !strings.Contains(body, "a.password") {
		t.Errorf("answered %s", body)
	}
}

func TestTheListenerChosenAsksForNothing(t *testing.T) {
	tlsOpen := Listener{Name: "tls", Port: 9093, Type: "internal", TLS: true, authorities: []string{"x"}}
	outside := Listener{Name: "out", Port: 9094, Type: "loadbalancer"}
	unchecked := Listener{Name: "bare", Port: 9095, Type: "internal", TLS: true}
	scram := Listener{Name: "scram", Port: 9096, Type: "internal", Auth: "scram-sha-512"}
	for want, list := range map[string][]Listener{
		"tls": {scram, outside, unchecked, tlsOpen}, "bare": {outside, unchecked}, "out": {scram, outside}, "": {scram},
	} {
		got := ""
		if l := openListener(list); l != nil {
			got = l.Name
		}
		if got != want {
			t.Errorf("chose %q, want %q", got, want)
		}
	}
}

// authority is a certificate authority and a certificate it signed for names.
func authority(t *testing.T, names ...string) (string, tls.Certificate) {
	t.Helper()
	newKey := func() *ecdsa.PrivateKey {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	caKey, leafKey := newKey(), newKey()
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "ca"}, IsCA: true, BasicConstraintsValid: true,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageCertSign}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), DNSNames: names, NotBefore: ca.NotBefore, NotAfter: ca.NotAfter}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, ca, &leafKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	_ = pem.Encode(&out, &pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	return out.String(), tls.Certificate{Certificate: [][]byte{leafDER}, PrivateKey: leafKey}
}

// The authorities the status publishes check every broker by its own name; a
// certificate that does not pass is not read, and one that cannot be checked
// is said.
func TestTLSIsCheckedAgainstThePublishedAuthority(t *testing.T) {
	right := "demo-main-0.demo-kafka-brokers.shop.svc"
	ca, cert := authority(t, right)
	other, wrongName := authority(t, "demo-main-1.demo-kafka-brokers.shop.svc")
	for name, c := range map[string]struct {
		served    tls.Certificate
		published []any
		verified  bool
		refused   bool
	}{
		"checked":              {cert, []any{ca}, true, false},
		"none published":       {cert, nil, false, false},
		"another authority":    {cert, []any{other}, false, true},
		"another broker's one": {wrongName, []any{other}, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			g := openRig(t, 1, kfake.TLS(&tls.Config{Certificates: []tls.Certificate{c.served}}))
			g.host.objects["kafkas"][0] = kafkaDoc("shop", "demo", []any{listener("tls", 9093, true, "")},
				map[string]any{"listeners": []any{map[string]any{"name": "tls", "certificates": c.published}}})
			if c.refused {
				refusedWith(t, serve(g.host, http.MethodPost, demo+"/brokers", ""), http.StatusBadGateway, CodeUnreachable)
				return
			}
			if via := readBrokers(t, g.host).Via; !via.TLS || via.Verified != c.verified || via.Listener != "tls" {
				t.Errorf("came through %+v", via)
			}
		})
	}
}

func TestTheSuggestionCountsAndStaysQuiet(t *testing.T) {
	h := strimzi(0, nil)
	r := newRequest(t)
	if said, err := New().Suggest(r, h, "prod"); err != nil || said != "1 Kafka cluster run by Strimzi" {
		t.Errorf("suggested %q, %v", said, err)
	}
	h.reg.served = nil
	if said, err := New().Suggest(r, h, "prod"); err != nil || said != "" {
		t.Errorf("without Strimzi suggested %q, %v", said, err)
	}
}
