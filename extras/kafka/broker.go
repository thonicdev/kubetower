package kafka

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"github.com/thonicdev/kubetower/extension"
	"github.com/thonicdev/kubetower/safego"
	"github.com/thonicdev/kubetower/textutil"
)

const (
	// maxTunnels is how many brokers one request reaches at once: a person has
	// four tunnels for every page they have open.
	maxTunnels = 2
	// requestBudget bounds a whole request, brokerBudget one broker of it.
	requestBudget = 20 * time.Second
	brokerBudget  = 8 * time.Second
	// quorumBudget bounds the wait for the controller's name.
	quorumBudget = 2 * time.Second
)

// errElsewhere is the client asking for another address than its broker's.
var errElsewhere = errors.New("this client reaches one broker, and no address a broker advertises")

// link is how the brokers of one Kafka cluster are reached for one request.
type link struct {
	r                             *http.Request
	pods                          extension.PodForwarder
	cluster, namespace, kafkaName string
	listener                      Listener
	tls                           *tls.Config
	// rights is whether the brokers are asked what this listener may do
	// (metadata.seesGroups).
	rights bool
	// host reads the Secret of as, the user the brokers are asked as; nil for
	// a listener that asks for none.
	host extension.Host
	as   *credentials
}

// Via is the listener an answer came through, and whether its certificate was
// checked.
type Via struct {
	Listener string `json:"listener"`
	TLS      bool   `json:"tls"`
	// Verified is whether the brokers' certificates were checked against the
	// authorities the cluster's status publishes. False without TLS.
	Verified bool `json:"verified"`
	// User is the KafkaUser it was asked as, empty for none.
	User string `json:"user,omitempty"`
}

// askedAs is the part of a request's body that names a KafkaUser; empty asks
// through a listener that wants none.
type askedAs struct {
	User string `json:"user"`
}

