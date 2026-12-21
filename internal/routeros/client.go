package routeros

import (
	"bufio"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

// ErrorKind mengklasifikasikan kegagalan client RouterOS.
type ErrorKind string

const (
	// KindUnavailable: koneksi gagal sebelum response (retry list diizinkan).
	KindUnavailable ErrorKind = "unavailable"
	// KindTimeout: dial, handshake, atau operasi melewati batas waktu.
	KindTimeout ErrorKind = "timeout"
	// KindAuth: login RouterOS ditolak.
	KindAuth ErrorKind = "auth"
	// KindTLSPin: fingerprint certificate tidak cocok dengan pin SHA-256.
	KindTLSPin ErrorKind = "tls_pin"
	// KindAPI: RouterOS membalas !trap atau !fatal.
	KindAPI ErrorKind = "api"
	// KindProtocol: balasan API tidak valid.
	KindProtocol ErrorKind = "protocol"
)

// Error adalah error client RouterOS yang aman (tidak pernah memuat password).
type Error struct {
	Kind    ErrorKind
	Message string
	Err     error
}

func (e *Error) Error() string {
	if e.Err != nil && e.Message != "" {
		return "routeros " + string(e.Kind) + ": " + e.Message + ": " + e.Err.Error()
	}
	if e.Message != "" {
		return "routeros " + string(e.Kind) + ": " + e.Message
	}
	if e.Err != nil {
		return "routeros " + string(e.Kind) + ": " + e.Err.Error()
	}
	return "routeros " + string(e.Kind)
}

// Unwrap mengembalikan error penyebab.
func (e *Error) Unwrap() error { return e.Err }

// IsKind memeriksa apakah err adalah *Error dengan kind tertentu.
func IsKind(err error, kind ErrorKind) bool {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind == kind
	}
	return false
}

// IsTimeout melaporkan apakah err disebabkan timeout RouterOS API.
func IsTimeout(err error) bool {
	if err == nil {
		return false
	}
	return IsKind(err, KindTimeout) || errors.Is(err, context.DeadlineExceeded)
}

// IsConnectError melaporkan apakah err adalah kegagalan koneksi sebelum
// response (layak di-retry untuk operasi baca seperti list target).
func IsConnectError(err error) bool {
	return IsKind(err, KindUnavailable)
}

// ClientConfig adalah konfigurasi client RouterOS API.
type ClientConfig struct {
	Host         string
	Port         int
	TLS          bool
	TLSPinSHA256 string
	User         string
	Password     string
	DialTimeout  time.Duration
	Timeout      time.Duration
}

// Client adalah implementasi RouterClient memakai TCP atau TLS dengan pinning
// fingerprint SHA-256. Satu Call membuka koneksi, login, menjalankan satu
// perintah, lalu menutup koneksi.
type Client struct {
	cfg         ClientConfig
	pin         []byte
	dialTimeout time.Duration
	timeout     time.Duration
}

var _ RouterClient = (*Client)(nil)

// NewClient memvalidasi konfigurasi dan membuat client.
func NewClient(cfg ClientConfig) (*Client, error) {
	if strings.TrimSpace(cfg.Host) == "" {
		return nil, errors.New("routeros: host API wajib diisi")
	}
	if cfg.Port <= 0 || cfg.Port > 65535 {
		return nil, errors.New("routeros: port API tidak valid")
	}
	c := &Client{
		cfg:         cfg,
		dialTimeout: cfg.DialTimeout,
		timeout:     cfg.Timeout,
	}
	if c.dialTimeout <= 0 {
		c.dialTimeout = 3 * time.Second
	}
	if c.timeout <= 0 {
		c.timeout = 5 * time.Second
	}
	if cfg.TLS {
		pin, err := decodePin(cfg.TLSPinSHA256)
		if err != nil {
			return nil, fmt.Errorf("routeros: pin TLS tidak valid: %w", err)
		}
		c.pin = pin
	}
	return c, nil
}

