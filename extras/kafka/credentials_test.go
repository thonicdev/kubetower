package kafka

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"github.com/thonicdev/kubetower/extension"
)

const marker = "MARKER-7f3a9c"

func userDoc(name, auth string, spec map[string]any) map[string]any {
	s := map[string]any{"authentication": map[string]any{"type": auth}}
	for k, v := range spec {
		s[k] = v
	}
	return map[string]any{"metadata": map[string]any{"namespace": "shop", "name": name, "labels": map[string]any{labelCluster: "demo"}},
		"spec": s, "status": map[string]any{"secret": name, "conditions": []any{condition("Ready")}}}
}

func brokerNames(n int) []string {
	out := []string{}
	for i := range n {
		out = append(out, fmt.Sprintf("demo-main-%d.demo-kafka-brokers.shop.svc", i))
	}
	return out
}

func published(name, ca string) map[string]any {
	return map[string]any{"kafkaVersion": "4.4.0", "listeners": []any{map[string]any{"name": name, "certificates": []any{ca}}}}
}

// openScram is a cluster whose one listener asks for a password, held by the
// KafkaUser reader.
func openScram(t *testing.T, n int, opts ...kfake.Opt) *rig {
	t.Helper()
	ca, cert := authority(t, brokerNames(n)...)
	g := openRig(t, n, append([]kfake.Opt{kfake.TLS(&tls.Config{Certificates: []tls.Certificate{cert}}), kfake.EnableSASL(),
		kfake.Superuser("SCRAM-SHA-512", "reader", marker)}, opts...)...)
	g.host.objects["kafkas"][0] = kafkaDoc("shop", "demo", []any{listener("scram", 9094, true, authScram)}, published("scram", ca))
	g.host.objects["kafkausers"] = []map[string]any{userDoc("reader", authScram, nil)}
	g.host.secrets = map[string]string{"shop/reader#password": marker}
	g.record()
	return g
}

// openCert is the same with a certificate.
func openCert(t *testing.T) *rig {
	t.Helper()
	ca, cert := authority(t, brokerNames(1)...)
	clients, client := authority(t, "reader")
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM([]byte(clients))
	g := openRig(t, 1, kfake.TLS(&tls.Config{Certificates: []tls.Certificate{cert}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool}))
	g.host.objects["kafkas"][0] = kafkaDoc("shop", "demo", []any{listener("mtls", 9093, true, authCert)}, published("mtls", ca))
	g.host.objects["kafkausers"] = []map[string]any{userDoc("reader", authCert, nil)}
	chain, private := pemOf(t, client)
	g.host.secrets = map[string]string{"shop/reader#user.crt": chain, "shop/reader#user.key": private}
	return g
}

func pemOf(t *testing.T, c tls.Certificate) (chain, private string) {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(c.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Certificate[0]})),
		string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

const asReader = `{"user":"reader"}`

// Every route reads as the user named, and the Secret is read once a request,
// however many brokers there are.
func TestEveryRouteReadsAsTheUser(t *testing.T) {
	g := openScram(t, 3)
	g.host.setting = "on"
	for _, c := range [][2]string{
		{"/brokers", asReader}, {"/groups", asReader}, {"/acls", asReader}, {"/topic", `{"topic":"orders","user":"reader"}`},
		{"/messages", `{"topic":"orders","from":"newest","user":"reader"}`},
	} {
		g.host.revealed, g.host.early = nil, nil
		rec := serve(g.host, http.MethodPost, demo+c[0], c[1])
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"via":{"listener":"scram","tls":true,"verified":true,"user":"reader"}`) {
			t.Errorf("%s answered %d %.300s", c[0], rec.Code, rec.Body)
		}
		if strings.Contains(rec.Body.String(), `"unread":{"`) {
			t.Errorf("%s left a broker unread: %.300s", c[0], rec.Body)
		}
		if !slices.Equal(g.host.revealed, []string{"shop/reader#password"}) || g.host.early != nil {
			t.Errorf("%s read %v, before a tunnel %v", c[0], g.host.revealed, g.host.early)
		}
	}
	refusedWith(t, serve(g.host, http.MethodPost, demo+"/group", `{"group":"nobody","user":"reader"}`), http.StatusNotFound, CodeNoSuchGroup)
	seen := g.received()
	for key := range seen {
		_, read := readOnly[key]
		if _, signs := toSignIn[key]; !read && !signs {
			t.Errorf("a broker received %s", kmsg.NameForKey(key))
		}
	}
	if seen[17] == 0 || seen[36] == 0 {
		t.Errorf("nobody signed in: %v", seen)
	}
}

