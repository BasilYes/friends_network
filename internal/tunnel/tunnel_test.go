package tunnel

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestFrameRoundTrip(t *testing.T) {
	var b bytes.Buffer
	if err := WriteFrame(&b, Frame{Type: FrameData, StreamID: 7, Payload: []byte("hello")}); err != nil {
		t.Fatal(err)
	}
	f, err := ReadFrame(&b)
	if err != nil {
		t.Fatal(err)
	}
	if f.Type != FrameData || f.StreamID != 7 || string(f.Payload) != "hello" {
		t.Fatalf("bad frame: %+v", f)
	}
}

func TestMuxPipe(t *testing.T) {
	a, b := tcpPair(t)
	var wg sync.WaitGroup
	makeMux := func(conn net.Conn, accept func(uint64) (io.ReadWriteCloser, error)) *Mux {
		return NewMux(conn, nil, accept, func(p []byte) ([]byte, error) {
			return append([]byte("reply:"), p...), nil
		})
	}
	accepted := make(chan string, 1)
	m1 := makeMux(a, func(id uint64) (io.ReadWriteCloser, error) {
		c1, c2 := net.Pipe()
		go func() {
			buf := make([]byte, 64)
			n, _ := c2.Read(buf)
			accepted <- string(buf[:n])
			c2.Write([]byte("pong"))
			c2.Close()
		}()
		return c1, nil
	})
	m2 := makeMux(b, nil)
	wg.Add(2)
	go func() { defer wg.Done(); m1.Run(a) }()
	go func() { defer wg.Done(); m2.Run(b) }()
	defer func() {
		m1.CloseAll()
		m2.CloseAll()
		a.Close()
		b.Close()
		wg.Wait()
	}()

	c1, c2 := net.Pipe()
	if _, err := m2.Open(c1); err != nil {
		t.Fatal(err)
	}
	if _, err := c2.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-accepted:
		if got != "ping" {
			t.Fatalf("got %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout")
	}
	buf := make([]byte, 4)
	_ = c2.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.ReadFull(c2, buf); err != nil {
		t.Fatal(err)
	}
	if string(buf) != "pong" {
		t.Fatalf("got %q", buf)
	}
	c2.Close()
}

func TestMuxControl(t *testing.T) {
	a, b := tcpPair(t)
	m1 := NewMux(a, nil, nil, func(p []byte) ([]byte, error) { return append([]byte("ok:"), p...), nil })
	m2 := NewMux(b, nil, nil, func(p []byte) ([]byte, error) { return nil, nil })
	go m1.Run(a)
	go m2.Run(b)
	defer func() { m1.CloseAll(); m2.CloseAll(); a.Close(); b.Close() }()
	resp, err := m2.Control([]byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if string(resp) != "ok:hello" {
		t.Fatalf("got %q", resp)
	}
}

// spyConn records whether it was closed.
type spyConn struct{ closed bool }

func (c *spyConn) Read(p []byte) (int, error)  { return 0, io.EOF }
func (c *spyConn) Write(p []byte) (int, error) { return len(p), nil }
func (c *spyConn) Close() error                { c.closed = true; return nil }

// blockingConn blocks reads until Close so a pumped stream stays quiet.
type blockingConn struct {
	once   sync.Once
	closed chan struct{}
}

func newBlockingConn() *blockingConn { return &blockingConn{closed: make(chan struct{})} }

func (c *blockingConn) Read(p []byte) (int, error) {
	<-c.closed
	return 0, io.EOF
}
func (c *blockingConn) Write(p []byte) (int, error) { return len(p), nil }
func (c *blockingConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return nil
}

// localRejectConn parks its reader (so the pump goroutine stays out of the
// way) and rejects writes, mimicking a dead local connection.
type localRejectConn struct{ closed chan struct{} }

func newLocalRejectConn() *localRejectConn { return &localRejectConn{closed: make(chan struct{})} }

func (c *localRejectConn) Read(p []byte) (int, error) {
	<-c.closed
	return 0, io.EOF
}
func (c *localRejectConn) Write(p []byte) (int, error) { return 0, errors.New("local write failed") }
func (c *localRejectConn) Close() error                { close(c.closed); return nil }

// failingWriter rejects every write.
type failingWriter struct{ err error }

func (w *failingWriter) Write(p []byte) (int, error) { return 0, w.err }

// switchWriter forwards writes until it is told to fail.
type switchWriter struct {
	mu   sync.Mutex
	fail bool
	w    io.Writer
}

func (s *switchWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return 0, errors.New("write switched off")
	}
	return s.w.Write(p)
}

