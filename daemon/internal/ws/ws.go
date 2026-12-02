package ws

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// Frame opcodes per RFC 6455 Section 5.2.
const (
	OpContinuation = 0x0
	OpText         = 0x1
	OpBinary       = 0x2
	OpClose        = 0x8
	OpPing         = 0x9
	OpPong         = 0xA
)

const maxPayloadBytes = 1 << 20 // 1 MiB safety cap

// Conn is an RFC 6455 WebSocket connection supporting concurrent writes and sequential reads.
type Conn struct {
	nc       net.Conn
	br       *bufio.Reader
	isClient bool

	writeMu sync.Mutex
	closed  bool
}

// Upgrade performs an RFC 6455 HTTP-to-WebSocket server handshake.
func Upgrade(w http.ResponseWriter, r *http.Request) (*Conn, error) {
	if !headerContainsToken(r.Header, "Connection", "upgrade") ||
		!headerContainsToken(r.Header, "Upgrade", "websocket") {
		http.Error(w, "websocket upgrade required", http.StatusUpgradeRequired)
		return nil, errors.New("ws: missing Upgrade/Connection headers")
	}
	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if key == "" {
		http.Error(w, "missing Sec-WebSocket-Key", http.StatusBadRequest)
		return nil, errors.New("ws: missing Sec-WebSocket-Key")
	}

	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "hijacking unsupported", http.StatusInternalServerError)
		return nil, errors.New("ws: ResponseWriter does not implement http.Hijacker")
	}

	nc, brw, err := hj.Hijack()
	if err != nil {
		return nil, fmt.Errorf("ws: hijack failed: %w", err)
	}
	_ = nc.SetDeadline(time.Time{})

	accept := computeAcceptKey(key)
	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n\r\n"

	if _, err := nc.Write([]byte(resp)); err != nil {
		_ = nc.Close()
		return nil, fmt.Errorf("ws: handshake write failed: %w", err)
	}

	return &Conn{
		nc:       nc,
		br:       brw.Reader,
		isClient: false,
	}, nil
}

// Dial connects to a `ws://` URL with an optional bearer token (used in integration tests and CLI diagnostics).
func Dial(rawURL string, bearerToken string, timeout time.Duration) (*Conn, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "ws" {
		return nil, fmt.Errorf("ws: unsupported scheme %q (expected ws)", u.Scheme)
	}
	host := u.Host
	if !strings.Contains(host, ":") {
		host += ":80"
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	nc, err := net.DialTimeout("tcp", host, timeout)
	if err != nil {
		return nil, err
	}

	keyBytes := make([]byte, 16)
	if _, err := rand.Read(keyBytes); err != nil {
		_ = nc.Close()
		return nil, err
	}
	secKey := base64.StdEncoding.EncodeToString(keyBytes)

	reqURI := u.RequestURI()
	if reqURI == "" {
		reqURI = "/"
	}

	var hdr strings.Builder
	hdr.WriteString("GET " + reqURI + " HTTP/1.1\r\n")
	hdr.WriteString("Host: " + u.Host + "\r\n")
	hdr.WriteString("Upgrade: websocket\r\n")
	hdr.WriteString("Connection: Upgrade\r\n")
	hdr.WriteString("Sec-WebSocket-Version: 13\r\n")
	hdr.WriteString("Sec-WebSocket-Key: " + secKey + "\r\n")
	if bearerToken != "" {
		hdr.WriteString("Authorization: Bearer " + bearerToken + "\r\n")
	}
	hdr.WriteString("\r\n")

	_ = nc.SetDeadline(time.Now().Add(timeout))
	if _, err := nc.Write([]byte(hdr.String())); err != nil {
		_ = nc.Close()
		return nil, err
	}

	br := bufio.NewReader(nc)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet})
	if err != nil {
		_ = nc.Close()
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusSwitchingProtocols {
		_ = nc.Close()
		return nil, fmt.Errorf("ws: unexpected handshake status %d", resp.StatusCode)
	}
	if resp.Header.Get("Sec-WebSocket-Accept") != computeAcceptKey(secKey) {
		_ = nc.Close()
		return nil, errors.New("ws: invalid Sec-WebSocket-Accept")
	}
	_ = nc.SetDeadline(time.Time{})

	return &Conn{
		nc:       nc,
		br:       br,
		isClient: true,
	}, nil
}

