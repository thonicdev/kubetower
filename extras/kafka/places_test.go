package kafka

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kmsg"
)

// soon gives a wait of the console's another length for one test.
func soon(t *testing.T, wait *time.Duration, d time.Duration) {
	was := *wait
	*wait = d
	t.Cleanup(func() { *wait = was })
}

// hold takes n places for person, and gives them back with the test.
func hold(t *testing.T, person string, n int) {
	t.Helper()
	for range n {
		leave, ok := reading.take(t.Context(), person)
		if !ok {
			t.Fatal("there was no place")
		}
		t.Cleanup(leave)
	}
}

func TestPlacesAreCounted(t *testing.T) {
	p := newPlaces()
	now, cancel := context.WithCancel(t.Context())
	cancel()
	leave := []func(){}
	for i := range maxPlaces {
		who := string(rune('a' + i/personPlaces))
		f, ok := p.take(now, who)
		if !ok {
			t.Fatalf("%s got no place", who)
		}
		leave = append(leave, f)
		if len(leave) == personPlaces {
			if _, ok := p.take(now, "a"); ok {
				t.Fatal("one sign-in took more than its share")
			}
		}
	}
	if _, ok := p.take(now, "x"); ok {
		t.Fatal("more places than there are")
	}
	// One that waits gets the next one given back, and one given back twice
	// is one.
	got := make(chan bool)
	go func() { _, ok := p.take(t.Context(), "x"); got <- ok }()
	time.Sleep(50 * time.Millisecond) // it waits
	leave[0]()
	leave[0]()
	select {
	case <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("the place given back went to nobody")
	}
	if _, ok := p.take(now, "y"); ok {
		t.Error("a place was given back twice")
	}
}

// A console with no place left says so, and never that a broker is silent.
func TestABusyConsoleSaysSo(t *testing.T) {
	soon(t, &placeWait, 30*time.Millisecond)
	h := openRig(t, 1).host
	for i := range maxPlaces / personPlaces {
		hold(t, fmt.Sprint("held", i), personPlaces)
	}
	for _, path := range []string{"/brokers", "/topic"} {
		refusedWith(t, asked(h, 1, path), http.StatusTooManyRequests, CodeBusy)
	}
	if len(h.opened) != 0 {
		t.Errorf("tunnels were opened with no place: %v", h.opened)
	}
	// What Kubernetes says has places of its own, and as few.
	for _, path := range []string{"/", demo} {
		if rec := serve(h, http.MethodGet, path, ""); rec.Code != http.StatusOK {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
	for range personPlaces {
		leave, _ := listing.take(t.Context(), "")
		defer leave()
	}
	for _, path := range []string{"/", demo} {
		refusedWith(t, serve(h, http.MethodGet, path, ""), http.StatusTooManyRequests, CodeBusy)
	}
}

// Brokers that go silent keep their readers' places, and the others say busy.
func TestSilentBrokersDoNotSilenceTheOthers(t *testing.T) {
	soon(t, &placeWait, 200*time.Millisecond)
	silent := strimzi(1, []string{rawBroker(t, map[int16]kmsg.Response{3: described(1, 0)})})
	sound := openRig(t, 1).host
	done := make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	for i := range maxPlaces - 1 {
		go func() {
			serve(silent, http.MethodPost, demo+"/brokers", "", func(r *http.Request) {
				r.AddCookie(&http.Cookie{Name: "kubetower_session", Value: fmt.Sprint(i)})
				*r = *r.WithContext(ctx)
			})
			done <- struct{}{}
		}()
	}
	waited := time.Now()
	for held := 0; held < maxPlaces-1; time.Sleep(time.Millisecond) {
		if time.Since(waited) > 5*time.Second {
			t.Fatalf("only %d places of %d are held", held, maxPlaces-1)
		}
		reading.mu.Lock()
		held = reading.taken
		reading.mu.Unlock()
	}
	began := time.Now()
	if rec := asked(sound, 100, "/brokers"); rec.Code != http.StatusOK || time.Since(began) > 2*time.Second {
		t.Errorf("beside silent brokers: %d after %v, %.200s", rec.Code, time.Since(began), rec.Body)
	}
	cancel()
	for range maxPlaces - 1 {
		<-done
	}
	allPlaces(t)
}

// A person who does not finish asking holds no place.
func TestAnUnfinishedQuestionHoldsNoPlace(t *testing.T) {
	for _, path := range []string{"/topic", "/brokers"} {
		in, out := io.Pipe()
		done := make(chan struct{})
		go func() {
			serve(openRig(t, 1).host, http.MethodPost, demo+path, "", func(r *http.Request) { r.Body = in })
			_ = in.Close()
			close(done)
		}()
		if _, err := out.Write([]byte(`{"topic":`)); err != nil { // the handler is reading
			t.Errorf("%s left its body unread", path)
		}
		allPlaces(t)
		_ = out.Close()
		<-done
	}
}

// A read that panics gives its place back.
func TestAPanicGivesThePlaceBack(t *testing.T) {
	func() {
		defer func() { _ = recover() }()
		inPlace(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil), reading, func(*http.Request) (int, *problem) { panic("a marker value") })
	}()
	allPlaces(t)
}

// The whole read has an end, whatever it waits for.
func TestAPlaceIsHeldForABoundedTime(t *testing.T) {
	inPlace(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil), reading, func(r *http.Request) (int, *problem) {
		if at, ok := r.Context().Deadline(); !ok || time.Until(at) > 25*time.Second {
			t.Errorf("until %v", at)
		}
		return 0, nil
	})
}

