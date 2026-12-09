package tunnel

import (
	"bytes"
	"io"
	"net"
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
