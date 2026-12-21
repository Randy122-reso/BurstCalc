package routeros

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"fmt"
	"math/big"
	"net"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeSetAction struct {
	Delay     time.Duration
	Trap      string
	SkipApply bool
	Drop      bool
}

type fakePrintAction struct {
	Delay time.Duration
	Trap  string
	Drop  bool
}

type fakeRouter struct {
	user     string
	password string
	identity string

	legacy          bool
	legacyChallenge string

	ln net.Listener

	mu       sync.Mutex
	objects  map[string]map[string]map[string]string
	nextID   int
	commands [][]string
	logins   [][]string
	onSet    func(path string, words []string) fakeSetAction
	onPrint  func(path string, words []string) fakePrintAction
	closed   bool

	wg sync.WaitGroup
}

func newFakeRouter(t *testing.T) *fakeRouter {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen fake router: %v", err)
	}
	return startFakeRouter(t, ln)
}

func startFakeRouter(t *testing.T, ln net.Listener) *fakeRouter {
	t.Helper()
	f := &fakeRouter{
		user:            "burstcalc",
		password:        "rahasia-panjang-32-karakter-123456",
		identity:        "RB5009-TEST",
		legacyChallenge: "0123456789abcdef0123456789abcdef",
		ln:              ln,
		objects:         make(map[string]map[string]map[string]string),
	}
	go f.acceptLoop()
	t.Cleanup(f.Close)
	return f
}

func (f *fakeRouter) acceptLoop() {
	for {
		conn, err := f.ln.Accept()
		if err != nil {
			return
		}
		f.wg.Add(1)
		go f.handle(conn)
	}
}

func (f *fakeRouter) Close() {
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return
	}
	f.closed = true
	f.mu.Unlock()
	_ = f.ln.Close()
	done := make(chan struct{})
	go func() {
		f.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
}

func (f *fakeRouter) port() int {
	return f.ln.Addr().(*net.TCPAddr).Port
}

func (f *fakeRouter) add(path string, fields map[string]string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	id := fmt.Sprintf("*%X", f.nextID)
	if f.objects[path] == nil {
		f.objects[path] = make(map[string]map[string]string)
	}
	cp := make(map[string]string, len(fields))
	for k, v := range fields {
		cp[k] = v
	}
	f.objects[path][id] = cp
	return id
}

func (f *fakeRouter) field(path, id, key string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.objects[path][id][key]
}

func (f *fakeRouter) commandsFor(command string) [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out [][]string
	for _, c := range f.commands {
		if len(c) > 0 && c[0] == command {
			out = append(out, append([]string(nil), c...))
		}
	}
	return out
}

func (f *fakeRouter) allCommands() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([][]string, 0, len(f.commands))
	for _, c := range f.commands {
		out = append(out, append([]string(nil), c...))
	}
	return out
}

func (f *fakeRouter) clearCommands() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.commands = nil
}

func (f *fakeRouter) loginCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.logins)
}

func (f *fakeRouter) handle(conn net.Conn) {
	defer f.wg.Done()
	defer conn.Close()
	br := bufio.NewReader(conn)
	authenticated := false
	legacyStage := 0
	for {
		words, err := ReadSentence(br)
		if err != nil {
			return
		}
		if len(words) == 0 {
			continue
		}
		if words[0] == "/login" {
			attrs := parseAttrs(words[1:])
			f.mu.Lock()
			f.logins = append(f.logins, append([]string(nil), words...))
			f.mu.Unlock()

			if f.legacy {
				if legacyStage == 0 {
					legacyStage = 1
					_ = writeSentence(conn, []string{"!done", "=ret=" + f.legacyChallenge})
					continue
				}
				ch, _ := hex.DecodeString(f.legacyChallenge)
				h := md5.New()
				h.Write([]byte{0})
				h.Write([]byte(f.password))
				h.Write(ch)
				expected := "00" + hex.EncodeToString(h.Sum(nil))
				if attrs["name"] == f.user && attrs["password"] == expected {
					authenticated = true
					_ = writeSentence(conn, []string{"!done"})
				} else {
					_ = writeSentence(conn, []string{"!trap", "=message=invalid user name or password (6)"})
				}
				continue
			}

			if attrs["name"] == f.user && attrs["password"] == f.password {
				authenticated = true
				_ = writeSentence(conn, []string{"!done"})
			} else {
				_ = writeSentence(conn, []string{"!trap", "=message=invalid user name or password (6)"})
			}
			continue
		}
		if !authenticated {
			_ = writeSentence(conn, []string{"!trap", "=message=not logged in"})
			continue
		}
		if !f.dispatch(conn, words) {
			return
		}
	}
}

func writeSentence(conn net.Conn, words []string) bool {
	_, err := conn.Write(EncodeSentence(words))
	return err == nil
}

