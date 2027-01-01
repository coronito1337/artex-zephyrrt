package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/oobnode"
)

// Managed OOB nodes: an "ngrok" node is an artex-oob node plus an ngrok agent.
//
// The panel hosts artex-oob itself (in-process, loopback listeners only) and
// runs the official ngrok agent as a child process forwarding a public
// hostname/port to the loopback listeners. Registering the node in the UI
// starts both; the public address is read back from the agent's local API.
//
// Two credentials, both sealed in oob_nodes:
//   - auth_sealed:            the panel-generated artex-oob admin token
//   - ngrok_authtoken_sealed: the operator's ngrok login credential
//
// Without the ngrok credential the local node still serves HTTP on loopback
// (reachable on the same host) but exposes nothing publicly; reverse shells
// need the public TCP tunnel and stay locked until the operator logs in.

const ngrokDefaultHTTPPort = 18080
const ngrokDefaultTCPPort = 14444
const ngrokDefaultAdminPort = 18787
const ngrokDefaultInspectPort = 14040

// ngrokTransport is the JSON stored in oob_nodes.transport for a managed node.
type ngrokTransport struct {
	AdminPort    int    `json:"admin_port"`
	HTTPPort     int    `json:"http_port"`
	TCPPort      int    `json:"tcp_port"`
	InspectPort  int    `json:"inspect_port"`
	Region       string `json:"region,omitempty"`
	CustomDomain string `json:"custom_domain,omitempty"`
	TCPEnabled   bool   `json:"tcp_enabled"`
}

func (t *ngrokTransport) normalize() {
	if t.AdminPort == 0 {
		t.AdminPort = ngrokDefaultAdminPort
	}
	if t.HTTPPort == 0 {
		t.HTTPPort = ngrokDefaultHTTPPort
	}
	if t.TCPPort == 0 {
		t.TCPPort = ngrokDefaultTCPPort
	}
	if t.InspectPort == 0 {
		t.InspectPort = ngrokDefaultInspectPort
	}
	t.Region = strings.ToLower(strings.TrimSpace(t.Region))
	t.CustomDomain = strings.ToLower(strings.TrimSpace(t.CustomDomain))
}

// ngrokCapabilities is the public-address state stored in oob_nodes.capabilities.
type ngrokCapabilities struct {
	PublicHost   string `json:"public_host,omitempty"`
	PublicURL    string `json:"public_url,omitempty"`
	TCPHost      string `json:"tcp_host,omitempty"`
	TCPPort      int    `json:"tcp_port,omitempty"`
	InspectURL   string `json:"inspect_url,omitempty"`
	AuthRequired bool   `json:"auth_required,omitempty"`
	// Error is why the agent never published a tunnel. It is persisted so the
	// panel can tell "no authtoken stored" apart from "ngrok rejected the
	// authtoken", and so the 2s node poller cannot silently overwrite it with a
	// clean "online" (the loopback node is healthy even when the agent is dead).
	Error string `json:"error,omitempty"`
}

// ngrokCapabilityError returns the recorded agent failure, if any.
func ngrokCapabilityError(raw json.RawMessage) string {
	if len(raw) == 0 || !json.Valid(raw) {
		return ""
	}
	var c ngrokCapabilities
	if json.Unmarshal(raw, &c) != nil {
		return ""
	}
	return c.Error
}

// ngrokNode is one running managed node (in-process artex-oob + ngrok child).
type ngrokNode struct {
	nodeID int64
	stop   context.CancelFunc
	done   chan struct{}
	once   sync.Once
	// ports are the loopback ports this node claimed, so another node started
	// later does not bind them.
	ports []int
}

// ngrokSupervisor owns every running managed node in this process.
type ngrokSupervisor struct {
	m    *Manager
	base string

	mu      sync.Mutex
	nodes   map[int64]*ngrokNode
	closing map[int64]chan struct{}
	// claims holds the port block each node has reserved, including nodes
	// still starting (they are not in nodes yet). Without it, two nodes
	// starting at the same time would both see the defaults as free.
	claims map[int64][]int
}