func TestACertificateOpensItsListener(t *testing.T) {
	g := openCert(t)
	got := decode[State](t, serve(g.host, http.MethodPost, demo+"/brokers", asReader))
	if got.Via.User != "reader" || !got.Via.Verified || len(got.Topics) != 3 {
		t.Errorf("read %+v, %d topics", got.Via, len(got.Topics))
	}
	if !slices.Equal(g.host.revealed, []string{"shop/reader#user.crt", "shop/reader#user.key"}) || g.host.early != nil {
		t.Errorf("read %v, before a tunnel %v", g.host.revealed, g.host.early)
	}
	// One the brokers do not know the authority of.
	_, stranger := authority(t, "reader")
	chain, private := pemOf(t, stranger)
	g.host.secrets = map[string]string{"shop/reader#user.crt": chain, "shop/reader#user.key": private}
	refusedWith(t, serve(g.host, http.MethodPost, demo+"/brokers", asReader), http.StatusForbidden, CodeUserRefused)
}

// What keeps a user from being used, each by its name; and what was read of a
// Secret before it was known.
func TestAUserThatCannotBeUsed(t *testing.T) {
	never := []string(nil)
	once := []string{"shop/reader#password"}
	secret := func(name string) func(*rig) {
		return func(g *rig) {
			g.host.objects["kafkausers"][0]["status"].(map[string]any)["secret"] = name
		}
	}
	listens := func(name string, port int64, tls bool, auth string) func(*rig) {
		return func(g *rig) {
			g.host.objects["kafkas"][0]["spec"] = map[string]any{"kafka": map[string]any{"listeners": []any{listener(name, port, tls, auth)}}}
		}
	}
	for name, c := range map[string]struct {
		change func(*rig)
		body   string
		status int
		code   string
		says   string
		read   []string
	}{
		"no user named": {nil, "", 409, CodeUserNeeded, "", never},
		"not a name":    {nil, `{"user":"Reader/../x"}`, 400, CodeBadRequest, "", never},
		"no such user":  {nil, `{"user":"writer"}`, 404, CodeNoSuchUser, "writer", never},
		"another cluster's user": {func(g *rig) {
			g.host.objects["kafkausers"][0]["metadata"].(map[string]any)["labels"] = map[string]any{labelCluster: "other"}
		}, asReader, 404, CodeNoSuchUser, "reader", never},
		"users not readable":       {func(g *rig) { g.host.listErr["kafkausers"] = extension.ErrDenied }, asReader, 403, CodeUserUnread, "", never},
		"users not listed":         {func(g *rig) { g.host.listErr["kafkausers"] = errors.New("down") }, asReader, 502, CodeListFailed, "", never},
		"no user kind":             {func(g *rig) { g.host.reg.served = []string{ClusterKind, PoolKind} }, asReader, 404, CodeNoSuchUser, "", never},
		"another authentication":   {func(g *rig) { g.host.objects["kafkausers"][0] = userDoc("reader", authCert, nil) }, asReader, 409, CodeNoOpenListener, "reader fits no listener", never},
		"not encrypted":            {listens("scram", 9094, false, authScram), asReader, 409, CodeNoOpenListener, "scram is not encrypted", never},
		"not checked":              {func(g *rig) { g.host.objects["kafkas"][0]["status"] = map[string]any{} }, asReader, 409, CodeNoOpenListener, "scram has no certificate", never},
		"oauth":                    {listens("sso", 9094, true, "oauth"), "", 409, CodeNoOpenListener, "sso asks for an authentication", never},
		"the operator's port":      {listens("scram", 9091, true, authScram), asReader, 409, CodeNoOpenListener, "on a port of Kafka's own", never},
		"the operator's, open":     {listens("plain", 9090, false, ""), "", 409, CodeNoOpenListener, "on a port of Kafka's own", never},
		"no tunnel":                {func(g *rig) { g.host.refuse["demo-main-0"] = extension.ErrDenied }, asReader, 403, CodeTunnelForbidden, "", never},
		"a tunnel to another pod":  {func(g *rig) { g.host.astray = func(x *extension.Tunnel) { x.Pod = "demo-main-9" } }, asReader, 502, CodeTunnelFailed, "", never},
		"a tunnel that names none": {func(g *rig) { g.host.astray = func(x *extension.Tunnel) { x.PodKnown = false } }, asReader, 502, CodeTunnelFailed, "", never},
		"no Secret yet":            {secret(""), asReader, 409, CodeSecretBad, "reader", never},
		"another's Secret":         {secret("payments"), asReader, 403, CodeSecretBad, "shop/payments", never},
		"denied":                   {func(g *rig) { g.host.revealErr = extension.ErrRevealDenied }, asReader, 403, CodeSecretDenied, "shop/reader", once},
		"not reviewed":             {func(g *rig) { g.host.revealErr = extension.ErrRevealUnreviewed }, asReader, 503, CodeSecretUnsure, "shop/reader", once},
		"no Secret":                {func(g *rig) { g.host.revealErr = extension.ErrNoSuchSecret }, asReader, 404, CodeSecretBad, "shop/reader", once},
		"no key":                   {func(g *rig) { g.host.secrets = nil }, asReader, 502, CodeSecretBad, "no key password", once},
		"read failed":              {func(g *rig) { g.host.revealErr = errors.New("down " + marker) }, asReader, 502, CodeSecretFailed, "shop/reader", once},
		"empty":                    {func(g *rig) { g.host.secrets["shop/reader#password"] = "" }, asReader, 502, CodeSecretBad, "shop/reader", once},
		"wrong password":           {func(g *rig) { g.host.secrets["shop/reader#password"] = marker + "x" }, asReader, 403, CodeUserRefused, "reader", once},
	} {
		t.Run(name, func(t *testing.T) {
			g := openScram(t, 1)
			if c.change != nil {
				c.change(g)
			}
			rec := serve(g.host, http.MethodPost, demo+"/brokers", c.body)
			refusedWith(t, rec, c.status, c.code)
			if !strings.Contains(rec.Body.String(), c.says) || strings.Contains(rec.Body.String(), marker) {
				t.Errorf("said %s", rec.Body)
			}
			if !slices.Equal(g.host.revealed, c.read) || g.host.early != nil {
				t.Errorf("read %v, before a tunnel %v", g.host.revealed, g.host.early)
			}
		})
	}
}

