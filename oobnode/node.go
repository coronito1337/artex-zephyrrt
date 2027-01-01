package oobnode

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"golang.org/x/net/dns/dnsmessage"
)

// Config configures one standalone OOB node.
type Config struct {
	AdminAddr       string
	// ListenHost is the interface address listeners bind on. Empty binds every
	// interface (the historical default). A loopback value ("127.0.0.1") is
	// required for a node fronted by a local tunnel agent (ngrok), so the public
	// port is only reachable through the tunnel.
	ListenHost      string
	Token           string
	DataDir         string
	KeyFile         string
	BaseDomain      string
	PublicHost      string
	MaxLiveSessions int
	RingBytes       int
	Version         string
}

// ListenerConfig is the operator-desired configuration and reported status of
// one public listener.
type ListenerConfig struct {
	ID           int64  `json:"id,omitempty"`
	NodeID       int64  `json:"node_id,omitempty"`
	Port         int    `json:"port"`
	Transport    string `json:"transport"`
	Mode         string `json:"mode"`
	TLS          bool   `json:"tls"`
	Enabled      bool   `json:"enabled"`
	Interactive  bool   `json:"interactive"`
	RecordInput  bool   `json:"record_input"`
	MaxSessions  int    `json:"max_sessions"`
	IdleTimeoutS int    `json:"idle_timeout_s"`
	Status       string `json:"status"`
	StatusDetail string `json:"status_detail"`
}

type activeListener struct {
	cfg      ListenerConfig
	cancel   context.CancelFunc
	tcpLn    net.Listener
	udpConn  net.PacketConn
	httpSrv  *http.Server
	mu       sync.Mutex
	stopOnce sync.Once
}

func (a *activeListener) close() {
	a.stopOnce.Do(func() {
		if a.cancel != nil {
			a.cancel()
		}
		if a.httpSrv != nil {
			_ = a.httpSrv.Close()
		}
		if a.tcpLn != nil {
			_ = a.tcpLn.Close()
		}
		if a.udpConn != nil {
			_ = a.udpConn.Close()
		}
	})
}

type wsFrame struct {
	Type int
	Data []byte
}

type liveSession struct {
	node *Node
	conn net.Conn
	meta Session
	mu   sync.Mutex
	ring []byte
	seq  int64
	subs map[chan wsFrame]struct{}
	done chan struct{}
	once sync.Once
}

// Node is one running OOB node: admin API, public listeners, and live sessions.
type Node struct {
	cfg       Config
	store     *Store
	sealer    *sealer
	cert      tls.Certificate
	startedAt time.Time

	mu         sync.RWMutex
	listeners  map[string]*activeListener
	sessions   map[string]*liveSession
	terminated atomic.Int64
	refused    atomic.Int64
}

const (
	defaultRingBytes = 2 << 20
	defaultMaxLive   = 64
)

// NewNode opens the node data dir/key and prepares the node (no listeners yet).
func NewNode(cfg Config) (*Node, error) {
	if strings.TrimSpace(cfg.Token) == "" {
		return nil, errors.New("ARTEX_OOB_TOKEN (admin bearer token) is required")
	}
	if cfg.DataDir == "" {
		cfg.DataDir = "oob-node-data"
	}
	if cfg.KeyFile == "" {
		cfg.KeyFile = cfg.DataDir + string(os.PathSeparator) + "node.key"
	}
	if cfg.MaxLiveSessions <= 0 {
		cfg.MaxLiveSessions = defaultMaxLive
	}
	if cfg.RingBytes <= 0 {
		cfg.RingBytes = defaultRingBytes
	}
	if cfg.Version == "" {
		cfg.Version = "0.1.0"
	}
	key, err := LoadOrCreateKey(cfg.KeyFile)
	if err != nil {
		return nil, err
	}
	store, err := OpenStore(cfg.DataDir, key)
	if err != nil {
		return nil, err
	}
	s, err := newSealer(key)
	if err != nil {
		store.Close()
		return nil, err
	}
	cert, err := selfSignedCert()
	if err != nil {
		store.Close()
		return nil, err
	}
	return &Node{
		cfg: cfg, store: store, sealer: s, cert: cert, startedAt: time.Now(),
		listeners: map[string]*activeListener{}, sessions: map[string]*liveSession{},
	}, nil
}

// Close stops admin/listeners and closes the store.
func (n *Node) Close() error {
	n.mu.Lock()
	for _, l := range n.listeners {
		l.close()
	}
	n.listeners = map[string]*activeListener{}
	n.mu.Unlock()
	for _, s := range n.snapshotSessions() {
		s.closeConn()
	}
	return n.store.Close()
}