func newNgrokSupervisor(m *Manager) (*ngrokSupervisor, error) {
	base := filepath.Join(m.dir, "oob-ngrok")
	if err := os.MkdirAll(base, 0o700); err != nil {
		return nil, err
	}
	return &ngrokSupervisor{
		m:       m,
		base:    base,
		nodes:   map[int64]*ngrokNode{},
		claims:  map[int64][]int{},
		closing: map[int64]chan struct{}{},
	}, nil
}

// Stop shuts every managed node down and waits for its goroutine to exit.
func (sv *ngrokSupervisor) Stop() {
	if sv == nil {
		return
	}
	sv.mu.Lock()
	running := make([]*ngrokNode, 0, len(sv.nodes))
	for _, n := range sv.nodes {
		running = append(running, n)
	}
	sv.nodes = map[int64]*ngrokNode{}
	sv.mu.Unlock()
	for _, n := range running {
		n.stop()
	}
	for _, n := range running {
		<-n.done
	}
}

// ensure starts the node if it is not already running. It is a no-op when the
// node is managed and healthy.
func (sv *ngrokSupervisor) ensure(ctx context.Context, node *db.OOBNode) error {
	if sv == nil {
		return errors.New("ngrok supervisor is not available")
	}
	sv.mu.Lock()
	if _, ok := sv.nodes[node.ID]; ok {
		sv.mu.Unlock()
		return nil
	}
	sv.mu.Unlock()
	return sv.start(ctx, node)
}

// restart tears the node down and starts it again (e.g. after a token change).
func (sv *ngrokSupervisor) restart(ctx context.Context, node *db.OOBNode) error {
	sv.stopOne(node.ID)
	return sv.start(ctx, node)
}

// assignPorts gives a managed node a loopback port block that no other running
// node holds. It reports whether it changed anything, so the caller can persist
// the new block and restarting a node keeps the ports it already had.
//
// A node whose ports are free keeps them, so this is stable across restarts. A
// second node created with the defaults is moved to the next free block instead
// of silently sharing ports with the first.
func (sv *ngrokSupervisor) assignPorts(id int64, tr *ngrokTransport) bool {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	// Ports are free but not yet bound when a node is being (re)started, so the
	// in-memory claim is the only collision signal that works at this point.
	used := func(ports []int) bool {
		for otherID, n := range sv.nodes {
			if otherID == id {
				continue
			}
			if n != nil && len(n.ports) == 4 && portsEqual(n.ports, ports) {
				return true
			}
		}
		for otherID, claimed := range sv.claims {
			if otherID == id {
				continue
			}
			if len(claimed) == 4 && portsEqual(claimed, ports) {
				return true
			}
		}
		return false
	}
	base := []int{tr.AdminPort, tr.HTTPPort, tr.TCPPort, tr.InspectPort}
	if !used(base) {
		sv.claims[id] = base
		return false
	}
	// Shift the whole block by the stride, keeping the four ports distinct.
	for step := 1; step <= 50; step++ {
		cand := []int{
			ngrokDefaultAdminPort + step*ngrokPortStride,
			ngrokDefaultHTTPPort + step*ngrokPortStride,
			ngrokDefaultTCPPort + step*ngrokPortStride,
			ngrokDefaultInspectPort + step*ngrokPortStride,
		}
		if used(cand) {
			continue
		}
		if !portsBindable(cand) {
			continue
		}
		tr.AdminPort, tr.HTTPPort, tr.TCPPort, tr.InspectPort = cand[0], cand[1], cand[2], cand[3]
		sv.claims[id] = cand
		return true
	}
	return false
}

const ngrokPortStride = 10