func (s *switchWriter) failFromNowOn() {
	s.mu.Lock()
	s.fail = true
	s.mu.Unlock()
}

// pipedMux builds a mux whose inbound and outbound streams are separate
// pipes, so a test can inject raw frames and observe exactly what the mux
// sends without a full peer implementation.
func pipedMux(t *testing.T, onAccept func(uint64) (io.ReadWriteCloser, error), onControl func([]byte) ([]byte, error)) (*Mux, net.Conn, net.Conn) {
	t.Helper()
	muxInR, muxInW := net.Pipe()
	muxOutR, muxOutW := net.Pipe()
	m := NewMux(muxOutW, nil, onAccept, onControl)
	go m.Run(muxInR)
	t.Cleanup(func() {
		m.CloseAll()
		muxInR.Close()
		muxInW.Close()
		muxOutR.Close()
		muxOutW.Close()
	})
	return m, muxInW, muxOutR
}

// assertSilent fails when the mux writes an unexpected frame.
func assertSilent(t *testing.T, c net.Conn) {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	if f, err := ReadFrame(c); err == nil {
		t.Fatalf("mux answered with a frame it should have dropped: %+v", f)
	}
}

type ctrlResult struct {
	resp []byte
	err  error
}

func TestNotifyAnswerDoesNotSatisfyNextControl(t *testing.T) {
	// A peer's answer to a Notify is unsolicited from this mux's point of
	// view. It must be dropped, not queued as the response to the next
	// Control exchange.
	accepted := make(chan struct{}, 1)
	m, inW, outR := pipedMux(t, func(id uint64) (io.ReadWriteCloser, error) {
		select {
		case accepted <- struct{}{}:
		default:
		}
		return newBlockingConn(), nil
	}, nil)

	// One fire-and-forget notify, as the provider sends for revocations.
	notified := make(chan error, 1)
	go func() { notified <- m.Notify([]byte("heads-up")) }()
	f, err := ReadFrame(outR)
	if err != nil {
		t.Fatal(err)
	}
	if f.Type != FrameControl || f.Payload[0] != 0 || string(f.Payload[1:]) != "heads-up" {
		t.Fatalf("notify request not framed: %+v", f)
	}
	if err := <-notified; err != nil {
		t.Fatal(err)
	}

	// The peer answers the notify.
	if err := WriteFrame(inW, Frame{Type: FrameControl, StreamID: 0, Payload: append([]byte{1}, []byte("notify-ack")...)}); err != nil {
		t.Fatal(err)
	}
	// Frames are handled in order, so an accepted stream proves the mux has
	// already consumed (and must have dropped) the notify answer before
	// any later exchange starts.
	if err := WriteFrame(inW, Frame{Type: FrameOpen, StreamID: 8}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-accepted:
	case <-time.After(2 * time.Second):
		t.Fatal("stream was not accepted")
	}

	// The next Control must receive its own answer.
	res := make(chan ctrlResult, 1)
	go func() {
		resp, err := m.Control([]byte("real-request"))
		res <- ctrlResult{resp, err}
	}()
	if f, err := ReadFrame(outR); err != nil || f.Type != FrameControl || f.Payload[0] != 0 || string(f.Payload[1:]) != "real-request" {
		t.Fatalf("unexpected control request: %+v err=%v", f, err)
	}
	if err := WriteFrame(inW, Frame{Type: FrameControl, StreamID: 0, Payload: append([]byte{1}, []byte("control-ack")...)}); err != nil {
		t.Fatal(err)
	}
	got := <-res
	if got.err != nil {
		t.Fatal(got.err)
	}
	if string(got.resp) != "control-ack" {
		t.Fatalf("Control consumed the stale notify answer: got %q", got.resp)
	}
}

func TestFrameSizeLimits(t *testing.T) {
	// A frame header announcing more than MaxFrameSize is refused on read.
	var b bytes.Buffer
	var hdr [13]byte
	hdr[0] = FrameData
	binary.BigEndian.PutUint32(hdr[9:13], uint32(MaxFrameSize+1))
	b.Write(hdr[:])
	if _, err := ReadFrame(&b); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("oversized header accepted: %v", err)
	}
	// Writing an oversized payload is refused too.
	big := make([]byte, MaxFrameSize+1)
	if err := WriteFrame(io.Discard, Frame{Type: FrameData, Payload: big}); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("oversized payload written: %v", err)
	}
}