func (n *Node) snapshotSessions() []*liveSession {
	n.mu.RLock()
	defer n.mu.RUnlock()
	out := make([]*liveSession, 0, len(n.sessions))
	for _, s := range n.sessions {
		out = append(out, s)
	}
	return out
}

func selfSignedCert() (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "artex-oob"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().AddDate(2, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"*", "artex-oob", "localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: tmpl}, nil
}

func listenerKey(port int, transport string) string {
	return fmt.Sprintf("%d/%s", port, transport)
}

func normalizeListener(l *ListenerConfig) error {
	l.Transport = strings.ToLower(strings.TrimSpace(l.Transport))
	l.Mode = strings.ToLower(strings.TrimSpace(l.Mode))
	if l.Port < 1 || l.Port > 65535 {
		return fmt.Errorf("port %d out of range", l.Port)
	}
	if l.Transport != "tcp" && l.Transport != "udp" {
		return errors.New("transport must be tcp or udp")
	}
	if l.Mode == "" {
		l.Mode = "auto"
	}
	switch l.Mode {
	case "auto", "http", "https", "dns", "smtp", "smtps", "ldap", "ldaps", "tls", "raw_tcp", "raw_udp":
	default:
		return fmt.Errorf("unsupported mode %q", l.Mode)
	}
	if l.Transport == "udp" && l.Mode != "auto" && l.Mode != "dns" && l.Mode != "raw_udp" {
		return fmt.Errorf("mode %q requires tcp", l.Mode)
	}
	if (l.Mode == "https" || l.Mode == "smtps" || l.Mode == "ldaps" || l.Mode == "tls") && l.Transport == "tcp" {
		l.TLS = true
	}
	if l.TLS && l.Transport == "udp" {
		return errors.New("TLS is only supported on tcp listeners")
	}
	if l.Interactive && (l.Transport != "tcp" || (l.Mode != "raw_tcp" && l.Mode != "tls" && l.Mode != "auto")) {
		return errors.New("interactive listeners must be tcp raw_tcp or tls")
	}
	if l.Mode == "auto" && l.Interactive {
		if l.TLS {
			l.Mode = "tls"
		} else {
			l.Mode = "raw_tcp"
		}
	}
	if l.MaxSessions <= 0 {
		l.MaxSessions = 16
	}
	if l.MaxSessions > 256 {
		l.MaxSessions = 256
	}
	if l.IdleTimeoutS <= 0 {
		l.IdleTimeoutS = 900
	}
	if l.IdleTimeoutS < 30 {
		l.IdleTimeoutS = 30
	}
	if l.IdleTimeoutS > 86400 {
		l.IdleTimeoutS = 86400
	}
	return nil
}

// SetListeners reconciles desired listeners with active ones and returns the
// actual status of every desired listener.
func (n *Node) SetListeners(cfgs []ListenerConfig) []ListenerConfig {
	out := make([]ListenerConfig, 0, len(cfgs))
	seen := map[string]bool{}
	desired := map[string]ListenerConfig{}
	for i := range cfgs {
		c := cfgs[i]
		if err := normalizeListener(&c); err != nil {
			c.Status = "error"
			c.StatusDetail = err.Error()
			out = append(out, c)
			continue
		}
		key := listenerKey(c.Port, c.Transport)
		if seen[key] {
			c.Status = "error"
			c.StatusDetail = "duplicate listener port/transport"
			out = append(out, c)
			continue
		}
		seen[key] = true
		desired[key] = c
	}
	n.mu.Lock()
	// Stop removed or changed listeners.
	for key, al := range n.listeners {
		d, ok := desired[key]
		if !ok || !d.Enabled || listenerChanged(al.cfg, d) {
			al.close()
			delete(n.listeners, key)
		}
	}
	// Update record_input/max/idle on unchanged listeners and start new ones.
	for key, d := range desired {
		if !d.Enabled {
			al := &activeListener{cfg: d}
			al.cfg.Status = "disabled"
			al.cfg.StatusDetail = "disabled by operator"
			n.listeners[key] = al
			continue
		}
		if al, ok := n.listeners[key]; ok {
			al.mu.Lock()
			al.cfg.RecordInput = d.RecordInput
			al.cfg.MaxSessions = d.MaxSessions
			al.cfg.IdleTimeoutS = d.IdleTimeoutS
			al.mu.Unlock()
			continue
		}
		al := n.startListenerLocked(d)
		n.listeners[key] = al
	}
	// Rebuild deterministic output matching requested order (with normalized values).
	result := make([]ListenerConfig, 0, len(cfgs))
	for _, raw := range cfgs {
		c := raw
		if err := normalizeListener(&c); err != nil {
			c.Status = "error"
			c.StatusDetail = err.Error()
			result = append(result, c)
			continue
		}
		key := listenerKey(c.Port, c.Transport)
		if al, ok := n.listeners[key]; ok {
			al.mu.Lock()
			st := al.cfg
			al.mu.Unlock()
			st.ID, st.NodeID = raw.ID, raw.NodeID
			result = append(result, st)
		}
	}
	n.mu.Unlock()
	return result
}

func listenerChanged(a, b ListenerConfig) bool {
	return a.Port != b.Port || a.Transport != b.Transport || a.Mode != b.Mode || a.TLS != b.TLS ||
		a.Enabled != b.Enabled || a.Interactive != b.Interactive
}

// Listeners returns the current listener statuses ordered by port/transport.
func (n *Node) Listeners() []ListenerConfig {
	n.mu.RLock()
	defer n.mu.RUnlock()
	out := make([]ListenerConfig, 0, len(n.listeners))
	for _, al := range n.listeners {
		al.mu.Lock()
		out = append(out, al.cfg)
		al.mu.Unlock()
	}
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].Port < out[i].Port || (out[j].Port == out[i].Port && out[j].Transport < out[i].Transport) {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

func (n *Node) startListenerLocked(d ListenerConfig) *activeListener {
	ctx, cancel := context.WithCancel(context.Background())
	al := &activeListener{cfg: d, cancel: cancel}
	setStatus := func(status, detail string) {
		al.mu.Lock()
		al.cfg.Status, al.cfg.StatusDetail = status, detail
		al.mu.Unlock()
	}
	host := strings.TrimSpace(n.cfg.ListenHost)
	if d.Transport == "udp" {
		pc, err := net.ListenPacket("udp", fmt.Sprintf("%s:%d", host, d.Port))
		if err != nil {
			setStatus("error", err.Error())
			return al
		}
		al.udpConn = pc
		setStatus("listening", fmt.Sprintf("udp :%d (%s)", d.Port, d.Mode))
		go n.serveUDP(ctx, al, pc, d)
		return al
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("%s:%d", host, d.Port))
	if err != nil {
		setStatus("error", err.Error())
		return al
	}
	al.tcpLn = ln
	setStatus("listening", fmt.Sprintf("tcp :%d (%s)", d.Port, d.Mode))
	if !d.Interactive && (d.Mode == "http" || d.Mode == "https" || d.Mode == "auto") {
		var serveLn net.Listener = ln
		if d.TLS || d.Mode == "https" {
			serveLn = tls.NewListener(ln, &tls.Config{Certificates: []tls.Certificate{n.cert}, MinVersion: tls.VersionTLS12})
		}
		srv := &http.Server{Handler: http.HandlerFunc(n.handleHTTP), ReadHeaderTimeout: 10 * time.Second}
		al.httpSrv = srv
		go func() { _ = srv.Serve(serveLn) }()
		return al
	}
	go n.serveTCP(ctx, al, ln, d)
	return al
}

func (n *Node) serveUDP(ctx context.Context, al *activeListener, pc net.PacketConn, d ListenerConfig) {
	buf := make([]byte, 65535)
	for {
		size, addr, err := pc.ReadFrom(buf)
		if err != nil {
			return
		}
		if ctx.Err() != nil {
			return
		}
		pkt := append([]byte(nil), buf[:size]...)
		switch d.Mode {
		case "dns", "auto":
			go n.handleDNSPacket(pc, addr, pkt)
		case "raw_udp":
			ev := &Event{Protocol: "udp", ObservedAt: nowUTC(), RemoteAddr: hostOnly(addr), RemotePort: portOnly(addr),
				Body: pkt, BodySize: len(pkt), Token: ExtractToken(string(pkt)), Summary: fmt.Sprintf("udp datagram %d bytes", len(pkt)),
				ListenerPort: d.Port, Transport: "udp"}
			_, _ = n.store.AddEvent(ev)
		}
	}
}

func (n *Node) serveTCP(ctx context.Context, al *activeListener, ln net.Listener, d ListenerConfig) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		if ctx.Err() != nil {
			c.Close()
			return
		}
		go n.handleTCPConn(c, d)
	}
}