func decodePin(s string) ([]byte, error) {
	clean := strings.ReplaceAll(strings.TrimSpace(s), ":", "")
	if len(clean) != 64 {
		return nil, errors.New("pin SHA-256 harus 64 karakter hex")
	}
	pin, err := hex.DecodeString(clean)
	if err != nil {
		return nil, errors.New("pin SHA-256 bukan hex yang valid")
	}
	return pin, nil
}

// Call menjalankan satu perintah API. words[0] adalah command (misalnya
// "/ppp/profile/print"), word berikutnya atribut ("=name=value") atau query.
// Record !re dikembalikan sebagai map nama atribut ke nilai.
func (c *Client) Call(ctx context.Context, words []string) ([]map[string]string, error) {
	if len(words) == 0 || !strings.HasPrefix(words[0], "/") {
		return nil, &Error{Kind: KindProtocol, Message: "perintah API tidak valid"}
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	conn, err := c.dial(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	br := bufio.NewReader(conn)
	if err := c.login(ctx, conn, br); err != nil {
		return nil, err
	}
	if err := writeAll(conn, EncodeSentence(words)); err != nil {
		return nil, classifyNetErr(ctx, err)
	}
	return c.readResponse(ctx, br)
}

func (c *Client) dial(ctx context.Context) (net.Conn, error) {
	d := net.Dialer{Timeout: c.dialTimeout}
	address := net.JoinHostPort(c.cfg.Host, strconv.Itoa(c.cfg.Port))
	raw, err := d.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, classifyNetErr(ctx, err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = raw.SetDeadline(deadline)
	}
	if !c.cfg.TLS {
		return raw, nil
	}
	pin := c.pin
	tlsCfg := &tls.Config{
		// Verifikasi certificate dilakukan manual dengan pinning fingerprint
		// SHA-256 di VerifyPeerCertificate (bukan trust store CA).
		InsecureSkipVerify: true, //nolint:gosec // pinning eksplisit di bawah
		MinVersion:         tls.VersionTLS12,
		ServerName:         c.cfg.Host,
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return &Error{Kind: KindTLSPin, Message: "server tidak mengirim certificate"}
			}
			sum := sha256.Sum256(rawCerts[0])
			if subtle.ConstantTimeCompare(sum[:], pin) != 1 {
				return &Error{Kind: KindTLSPin, Message: "fingerprint certificate SHA-256 tidak cocok dengan pin"}
			}
			return nil
		},
	}
	tlsConn := tls.Client(raw, tlsCfg)
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		_ = raw.Close()
		var re *Error
		if errors.As(err, &re) {
			return nil, re
		}
		return nil, classifyNetErr(ctx, err)
	}
	return tlsConn, nil
}

func (c *Client) login(ctx context.Context, conn net.Conn, br *bufio.Reader) error {
	// Login modern RouterOS >= 6.43: name dan password dikirim dalam satu
	// sentence /login.
	words := []string{"/login", "=name=" + c.cfg.User, "=password=" + c.cfg.Password}
	if err := writeAll(conn, EncodeSentence(words)); err != nil {
		return classifyNetErr(ctx, err)
	}
	challenge := ""
	for {
		sentence, err := ReadSentence(br)
		if err != nil {
			return classifyReadErr(ctx, err)
		}
		if len(sentence) == 0 {
			continue
		}
		switch sentence[0] {
		case "!done":
			attrs := parseAttrs(sentence[1:])
			if ret := attrs["ret"]; ret != "" {
				challenge = ret
			}
			if challenge == "" {
				return nil
			}
		case "!trap", "!fatal":
			attrs := parseAttrs(sentence[1:])
			msg := attrs["message"]
			if msg == "" {
				msg = "login RouterOS ditolak"
			}
			return &Error{Kind: KindAuth, Message: msg}
		}
		if challenge != "" {
			break
		}
	}

	// Fallback RouterOS lama (< 6.43): challenge-response MD5.
	digest, err := legacyLoginResponse(challenge, c.cfg.Password)
	if err != nil {
		return &Error{Kind: KindAuth, Message: "challenge login RouterOS tidak valid", Err: err}
	}
	legacyWords := []string{"/login", "=name=" + c.cfg.User, "=password=00" + digest}
	if err := writeAll(conn, EncodeSentence(legacyWords)); err != nil {
		return classifyNetErr(ctx, err)
	}
	for {
		sentence, err := ReadSentence(br)
		if err != nil {
			return classifyReadErr(ctx, err)
		}
		if len(sentence) == 0 {
			continue
		}
		switch sentence[0] {
		case "!done":
			return nil
		case "!trap", "!fatal":
			attrs := parseAttrs(sentence[1:])
			msg := attrs["message"]
			if msg == "" {
				msg = "login RouterOS ditolak"
			}
			return &Error{Kind: KindAuth, Message: msg}
		}
	}
}

