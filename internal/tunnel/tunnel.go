// Package tunnel implements the framed multiplexer carried inside an HTTP/2
// CONNECT stream between a provider and a lighthouse. It carries the provider's
// cache updates, invitation relay streams, control messages, and lighthouse
// observations; hosts never open a tunnel or reach the provider directly.
package tunnel

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"
)

// Frame types.
const (
	FrameOpen    byte = 1
	FrameData    byte = 2
	FrameClose   byte = 3
	FrameControl byte = 4
	FramePing    byte = 5
)

// MaxFrameSize bounds a single frame payload.
const MaxFrameSize = 1 << 20

// ErrClosed is returned when the underlying tunnel is closed.
var ErrClosed = errors.New("tunnel closed")

// Frame is one multiplexer frame.
type Frame struct {
	Type     byte
	StreamID uint64
	Payload  []byte
}

// ReadFrame reads one frame from r.
func ReadFrame(r io.Reader) (Frame, error) {
	var hdr [13]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return Frame{}, err
	}
	f := Frame{Type: hdr[0], StreamID: binary.BigEndian.Uint64(hdr[1:9])}
	n := binary.BigEndian.Uint32(hdr[9:13])
	if n > MaxFrameSize {
		return Frame{}, fmt.Errorf("frame too large: %d", n)
	}
	if n > 0 {
		f.Payload = make([]byte, n)
		if _, err := io.ReadFull(r, f.Payload); err != nil {
			return Frame{}, err
		}
	}
	return f, nil
}

// WriteFrame writes one frame to w. The caller must serialize writes.
func WriteFrame(w io.Writer, f Frame) error {
	if len(f.Payload) > MaxFrameSize {
		return fmt.Errorf("frame too large: %d", len(f.Payload))
	}
	var hdr [13]byte
	hdr[0] = f.Type
	binary.BigEndian.PutUint64(hdr[1:9], f.StreamID)
	binary.BigEndian.PutUint32(hdr[9:13], uint32(len(f.Payload)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	if len(f.Payload) > 0 {
		if _, err := w.Write(f.Payload); err != nil {
			return err
		}
	}
	return nil
}

// Flusher is implemented by writers that buffer.
type Flusher interface{ Flush() error }

// Mux multiplexes byte streams over a single tunnel.
type Mux struct {
	w         io.Writer
	flush     func() error
	onAccept  func(id uint64) (io.ReadWriteCloser, error)
	onControl func([]byte) ([]byte, error)

	mu             sync.Mutex
	nextID         uint64
	streams        map[uint64]*Stream
	controlMu      sync.Mutex
	controlCh      chan []byte
	controlPending bool
	closed         bool
}

// NewMux creates a mux. onAccept is called for streams opened by the peer;
// it must return the local end of the connection. onControl handles control
// messages and may return a response.
func NewMux(w io.Writer, flush func() error, onAccept func(id uint64) (io.ReadWriteCloser, error), onControl func([]byte) ([]byte, error)) *Mux {
	if flush == nil {
		flush = func() error { return nil }
	}
	return &Mux{
		w: w, flush: flush, onAccept: onAccept, onControl: onControl,
		nextID: 2, streams: map[uint64]*Stream{}, controlCh: make(chan []byte, 1),
	}
}

// Run reads frames until the tunnel closes.
func (m *Mux) Run(r io.Reader) error {
	for {
		f, err := ReadFrame(r)
		if err != nil {
			m.CloseAll()
			return err
		}
		switch f.Type {
		case FrameOpen:
			m.accept(f.StreamID)
		case FrameData:
			m.mu.Lock()
			s := m.streams[f.StreamID]
			m.mu.Unlock()
			if s != nil {
				if _, err := s.localWrite(f.Payload); err != nil {
					m.closeStream(f.StreamID, false)
				}
			}
		case FrameClose:
			m.closeStream(f.StreamID, false)
		case FrameControl:
			if len(f.Payload) == 0 {
				continue
			}
			switch f.Payload[0] {
			case 0: // request
				var resp []byte
				if m.onControl != nil {
					r, err := m.onControl(f.Payload[1:])
					if err == nil && r != nil {
						resp = r
					}
				}
				_ = m.send(FrameControl, 0, append([]byte{1}, resp...))
			case 1: // response
				// Only queue responses that belong to a waiting Control
				// exchange. An answer to a Notify, or a late answer after a
				// Control timed out, has no waiter; dropping it here keeps a
				// later exchange from consuming a stale response.
				m.mu.Lock()
				if m.controlPending {
					select {
					case m.controlCh <- f.Payload[1:]:
					default:
					}
				}
				m.mu.Unlock()
			}
		case FramePing:
			_ = m.send(FramePing, 0, f.Payload)
		}
	}
}

func (m *Mux) accept(id uint64) {
	if m.onAccept == nil {
		_ = m.send(FrameClose, id, nil)
		return
	}
	conn, err := m.onAccept(id)
	if err != nil {
		_ = m.send(FrameClose, id, nil)
		return
	}
	s := m.register(&Stream{mux: m, id: id, conn: conn})
	if s == nil {
		conn.Close()
		return
	}
	go s.pumpLocal()
}

// Open opens a new stream and starts pumping conn.
func (m *Mux) Open(conn io.ReadWriteCloser) (*Stream, error) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		conn.Close()
		return nil, ErrClosed
	}
	id := m.nextID
	m.nextID += 2
	m.mu.Unlock()
	if err := m.send(FrameOpen, id, nil); err != nil {
		conn.Close()
		return nil, err
	}
	s := m.register(&Stream{mux: m, id: id, conn: conn})
	if s == nil {
		conn.Close()
		return nil, ErrClosed
	}
	go s.pumpLocal()
	return s, nil
}