// userName is what Kubernetes takes for a resource's name.
var userName = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$`)

func (a askedAs) valid() bool { return a.User == "" || userName.MatchString(a.User) }

func badUser() *problem {
	return problemf(http.StatusBadRequest, CodeBadRequest, "The request names something that is no KafkaUser.", nil)
}

// reach is the Kafka cluster a request is about, and how its brokers are
// reached as that user.
func reach(r *http.Request, h extension.Host, as string) (target, *link, *problem) {
	t, p := readTarget(r, h)
	if p != nil {
		return t, nil, p
	}
	l, p := newLink(r, h, t, as)
	return t, l, p
}

// listenerAs is the listener asked through, and with whose credentials.
func listenerAs(r *http.Request, h extension.Host, t target, as string) (*Listener, *credentials, *problem) {
	list := t.Cluster.Cluster.Listeners
	if as == "" {
		switch {
		case t.Listener != nil:
			return t.Listener, nil, nil
		case needsUser(list):
			return nil, nil, problemf(http.StatusConflict, CodeUserNeeded, "This Kafka cluster is read as one of its KafkaUsers.", nil)
		}
		return nil, nil, noListener(list)
	}
	u, p := readUser(r, h, t, as)
	if p != nil {
		return nil, nil, p
	}
	l := listenerFor(list, u.Auth)
	if l == nil {
		p := noListener(list)
		p.Message = "The KafkaUser " + u.Name + " fits no listener. " + p.Message
		return nil, nil, p
	}
	return l, &credentials{user: u}, nil
}

func newLink(r *http.Request, h extension.Host, t target, as string) (*link, *problem) {
	listener, user, p := listenerAs(r, h, t, as)
	if p != nil {
		return nil, p
	}
	pods, ok := h.(extension.PodForwarder)
	if !ok {
		return nil, problemf(http.StatusNotImplemented, CodeNoTunnel, "This console cannot open a tunnel to a pod.", nil)
	}
	c := t.Cluster.Cluster
	l := &link{r: r, pods: pods, cluster: r.PathValue("cluster"), namespace: c.Namespace, kafkaName: c.Name, listener: *listener, host: h, as: user}
	if l.listener.TLS {
		l.tls = &tls.Config{MinVersion: tls.VersionTLS12}
		if l.tls.RootCAs = rootsOf(l.listener); l.tls.RootCAs == nil {
			// Nothing to check it with: read all the same, and said (Via). No
			// credential ever goes through such a connection: refusedFor, and
			// here again.
			l.tls.InsecureSkipVerify = true
		}
	}
	if l.as != nil && !l.via().Verified {
		return nil, noListener([]Listener{l.listener})
	}
	return l, nil
}

func (l *link) via() Via {
	v := Via{Listener: l.listener.Name, TLS: l.listener.TLS, Verified: l.tls != nil && !l.tls.InsecureSkipVerify}
	if l.as != nil {
		v.User = l.as.user.Name
	}
	return v
}

// broker is a connection to one broker, for as long as its tunnel is open.
type broker struct {
	kc     *kgo.Client
	no     *refusal
	rights bool
}

// ask is the one send of this package. The connection under it refuses what is
// not a read (guard.go), and an answer larger than such a read has (bounds.go).
// A failure is said, not retried; a request the guard refused is tried on a second connection by
// the client, and refused there too.
func (b broker) ask(ctx context.Context, req kmsg.Request) (kmsg.Response, error) {
	_ = b.no.set(nil)
	resp, err := b.kc.SeedBrokers()[0].Request(ctx, req)
	if err != nil {
		if ends, why := b.no.get(); why != nil {
			// The client says the error before it closes the connection, and
			// would send the next request on it.
			if ends != nil {
				select {
				case <-ends:
				case <-ctx.Done():
				}
			}
			return nil, why
		}
		// While signing in, the client puts the broker's own words before the
		// error, and those can repeat what it was sent, the proof of the
		// password included. The error alone is kept.
		var refused *kerr.Error
		if errors.As(err, &refused) {
			return nil, refused
		}
	}
	return resp, err
}

// inflate opens a batch, and refuses one that would be larger than maxBatch.
func (b broker) inflate() kgo.Decompressor {
	return b.kc.OptValue(kgo.WithDecompressor).(kgo.Decompressor)
}

// with opens a tunnel to pod, hands use its broker, and closes both. The
// client is made with the tunnel and dies with it, so none of its connections
// can outlive the tunnel it went through.
func (l *link) with(ctx context.Context, pod string, use func(context.Context, broker) error) error {
	ctx, cancel := context.WithTimeout(ctx, brokerBudget)
	defer cancel()
	tunnel, err := l.pods.ForwardPod(l.r.WithContext(ctx), l.cluster, l.namespace, pod, l.listener.Port)
	if err != nil {
		return &tunnelError{err}
	}
	defer tunnel.Stop()
	if !tunnel.PodKnown || tunnel.Pod != pod {
		return &tunnelError{errors.New("the tunnel did not reach the pod it was opened for")}
	}
	no := &refusal{}
	signIn := kgo.SASL()
	if l.as != nil {
		// Now, and not before: the tunnel is open, to a broker of this cluster.
		if p := l.as.load(l, l.host); p != nil {
			return p
		}
		if l.as.password != "" {
			signIn = kgo.SASL(l.as.mechanism(no))
		}
	}
	at := net.JoinHostPort(pod, fmt.Sprint(l.listener.Port))
	kc, err := kgo.NewClient(
		signIn,
		kgo.SeedBrokers(at),
		kgo.Dialer(func(ctx context.Context, _, addr string) (net.Conn, error) {
			if addr != at {
				return nil, errElsewhere
			}
			return l.dial(ctx, tunnel.Addr, pod, no)
		}),
		kgo.ClientID("kubetower"),
		kgo.DisableClientMetrics(),
		kgo.RequestRetries(0),
		kgo.MaxVersions(versions()),
		kgo.FetchMaxBytes(maxAnswer/2),
		kgo.BrokerMaxReadBytes(maxAnswer),
		kgo.MaxDecompressBatchBytes(maxBatch),
	)
	if err != nil {
		return err
	}
	defer kc.Close()
	return use(ctx, broker{kc, no, l.rights})
}

func (l *link) dial(ctx context.Context, addr, pod string, no *refusal) (net.Conn, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	if l.tls == nil {
		return guard(conn, no, false), nil
	}
	config := l.tls.Clone()
	// The name every broker's certificate holds, whatever it advertises.
	config.ServerName = pod + "." + l.kafkaName + "-kafka-brokers." + l.namespace + ".svc"
	signsIn := false
	if l.as != nil {
		if signsIn = l.as.password != ""; l.as.certificate != nil {
			config.Certificates = []tls.Certificate{*l.as.certificate}
		}
	}
	secured := tls.Client(conn, config)
	if err := secured.HandshakeContext(ctx); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return guard(secured, no, signsIn), nil
}

// tunnelError is a tunnel that did not open, as against a broker that did not
// answer through one.
type tunnelError struct{ error }

func (e *tunnelError) Unwrap() error { return e.error }

// each runs use on every broker, maxTunnels at a time, and says which did not
// answer, and why. A broker the budget left no time for is among them.
func (l *link) each(ctx context.Context, nodes []Pod, use func(context.Context, Pod, broker) error) map[int]*problem {
	var mu sync.Mutex
	failed := map[int]*problem{}
	next := make(chan Pod)
	var wg sync.WaitGroup
	for range min(maxTunnels, len(nodes)) {
		wg.Add(1)
		safego.Go("kafka: a broker worker", func() error {
			for node := range next {
				err := safego.Call("kafka: reading one broker", func() error {
					return l.with(ctx, node.Name, func(ctx context.Context, b broker) error { return use(ctx, node, b) })
				})
				if err != nil {
					mu.Lock()
					failed[node.ID] = l.said(node.Name, err)
					mu.Unlock()
				}
			}
			return nil
		}, func(error) { wg.Done() })
	}
	for _, node := range nodes {
		next <- node
	}
	close(next)
	wg.Wait()
	return failed
}

// said is why one broker gave nothing.
func (l *link) said(pod string, err error) *problem {
	var already *problem
	var tunnel *tunnelError
	var kafka *kerr.Error
	var panicked *safego.Panic
	var certificate *tls.CertificateVerificationError
	switch {
	case errors.As(err, &panicked):
		return problemf(http.StatusInternalServerError, CodeReadFailed, "The console failed while reading "+pod+".", nil)
	case errors.As(err, &already):
		return already
	case errors.As(err, &tunnel):
		switch {
		case errors.Is(err, extension.ErrUnknownCluster):
			return problemf(http.StatusNotFound, CodeUnknownCluster, extension.UnknownClusterText(l.cluster), err)
		case errors.Is(err, extension.ErrReadOnly):
			return problemf(http.StatusForbidden, CodeReadOnly, l.cluster+" is read-only: no tunnel is opened to its brokers.", err)
		case errors.Is(err, extension.ErrDenied):
			return problemf(http.StatusForbidden, CodeTunnelForbidden, "You may not port-forward to "+key(l.namespace, pod)+".", err)
		case errors.Is(err, extension.ErrUnreviewable):
			return problemf(http.StatusServiceUnavailable, CodeTunnelForbidden,
				"The console could not ask the cluster whether you may port-forward to "+key(l.namespace, pod)+".", err)
		}
		return problemf(http.StatusBadGateway, CodeTunnelFailed, "No tunnel to "+key(l.namespace, pod)+" could be opened.", err)
	case errors.Is(err, errUnproved):
		return problemf(http.StatusBadGateway, CodeUserRefused, pod+" did not prove it knows the KafkaUser "+l.asName()+".", nil)
	case errors.Is(err, errNotARead) && l.as != nil && l.as.password != "":
		// What the client falls back on where a broker announces no SASL, or
		// its first version alone. The guard sent none of it.
		return problemf(http.StatusBadGateway, CodeKafkaRefused, pod+" offers no way to sign in that this console uses.", nil)
	case isAlert(err) && (l.as == nil || l.as.certificate == nil):
		// Nothing of the user was sent yet.
		return problemf(http.StatusBadGateway, CodeKafkaRefused, pod+" refused the TLS connection.", err)
	case errors.Is(err, kerr.SaslAuthenticationFailed), isAlert(err):
		return problemf(http.StatusForbidden, CodeUserRefused, pod+" did not take the credentials of the KafkaUser "+l.asName()+".", nil)
	case errors.Is(err, errTooLarge):
		return problemf(http.StatusBadGateway, CodeTooLarge, pod+" answered more than this console reads.", err)
	case errors.Is(err, errNotKafka):
		return problemf(http.StatusBadGateway, CodeKafkaRefused, pod+" does not answer as Kafka does.", err)
	case errors.As(err, &certificate):
		return problemf(http.StatusBadGateway, CodeCertificate, "The certificate of "+pod+" is not one this Kafka cluster vouches for.", err)
	case errors.As(err, &kafka):
		return problemf(http.StatusBadGateway, CodeKafkaRefused, pod+" answered "+kafka.Message+".", err)
	}
	return problemf(http.StatusBadGateway, CodeUnreachable, pod+" did not answer on port "+fmt.Sprint(l.listener.Port)+".", err)
}

func (l *link) asName() string {
	if l.as == nil {
		return ""
	}
	return l.as.user.Name
}

// refusedKafka turns an error code of a broker's answer into an error, nil for
// none.
func refusedKafka(code int16) error {
	if err := kerr.ErrorForCode(code); err != nil {
		var known *kerr.Error
		if errors.As(err, &known) {
			return known
		}
		return errors.New(textutil.FirstLineN(err.Error(), 200))
	}
	return nil
}

// brokerNodes are the nodes a broker can be asked at, ready ones first.
func brokerNodes(t target) []Pod {
	out := []Pod{}
	for _, n := range t.Nodes {
		if n.Broker {
			out = append(out, n)
		}
	}
	slices.SortStableFunc(out, func(a, b Pod) int {
		if a.Ready != b.Ready {
			if a.Ready {
				return -1
			}
			return 1
		}
		return a.ID - b.ID
	})
	return out
}
