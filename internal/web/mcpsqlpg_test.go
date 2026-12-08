package web

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/internal/audit"
)

// A statement of `kubetower mcp` that succeeds through the Postgres page's own
// statement route, behind the gate and the console's real extension host:
// the host reveals the application Secret for that route only (the one
// exception to an MCP session revealing nothing), the credential reaches
// Postgres, and the session reads the statement's result and never a value.

// fakePostgres is a Postgres server over TLS that takes a cleartext password
// and answers the statement route's queries by their text: just enough of the
// protocol for the console's client, and what it was sent recorded.
type fakePostgres struct {
	addr string

	mu       sync.Mutex
	user     string
	database string
	password string
	queries  []string
}

func (f *fakePostgres) sent() (user, database, password string, queries []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.user, f.database, f.password, append([]string(nil), f.queries...)
}

func startFakePostgres(t *testing.T) *fakePostgres {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "pg-rw.db.svc"},
		DNSNames: []string{"pg-rw.db.svc"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	f := &fakePostgres{addr: listener.Addr().String()}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go f.serve(conn, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
		}
	}()
	return f
}

// pgField is one column of the fake's answer: a name and a type OID.
type pgField struct {
	name string
	oid  uint32
}

// pgWire writes the server's side of the protocol, and reads the client's:
// a type byte, a length that counts itself, a payload. Written by hand so
// that only extras/cnpg links a Postgres package.
type pgWire struct {
	conn net.Conn
	out  []byte
}

func (w *pgWire) msg(kind byte, payload []byte) {
	w.out = append(w.out, kind)
	w.out = binary.BigEndian.AppendUint32(w.out, uint32(len(payload)+4))
	w.out = append(w.out, payload...)
}

func (w *pgWire) flush() bool {
	_, err := w.conn.Write(w.out)
	w.out = w.out[:0]
	return err == nil
}

// startup reads a message with no type byte: the first ones a client sends.
func (w *pgWire) startup() (code uint32, body []byte, err error) {
	var head [8]byte
	if _, err = io.ReadFull(w.conn, head[:]); err != nil {
		return 0, nil, err
	}
	body = make([]byte, binary.BigEndian.Uint32(head[:4])-8)
	_, err = io.ReadFull(w.conn, body)
	return binary.BigEndian.Uint32(head[4:]), body, err
}

func (w *pgWire) receive() (kind byte, body []byte, err error) {
	var head [5]byte
	if _, err = io.ReadFull(w.conn, head[:]); err != nil {
		return 0, nil, err
	}
	body = make([]byte, binary.BigEndian.Uint32(head[1:])-4)
	_, err = io.ReadFull(w.conn, body)
	return head[0], body, err
}

func cstring(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		return string(b[:i])
	}
	return string(b)
}

func (w *pgWire) ready() { w.msg('Z', []byte{'T'}) }

func (w *pgWire) complete(tag string) { w.msg('C', append([]byte(tag), 0)) }

func (w *pgWire) describe(cols []pgField) {
	if len(cols) == 0 {
		w.msg('n', nil)
		return
	}
	b := binary.BigEndian.AppendUint16(nil, uint16(len(cols)))
	for _, c := range cols {
		b = append(append(b, c.name...), 0)
		b = binary.BigEndian.AppendUint32(b, 0)
		b = binary.BigEndian.AppendUint16(b, 0)
		b = binary.BigEndian.AppendUint32(b, c.oid)
		b = binary.BigEndian.AppendUint16(b, 0xffff)
		b = binary.BigEndian.AppendUint32(b, 0xffffffff)
		b = binary.BigEndian.AppendUint16(b, 0)
	}
	w.msg('T', b)
}

func (w *pgWire) row(values [][]byte) {
	b := binary.BigEndian.AppendUint16(nil, uint16(len(values)))
	for _, v := range values {
		if v == nil {
			b = binary.BigEndian.AppendUint32(b, 0xffffffff)
			continue
		}
		b = binary.BigEndian.AppendUint32(b, uint32(len(v)))
		b = append(b, v...)
	}
	w.msg('D', b)
}