func (f *fakeRouter) dispatch(conn net.Conn, words []string) bool {
	cmd := words[0]
	f.mu.Lock()
	f.commands = append(f.commands, append([]string(nil), words...))
	onSet := f.onSet
	onPrint := f.onPrint
	f.mu.Unlock()

	switch {
	case cmd == "/system/identity/print":
		act := fakePrintAction{}
		if onPrint != nil {
			act = onPrint(cmd, words)
		}
		if act.Drop {
			return false
		}
		if act.Delay > 0 {
			time.Sleep(act.Delay)
		}
		if act.Trap != "" {
			_ = writeSentence(conn, []string{"!trap", "=message=" + act.Trap})
			_ = writeSentence(conn, []string{"!done"})
			return true
		}
		_ = writeSentence(conn, []string{"!re", "=name=" + f.identity})
		_ = writeSentence(conn, []string{"!done"})
		return true

	case strings.HasSuffix(cmd, "/print"):
		path := strings.TrimSuffix(cmd, "/print")
		act := fakePrintAction{}
		if onPrint != nil {
			act = onPrint(path, words)
		}
		if act.Drop {
			return false
		}
		if act.Delay > 0 {
			time.Sleep(act.Delay)
		}
		if act.Trap != "" {
			_ = writeSentence(conn, []string{"!trap", "=message=" + act.Trap})
			_ = writeSentence(conn, []string{"!done"})
			return true
		}
		for _, rec := range f.snapshot(path) {
			out := []string{"!re", "=.id=" + rec["id"]}
			keys := make([]string, 0, len(rec))
			for k := range rec {
				if k != "id" {
					keys = append(keys, k)
				}
			}
			sort.Strings(keys)
			for _, k := range keys {
				out = append(out, "="+k+"="+rec[k])
			}
			if !writeSentence(conn, out) {
				return false
			}
		}
		_ = writeSentence(conn, []string{"!done"})
		return true

	case strings.HasSuffix(cmd, "/set"):
		path := strings.TrimSuffix(cmd, "/set")
		act := fakeSetAction{}
		if onSet != nil {
			act = onSet(path, words)
		}
		if act.SkipApply == false {
			f.applySet(path, words)
		}
		if act.Drop {
			return false
		}
		if act.Delay > 0 {
			time.Sleep(act.Delay)
		}
		if act.Trap != "" {
			_ = writeSentence(conn, []string{"!trap", "=message=" + act.Trap})
			_ = writeSentence(conn, []string{"!done"})
			return true
		}
		_ = writeSentence(conn, []string{"!done"})
		return true

	default:
		_ = writeSentence(conn, []string{"!trap", "=message=no such command prefix"})
		_ = writeSentence(conn, []string{"!done"})
		return true
	}
}

func (f *fakeRouter) snapshot(path string) []map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	objs := f.objects[path]
	ids := make([]string, 0, len(objs))
	for id := range objs {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		if len(ids[i]) != len(ids[j]) {
			return len(ids[i]) < len(ids[j])
		}
		return ids[i] < ids[j]
	})
	out := make([]map[string]string, 0, len(ids))
	for _, id := range ids {
		rec := make(map[string]string, len(objs[id])+1)
		rec["id"] = id
		for k, v := range objs[id] {
			rec[k] = v
		}
		out = append(out, rec)
	}
	return out
}

func (f *fakeRouter) applySet(path string, words []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var id string
	fields := make(map[string]string)
	for _, w := range words[1:] {
		if strings.HasPrefix(w, "=.id=") {
			id = strings.TrimPrefix(w, "=.id=")
			continue
		}
		if strings.HasPrefix(w, "=") {
			if k, v, ok := strings.Cut(w[1:], "="); ok {
				fields[k] = v
			}
		}
	}
	obj, ok := f.objects[path][id]
	if !ok {
		return
	}
	for k, v := range fields {
		obj[k] = v
	}
}

// setOnSet memasang hook set secara aman terhadap race.
func (f *fakeRouter) setOnSet(fn func(path string, words []string) fakeSetAction) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onSet = fn
}

func (f *fakeRouter) setOnPrint(fn func(path string, words []string) fakePrintAction) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onPrint = fn
}

// generateSelfSignedCert membuat certificate self-signed untuk uji pinning.
func generateSelfSignedCert(t *testing.T) (tls.Certificate, [32]byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "router.test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create cert: %v", err)
	}
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	return cert, sha256.Sum256(der)
}

func TestFakeRouterSelfCheck(t *testing.T) {
	// Memastikan fake server bisa login dan print tanpa provider.
	f := newFakeRouter(t)
	f.add(pppProfilePath, map[string]string{"name": "default", "rate-limit": ""})
	c, err := NewClient(ClientConfig{Host: "127.0.0.1", Port: f.port(), User: f.user, Password: f.password})
	if err != nil {
		t.Fatal(err)
	}
	recs, err := c.Call(t.Context(), []string{"/ppp/profile/print"})
	if err != nil {
		t.Fatalf("call gagal: %v", err)
	}
	if len(recs) != 1 || recs[0]["name"] != "default" {
		t.Fatalf("records = %+v", recs)
	}
	if f.loginCount() == 0 {
		t.Error("login tidak tercatat")
	}
}