// ReadText reads the next complete text/binary message, automatically answering Ping frames.
func (c *Conn) ReadText() ([]byte, error) {
	var messageBuf []byte
	var assembling bool

	for {
		fin, opcode, payload, err := c.readFrame()
		if err != nil {
			return nil, err
		}

		switch opcode {
		case OpPing:
			_ = c.WriteFrame(OpPong, payload)
		case OpPong:
			continue
		case OpClose:
			_ = c.WriteFrame(OpClose, nil)
			_ = c.Close()
			return nil, io.EOF
		case OpText, OpBinary:
			if fin {
				return payload, nil
			}
			assembling = true
			messageBuf = append(messageBuf[:0], payload...)
		case OpContinuation:
			if !assembling {
				return nil, errors.New("ws: unexpected continuation frame")
			}
			if len(messageBuf)+len(payload) > maxPayloadBytes {
				return nil, errors.New("ws: fragmented payload exceeds limit")
			}
			messageBuf = append(messageBuf, payload...)
			if fin {
				assembling = false
				out := make([]byte, len(messageBuf))
				copy(out, messageBuf)
				return out, nil
			}
		default:
			return nil, fmt.Errorf("ws: unsupported opcode 0x%x", opcode)
		}
	}
}

// WriteJSON serializes v to JSON and sends it as an OpText WebSocket frame.
func (c *Conn) WriteJSON(v interface{}) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.WriteFrame(OpText, data)
}

// WriteFrame writes a single WebSocket frame (masked when client, unmasked when server).
func (c *Conn) WriteFrame(opcode byte, payload []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	if c.closed {
		return net.ErrClosed
	}

	var header [14]byte
	header[0] = 0x80 | (opcode & 0x0F) // FIN = 1
	hdrLen := 2

	maskBit := byte(0)
	if c.isClient {
		maskBit = 0x80
	}

	n := len(payload)
	switch {
	case n < 126:
		header[1] = maskBit | byte(n)
	case n <= 65535:
		header[1] = maskBit | 126
		binary.BigEndian.PutUint16(header[2:4], uint16(n))
		hdrLen = 4
	default:
		header[1] = maskBit | 127
		binary.BigEndian.PutUint64(header[2:10], uint64(n))
		hdrLen = 10
	}

	var framePayload []byte
	if c.isClient {
		var maskKey [4]byte
		if _, err := rand.Read(maskKey[:]); err != nil {
			return err
		}
		copy(header[hdrLen:hdrLen+4], maskKey[:])
		hdrLen += 4
		framePayload = make([]byte, n)
		for i := 0; i < n; i++ {
			framePayload[i] = payload[i] ^ maskKey[i%4]
		}
	} else {
		framePayload = payload
	}

	_ = c.nc.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if _, err := c.nc.Write(header[:hdrLen]); err != nil {
		return err
	}
	if len(framePayload) > 0 {
		if _, err := c.nc.Write(framePayload); err != nil {
			return err
		}
	}
	_ = c.nc.SetWriteDeadline(time.Time{})
	return nil
}

// Close closes the underlying TCP connection safely.
func (c *Conn) Close() error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	return c.nc.Close()
}

func (c *Conn) readFrame() (fin bool, opcode byte, payload []byte, err error) {
	var b [2]byte
	if _, err := io.ReadFull(c.br, b[:]); err != nil {
		return false, 0, nil, err
	}
	fin = (b[0] & 0x80) != 0
	opcode = b[0] & 0x0F
	masked := (b[1] & 0x80) != 0
	length := uint64(b[1] & 0x7F)

	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}

	if length > maxPayloadBytes {
		return false, 0, nil, errors.New("ws: frame payload too large")
	}

	var maskKey [4]byte
	if masked {
		if _, err := io.ReadFull(c.br, maskKey[:]); err != nil {
			return false, 0, nil, err
		}
	}

	payload = make([]byte, int(length))
	if length > 0 {
		if _, err := io.ReadFull(c.br, payload); err != nil {
			return false, 0, nil, err
		}
		if masked {
			for i := range payload {
				payload[i] ^= maskKey[i%4]
			}
		}
	}
	return fin, opcode, payload, nil
}

func computeAcceptKey(secKey string) string {
	h := sha1.New()
	_, _ = h.Write([]byte(secKey + wsGUID))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

func headerContainsToken(h http.Header, key string, token string) bool {
	for _, v := range h.Values(key) {
		for _, part := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return true
			}
		}
	}
	return false
}