func (f *fakePostgres) serve(raw net.Conn, config *tls.Config) {
	defer raw.Close()
	if code, _, err := (&pgWire{conn: raw}).startup(); err != nil || code != 80877103 {
		return // not an SSLRequest
	}
	if _, err := raw.Write([]byte("S")); err != nil {
		return
	}
	w := &pgWire{conn: tls.Server(raw, config)}
	code, body, err := w.startup()
	if err != nil || code != 196608 {
		return
	}
	params := map[string]string{}
	for parts := bytes.Split(body, []byte{0}); len(parts) >= 2 && len(parts[0]) > 0; parts = parts[2:] {
		params[string(parts[0])] = string(parts[1])
	}
	w.msg('R', binary.BigEndian.AppendUint32(nil, 3)) // a cleartext password
	if !w.flush() {
		return
	}
	kind, body, err := w.receive()
	if err != nil || kind != 'p' {
		return
	}
	f.mu.Lock()
	f.user, f.database, f.password = params["user"], params["database"], cstring(body)
	f.mu.Unlock()
	w.msg('R', binary.BigEndian.AppendUint32(nil, 0))
	for _, p := range [][2]string{{"server_version", "16.4"}, {"client_encoding", "UTF8"}} {
		w.msg('S', append(append(append([]byte(p[0]), 0), p[1]...), 0))
	}
	w.msg('K', []byte{0, 0, 0, 1, 0, 0, 0, 1})
	w.msg('Z', []byte{'I'})
	if !w.flush() {
		return
	}
	var parsed string
	for {
		kind, body, err := w.receive()
		if err != nil {
			return
		}
		switch kind {
		case 'Q':
			query := cstring(body)
			f.record(query)
			w.complete(strings.Fields(query)[0])
			w.ready()
			if !w.flush() {
				return
			}
		case 'P':
			parsed = cstring(body[bytes.IndexByte(body, 0)+1:])
			f.record(parsed)
			w.msg('1', nil)
		case 'B':
			w.msg('2', nil)
		case 'D':
			cols, _, _ := answerTo(parsed)
			w.describe(cols)
		case 'E':
			_, rows, tag := answerTo(parsed)
			for _, r := range rows {
				w.row(r)
			}
			w.complete(tag)
		case 'S':
			w.ready()
			if !w.flush() {
				return
			}
		case 'X':
			return
		}
	}
}

func (f *fakePostgres) record(query string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queries = append(f.queries, query)
}

// answerTo is the fake's answer to one query, by its text: the role owns the
// database and holds nothing more, the server is PostgreSQL 16 and the
// database adds nothing, the transaction is read-only, and the statement
// `select id, title from orders` reads two rows of a sequential scan.
func answerTo(query string) ([]pgField, [][][]byte, string) {
	text := func(names ...string) []pgField {
		out := make([]pgField, len(names))
		for i, n := range names {
			out[i] = pgField{n, 25}
		}
		return out
	}
	row := func(values ...string) [][]byte {
		out := make([][]byte, len(values))
		for i, v := range values {
			out[i] = []byte(v)
		}
		return out
	}
	switch {
	case strings.Contains(query, "pg_get_userbyid(d.datdba)"):
		return text("owner", "dba", "privileged"), [][][]byte{row("true", "app", "false")}, "SELECT 1"
	case strings.HasPrefix(query, "WITH RECURSIVE written"):
		return text("k", "v"), [][][]byte{row("v", "160004")}, "SELECT 1"
	case strings.Contains(query, "current_setting('transaction_read_only')"):
		return text("ro"), [][][]byte{row("on")}, "SELECT 1"
	case strings.HasPrefix(query, "EXPLAIN"):
		return text("QUERY PLAN"), [][][]byte{row(`[{"Plan": {"Node Type": "Seq Scan", "Relation Name": "orders", ` +
			`"Schema": "public", "Alias": "orders", "Output": ["orders.id", "orders.title"]}}]`)}, "EXPLAIN"
	case strings.Contains(query, "FROM pg_type"):
		return text("oid", "name"), [][][]byte{row("20", "bigint"), row("25", "text")}, "SELECT 2"
	case strings.Contains(query, "from orders"):
		return []pgField{{"id", 20}, {"title", 25}}, [][][]byte{row("1", "a"), {[]byte("2"), nil}}, "SELECT 2"
	case query == "SELECT 1":
		return text("one"), [][][]byte{row("1")}, "SELECT 1"
	}
	return nil, nil, "SELECT 0"
}