func (n *Node) handleTCPConn(c net.Conn, d ListenerConfig) {
	defer func() {
		if r := recover(); r != nil {
			_ = r
		}
	}()
	if d.Interactive {
		n.handleInteractive(c, d)
		return
	}
	defer c.Close()
	switch d.Mode {
	case "http", "https", "auto":
		// handled by the HTTP server started with the listener
	case "dns":
		n.handleDNSTCP(c, d)
	case "raw_tcp":
		n.handleRawConn(c, d, nil, false)
	case "tls":
		tc, sni, ok := n.wrapTLS(c, 5*time.Second)
		if !ok {
			return
		}
		n.handleRawConn(tc, d, &sni, true)
	case "smtp", "smtps":
		conn, sni, ok := n.maybeTLS(c, d, 5*time.Second)
		if !ok {
			return
		}
		if tc, ok := conn.(*tls.Conn); ok {
			defer tc.Close()
		}
		_ = sni
		n.handleSMTP(conn, d)
	case "ldap", "ldaps":
		conn, sni, ok := n.maybeTLS(c, d, 5*time.Second)
		if !ok {
			return
		}
		n.handleLDAP(conn, d, sni)
	}
}

func (n *Node) maybeTLS(c net.Conn, d ListenerConfig, timeout time.Duration) (net.Conn, string, bool) {
	if !d.TLS {
		return c, "", true
	}
	return n.wrapTLS(c, timeout)
}