func portsEqual(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// portsBindable reports whether every port can currently be bound on loopback.
func portsBindable(ports []int) bool {
	for _, p := range ports {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err != nil {
			return false
		}
		_ = ln.Close()
	}
	return true
}

func (sv *ngrokSupervisor) stopOne(id int64) {
	sv.mu.Lock()
	n := sv.nodes[id]
	delete(sv.nodes, id)
	delete(sv.claims, id)
	sv.mu.Unlock()
	if n != nil {
		n.stop()
		<-n.done
	}
}

func (sv *ngrokSupervisor) start(ctx context.Context, node *db.OOBNode) error {
	tr, err := decodeNgrokTransport(node.Transport)
	if err != nil {
		return err
	}
	tr.normalize()
	// Every managed node defaults to the same port block, so a second node
	// cannot bind its in-process node ("address already in use") and its agent
	// then reads the FIRST node's inspect API: it adopts that node's tunnels and
	// the poller gets 401 from the foreign admin API. Claim a private block
	// before anything binds.
	if sv.assignPorts(node.ID, tr) {
		// api_url is the admin endpoint the poller calls. It must follow the
		// admin port, or the node keeps polling whichever node now owns the old
		// port (that node answers 401 for our token).
		node.APIURL = fmt.Sprintf("http://127.0.0.1:%d", tr.AdminPort)
		if raw, merr := json.Marshal(tr); merr == nil {
			node.Transport = raw
			_ = sv.m.pg.SetOOBNodeTransport(ctx, node.ID, raw)
			_ = sv.m.pg.SetOOBNodeAPIURL(ctx, node.ID, node.APIURL)
		}
	}
	// api_url is the admin endpoint the poller calls, so it must always name the
	// node's own admin port. A node moved to another block (or created before
	// the port was assigned) would otherwise poll a stranger's admin API and sit
	// at "401 unauthorized" forever.
	if want := fmt.Sprintf("http://127.0.0.1:%d", tr.AdminPort); strings.TrimRight(node.APIURL, "/") != want {
		node.APIURL = want
		_ = sv.m.pg.SetOOBNodeAPIURL(ctx, node.ID, want)
	}
	dataDir := filepath.Join(sv.base, fmt.Sprintf("node-%d", node.ID))
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	adminToken, err := sv.m.pg.OOBNodeToken(ctx, node.ID)
	if err != nil {
		return err
	}
	if adminToken == "" {
		adminToken, err = mintOOBToken()
		if err != nil {
			return err
		}
		if err := sv.m.pg.SetOOBNodeToken(ctx, node.ID, adminToken); err != nil {
			return err
		}
	}
	// artex-oob runs in-process on loopback: its listeners are only reachable
	// from this host, and the ngrok agent forwards the public port to them.
	n, err := oobnode.NewNode(oobnode.Config{
		AdminAddr:  fmt.Sprintf("127.0.0.1:%d", tr.AdminPort),
		ListenHost: "127.0.0.1",
		Token:      adminToken,
		DataDir:    dataDir,
		BaseDomain: node.BaseDomain,
		PublicHost: "127.0.0.1",
		Version:    "0.1.0",
	})
	if err != nil {
		return fmt.Errorf("start artex-oob: %w", err)
	}
	nodeCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	started := make(chan struct{})
	run := &ngrokNode{nodeID: node.ID, stop: cancel, done: done, ports: []int{tr.AdminPort, tr.HTTPPort, tr.TCPPort, tr.InspectPort}}
	// Start the goroutine FIRST so we can safely stop if it fails before registration
	go func() {
		defer close(done)
		defer n.Close()
		close(started) // Signal that the goroutine is definitely running
		// Run blocks until nodeCtx ends; the admin API answers /v1/health meanwhile.
		_ = n.Run(nodeCtx)
	}()
	// Wait briefly for the goroutine to start before proceeding
	select {
	case <-started:
		// Goroutine is running, safe to add to map
	case <-time.After(2 * time.Second):
		return fmt.Errorf("artex-oob goroutine did not start in time")
	}
	// Now safe to add to map
	sv.mu.Lock()
	sv.nodes[node.ID] = run
	sv.mu.Unlock()
	// Wait briefly for the admin API to come up before wiring the agent.
	if err := waitTCP(fmt.Sprintf("127.0.0.1:%d", tr.AdminPort), 5*time.Second); err != nil {
		sv.stopOne(node.ID)
		return fmt.Errorf("artex-oob admin API did not start: %w", err)
	}
	// Apply the operator's stored listeners to the local node.
	if err := sv.applyLocalListeners(ctx, node, n, tr); err != nil {
		sv.stopOne(node.ID)
		return err
	}
	// Start the ngrok agent (only when a login credential is present).
	if ngrokToken, _ := sv.m.pg.OOBNodeNgrokToken(ctx, node.ID); strings.TrimSpace(ngrokToken) != "" {
		if err := sv.startAgent(ctx, node, tr, dataDir, ngrokToken, nodeCtx); err != nil {
			sv.stopOne(node.ID)
			return err
		}
	}
	return nil
}

func decodeNgrokTransport(raw json.RawMessage) (*ngrokTransport, error) {
	tr := &ngrokTransport{}
	if len(raw) > 0 && json.Valid(raw) {
		if err := json.Unmarshal(raw, tr); err != nil {
			return nil, err
		}
	}
	return tr, nil
}

// applyLocalListeners pushes the stored listeners to the local artex-oob node
// (mapping the operator's configured ports as-is; ngrok forwards to them).
func (sv *ngrokSupervisor) applyLocalListeners(ctx context.Context, node *db.OOBNode, n *oobnode.Node, tr *ngrokTransport) error {
	ls, err := sv.m.pg.ListOOBListeners(ctx, node.ID)
	if err != nil {
		return err
	}
	cfgs := make([]oobnode.ListenerConfig, 0, len(ls))
	for _, l := range ls {
		if !l.Enabled {
			continue
		}
		cfgs = append(cfgs, oobnode.ListenerConfig{
			Port: l.Port, Transport: l.Transport, Mode: l.Mode, TLS: l.TLS,
			Enabled: l.Enabled, Interactive: l.Interactive, RecordInput: l.RecordInput,
			MaxSessions: l.MaxSessions, IdleTimeoutS: l.IdleTimeoutS,
		})
	}
	if len(cfgs) == 0 {
		return nil
	}
	n.SetListeners(cfgs)
	return nil
}

func waitTCP(addr string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		c, err := net.DialTimeout("tcp", addr, 300*time.Millisecond)
		if err == nil {
			_ = c.Close()
			return nil
		}
		if time.Now().After(deadline) {
			return err
		}
		time.Sleep(80 * time.Millisecond)
	}
}