func TestMuxOpenErrors(t *testing.T) {
	t.Run("closed mux refuses new streams", func(t *testing.T) {
		m, _, _ := pipedMux(t, nil, nil)
		m.CloseAll()
		c1, c2 := net.Pipe()
		defer c2.Close()
		_, err := m.Open(c1)
		if !errors.Is(err, ErrClosed) {
			t.Fatalf("Open after CloseAll: %v", err)
		}
		// The proposed connection is closed so the caller cannot leak it.
		if _, err := c2.Read(make([]byte, 1)); err == nil {
			t.Fatal("proposed connection was left open")
		}
	})

	t.Run("send failure closes the connection", func(t *testing.T) {
		m := NewMux(&failingWriter{err: errors.New("nope")}, nil, nil, nil)
		c1, c2 := net.Pipe()
		defer c2.Close()
		_, err := m.Open(c1)
		if err == nil || errors.Is(err, ErrClosed) {
			t.Fatalf("send failure not reported: %v", err)
		}
		if _, err := c2.Read(make([]byte, 1)); err == nil {
			t.Fatal("proposed connection was left open after a send failure")
		}
	})

	t.Run("registration failure closes the accepted connection", func(t *testing.T) {
		var accepted *spyConn
		m, _, _ := pipedMux(t, func(id uint64) (io.ReadWriteCloser, error) {
			accepted = &spyConn{}
			return accepted, nil
		}, nil)
		m.CloseAll()
		m.accept(21)
		if accepted == nil || !accepted.closed {
			t.Fatal("accepted connection leaked when registration failed")
		}
	})
}

func TestMuxAcceptRejection(t *testing.T) {
	t.Run("streams are refused without an accept handler", func(t *testing.T) {
		_, inW, outR := pipedMux(t, nil, nil)
		if err := WriteFrame(inW, Frame{Type: FrameOpen, StreamID: 5}); err != nil {
			t.Fatal(err)
		}
		f, err := ReadFrame(outR)
		if err != nil {
			t.Fatal(err)
		}
		if f.Type != FrameClose || f.StreamID != 5 || len(f.Payload) != 0 {
			t.Fatalf("peer open was not refused with a close frame: %+v", f)
		}
	})

	t.Run("accept failures refuse the stream", func(t *testing.T) {
		_, inW, outR := pipedMux(t, func(id uint64) (io.ReadWriteCloser, error) {
			return nil, errors.New("no backend")
		}, nil)
		if err := WriteFrame(inW, Frame{Type: FrameOpen, StreamID: 9}); err != nil {
			t.Fatal(err)
		}
		f, err := ReadFrame(outR)
		if err != nil {
			t.Fatal(err)
		}
		if f.Type != FrameClose || f.StreamID != 9 {
			t.Fatalf("peer open was not refused with a close frame: %+v", f)
		}
	})
}

func TestMuxFrameHandling(t *testing.T) {
	// Frames injected directly on the mux's reader cover the dispatch paths
	// a well-behaved peer normally drives.
	t.Run("ping is echoed", func(t *testing.T) {
		_, inW, outR := pipedMux(t, nil, nil)
		if err := WriteFrame(inW, Frame{Type: FramePing, Payload: []byte("ka")}); err != nil {
			t.Fatal(err)
		}
		f, err := ReadFrame(outR)
		if err != nil {
			t.Fatal(err)
		}
		if f.Type != FramePing || string(f.Payload) != "ka" {
			t.Fatalf("ping not echoed: %+v", f)
		}
	})

	t.Run("data for an unknown stream is dropped", func(t *testing.T) {
		_, inW, outR := pipedMux(t, nil, nil)
		if err := WriteFrame(inW, Frame{Type: FrameData, StreamID: 404, Payload: []byte("x")}); err != nil {
			t.Fatal(err)
		}
		assertSilent(t, outR)
	})

	t.Run("close for an unknown stream is ignored", func(t *testing.T) {
		_, inW, outR := pipedMux(t, nil, nil)
		if err := WriteFrame(inW, Frame{Type: FrameClose, StreamID: 404}); err != nil {
			t.Fatal(err)
		}
		assertSilent(t, outR)
	})

	t.Run("empty control payload is ignored", func(t *testing.T) {
		_, inW, outR := pipedMux(t, nil, nil)
		if err := WriteFrame(inW, Frame{Type: FrameControl, StreamID: 0}); err != nil {
			t.Fatal(err)
		}
		assertSilent(t, outR)
	})

	t.Run("unknown control kind is ignored", func(t *testing.T) {
		_, inW, outR := pipedMux(t, nil, nil)
		if err := WriteFrame(inW, Frame{Type: FrameControl, StreamID: 0, Payload: []byte{9, 'x'}}); err != nil {
			t.Fatal(err)
		}
		assertSilent(t, outR)
	})

	t.Run("control request without a handler answers empty", func(t *testing.T) {
		_, inW, outR := pipedMux(t, nil, nil)
		if err := WriteFrame(inW, Frame{Type: FrameControl, StreamID: 0, Payload: []byte{0, 'q'}}); err != nil {
			t.Fatal(err)
		}
		f, err := ReadFrame(outR)
		if err != nil {
			t.Fatal(err)
		}
		if f.Type != FrameControl || len(f.Payload) != 1 || f.Payload[0] != 1 {
			t.Fatalf("unexpected empty answer: %+v", f)
		}
	})
}