func (n *Node) wrapTLS(c net.Conn, timeout time.Duration) (*tls.Conn, string, bool) {
	sni := ""
	cfg := &tls.Config{
		Certificates: []tls.Certificate{n.cert},
		MinVersion:   tls.VersionTLS12,
		GetConfigForClient: func(chi *tls.ClientHelloInfo) (*tls.Config, error) {
			sni = strings.ToLower(strings.TrimSuffix(chi.ServerName, "."))
			return nil, nil
		},
	}
	tc := tls.Server(c, cfg)
	_ = tc.SetDeadline(time.Now().Add(timeout))
	if err := tc.Handshake(); err != nil {
		c.Close()
		return nil, "", false
	}
	_ = tc.SetDeadline(time.Time{})
	return tc, sni, true
}

func hostOnly(addr net.Addr) string {
	if addr == nil {
		return ""
	}
	h, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		return addr.String()
	}
	return h
}

func portOnly(addr net.Addr) int {
	if addr == nil {
		return 0
	}
	_, p, err := net.SplitHostPort(addr.String())
	if err != nil {
		return 0
	}
	v, _ := strconv.Atoi(p)
	return v
}

func (n *Node) handleRawConn(c net.Conn, d ListenerConfig, sni *string, isTLS bool) {
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 32<<10)
	size, _ := c.Read(buf)
	_ = c.SetReadDeadline(time.Time{})
	data := buf[:size]
	proto := "raw"
	if isTLS {
		proto = "tls"
	}
	token := ExtractToken(string(data))
	if token == "" && sni != nil {
		token = ExtractTokenFromHost(*sni)
	}
	ev := &Event{Protocol: proto, ObservedAt: nowUTC(), RemoteAddr: hostOnly(c.RemoteAddr()), RemotePort: portOnly(c.RemoteAddr()),
		Token: token, Body: data, BodySize: len(data), Summary: fmt.Sprintf("%s connect, %d bytes", proto, len(data)),
		ListenerPort: d.Port, Transport: "tcp"}
	if sni != nil {
		ev.ServerName = *sni
	}
	_, _ = n.store.AddEvent(ev)
}