func ngrokBinary() string {
	if v := strings.TrimSpace(os.Getenv("ARTEX_NGROK_BIN")); v != "" {
		return v
	}
	return "ngrok"
}

// startOOBManaged creates the ngrok supervisor and starts any managed ngrok nodes
// that are persisted in the database. This is called during server initialization.
func (s *Server) startOOBManaged() error {
	if s == nil || s.m == nil || s.m.pg == nil {
		return nil
	}
	sv, err := newNgrokSupervisor(s.m)
	if err != nil {
		return fmt.Errorf("create ngrok supervisor: %w", err)
	}
	s.oobNgrok = sv

	// Start all managed ngrok nodes
	nodes, err := s.m.pg.ListOOBNodes(s.ctx)
	if err != nil {
		return fmt.Errorf("list OOB nodes: %w", err)
	}
	for _, node := range nodes {
		if node.Kind != "ngrok" || !node.Managed {
			continue
		}
		if err := sv.ensure(s.ctx, node); err != nil {
			log.Printf("[oob] start ngrok node %d failed: %v", node.ID, err)
		}
	}
	return nil
}

// ensureNgrokNode ensures a managed ngrok node is running. It is safe to call
// concurrently. This is a no-op if the node is already running and healthy.
func (s *Server) ensureNgrokNode(ctx context.Context, node *db.OOBNode) error {
	if s.oobNgrok == nil {
		return errors.New("ngrok supervisor not initialized")
	}
	if node.Kind != "ngrok" || !node.Managed {
		return errors.New("node is not a managed ngrok node")
	}
	return s.oobNgrok.ensure(ctx, node)
}

// restartNgrokNode restarts a managed ngrok node. This stops and starts the node,
// which is useful when credentials change.
func (s *Server) restartNgrokNode(ctx context.Context, node *db.OOBNode) error {
	if s.oobNgrok == nil {
		return errors.New("ngrok supervisor not initialized")
	}
	if node.Kind != "ngrok" || !node.Managed {
		return errors.New("node is not a managed ngrok node")
	}
	return s.oobNgrok.restart(ctx, node)
}

// stopNgrokNode stops a specific managed ngrok node.
func (s *Server) stopNgrokNode(nodeID int64) {
	if s.oobNgrok == nil {
		return
	}
	s.oobNgrok.stopOne(nodeID)
}