func TestAnAnswerTooLargeToSendIsNotSent(t *testing.T) {
	for n, code := range map[int]int{maxSent - 2: http.StatusOK, maxSent - 1: http.StatusBadGateway} {
		rec := httptest.NewRecorder()
		send(rec, strings.Repeat("a", n), nil)
		if rec.Code != code || rec.Body.Len() > maxSent {
			t.Errorf("%d bytes: %d, %d bytes sent", n, rec.Code, rec.Body.Len())
		}
	}
}

// Someone who asks and never reads the answers holds a place for sendBudget,
// and nothing after.
func TestAnAnswerNobodyReadsIsGivenUp(t *testing.T) {
	soon(t, &sendBudget, 300*time.Millisecond)
	body := strings.Repeat("a", maxSent-10)
	ended := make(chan time.Duration, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/other" {
			_, _ = w.Write([]byte("other"))
			return
		}
		began := time.Now()
		inPlace(w, r, reading, func(*http.Request) (string, *problem) { return body, nil })
		ended <- time.Since(began)
	}))
	defer server.Close()
	ask := func() net.Conn {
		c, err := net.Dial("tcp", server.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fmt.Fprintf(c, "GET / HTTP/1.1\r\nHost: x\r\n\r\n")
		return c
	}
	silent := ask()
	defer func() { _ = silent.Close() }()
	time.Sleep(sendBudget / 2)
	reading.mu.Lock()
	if reading.taken != 1 {
		t.Errorf("%d places are held while an answer is sent", reading.taken)
	}
	reading.mu.Unlock()
	if d := <-ended; d < 200*time.Millisecond || d > 3*time.Second {
		t.Errorf("an answer nobody reads was held %v", d)
	}
	allPlaces(t)
	// One who reads gets it all, and the limit does not outlive its answer:
	// what the connection carries next has none.
	c := ask()
	defer func() { _ = c.Close() }()
	r := bufio.NewReader(c)
	for i, want := range []int{len(body) + 2, len("other")} {
		resp, err := http.ReadResponse(r, nil)
		if err != nil {
			t.Fatal(err)
		}
		if n, err := io.Copy(io.Discard, resp.Body); err != nil || n != int64(want) {
			t.Fatalf("answer %d: %d bytes, %v", i, n, err)
		}
		if i == 0 {
			<-ended
			time.Sleep(2 * sendBudget)
			_, _ = fmt.Fprintf(c, "GET /other HTTP/1.1\r\nHost: x\r\n\r\n")
		}
	}
}

// ordered notes what is done to a response, in order.
type ordered struct {
	*httptest.ResponseRecorder
	did []string
}

func (o *ordered) Write(p []byte) (int, error) {
	o.did = append(o.did, "write")
	return o.ResponseRecorder.Write(p)
}

func (o *ordered) FlushError() error {
	o.did = append(o.did, "flush")
	return nil
}

func (o *ordered) SetWriteDeadline(at time.Time) error {
	o.did = append(o.did, fmt.Sprintf("limit %v", !at.IsZero()))
	return nil
}

// The end of an answer waits in the server's buffer: it goes out under the
// limit too, or a peer that stopped reading would block the server on it.
func TestAnAnswerIsWholeUnderItsLimit(t *testing.T) {
	o := &ordered{ResponseRecorder: httptest.NewRecorder()}
	send(o, "body", nil)
	if got := strings.Join(o.did, ", "); got != "limit true, write, flush, limit false" {
		t.Error(got)
	}
}

// The other tests shorten the waits: these are what a person is left with.
func TestTheWaitsAreShort(t *testing.T) {
	for name, c := range map[string]struct{ is, most time.Duration }{
		"for a place": {placeWait, 5 * time.Second}, "for the sending": {sendBudget, 20 * time.Second}, "for the read": {requestBudget, 25 * time.Second},
	} {
		if c.is > c.most {
			t.Errorf("the wait %s is %v, past %v", name, c.is, c.most)
		}
	}
}