func legacyLoginResponse(challengeHex, password string) (string, error) {
	challenge, err := hex.DecodeString(challengeHex)
	if err != nil {
		return "", err
	}
	h := md5.New()
	h.Write([]byte{0}) //nolint:errcheck // hash.Write tidak pernah error
	h.Write([]byte(password))
	h.Write(challenge)
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (c *Client) readResponse(ctx context.Context, br *bufio.Reader) ([]map[string]string, error) {
	var records []map[string]string
	for {
		sentence, err := ReadSentence(br)
		if err != nil {
			return nil, classifyReadErr(ctx, err)
		}
		if len(sentence) == 0 {
			continue
		}
		switch sentence[0] {
		case "!re":
			records = append(records, parseAttrs(sentence[1:]))
		case "!done":
			return records, nil
		case "!trap":
			attrs := parseAttrs(sentence[1:])
			return nil, apiTrapError(attrs, sentence[1:])
		case "!fatal":
			attrs := parseAttrs(sentence[1:])
			msg := attrs["message"]
			if msg == "" {
				msg = "RouterOS menutup koneksi (!fatal)"
			}
			return nil, &Error{Kind: KindAPI, Message: msg}
		default:
			// Sentence lain seperti !empty diabaikan.
		}
	}
}

func apiTrapError(attrs map[string]string, words []string) error {
	msg := attrs["message"]
	if msg == "" && len(words) > 0 {
		msg = strings.Join(words, " ")
	}
	if msg == "" {
		msg = "RouterOS menolak perintah (!trap)"
	}
	return &Error{Kind: KindAPI, Message: msg}
}

// parseAttrs mengubah word balasan API menjadi map. RouterOS mengirim
// properti sebagai "=name=value" dan ".id" sebagai "=.id=*1" (kadang
// ".id=*1"); keduanya dinormalkan menjadi key "name" dan "id".
func parseAttrs(words []string) map[string]string {
	attrs := make(map[string]string, len(words))
	for _, w := range words {
		if len(w) < 2 {
			continue
		}
		if w[0] != '=' && w[0] != '.' {
			continue
		}
		k, v, ok := strings.Cut(w[1:], "=")
		if !ok {
			continue
		}
		k = strings.TrimPrefix(k, ".")
		if k == "" {
			continue
		}
		attrs[k] = v
	}
	return attrs
}

func writeAll(conn net.Conn, data []byte) error {
	for len(data) > 0 {
		n, err := conn.Write(data)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}

func classifyNetErr(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	var re *Error
	if errors.As(err, &re) {
		return re
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, context.Canceled) {
		return &Error{Kind: KindTimeout, Message: "timeout", Err: err}
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return &Error{Kind: KindTimeout, Message: "timeout", Err: err}
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return &Error{Kind: KindTimeout, Message: "timeout", Err: ctxErr}
	}
	return &Error{Kind: KindUnavailable, Message: "koneksi ke RouterOS API gagal", Err: err}
}

func classifyReadErr(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	var re *Error
	if errors.As(err, &re) {
		return re
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return &Error{Kind: KindUnavailable, Message: "koneksi ditutup RouterOS", Err: err}
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, context.Canceled) {
		return &Error{Kind: KindTimeout, Message: "timeout", Err: err}
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return &Error{Kind: KindTimeout, Message: "timeout", Err: err}
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return &Error{Kind: KindTimeout, Message: "timeout", Err: ctxErr}
	}
	return &Error{Kind: KindProtocol, Message: "balasan RouterOS API tidak valid", Err: err}
}
