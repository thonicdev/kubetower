package runtimeinspect

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"

	"github.com/gorilla/websocket"
)

// What the Node.js inspector's messages may cost the console.
//
//   - A message held whole - every answer and event but Profiler.stop's - is
//     at most cdpReadLimit bytes; the diagnostic report is the largest.
//   - Profiler.stop's answer, the CPU profile, is never held: it is copied
//     to the response as it is read, up to nodeProfileLimit bytes.
//   - Across every session of the process, the bytes read off the wire for
//     those messages are at most nodeBudget's: an answer stays counted until
//     its session closes, an event until it is handled, and the profile's
//     bytes while they wait between the socket and the response. It counts
//     wire bytes, not memory: a held answer is also decoded, and written out.
//   - One session holds at most nodePersonShare of it: an answer stays
//     counted while it is written, so a few slow-reading downloads of one
//     session would otherwise take the whole budget and refuse everybody
//     else. The share is half the budget, and no less than cdpReadLimit, so
//     one message held whole always fits in it. The session is told apart as
//     for the extras' held reads (extension.Person, the hash of the session
//     cookie), so one person signed in twice holds two shares; requests with
//     no session share one share.
//
// A message over its cap is refused as too large, one that would take the
// process past its budget as busy, and one that would take its session past
// its share as over share, each with its own code.

var (
	// cdpReadLimit bounds one message held whole. A variable for the tests,
	// as are the limits below.
	cdpReadLimit int64 = 32 << 20
	// nodeProfileLimit bounds Profiler.stop's answer, streamed.
	nodeProfileLimit int64 = 256 << 20
	// nodeBudget bounds the wire bytes of the inspector messages the process
	// holds at once; the memory they take decoded is a multiple of it.
	nodeBudget = &byteBudget{free: 128 << 20, share: nodePersonShare}
)

// nodePersonShare is what one person may hold of nodeBudget: half of it, and
// at least cdpReadLimit.
const nodePersonShare int64 = 64 << 20

// The codes of a message the console would not hold.
const (
	CodeInspectorTooLarge = "inspector_too_large"
	CodeInspectorBusy     = "inspector_busy"
	CodeInspectorShare    = "inspector_share"
)

// errNodeBudget is a read that would take the process past nodeBudget;
// errNodeShare, its session past its share of it.
var (
	errNodeBudget = errors.New("the console already holds as much from Node.js inspectors as it allows")
	errNodeShare  = errors.New("this session already holds its share of what the console takes from Node.js inspectors")
)

// byteBudget is a count of bytes shared by every session, of which one person
// holds at most share (none when 0). Safe for concurrent use.
type byteBudget struct {
	mu    sync.Mutex
	free  int64
	share int64
	held  map[string]int64 // by person, only while they hold some
}

// take counts n bytes for person, or says which bound refused them.
func (b *byteBudget) take(person string, n int64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.share > 0 && b.held[person]+n > b.share {
		return errNodeShare
	}
	if n > b.free {
		return errNodeBudget
	}
	b.free -= n
	if b.held == nil {
		b.held = map[string]int64{}
	}
	b.held[person] += n
	return nil
}

func (b *byteBudget) give(person string, n int64) {
	if n <= 0 {
		return
	}
	b.mu.Lock()
	b.free += n
	if b.held[person] -= n; b.held[person] <= 0 {
		delete(b.held, person)
	}
	b.mu.Unlock()
}

// available is what is left, for the tests.
func (b *byteBudget) available() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.free
}

// counted reads r, taking from budget every byte it hands on; taken is how
// many it holds. A read that the budget cannot cover fails with
// errNodeBudget or errNodeShare.
type counted struct {
	r      io.Reader
	budget *byteBudget
	person string
	taken  int64
}

func (c *counted) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		if err := c.budget.take(c.person, int64(n)); err != nil {
			return 0, err
		}
		c.taken += int64(n)
	}
	return n, err
}

// release gives back everything taken.
func (c *counted) release() {
	c.budget.give(c.person, c.taken)
	c.taken = 0
}