// What one broker refuses, or the cluster, the next would too: it is not asked,
// and a wrong password is not tried on each of them.
func TestARefusedUserIsTriedOnce(t *testing.T) {
	for name, change := range map[string]func(*rig){
		"denied":         func(g *rig) { g.host.revealErr = extension.ErrRevealDenied },
		"wrong password": func(g *rig) { g.host.secrets["shop/reader#password"] = "x" },
	} {
		g := openScram(t, 3)
		change(g)
		if rec := serve(g.host, http.MethodPost, demo+"/brokers", asReader); rec.Code != http.StatusForbidden || len(g.host.opened) != 1 {
			t.Errorf("%s: answered %d after %d tunnels", name, rec.Code, len(g.host.opened))
		}
	}
}

// A broker that cannot be signed in to, for a reason that is not the password:
// the user is not blamed, and nothing of the exchange is sent.
func TestABrokerThatTakesNoSignIn(t *testing.T) {
	announces := func(handshake int16) func(*testing.T) *rig {
		return func(t *testing.T) *rig {
			g := openScram(t, 1)
			g.fake.ControlKey(18, func(r kmsg.Request) (kmsg.Response, error, bool) {
				g.fake.KeepControl()
				resp := r.ResponseKind().(*kmsg.ApiVersionsResponse)
				add := func(key, most int16) {
					a := kmsg.NewApiVersionsResponseApiKey()
					a.ApiKey, a.MaxVersion = key, most
					resp.ApiKeys = append(resp.ApiKeys, a)
				}
				for key := range readOnly {
					add(key, 12)
				}
				if handshake >= 0 {
					add(17, handshake)
				}
				return resp, nil, true
			})
			return g
		}
	}
	for name, c := range map[string]struct {
		open func(*testing.T) *rig
		says string
	}{
		"no handshake":  {announces(-1), "offers no way to sign in"},
		"the first one": {announces(0), "offers no way to sign in"},
		"a certificate wanted": {func(t *testing.T) *rig {
			ca, cert := authority(t, brokerNames(1)...)
			g := openScram(t, 1, kfake.TLS(&tls.Config{Certificates: []tls.Certificate{cert}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: x509.NewCertPool()}))
			g.host.objects["kafkas"][0]["status"] = published("scram", ca)
			return g
		}, "refused the TLS connection"},
	} {
		g := c.open(t)
		rec := serve(g.host, http.MethodPost, demo+"/brokers", asReader)
		refusedWith(t, rec, http.StatusBadGateway, CodeKafkaRefused)
		if !strings.Contains(rec.Body.String(), c.says) || strings.Contains(rec.Body.String(), "reader") {
			t.Errorf("%s: said %s", name, rec.Body)
		}
		if n := g.received()[36]; n != 0 {
			t.Errorf("%s: %d messages of the exchange were sent", name, n)
		}
	}
}