func (n *Node) handleHTTP(w http.ResponseWriter, r *http.Request) {
	port := 80
	proto := "http"
	if r.TLS != nil {
		proto = "https"
	}
	if la, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr); ok {
		port = la.Port
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	host := strings.ToLower(r.Host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	sni := ""
	if r.TLS != nil {
		sni = strings.ToLower(r.TLS.ServerName)
	}
	token := ExtractTokenFromHost(host)
	if token == "" {
		token = ExtractToken(r.URL.Path)
	}
	if token == "" {
		token = ExtractToken(r.URL.RawQuery)
	}
	if token == "" {
		token = ExtractToken(sni)
	}
	if token == "" {
		token = ExtractToken(string(body))
	}
	headers := map[string]string{}
	for _, k := range []string{"User-Agent", "Content-Type", "X-Forwarded-For", "Referer", "X-Artex-Probe"} {
		if v := r.Header.Get(k); v != "" {
			headers[strings.ToLower(k)] = SanitizeText(v, 512)
		}
	}
	ev := &Event{Protocol: proto, ObservedAt: nowUTC(), RemoteAddr: hostOnly(remoteAddr(r.RemoteAddr)), RemotePort: portOnly(remoteAddr(r.RemoteAddr)),
		Host: host, Token: token, ServerName: sni, Method: r.Method, Path: SanitizeText(r.URL.RequestURI(), 2048),
		StatusCode: 200, Headers: headers, Body: body, BodySize: len(body),
		Summary: fmt.Sprintf("%s %s%s", r.Method, host, SanitizeText(r.URL.RequestURI(), 256)), ListenerPort: port, Transport: "tcp"}
	_, _ = n.store.AddEvent(ev)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	_, _ = w.Write([]byte("ok\n"))
}

func remoteAddr(s string) net.Addr {
	a, _ := net.ResolveTCPAddr("tcp", s)
	if a != nil {
		return a
	}
	return &net.TCPAddr{}
}

func (n *Node) handleDNSQuery(pkt []byte) ([]byte, *Event) {
	var m dnsmessage.Message
	if err := m.Unpack(pkt); err != nil {
		return nil, nil
	}
	if len(m.Questions) == 0 {
		return nil, nil
	}
	q := m.Questions[0]
	qname := strings.ToLower(strings.TrimSuffix(q.Name.String(), "."))
	token := ExtractTokenFromHost(qname)
	ev := &Event{Protocol: "dns", ObservedAt: nowUTC(), QueryName: qname, QType: q.Type.String(), Token: token,
		Host: qname, Summary: fmt.Sprintf("dns %s %s", q.Type.String(), qname)}
	resp := dnsmessage.Message{
		Header: dnsmessage.Header{ID: m.ID, Response: true, Authoritative: true,
			RecursionDesired: m.Header.RecursionDesired, RecursionAvailable: false},
		Questions: m.Questions,
	}
	ip := net.ParseIP(n.cfg.PublicHost)
	if ip == nil || ip.To4() == nil {
		ip = net.IPv4(127, 0, 0, 1)
	}
	if q.Type == dnsmessage.TypeA || q.Type == dnsmessage.TypeALL {
		resp.Answers = append(resp.Answers, dnsmessage.Resource{
			Header: dnsmessage.ResourceHeader{Name: q.Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 60},
			Body:   &dnsmessage.AResource{A: [4]byte{ip[0], ip[1], ip[2], ip[3]}},
		})
	}
	if q.Type == dnsmessage.TypeAAAA || q.Type == dnsmessage.TypeALL {
		resp.Answers = append(resp.Answers, dnsmessage.Resource{
			Header: dnsmessage.ResourceHeader{Name: q.Name, Type: dnsmessage.TypeAAAA, Class: dnsmessage.ClassINET, TTL: 60},
			Body:   &dnsmessage.AAAAResource{AAAA: [16]byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1}},
		})
	}
	out, err := resp.Pack()
	if err != nil {
		return nil, ev
	}
	return out, ev
}

func (n *Node) handleDNSPacket(pc net.PacketConn, addr net.Addr, pkt []byte) {
	resp, ev := n.handleDNSQuery(pkt)
	if ev != nil {
		ev.RemoteAddr = hostOnly(addr)
		ev.RemotePort = portOnly(addr)
		ev.Transport = "udp"
		if ev.Token == "" {
			if t := ExtractToken(ev.QueryName); t != "" {
				ev.Token = t
			}
		}
		_, _ = n.store.AddEvent(ev)
	}
	if len(resp) > 0 && pc != nil && addr != nil {
		_, _ = pc.WriteTo(resp, addr)
	}
}

func (n *Node) handleDNSTCP(c net.Conn, d ListenerConfig) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	var lb [2]byte
	if _, err := io.ReadFull(c, lb[:]); err != nil {
		return
	}
	size := int(lb[0])<<8 | int(lb[1])
	if size <= 0 || size > 65535 {
		return
	}
	pkt := make([]byte, size)
	if _, err := io.ReadFull(c, pkt); err != nil {
		return
	}
	resp, ev := n.handleDNSQuery(pkt)
	if ev != nil {
		ev.RemoteAddr = hostOnly(c.RemoteAddr())
		ev.RemotePort = portOnly(c.RemoteAddr())
		ev.Transport = "tcp"
		ev.ListenerPort = d.Port
		_, _ = n.store.AddEvent(ev)
	}
	if len(resp) > 0 {
		out := make([]byte, 2+len(resp))
		out[0] = byte(len(resp) >> 8)
		out[1] = byte(len(resp))
		copy(out[2:], resp)
		_, _ = c.Write(out)
	}
}