func TestStreamPumpLocalSendFailure(t *testing.T) {
	// A stream whose tunnel writes fail mid-pump is torn down and its local
	// connection is closed.
	muxInR, muxInW := net.Pipe()
	muxOutR, muxOutW := net.Pipe()
	sw := &switchWriter{w: muxOutW}
	local := make(chan net.Conn, 1)
	m := NewMux(sw, nil, func(id uint64) (io.ReadWriteCloser, error) {
		c1, c2 := net.Pipe()
		local <- c2 // the test writes into c2; the mux pumps c1
		return c1, nil
	}, nil)
	go m.Run(muxInR)
	t.Cleanup(func() {
		m.CloseAll()
		muxInR.Close()
		muxInW.Close()
		muxOutR.Close()
		muxOutW.Close()
	})

	if err := WriteFrame(muxInW, Frame{Type: FrameOpen, StreamID: 7}); err != nil {
		t.Fatal(err)
	}
	var testEnd net.Conn
	select {
	case testEnd = <-local:
	case <-time.After(2 * time.Second):
		t.Fatal("stream was not accepted")
	}
	defer testEnd.Close()

	// Happy path: local data is framed to the peer.
	if _, err := testEnd.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	f, err := ReadFrame(muxOutR)
	if err != nil || f.Type != FrameData || f.StreamID != 7 || string(f.Payload) != "hello" {
		t.Fatalf("local data not framed: %+v err=%v", f, err)
	}

	// Now the tunnel write fails mid-pump.
	sw.failFromNowOn()
	if _, err := testEnd.Write([]byte("more")); err != nil {
		t.Fatal(err)
	}
	_ = testEnd.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := testEnd.Read(make([]byte, 1)); err == nil {
		t.Fatal("local connection survived a tunnel write failure")
	}
}

func TestStreamLocalWriteFailureClosesStream(t *testing.T) {
	// Data delivered to a stream whose local connection rejects writes
	// tears the stream down; the pump goroutine then notifies the peer.
	muxInR, muxInW := net.Pipe()
	muxOutR, muxOutW := net.Pipe()
	local := newLocalRejectConn()
	m := NewMux(muxOutW, nil, func(id uint64) (io.ReadWriteCloser, error) { return local, nil }, nil)
	go m.Run(muxInR)
	t.Cleanup(func() {
		m.CloseAll()
		muxInR.Close()
		muxInW.Close()
		muxOutR.Close()
		muxOutW.Close()
	})

	if err := WriteFrame(muxInW, Frame{Type: FrameOpen, StreamID: 7}); err != nil {
		t.Fatal(err)
	}
	if err := WriteFrame(muxInW, Frame{Type: FrameData, StreamID: 7, Payload: []byte("x")}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-local.closed:
	case <-time.After(2 * time.Second):
		t.Fatal("local connection was not closed after a failed write")
	}
	_ = muxOutR.SetReadDeadline(time.Now().Add(2 * time.Second))
	f, err := ReadFrame(muxOutR)
	if err != nil {
		t.Fatal(err)
	}
	if f.Type != FrameClose || f.StreamID != 7 {
		t.Fatalf("stream teardown not notified to the peer: %+v", f)
	}
}

func TestCloseAllIsIdempotent(t *testing.T) {
	m, _, _ := pipedMux(t, nil, nil)
	spy := &spyConn{}
	if s := m.register(&Stream{mux: m, id: 3, conn: spy}); s == nil {
		t.Fatal("register refused an open mux")
	}
	m.CloseAll()
	if !spy.closed {
		t.Fatal("registered stream was not closed")
	}
	m.CloseAll() // a second close must not panic
}