// readHeld reads the next message whole into m. The bytes it took stay
// counted: the caller releases them (counted.release).
func (c *cdp) readHeld(m *cdpMessage) (*counted, error) {
	c.conn.SetReadLimit(cdpReadLimit)
	_, r, err := c.conn.NextReader()
	if err != nil {
		return nil, err
	}
	in := &counted{r: r, budget: nodeBudget, person: c.person}
	if err := json.NewDecoder(in).Decode(m); err != nil {
		in.release()
		return nil, err
	}
	return in, nil
}

// messageRefused answers a message the console would not hold - over limit,
// past the process's budget, or past its session's share - and says whether
// err was one of those.
func messageRefused(w http.ResponseWriter, what string, limit int64, err error) bool {
	switch {
	case errors.Is(err, websocket.ErrReadLimit):
		writeProblem(w, http.StatusBadGateway, CodeInspectorTooLarge,
			fmt.Sprintf("%s is larger than %s, so it was not read.", what, sizeText(limit)), err)
		return true
	case errors.Is(err, errNodeBudget):
		writeProblem(w, http.StatusServiceUnavailable, CodeInspectorBusy,
			"The console already holds as much from Node.js inspectors as it allows; try again once a read ends.", err)
		return true
	case errors.Is(err, errNodeShare):
		writeProblem(w, http.StatusServiceUnavailable, CodeInspectorShare,
			"This session already holds its share of what the console takes from Node.js inspectors; try again once one of its reads ends.", err)
		return true
	}
	return false
}

// sizeText is n bytes in MiB when it is a whole number of them.
func sizeText(n int64) string {
	if n >= 1<<20 && n%(1<<20) == 0 {
		return strconv.FormatInt(n>>20, 10) + " MiB"
	}
	return strconv.FormatInt(n, 10) + " bytes"
}

// --- the streamed answer -----------------------------------------------------

// sliding reads r, taking from budget what it hands on and giving it back as
// the decoder reading it moves past it (settle): what is counted is what
// waits in the decoder's buffer.
type sliding struct {
	r        io.Reader
	budget   *byteBudget
	person   string
	read     int64
	released int64
}

func (s *sliding) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	if n > 0 {
		if err := s.budget.take(s.person, int64(n)); err != nil {
			return 0, err
		}
		s.read += int64(n)
	}
	return n, err
}

// settle gives back every byte before offset.
func (s *sliding) settle(offset int64) {
	if offset > s.read {
		offset = s.read
	}
	s.budget.give(s.person, offset-s.released)
	if offset > s.released {
		s.released = offset
	}
}

func (s *sliding) close() { s.budget.give(s.person, s.read-s.released); s.released = s.read }

// errNotItsAnswer is a streamed field that came under another id.
var errNotItsAnswer = errors.New("the inspector answered another command")

// streamed reads the answer by copying its result.<field> to the writer open
// returns, as it is read: open is called before the first byte, and never
// when the answer carries no such field. *written counts the bytes copied;
// events arriving meanwhile are read and dropped. The answer it returns is
// empty: what it carried went to the writer.
func streamed(field string, open func() io.Writer, written *int64) answerReader {
	return func(c *cdp, id int, _ string) (json.RawMessage, error) {
		for {
			c.conn.SetReadLimit(nodeProfileLimit)
			_, r, err := c.conn.NextReader()
			if err != nil {
				return nil, err
			}
			in := &sliding{r: r, budget: nodeBudget, person: c.person}
			got, answered, err := streamMessage(in, id, field, open)
			in.close()
			*written += got
			if err != nil || answered {
				return nil, err
			}
		}
	}
}