func (n *Node) handleSMTP(c net.Conn, d ListenerConfig) {
	_ = c.SetDeadline(time.Now().Add(15 * time.Second))
	defer c.Close()
	proto := "smtp"
	if d.TLS {
		proto = "smtps"
	}
	_, _ = c.Write([]byte("220 artex-oob ESMTP\r\n"))
	br := bufio.NewReaderSize(io.LimitReader(c, 2<<20), 64<<10)
	mailFrom := ""
	var rcpts []string
	body := &strings.Builder{}
	inData := false
	for {
		line, err := br.ReadString('\n')
		if err != nil && line == "" {
			break
		}
		line = strings.TrimRight(line, "\r\n")
		if inData {
			if line == "." {
				inData = false
				_, _ = c.Write([]byte("250 OK queued\r\n"))
				continue
			}
			if body.Len() < 1<<20 {
				body.WriteString(line)
				body.WriteByte('\n')
			}
			if err != nil {
				break
			}
			continue
		}
		upper := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
			_, _ = c.Write([]byte("250-artex-oob\r\n250 OK\r\n"))
		case strings.HasPrefix(upper, "MAIL FROM:"):
			mailFrom = strings.TrimSpace(line[len("MAIL FROM:"):])
			mailFrom = strings.Trim(mailFrom, "<> ")
			_, _ = c.Write([]byte("250 OK\r\n"))
		case strings.HasPrefix(upper, "RCPT TO:"):
			rcpt := strings.Trim(strings.TrimSpace(line[len("RCPT TO:"):]), "<> ")
			if len(rcpts) < 32 {
				rcpts = append(rcpts, rcpt)
			}
			_, _ = c.Write([]byte("250 OK\r\n"))
		case upper == "DATA":
			inData = true
			_, _ = c.Write([]byte("354 End data with <CR><LF>.<CR><LF>\r\n"))
		case strings.HasPrefix(upper, "QUIT"):
			_, _ = c.Write([]byte("221 Bye\r\n"))
			line = ""
			err = io.EOF
		default:
			_, _ = c.Write([]byte("250 OK\r\n"))
		}
		if err != nil {
			break
		}
		if upper == "QUIT" {
			break
		}
	}
	rawBody := []byte(body.String())
	token := ""
	for _, r := range rcpts {
		token = ExtractToken(r)
		if token != "" {
			break
		}
	}
	if token == "" {
		token = ExtractToken(string(rawBody))
	}
	if token == "" {
		token = ExtractToken(mailFrom)
	}
	ev := &Event{Protocol: proto, ObservedAt: nowUTC(), RemoteAddr: hostOnly(c.RemoteAddr()), RemotePort: portOnly(c.RemoteAddr()),
		Token: token, MailFrom: mailFrom, RcptTo: rcpts, Body: rawBody, BodySize: len(rawBody),
		Summary: fmt.Sprintf("smtp mail from %s to %s", mailFrom, strings.Join(rcpts, ",")), ListenerPort: d.Port, Transport: "tcp"}
	_, _ = n.store.AddEvent(ev)
}

func (n *Node) handleLDAP(c net.Conn, d ListenerConfig, sni string) {
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	defer c.Close()
	buf := make([]byte, 16<<10)
	size, _ := c.Read(buf)
	data := buf[:size]
	proto := "ldap"
	if d.TLS {
		proto = "ldaps"
	}
	token := ExtractToken(string(data))
	if token == "" {
		token = ExtractTokenFromHost(sni)
	}
	ev := &Event{Protocol: proto, ObservedAt: nowUTC(), RemoteAddr: hostOnly(c.RemoteAddr()), RemotePort: portOnly(c.RemoteAddr()),
		ServerName: sni, Token: token, Body: data, BodySize: len(data),
		Summary: fmt.Sprintf("%s bind/connect %d bytes", proto, len(data)), ListenerPort: d.Port, Transport: "tcp"}
	_, _ = n.store.AddEvent(ev)
}

// ---------- interactive sessions ----------

func (n *Node) liveCount() int {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return len(n.sessions)
}

func (n *Node) isLive(id string) bool {
	n.mu.RLock()
	defer n.mu.RUnlock()
	_, ok := n.sessions[id]
	return ok
}

