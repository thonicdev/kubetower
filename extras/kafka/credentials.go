package kafka

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"strings"
	"sync"

	"github.com/twmb/franz-go/pkg/sasl"
	"github.com/twmb/franz-go/pkg/sasl/scram"

	"github.com/thonicdev/kubetower/extension"
)

// A listener that asks who is there is answered with the Secret of one
// KafkaUser, the one the person names, and:
//
//   - it is read through Host.Reveal, for the person and recorded, once a
//     tunnel is open to a broker pod of this cluster and not before;
//   - it goes only where the broker's certificate was checked against what the
//     cluster publishes (refusedFor). Of a password, SCRAM sends a proof;
//   - only the keys `password`, `user.crt` and `user.key` are ever asked for,
//     in the Secret the operator made for that user (secretOf);
//   - it is in no answer, log line or error: what failed is said in words of
//     this file, never in those of the library that read it.

// credentials are one user's, for one request. They are read once, whether
// that worked or not, and gone with the request.
type credentials struct {
	user User

	once sync.Once
	// The three below are set by once. password and certificate are never put
	// in anything that is written.
	why         *problem
	password    string
	certificate *tls.Certificate
}

// load reads the Secret, the first time it is called.
func (c *credentials) load(l *link, h extension.Host) *problem {
	c.once.Do(func() {
		c.why = problemf(http.StatusInternalServerError, CodeReadFailed, "The credentials of "+c.user.Name+" could not be read.", nil)
		c.why = c.read(l, h)
	})
	return c.why
}

func (c *credentials) read(l *link, h extension.Host) *problem {
	secret, p := secretOf(l.namespace, c.user)
	if p != nil {
		return p
	}
	// The request's own context, not one broker's: another may be waiting for
	// this same read.
	get := func(name string) (string, *problem) {
		value, err := h.Reveal(l.r, l.cluster, l.namespace, secret, name)
		if err != nil {
			return "", c.unread(l, secret, name, err)
		}
		if value == "" {
			return "", c.malformed(l, secret, name)
		}
		return value, nil
	}
	if c.user.Auth == authScram {
		c.password, p = get("password")
		return p
	}
	chain, p := get("user.crt")
	if p != nil {
		return p
	}
	private, p := get("user.key")
	if p != nil {
		return p
	}
	pair, err := tls.X509KeyPair([]byte(chain), []byte(private))
	if err != nil {
		return c.malformed(l, secret, "user.crt and user.key")
	}
	c.certificate = &pair
	return nil
}

func (c *credentials) malformed(l *link, secret, what string) *problem {
	return problemf(http.StatusBadGateway, CodeSecretBad, "The Secret "+key(l.namespace, secret)+" holds no usable "+what+".", nil)
}

func (c *credentials) unread(l *link, secret, name string, err error) *problem {
	at := key(l.namespace, secret)
	switch {
	case errors.Is(err, extension.ErrRevealDenied):
		return problemf(http.StatusForbidden, CodeSecretDenied, "You may not read the Secret "+at+" of the KafkaUser "+c.user.Name+".", nil)
	case errors.Is(err, extension.ErrRevealUnreviewed):
		return problemf(http.StatusServiceUnavailable, CodeSecretUnsure, "The console could not ask whether you may read the Secret "+at+", or record it.", nil)
	case errors.Is(err, extension.ErrNoSuchSecret):
		return problemf(http.StatusNotFound, CodeSecretBad, "There is no Secret "+at+".", nil)
	case errors.Is(err, extension.ErrNoSuchKey):
		return problemf(http.StatusBadGateway, CodeSecretBad, "The Secret "+at+" has no key "+name+".", nil)
	case errors.Is(err, extension.ErrUnknownCluster):
		return problemf(http.StatusNotFound, CodeUnknownCluster, extension.UnknownClusterText(l.cluster), nil)
	}
	return problemf(http.StatusBadGateway, CodeSecretFailed, "The Secret "+at+" could not be read.", nil)
}

// ownSecrets end the names of the Secrets the operator keeps for itself and
// for its components.
var ownSecrets = []string{"-ca", "-ca-cert", "-operator-certs", "-kafka-brokers", "-exporter-certs", "-cruise-control-certs", "-cruise-control-api"}

// secretOf is the Secret the operator made for a user: its name, after the
// prefix the operator may be given. A status that names another one is not
// followed, nor one of the operator's own whatever the user is called.
func secretOf(namespace string, u User) (string, *problem) {
	if u.secret == "" {
		return "", problemf(http.StatusConflict, CodeSecretBad, "The operator has made no Secret for the KafkaUser "+u.Name+" yet.", nil)
	}
	own := !strings.HasSuffix(u.secret, u.Name)
	for _, end := range ownSecrets {
		own = own || strings.HasSuffix(u.secret, end)
	}
	if own {
		return "", problemf(http.StatusForbidden, CodeSecretBad, "The Secret "+key(namespace, short(u.secret))+" is not one of a KafkaUser: it is not read.", nil)
	}
	return u.secret, nil
}

// rootsOf is what a listener's brokers are checked with, nil when its status
// publishes nothing that reads.
func rootsOf(l Listener) *x509.CertPool {
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM([]byte(strings.Join(l.authorities, "\n"))) {
		return nil
	}
	return roots
}

// errUnproved is a broker that did not hold up its half of the exchange: it
// does not know the user's password, or answered something else.
var errUnproved = errors.New("the broker did not complete the authentication")

// quiet is SCRAM with nothing said of a failure but that it failed. The
// library's own errors quote the exchange, the signature that is worked out
// from the password among it.
type quiet struct {
	sasl.Mechanism
	no *refusal
}

func (c *credentials) mechanism(no *refusal) sasl.Mechanism {
	return quiet{scram.Auth{User: strings.TrimPrefix(c.user.principal, "User:"), Pass: c.password}.AsSha512Mechanism(), no}
}

func (q quiet) Authenticate(ctx context.Context, host string) (sasl.Session, []byte, error) {
	s, first, err := q.Mechanism.Authenticate(ctx, host)
	if err != nil {
		return nil, nil, q.no.set(errUnproved)
	}
	return quietSession{s, q.no}, first, nil
}

type quietSession struct {
	sasl.Session
	no *refusal
}

func (q quietSession) Challenge(said []byte) (bool, []byte, error) {
	done, next, err := q.Session.Challenge(said)
	if err != nil {
		return false, nil, q.no.set(errUnproved)
	}
	return done, next, nil
}