// A user may be called anything, one of the operator's Secrets included.
func TestTheOperatorsSecretsAreNeverRead(t *testing.T) {
	for _, name := range []string{"demo-clients-ca", "demo-clients-ca-cert", "demo-cluster-ca", "demo-cluster-ca-cert", "demo-cluster-operator-certs",
		"demo-entity-user-operator-certs", "demo-entity-topic-operator-certs", "demo-kafka-brokers", "demo-kafka-exporter-certs", "demo-cruise-control-certs"} {
		for _, auth := range []string{authScram, authCert} {
			if got, p := secretOf("shop", User{Name: name, Auth: auth, secret: name}); p == nil {
				t.Errorf("the Secret %q would be read", got)
			}
		}
	}
	for secret, name := range map[string]string{"reader": "reader", "kafka-reader": "reader"} {
		if got, p := secretOf("shop", User{Name: name, secret: secret}); p != nil || got != secret {
			t.Errorf("%s is not read: %v", secret, p)
		}
	}
}

// Every user that fits a listener is offered, and no Secret is read to tell
// which of them the person may use.
func TestTheUsersThatFitAreOffered(t *testing.T) {
	g := openScram(t, 1)
	unready := userDoc("audit", authScram, nil)
	unready["status"] = map[string]any{}
	other := userDoc("elsewhere", authScram, nil)
	other["metadata"].(map[string]any)["labels"] = map[string]any{labelCluster: "other"}
	g.host.objects["kafkausers"] = append(g.host.objects["kafkausers"], unready, other, userDoc("mirror", authCert, nil), userDoc("nobody", "", nil))
	g.host.revealErr = extension.ErrRevealDenied
	read := func() Cluster { return decode[Cluster](t, serve(g.host, http.MethodGet, demo, "")) }
	got := []string{}
	for _, u := range read().Users {
		got = append(got, fmt.Sprintf("%s %s %v", u.Name, u.Listener, u.Ready))
	}
	if !slices.Equal(got, []string{"audit scram false", "reader scram true"}) || g.host.revealed != nil {
		t.Errorf("offered %q, read %v", got, g.host.revealed)
	}
	g.host.listErr["kafkausers"] = extension.ErrDenied
	if d := read(); d.UserRead.State != "refused" || d.Users == nil {
		t.Errorf("refused: %+v", d)
	}
	g.host.objects["kafkas"][0]["spec"] = map[string]any{"kafka": map[string]any{"listeners": []any{listener("plain", 9092, false, "")}}}
	if d := read(); d.UserRead.State != "absent" || d.Users == nil {
		t.Errorf("not asked for: %+v", d)
	}
}

// A listener open to anyone is used without a user, and with the user named
// where one is.
func TestAnOpenListenerNeedsNoUser(t *testing.T) {
	g := openScram(t, 1)
	list := []any{listener("scram", 9094, true, authScram), listener("tls", 9095, true, "")}
	g.host.objects["kafkas"][0]["spec"] = map[string]any{"kafka": map[string]any{"listeners": list}}
	d := decode[Cluster](t, serve(g.host, http.MethodGet, demo, ""))
	if d.Listener == nil || d.Listener.Name != "tls" {
		t.Errorf("reads through %+v", d.Listener)
	}
	if got := decode[State](t, serve(g.host, http.MethodPost, demo+"/brokers", asReader)); got.Via.Listener != "scram" {
		t.Errorf("reads through %+v", got.Via)
	}
}