func (n *Node) handleInteractive(c net.Conn, d ListenerConfig) {
	if n.liveCount() >= n.cfg.MaxLiveSessions {
		n.refused.Add(1)
		c.Close()
		return
	}
	started := nowUTC()
	transport := "tcp"
	sni := ""
	sniToken := ""
	if d.TLS || d.Mode == "tls" {
		transport = "tls"
		tc, gotSNI, ok := n.wrapTLS(c, 5*time.Second)
		if !ok {
			return
		}
		c = tc
		sni = gotSNI
		sniToken = ExtractTokenFromHost(sni)
	}
	// Read first stager line (sentinel) within 2s / 512 bytes.
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	first := make([]byte, 512)
	nRead := 0
	for nRead < len(first) {
		m, err := c.Read(first[nRead:])
		nRead += m
		if err != nil {
			break
		}
		if strings.ContainsAny(string(first[:nRead]), "\n") || nRead >= 512 {
			break
		}
		if len(first[:nRead]) > 64 && ExtractToken(string(first[:nRead])) != "" {
			// short token-only line already complete
			break
		}
	}
	_ = c.SetReadDeadline(time.Time{})
	if nRead == 0 {
		_ = c.Close()
		return
	}
	initial := first[:nRead]
	token, rest := ExtractSentinel(initial)
	attribution := "unattributed"
	useToken := ""
	if token != "" && strings.HasPrefix(token, "oob_") {
		attribution = "token"
		useToken = token
	} else if sniToken != "" {
		attribution = "sni"
		useToken = sniToken
		rest = initial
	} else {
		token = ExtractToken(string(initial))
		if token != "" {
			attribution = "token"
			useToken = token
			rest = nil
		} else {
			rest = initial
		}
	}
	id := NewUUID()
	meta := Session{
		ID: id, Token: useToken, SNIToken: sniToken, Attribution: attribution,
		ListenerPort: d.Port, Transport: transport, Mode: d.Mode,
		RemoteAddr: hostOnly(c.RemoteAddr()), RemotePort: portOnly(c.RemoteAddr()),
		ClientHint: fmt.Sprintf("interactive-%s", transport), State: "live",
		StartedAt: started, LastActivityAt: started,
		TranscriptState: "pending", RecordInput: d.RecordInput, RecordedInput: d.RecordInput,
		MaxSessions: d.MaxSessions, IdleTimeoutS: d.IdleTimeoutS,
	}
	ls := &liveSession{node: n, conn: c, meta: meta, subs: map[chan wsFrame]struct{}{}, done: make(chan struct{})}
	n.mu.Lock()
	if len(n.sessions) >= n.cfg.MaxLiveSessions {
		n.mu.Unlock()
		n.refused.Add(1)
		c.Close()
		return
	}
	n.sessions[id] = ls
	n.mu.Unlock()
	if err := n.store.CreateSession(&ls.meta); err != nil {
		n.removeSession(ls)
		c.Close()
		return
	}
	if len(rest) > 0 {
		ls.emitOutput(rest, true)
	}
	go ls.readLoop()
	go ls.idleLoop()
}

func (ls *liveSession) readLoop() {
	buf := make([]byte, 32<<10)
	for {
		size, err := ls.conn.Read(buf)
		if size > 0 {
			ls.emitOutput(buf[:size], true)
		}
		if err != nil {
			ls.node.finishSession(ls, "closed", "", "closed")
			return
		}
	}
}

func (ls *liveSession) idleLoop() {
	idle := time.Duration(ls.meta.IdleTimeoutS) * time.Second
	if idle <= 0 {
		idle = 15 * time.Minute
	}
	t := time.NewTicker(idle / 3)
	defer t.Stop()
	for {
		select {
		case <-ls.done:
			return
		case <-t.C:
			ls.mu.Lock()
			last := ls.meta.LastActivityAt
			ls.mu.Unlock()
			if time.Since(last) >= idle {
				ls.node.finishSession(ls, "expired", "idle_timeout", "expired")
				return
			}
		}
	}
}

func (ls *liveSession) emitOutput(data []byte, record bool) {
	if len(data) == 0 {
		return
	}
	ls.mu.Lock()
	if len(ls.ring)+len(data) > ls.node.cfg.RingBytes {
		drop := len(ls.ring) + len(data) - ls.node.cfg.RingBytes
		if drop >= len(ls.ring) {
			ls.ring = nil
		} else {
			ls.ring = append([]byte(nil), ls.ring[drop:]...)
		}
	}
	ls.ring = append(ls.ring, data...)
	ls.meta.BytesOut += int64(len(data))
	ls.meta.LastActivityAt = nowUTC()
	ls.seq++
	subs := make([]chan wsFrame, 0, len(ls.subs))
	for ch := range ls.subs {
		subs = append(subs, ch)
	}
	ls.mu.Unlock()
	if record {
		_ = ls.node.store.appendTranscript(ls.meta.ID, transcriptOutRec, data)
	}
	for _, ch := range subs {
		select {
		case ch <- wsFrame{Type: websocket.BinaryMessage, Data: append([]byte(nil), data...)}:
		default:
		}
	}
}

func (ls *liveSession) sendInput(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	if len(data) > 64<<10 {
		data = data[:64<<10]
	}
	ls.mu.Lock()
	closed := ls.meta.State != "live" && ls.meta.State != "detached"
	rec := ls.meta.RecordInput
	ls.mu.Unlock()
	if closed {
		return errors.New("session is closed")
	}
	if _, err := ls.conn.Write(data); err != nil {
		return err
	}
	ls.mu.Lock()
	ls.meta.BytesIn += int64(len(data))
	ls.meta.LastActivityAt = nowUTC()
	ls.seq++
	ls.mu.Unlock()
	if rec {
		// Operator input is recorded only when the listener opted in.
		_ = ls.node.store.appendTranscript(ls.meta.ID, transcriptInRec, []byte("\r\n[artex-oob: operator input] "+SanitizeText(string(data), 4096)+"\r\n"))
	}
	return nil
}