func TestStreamCloseNotifiesPeerOnce(t *testing.T) {
	m, _, outR := pipedMux(t, nil, nil)
	c := &spyConn{}
	s := m.register(&Stream{mux: m, id: 4, conn: c})
	if s == nil {
		t.Fatal("register refused an open mux")
	}

	// The first close notifies the peer exactly once...
	//
	// Close writes the frame synchronously, so it must run beside the
	// reader on an unbuffered pipe.
	closed := make(chan error, 1)
	go func() { closed <- s.Close() }()
	_ = outR.SetReadDeadline(time.Now().Add(2 * time.Second))
	f, err := ReadFrame(outR)
	if err != nil || f.Type != FrameClose || f.StreamID != 4 {
		t.Fatalf("close frame missing: %+v err=%v", f, err)
	}
	if err := <-closed; err != nil {
		t.Fatal(err)
	}
	if !c.closed {
		t.Fatal("local connection not closed")
	}
	// ...and a second close is a no-op.
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	assertSilent(t, outR)
}

func TestControlEmptyPeerResponse(t *testing.T) {
	m, inW, outR := pipedMux(t, nil, nil)
	res := make(chan ctrlResult, 1)
	go func() {
		resp, err := m.Control([]byte("q"))
		res <- ctrlResult{resp, err}
	}()
	if f, err := ReadFrame(outR); err != nil || f.Type != FrameControl || f.Payload[0] != 0 || string(f.Payload[1:]) != "q" {
		t.Fatalf("unexpected request: %+v err=%v", f, err)
	}
	if err := WriteFrame(inW, Frame{Type: FrameControl, StreamID: 0, Payload: []byte{1}}); err != nil {
		t.Fatal(err)
	}
	got := <-res
	if got.err != nil || got.resp != nil {
		t.Fatalf("empty answer not normalized: %+v", got)
	}
}

func TestControlTimeoutAndLateAnswer(t *testing.T) {
	old := controlTimeout
	controlTimeout = 150 * time.Millisecond
	t.Cleanup(func() { controlTimeout = old })

	// A real TCP pair so the request write drains even though the peer
	// never reads it.
	a, b := tcpPair(t)
	t.Cleanup(func() { a.Close(); b.Close() })
	m := NewMux(a, nil, nil, nil)
	go m.Run(a)

	// The peer never answers; Control gives up after the injected timeout.
	start := time.Now()
	_, err := m.Control([]byte("anyone there?"))
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("silent peer: %v", err)
	}
	if elapsed := time.Since(start); elapsed < 100*time.Millisecond {
		t.Fatalf("Control returned after %s, before the injected timeout", elapsed)
	}

	// The peer answers late anyway. Frames are handled in order, so a ping
	// after the late answer proves the mux consumed (and dropped) the late
	// answer before the next exchange starts.
	_ = b.SetDeadline(time.Now().Add(5 * time.Second))
	if err := WriteFrame(b, Frame{Type: FrameControl, StreamID: 0, Payload: append([]byte{1}, []byte("late")...)}); err != nil {
		t.Fatal(err)
	}
	if err := WriteFrame(b, Frame{Type: FramePing, Payload: []byte("sync")}); err != nil {
		t.Fatal(err)
	}
	// The peer's receive stream first carries the request from the
	// timed-out exchange, then the ping echo.
	if f, err := ReadFrame(b); err != nil || f.Type != FrameControl || f.Payload[0] != 0 || string(f.Payload[1:]) != "anyone there?" {
		t.Fatalf("unexpected inbound at the peer: %+v err=%v", f, err)
	}
	if f, err := ReadFrame(b); err != nil || f.Type != FramePing || string(f.Payload) != "sync" {
		t.Fatalf("ping sync missing, late answer not processed: %+v err=%v", f, err)
	}

	// The next exchange must see its own answer, not the late one.
	res := make(chan ctrlResult, 1)
	go func() {
		resp, err := m.Control([]byte("fresh"))
		res <- ctrlResult{resp, err}
	}()
	if f, err := ReadFrame(b); err != nil || f.Type != FrameControl || f.Payload[0] != 0 || string(f.Payload[1:]) != "fresh" {
		t.Fatalf("unexpected control request: %+v err=%v", f, err)
	}
	if err := WriteFrame(b, Frame{Type: FrameControl, StreamID: 0, Payload: append([]byte{1}, []byte("answer")...)}); err != nil {
		t.Fatal(err)
	}
	got := <-res
	if got.err != nil || string(got.resp) != "answer" {
		t.Fatalf("Control returned %q, %v; the late answer poisoned the exchange", got.resp, got.err)
	}
}

func tcpPair(t *testing.T) (net.Conn, net.Conn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ch := make(chan net.Conn, 1)
	go func() {
		c, err := ln.Accept()
		if err == nil {
			ch <- c
		}
	}()
	a, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		ln.Close()
		t.Fatal(err)
	}
	b := <-ch
	ln.Close()
	return a, b
}