// A marker is in the password and in the private key, and nothing a request
// answers or logs holds it, whatever fails.
func TestCredentialsAreSaidNowhere(t *testing.T) {
	var logged bytes.Buffer
	before, writer := slog.Default(), log.Writer()
	log.SetOutput(&logged)
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(before); log.SetOutput(writer) })

	// answers makes the broker say these in every sign-in, in place of its own;
	// an empty one is its own.
	answers := func(g *rig, said ...string) {
		i := 0
		g.fake.ControlKey(36, func(r kmsg.Request) (kmsg.Response, error, bool) {
			g.fake.KeepControl()
			next := said[i%len(said)]
			if i++; next == "" {
				return nil, nil, false
			}
			resp := r.ResponseKind().(*kmsg.SASLAuthenticateResponse)
			resp.SASLAuthBytes = []byte(next)
			return resp, nil, true
		})
	}
	// refuses makes it repeat what it is sent as why it refuses, the proof of
	// the password included.
	refuses := func(code int16) func() *rig {
		return func() *rig {
			g := openScram(t, 1)
			i := 0
			g.fake.ControlKey(36, func(r kmsg.Request) (kmsg.Response, error, bool) {
				g.fake.KeepControl()
				if i++; i%2 == 1 {
					return nil, nil, false
				}
				resp := r.ResponseKind().(*kmsg.SASLAuthenticateResponse)
				resp.ErrorCode, resp.ErrorMessage = code, kmsg.StringPtr(marker+" "+string(r.(*kmsg.SASLAuthenticateRequest).SASLAuthBytes))
				return resp, nil, true
			})
			return g
		}
	}
	key := func(value string) func() *rig {
		return func() *rig {
			g := openCert(t)
			g.host.secrets["shop/reader#user.key"] = value
			return g
		}
	}
	password := func(value string) func() *rig {
		return func() *rig {
			g := openScram(t, 1)
			g.host.secrets["shop/reader#password"] = value
			return g
		}
	}
	for name, open := range map[string]func() *rig{
		"taken":                        password(marker),
		"wrong":                        password(marker + "\n"),
		"not text":                     password(marker + "\x00\xff,="),
		"a key that is no key":         key(marker),
		"a key of another kind":        key("-----BEGIN " + marker + "-----\nAAAA\n-----END " + marker + "-----\n"),
		"a key that does not parse":    key("-----BEGIN PRIVATE KEY-----\n" + marker + "\n-----END PRIVATE KEY-----\n"),
		"a broker that says rubbish":   func() *rig { g := openScram(t, 1); answers(g, marker); return g },
		"a broker that is not one":     func() *rig { g := openScram(t, 1); answers(g, "", "v=AAAA"); return g },
		"a broker that gives a reason": func() *rig { g := openScram(t, 1); answers(g, "", "e="+marker); return g },
		"refused, with the exchange":   refuses(kerr.SaslAuthenticationFailed.Code),
		"refused for another reason":   refuses(kerr.IllegalSaslState.Code),
		"refused with an unknown code": refuses(9999),
	} {
		g := open()
		for _, path := range []string{"/brokers", "/groups", "/acls"} {
			rec := serve(g.host, http.MethodPost, demo+path, asReader)
			body := rec.Body.String() + fmt.Sprint(rec.Header())
			if (rec.Code == http.StatusOK) != (name == "taken") {
				t.Errorf("%s: %s answered %d %s", name, path, rec.Code, body)
			}
			for _, not := range []string{marker, "signature", "PEM", "nonce", "BEGIN", ",p=", "c=biws"} {
				if strings.Contains(body, not) && name != "taken" || strings.Contains(body, marker) {
					t.Errorf("%s: %s said %q: %s", name, path, not, body)
				}
			}
		}
	}
	if strings.Contains(logged.String(), marker) {
		t.Errorf("logged %s", logged.String())
	}
}

// The requests of an authentication pass only where there is a password.
func TestSigningInIsForWhoHasAPassword(t *testing.T) {
	for _, key := range []int16{17, 36} {
		req := kmsg.RequestForKey(key)
		req.SetVersion(1)
		raw := kmsg.NewRequestFormatter(kmsg.FormatterClientID("x")).AppendRequest(nil, req, 7)
		if allowed(raw, true) != nil || allowed(raw, false) == nil {
			t.Errorf("request %d: %v with a password, %v without", key, allowed(raw, true), allowed(raw, false))
		}
	}
	req := kmsg.RequestForKey(17)
	req.SetVersion(0)
	if allowed(kmsg.NewRequestFormatter().AppendRequest(nil, req, 7), true) == nil {
		t.Error("a handshake with no header after it passed")
	}
}