func (ls *liveSession) subscribe() (snapshot []byte, ch chan wsFrame, state string) {
	ch = make(chan wsFrame, 64)
	ls.mu.Lock()
	snapshot = append([]byte(nil), ls.ring...)
	state = ls.meta.State
	if state == "live" || state == "detached" {
		ls.subs[ch] = struct{}{}
	}
	ls.mu.Unlock()
	return
}

func (ls *liveSession) unsubscribe(ch chan wsFrame) {
	ls.mu.Lock()
	delete(ls.subs, ch)
	ls.mu.Unlock()
}

func (ls *liveSession) closeConn() {
	ls.once.Do(func() {
		close(ls.done)
		_ = ls.conn.Close()
		ls.mu.Lock()
		subs := make([]chan wsFrame, 0, len(ls.subs))
		for ch := range ls.subs {
			subs = append(subs, ch)
		}
		ls.subs = map[chan wsFrame]struct{}{}
		ls.mu.Unlock()
		for _, ch := range subs {
			// Closing the channel tells the stream handler to finish.
			func() {
				defer func() { _ = recover() }()
				close(ch)
			}()
		}
	})
}

func (n *Node) removeSession(ls *liveSession) {
	n.mu.Lock()
	if cur, ok := n.sessions[ls.meta.ID]; ok && cur == ls {
		delete(n.sessions, ls.meta.ID)
	}
	n.mu.Unlock()
}

// finishSession transitions a live session to its terminal state (once).
func (n *Node) finishSession(ls *liveSession, state, reason, _ string) {
	ls.mu.Lock()
	if ls.meta.State != "live" && ls.meta.State != "detached" {
		ls.mu.Unlock()
		return
	}
	now := nowUTC()
	ls.meta.State = state
	ls.meta.EndedAt = &now
	ls.meta.LastActivityAt = now
	ls.mu.Unlock()
	if reason != "" {
		_ = reason
	}
	ls.closeConn()
	n.removeSession(ls)
	// Finalize transcript metadata and persist.
	ls.mu.Lock()
	meta := ls.meta
	ls.mu.Unlock()
	n.store.FinalizeSession(&meta)
	ls.mu.Lock()
	ls.meta.TranscriptState = meta.TranscriptState
	ls.meta.TranscriptSHA256 = meta.TranscriptSHA256
	ls.meta.TranscriptSize = meta.TranscriptSize
	ls.mu.Unlock()
}

// TerminateSession closes a live session (killed) or marks a stale stored one
// killed. Returns the session metadata afterwards.
func (n *Node) TerminateSession(id, reason, state string) (*Session, error) {
	if state == "" {
		state = "killed"
	}
	n.mu.RLock()
	ls := n.sessions[id]
	n.mu.RUnlock()
	if ls != nil {
		ls.mu.Lock()
		if reason != "" {
			ls.meta.ClientHint = strings.TrimSpace(ls.meta.ClientHint + " terminate:" + SanitizeText(reason, 120))
		}
		ls.mu.Unlock()
		n.finishSession(ls, state, reason, state)
		n.terminated.Add(1)
		return n.store.GetSession(id)
	}
	m, err := n.store.GetSession(id)
	if err != nil {
		return nil, err
	}
	if m.State == "live" || m.State == "detached" {
		now := nowUTC()
		m.State = state
		m.EndedAt = &now
		if reason != "" {
			m.ClientHint = strings.TrimSpace(m.ClientHint + " terminate:" + SanitizeText(reason, 120))
		}
		n.store.FinalizeSession(m)
		n.terminated.Add(1)
	}
	return m, nil
}

// TerminateAll closes every live session and optionally matches a listener port.
func (n *Node) TerminateAll(reason string, port int) int {
	count := 0
	for _, ls := range n.snapshotSessions() {
		if port > 0 && ls.meta.ListenerPort != port {
			continue
		}
		n.finishSession(ls, "killed", reason, "killed")
		count++
	}
	return count
}

// ParseSessionCursor parses an opaque numeric cursor; invalid values mean 0.
func ParseSessionCursor(s string) int64 {
	v, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	return v
}

// Run starts the admin API and stored listeners, then blocks until ctx ends.
func (n *Node) Run(ctx context.Context) error {
	if cfgs, err := n.store.LoadListenerConfig(); err == nil && len(cfgs) > 0 {
		n.SetListeners(cfgs)
	}
	ln, err := net.Listen("tcp", n.cfg.AdminAddr)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: n.AdminHandler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()
	err = srv.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

var _ = base64.StdEncoding
var _ = json.Marshal