// streamMessage walks one message token by token: an event is dropped, and
// the answer to id has result.<field> copied out. answered says the message
// was that answer.
func streamMessage(in *sliding, id int, field string, open func() io.Writer) (written int64, answered bool, err error) {
	dec := json.NewDecoder(in)
	dec.UseNumber()
	token := func() (json.Token, error) {
		t, err := dec.Token()
		in.settle(dec.InputOffset())
		return t, err
	}
	if err := expect(token, '{'); err != nil {
		return 0, false, err
	}
	gotID, event, failure := -1, false, ""
	for dec.More() {
		key, err := token()
		if err != nil {
			return written, false, err
		}
		switch key {
		case "id":
			t, err := token()
			if err != nil {
				return written, false, err
			}
			n, _ := t.(json.Number)
			v, convErr := n.Int64()
			if convErr != nil {
				return written, false, fmt.Errorf("an id that is not a number: %v", t)
			}
			gotID = int(v)
		case "method":
			event = true
			if err := skip(token); err != nil {
				return written, false, err
			}
		case "error":
			var e struct {
				Message string `json:"message"`
			}
			if err := dec.Decode(&e); err != nil {
				return written, false, err
			}
			in.settle(dec.InputOffset())
			failure = e.Message
			if failure == "" {
				failure = "an error with no message"
			}
		case "result":
			if event {
				if err := skip(token); err != nil {
					return written, false, err
				}
				continue
			}
			if err := expect(token, '{'); err != nil {
				return written, false, err
			}
			for dec.More() {
				name, err := token()
				if err != nil {
					return written, false, err
				}
				if name != field {
					if err := skip(token); err != nil {
						return written, false, err
					}
					continue
				}
				out := bufio.NewWriterSize(&countingWriter{open: open, n: &written}, 32<<10)
				// A value cut short is not flushed: what was buffered is
				// dropped, and a profile that fails within its first 32 KiB
				// is still a problem rather than a broken download.
				if err := copyValue(token, out); err != nil {
					return written, false, err
				}
				if err := out.Flush(); err != nil {
					return written, false, err
				}
			}
			if err := expect(token, '}'); err != nil {
				return written, false, err
			}
		default:
			if err := skip(token); err != nil {
				return written, false, err
			}
		}
	}
	if err := expect(token, '}'); err != nil {
		return written, false, err
	}
	if event {
		return written, false, nil
	}
	if gotID != id {
		if written > 0 {
			return written, false, errNotItsAnswer
		}
		return 0, false, nil
	}
	if failure != "" {
		return written, true, errors.New(failure)
	}
	return written, true, nil
}

// countingWriter opens its writer on the first byte and counts what it
// writes.
type countingWriter struct {
	open func() io.Writer
	w    io.Writer
	n    *int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if c.w == nil {
		c.w = c.open()
	}
	n, err := c.w.Write(p)
	*c.n += int64(n)
	return n, err
}

func expect(token func() (json.Token, error), want json.Delim) error {
	t, err := token()
	if err != nil {
		return err
	}
	if t != want {
		return fmt.Errorf("the inspector's message has %v where %v was expected", t, want)
	}
	return nil
}

// skip reads one value and drops it.
func skip(token func() (json.Token, error)) error {
	depth := 0
	for {
		t, err := token()
		if err != nil {
			return err
		}
		switch t {
		case json.Delim('{'), json.Delim('['):
			depth++
		case json.Delim('}'), json.Delim(']'):
			depth--
		}
		if depth == 0 {
			return nil
		}
	}
}

// copyValue reads one value token by token and writes it to out as JSON.
func copyValue(token func() (json.Token, error), out io.Writer) error {
	type level struct {
		object bool
		n      int // values (and, in an object, keys) written so far
	}
	var stack []level
	write := func(s string) error { _, err := io.WriteString(out, s); return err }
	for {
		t, err := token()
		if err != nil {
			return err
		}
		closing := t == json.Delim('}') || t == json.Delim(']')
		if !closing && len(stack) > 0 {
			top := &stack[len(stack)-1]
			sep := ""
			switch {
			case top.object && top.n%2 == 1:
				sep = ":"
			case top.n > 0:
				sep = ","
			}
			if err := write(sep); err != nil {
				return err
			}
			top.n++
		}
		switch v := t.(type) {
		case json.Delim:
			if err := write(v.String()); err != nil {
				return err
			}
			if closing {
				stack = stack[:len(stack)-1]
			} else {
				stack = append(stack, level{object: v == '{'})
			}
		case string:
			b, _ := json.Marshal(v)
			if _, err := out.Write(b); err != nil {
				return err
			}
		case json.Number:
			err = write(v.String())
		case bool:
			err = write(strconv.FormatBool(v))
		case nil:
			err = write("null")
		default:
			err = fmt.Errorf("an unexpected token %v", v)
		}
		if err != nil {
			return err
		}
		if len(stack) == 0 {
			return nil
		}
	}
}