func (m *Mux) register(s *Stream) *Stream {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil
	}
	m.streams[s.id] = s
	return s
}

func (m *Mux) send(t byte, id uint64, payload []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if err := WriteFrame(m.w, Frame{Type: t, StreamID: id, Payload: payload}); err != nil {
		return err
	}
	return m.flush()
}

func (m *Mux) closeStream(id uint64, notify bool) {
	m.mu.Lock()
	s := m.streams[id]
	if s != nil {
		delete(m.streams, id)
	}
	m.mu.Unlock()
	if s != nil {
		s.conn.Close()
	}
	if notify {
		_ = m.send(FrameClose, id, nil)
	}
}

// controlTimeout bounds the wait for a peer's control response.
var controlTimeout = 30 * time.Second

// Control sends a control message and waits for a response.
func (m *Mux) Control(payload []byte) ([]byte, error) {
	m.controlMu.Lock()
	defer m.controlMu.Unlock()
	// Drop a late answer to a previous exchange (for example a peer's
	// answer to a Notify) so it cannot be mistaken for this one.
	select {
	case <-m.controlCh:
	default:
	}
	// Mark the exchange in flight before the request leaves so a fast peer
	// cannot answer before the response path is armed.
	m.mu.Lock()
	m.controlPending = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.controlPending = false
		m.mu.Unlock()
	}()
	if err := m.send(FrameControl, 0, append([]byte{0}, payload...)); err != nil {
		return nil, err
	}
	// The peer's response is delivered as a control frame and mirrored
	// into controlCh by Run while this exchange is in flight.
	select {
	case resp := <-m.controlCh:
		if len(resp) == 0 {
			return nil, nil
		}
		return resp, nil
	case <-time.After(controlTimeout):
		return nil, fmt.Errorf("control response timed out")
	}
}

// Notify sends a control message without waiting for the response. The peer
// may still answer; the answer is discarded.
func (m *Mux) Notify(payload []byte) error {
	return m.send(FrameControl, 0, append([]byte{0}, payload...))
}

// CloseAll closes every stream.
func (m *Mux) CloseAll() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	streams := make([]*Stream, 0, len(m.streams))
	for _, s := range m.streams {
		streams = append(streams, s)
	}
	m.streams = map[uint64]*Stream{}
	m.mu.Unlock()
	for _, s := range streams {
		s.conn.Close()
	}
}

// Stream is one multiplexed connection.
type Stream struct {
	mux  *Mux
	id   uint64
	conn io.ReadWriteCloser

	writeMu sync.Mutex
	once    sync.Once
}

func (s *Stream) localWrite(p []byte) (int, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return s.conn.Write(p)
}

func (s *Stream) pumpLocal() {
	buf := make([]byte, 32*1024)
	for {
		n, err := s.conn.Read(buf)
		if n > 0 {
			if werr := s.mux.send(FrameData, s.id, buf[:n]); werr != nil {
				s.Close()
				return
			}
		}
		if err != nil {
			s.Close()
			return
		}
	}
}

// Close closes the stream and notifies the peer once.
func (s *Stream) Close() error {
	s.once.Do(func() {
		s.mux.closeStream(s.id, true)
	})
	return nil
}

// ID returns the stream identifier.
func (s *Stream) ID() uint64 { return s.id }