func TestAnMCPSessionsStatementRunsThroughThePostgresPageAndRevealsNoValue(t *testing.T) {
	pg := startFakePostgres(t)
	mux, fake, dig, reviews, sink := pgPage(t, false)
	dig.at = pg.addr

	rec, records := postMCPStatement(t, mux, `{"database":"shop","statement":"select id, title from orders"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Database, Role, Command string
		Rows                    [][]struct {
			Text string
			Null bool
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Command != "SELECT 2" || got.Role != "app" || got.Database != "shop" || len(got.Rows) != 2 ||
		got.Rows[0][1].Text != "a" || !got.Rows[1][1].Null {
		t.Fatalf("the result is %s", rec.Body.String())
	}

	// The credential the host revealed reached Postgres, and nowhere else.
	user, database, password, queries := pg.sent()
	if user != "app" || database != "shop" || password != "not-a-password" {
		t.Fatalf("Postgres was reached as %q on %q with password %q", user, database, password)
	}
	if strings.Contains(rec.Body.String(), password) || bytes.Contains(records, []byte(password)) {
		t.Fatal("the password left the console")
	}
	if !strings.Contains(strings.Join(queries, "\n"), "select id, title from orders") {
		t.Fatalf("Postgres was asked %q", queries)
	}
	if len(fake.askedSecrets()) == 0 || dig.count() != 1 {
		t.Fatalf("the Secret was read %v times and %d tunnels dug", fake.askedSecrets(), dig.count())
	}

	// Each reveal was reviewed for the person and recorded as a reveal by the
	// extension, without its value; the gate kept its one record.
	reviewed := false
	for _, q := range reviews.Asked() {
		reviewed = reviewed || (q.Attributes.Resource == "secrets" && q.Attributes.Name == "pg-app")
	}
	if !reviewed {
		t.Fatal("the Secret's read was not reviewed for the person")
	}
	reveals := 0
	for _, r := range sink.records(t) {
		if r.Act == audit.Reveal && r.Name == "pg-app" && r.Extension == "cnpg" && r.Phase == audit.Outcome {
			reveals++
		}
	}
	if reveals < 2 || bytes.Contains(sink.buf.Bytes(), []byte(password)) {
		t.Fatalf("%d reveals of pg-app recorded: %s", reveals, sink.buf.String())
	}
	if n := bytes.Count(records, []byte("\n")); n != 1 {
		t.Fatalf("the gate left %d records", n)
	}
}

// The host's exception is mcpgate.CredentialRoutes' and no other's: an MCP
// session on the Postgres page's rows, a POST the gate refuses anyway, is not
// let reveal by the host either, nor another extension at the same address.
func TestTheRevealExceptionIsTheCredentialRoutesOnly(t *testing.T) {
	for _, c := range []struct {
		ext, method, path string
		want              bool
	}{
		{"cnpg", http.MethodPost, "/x/prod/cnpg/clusters/db/pg/statement", true},
		{"redis", http.MethodPost, "/x/prod/cnpg/clusters/db/pg/statement", false},
		{"cnpg", http.MethodGet, "/x/prod/cnpg/clusters/db/pg/statement", true},
		{"cnpg", http.MethodGet, "/x/prod/cnpg/clusters/db/pg/lag", false},
		{"cnpg", http.MethodPost, "/x/prod/cnpg/clusters/db/pg/tables/public/orders", false},
		{"cnpg", http.MethodPost, "/x/prod/cnpg/clusters/db/pg/statement/x", false},
	} {
		if got := mcpCredential(c.ext, httptest.NewRequest(c.method, c.path, nil)); got != c.want {
			t.Errorf("%s %s %s: %v, want %v", c.ext, c.method, c.path, got, c.want)
		}
	}
}
