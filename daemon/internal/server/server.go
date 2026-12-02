package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/agy-watch/agy-watch/daemon/internal/auth"
	"github.com/agy-watch/agy-watch/daemon/internal/protocol"
	"github.com/agy-watch/agy-watch/daemon/internal/ws"
)

// Config configures the local hook HTTP API and authenticated companion WebSocket hub.
type Config struct {
	Token           string
	ApprovalTimeout time.Duration
	Logger          *log.Logger
}

type pendingWaiter struct {
	approval protocol.PendingApproval
	ch       chan protocol.ApprovalDecision
}

// Daemon coordinates Antigravity hook callbacks and live Wear OS companion WebSocket relays.
type Daemon struct {
	token           string
	approvalTimeout time.Duration
	logger          *log.Logger

	mu               sync.Mutex
	sessions         map[string]*protocol.SessionInfo
	pending          map[string]*pendingWaiter
	clients          map[*ws.Conn]struct{}
	watchAlways      bool
	lastEvent        string
	lastNotification string
	updatedAtUnixMs  int64

	shutdownOnce sync.Once
	shutdownCh   chan struct{}
}

// New creates a new Daemon instance.
func New(cfg Config) *Daemon {
	timeout := cfg.ApprovalTimeout
	if timeout <= 0 {
		timeout = 290 * time.Second
	}
	logger := cfg.Logger
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	return &Daemon{
		token:           cfg.Token,
		approvalTimeout: timeout,
		logger:          logger,
		sessions:        make(map[string]*protocol.SessionInfo),
		pending:         make(map[string]*pendingWaiter),
		clients:         make(map[*ws.Conn]struct{}),
		lastEvent:       protocol.EventActivity,
		updatedAtUnixMs: time.Now().UnixMilli(),
		shutdownCh:      make(chan struct{}),
	}
}

// Handler returns the primary HTTP mux (serving loopback hook callbacks + bearer-protected `/ws`).
func (d *Daemon) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", d.handleHealthz)
	mux.HandleFunc("GET /ws", d.handleWebSocket)
	mux.HandleFunc("GET /api/v1/state", d.requireLoopbackOrBearer(d.handleGetState))
	mux.HandleFunc("POST /api/v1/hook/session-start", d.requireLoopback(d.handleSessionStart))
	mux.HandleFunc("POST /api/v1/hook/activity", d.requireLoopback(d.handleActivity))
	mux.HandleFunc("POST /api/v1/hook/pre-tool", d.requireLoopback(d.handlePreTool))
	mux.HandleFunc("POST /api/v1/hook/stop", d.requireLoopback(d.handleStop))
	return mux
}

// RelayHandler returns a WebSocket-only mux suitable for binding to LAN/Tailscale interfaces
// without exposing unauthenticated loopback hook endpoints.
func (d *Daemon) RelayHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", d.handleHealthz)
	mux.HandleFunc("GET /ws", d.handleWebSocket)
	return mux
}

// Shutdown closes all WebSocket clients and fails closed any in-flight PreToolUse waiters.
func (d *Daemon) Shutdown() {
	d.shutdownOnce.Do(func() {
		close(d.shutdownCh)
		d.mu.Lock()
		conns := make([]*ws.Conn, 0, len(d.clients))
		for c := range d.clients {
			conns = append(conns, c)
		}
		d.clients = make(map[*ws.Conn]struct{})
		d.mu.Unlock()

		for _, c := range conns {
			_ = c.Close()
		}
	})
}

// Snapshot returns a deep copy of the current AgentState.
func (d *Daemon) Snapshot() protocol.AgentState {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.snapshotLocked()
}

func (d *Daemon) snapshotLocked() protocol.AgentState {
	sessions := make([]protocol.SessionInfo, 0, len(d.sessions))
	runningCount := 0
	blockedCount := 0

	for _, s := range d.sessions {
		cp := *s
		if s.PendingApproval != nil {
			pa := *s.PendingApproval
			cp.PendingApproval = &pa
		}
		sessions = append(sessions, cp)
		switch s.Status {
		case protocol.StatusRunning:
			runningCount++
		case protocol.StatusBlocked:
			blockedCount++
		}
	}

	sort.Slice(sessions, func(i, j int) bool {
		// Blocked sessions always sort first on the watch inbox, then most recently updated.
		if (sessions[i].Status == protocol.StatusBlocked) != (sessions[j].Status == protocol.StatusBlocked) {
			return sessions[i].Status == protocol.StatusBlocked
		}
		if sessions[i].UpdatedAtUnixMs != sessions[j].UpdatedAtUnixMs {
			return sessions[i].UpdatedAtUnixMs > sessions[j].UpdatedAtUnixMs
		}
		return sessions[i].ConversationID < sessions[j].ConversationID
	})

	approvals := make([]protocol.PendingApproval, 0, len(d.pending))
	for _, w := range d.pending {
		approvals = append(approvals, w.approval)
	}
	sort.Slice(approvals, func(i, j int) bool {
		if approvals[i].CreatedAtUnixMs != approvals[j].CreatedAtUnixMs {
			return approvals[i].CreatedAtUnixMs < approvals[j].CreatedAtUnixMs
		}
		return approvals[i].RequestID < approvals[j].RequestID
	})

	return protocol.AgentState{
		RunningCount:     runningCount,
		BlockedCount:     blockedCount,
		WatchAlways:      d.watchAlways,
		Sessions:         sessions,
		PendingApprovals: approvals,
		LastEvent:        d.lastEvent,
		LastNotification: d.lastNotification,
		UpdatedAtUnixMs:  d.updatedAtUnixMs,
	}
}

// SyncTranscriptSessions merges live Antigravity App/CLI/IDE transcript sessions into daemon state
// without overriding any active BLOCKED approval or hook-owned metadata, and broadcasts if changed.
func (d *Daemon) SyncTranscriptSessions(discovered []protocol.SessionInfo) {
	nowMs := time.Now().UnixMilli()
	d.mu.Lock()
	for _, ts := range discovered {
		existing, ok := d.sessions[ts.ConversationID]
		if !ok {
			cp := ts
			d.sessions[ts.ConversationID] = &cp
			continue
		}
		// Preserve BLOCKED status and PendingApproval if a PreToolUse hook is currently waiting.
		if existing.Status != protocol.StatusBlocked {
			existing.Status = ts.Status
		}
		if ts.Title != "" {
			existing.Title = ts.Title
		}
		if ts.Source != "" {
			existing.Source = ts.Source
		}
		if existing.WorkspaceName == "" || existing.WorkspaceName == "default" {
			existing.WorkspaceName = ts.WorkspaceName
		}
		if ts.LastToolName != "" {
			existing.LastToolName = ts.LastToolName
		}
		if len(ts.RecentMessages) > 0 {
			existing.RecentMessages = ts.RecentMessages
		}
		if ts.UpdatedAtUnixMs > existing.UpdatedAtUnixMs {
			existing.UpdatedAtUnixMs = ts.UpdatedAtUnixMs
		}
	}
	d.updatedAtUnixMs = nowMs
	state := d.snapshotLocked()
	d.mu.Unlock()

	d.broadcastState(state)
}

// SetWatchAlways toggles routing all PreToolUse approvals directly to the watch even while at desk.
func (d *Daemon) SetWatchAlways(enabled bool) {
	d.mu.Lock()
	d.watchAlways = enabled
	d.updatedAtUnixMs = time.Now().UnixMilli()
	state := d.snapshotLocked()
	d.mu.Unlock()
	d.logger.Printf("watchAlways mode set to %v", enabled)
	d.broadcastState(state)
}

// ResolveApproval delivers a watch decision to the waiting PreToolUse request.
func (d *Daemon) ResolveApproval(dec protocol.ApprovalDecision) bool {
	dec.RequestID = strings.TrimSpace(dec.RequestID)
	dec.Decision = strings.ToLower(strings.TrimSpace(dec.Decision))
	if dec.Decision != "allow" && dec.Decision != "deny" {
		return false
	}

	d.mu.Lock()
	var waiter *pendingWaiter
	if dec.RequestID != "" {
		waiter = d.pending[dec.RequestID]
	} else if dec.ConversationID != "" {
		for _, w := range d.pending {
			if w.approval.ConversationID == dec.ConversationID {
				waiter = w
				break
			}
		}
	}
	if waiter != nil {
		delete(d.pending, waiter.approval.RequestID)
	}
	d.mu.Unlock()

	if waiter == nil {
		return false
	}

	select {
	case waiter.ch <- dec:
		return true
	default:
		return false
	}
}

func (d *Daemon) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (d *Daemon) handleGetState(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, d.Snapshot())
}

func (d *Daemon) handleSessionStart(w http.ResponseWriter, r *http.Request) {
	req, err := decodeCallbackRequest(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	now := time.Now().UnixMilli()
	d.mu.Lock()
	sess := d.upsertSessionLocked(req, now)
	sess.Status = protocol.StatusRunning
	sess.PendingApproval = nil
	d.lastEvent = protocol.EventSessionStart
	d.lastNotification = ""
	d.updatedAtUnixMs = now
	state := d.snapshotLocked()
	d.mu.Unlock()

	d.broadcastState(state)
	writeJSON(w, http.StatusOK, protocol.NoOpinionOutput())
}

func (d *Daemon) handleActivity(w http.ResponseWriter, r *http.Request) {
	req, err := decodeCallbackRequest(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	now := time.Now().UnixMilli()
	d.mu.Lock()
	sess := d.upsertSessionLocked(req, now)
	if sess.Status != protocol.StatusBlocked {
		sess.Status = protocol.StatusRunning
	}
	if req.ToolName != "" {
		sess.LastToolName = req.ToolName
	}
	d.lastEvent = protocol.EventActivity
	d.lastNotification = ""
	d.updatedAtUnixMs = now
	state := d.snapshotLocked()
	d.mu.Unlock()

	d.broadcastState(state)
	writeJSON(w, http.StatusOK, protocol.NoOpinionOutput())
}

func (d *Daemon) handleStop(w http.ResponseWriter, r *http.Request) {
	req, err := decodeCallbackRequest(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	now := time.Now().UnixMilli()
	var cancelled []*pendingWaiter

	d.mu.Lock()
	wsName := req.WorkspaceName
	if existing, ok := d.sessions[req.ConversationID]; ok && wsName == "" {
		wsName = existing.WorkspaceName
	}
	delete(d.sessions, req.ConversationID)

	for id, waiter := range d.pending {
		if waiter.approval.ConversationID == req.ConversationID {
			cancelled = append(cancelled, waiter)
			delete(d.pending, id)
		}
	}

	if req.UserIdle {
		d.lastEvent = protocol.EventTaskFinished
		if wsName != "" {
			d.lastNotification = "Task finished · " + wsName
		} else {
			d.lastNotification = "Task finished"
		}
	} else {
		d.lastEvent = protocol.EventResolved
		d.lastNotification = ""
	}
	d.updatedAtUnixMs = now
	state := d.snapshotLocked()
	d.mu.Unlock()

	for _, waiter := range cancelled {
		select {
		case waiter.ch <- protocol.ApprovalDecision{
			RequestID:      waiter.approval.RequestID,
			ConversationID: waiter.approval.ConversationID,
			Decision:       "deny",
			Reason:         "Session stopped before approval",
		}:
		default:
		}
	}

	d.broadcastState(state)
	writeJSON(w, http.StatusOK, protocol.NoOpinionOutput())
}

func (d *Daemon) handlePreTool(w http.ResponseWriter, r *http.Request) {
	req, err := decodeCallbackRequest(r)
	if err != nil {
		writeJSON(w, http.StatusOK, protocol.DenyOutput("Watch approval timed out"))
		return
	}

	now := time.Now()
	nowMs := now.UnixMilli()
	expMs := now.Add(d.approvalTimeout).UnixMilli()
	reqID := newRequestID()

	pa := protocol.PendingApproval{
		RequestID:       reqID,
		ConversationID:  req.ConversationID,
		WorkspaceName:   fallbackString(req.WorkspaceName, "default"),
		ToolName:        fallbackString(req.ToolName, "unknown_tool"),
		Summary:         fallbackString(req.Summary, "(no summary)"),
		CreatedAtUnixMs: nowMs,
		ExpiresAtUnixMs: expMs,
	}

	waiter := &pendingWaiter{
		approval: pa,
		ch:       make(chan protocol.ApprovalDecision, 1),
	}

	d.mu.Lock()
	sess := d.upsertSessionLocked(req, nowMs)
	sess.Status = protocol.StatusBlocked
	sess.LastToolName = pa.ToolName
	paCopy := pa
	sess.PendingApproval = &paCopy
	d.pending[reqID] = waiter
	d.lastEvent = protocol.EventBlocked
	d.lastNotification = ""
	d.updatedAtUnixMs = nowMs
	state := d.snapshotLocked()
	d.mu.Unlock()

	d.logger.Printf("blocked pre-tool [%s] workspace=%s tool=%s summary=%q", reqID, pa.WorkspaceName, pa.ToolName, pa.Summary)
	d.broadcastState(state)

	timer := time.NewTimer(d.approvalTimeout)
	defer timer.Stop()

	var out protocol.HookOutput
	var nextSessionStatus protocol.SessionStatus

	select {
	case dec := <-waiter.ch:
		if dec.Decision == "allow" {
			out = protocol.AllowOutput()
			nextSessionStatus = protocol.StatusRunning
		} else {
			reason := strings.TrimSpace(dec.Reason)
			if reason == "" {
				reason = "Denied from Pixel Watch"
			}
			out = protocol.DenyOutput(reason)
			nextSessionStatus = protocol.StatusIdle
		}
	case <-timer.C:
		out = protocol.DenyOutput("Watch approval timed out")
		nextSessionStatus = protocol.StatusIdle
	case <-r.Context().Done():
		out = protocol.DenyOutput("Watch approval timed out")
		nextSessionStatus = protocol.StatusIdle
	case <-d.shutdownCh:
		out = protocol.DenyOutput("Watch approval timed out")
		nextSessionStatus = protocol.StatusIdle
	}

	resolvedMs := time.Now().UnixMilli()
	d.mu.Lock()
	delete(d.pending, reqID)
	if curr, exists := d.sessions[req.ConversationID]; exists {
		if curr.PendingApproval != nil && curr.PendingApproval.RequestID == reqID {
			curr.PendingApproval = nil
			curr.Status = nextSessionStatus
			curr.UpdatedAtUnixMs = resolvedMs
		}
	}
	d.lastEvent = protocol.EventResolved
	d.lastNotification = ""
	d.updatedAtUnixMs = resolvedMs
	postState := d.snapshotLocked()
	d.mu.Unlock()

	d.broadcastState(postState)
	writeJSON(w, http.StatusOK, out)
}

func (d *Daemon) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	if err := auth.VerifyRequest(r, d.token); err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	conn, err := ws.Upgrade(w, r)
	if err != nil {
		return
	}

	d.mu.Lock()
	d.clients[conn] = struct{}{}
	initialState := d.snapshotLocked()
	d.mu.Unlock()

	d.logger.Printf("companion connected via WebSocket (%s)", r.RemoteAddr)

	// Immediately push current AgentState snapshot so the phone & watch sync on connect.
	if err := conn.WriteJSON(protocol.WsEnvelope{
		Type:  "agent_state",
		State: &initialState,
	}); err != nil {
		d.removeClient(conn)
		return
	}

	defer d.removeClient(conn)

	// 15s server-side WebSocket Ping heartbeat keeps LAN/Wi-Fi sockets alive across phone screen-off.
	pingDone := make(chan struct{})
	defer close(pingDone)
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-pingDone:
				return
			case <-d.shutdownCh:
				return
			case <-ticker.C:
				if err := conn.WriteFrame(ws.OpPing, nil); err != nil {
					_ = conn.Close()
					return
				}
			}
		}
	}()

	for {
		msgBytes, err := conn.ReadText()
		if err != nil {
			return
		}
		d.handleIncomingWSMessage(conn, msgBytes)
	}
}

func (d *Daemon) handleIncomingWSMessage(conn *ws.Conn, raw []byte) {
	var env protocol.WsEnvelope
	if err := json.Unmarshal(raw, &env); err == nil {
		switch strings.ToLower(strings.TrimSpace(env.Type)) {
		case "ping":
			_ = conn.WriteJSON(protocol.WsEnvelope{Type: "pong"})
			return
		case "decision":
			if env.Decision != nil {
				d.ResolveApproval(*env.Decision)
				return
			}
		case "set_mode":
			if env.WatchAlways != nil {
				d.SetWatchAlways(*env.WatchAlways)
				return
			}
		case "prompt":
			if env.Prompt != nil && strings.TrimSpace(env.Prompt.Text) != "" {
				go d.dispatchWatchPrompt(*env.Prompt)
				return
			}
		}
	}

	// Also support direct unwrapped ApprovalDecision JSON payloads.
	var direct protocol.ApprovalDecision
	if err := json.Unmarshal(raw, &direct); err == nil && direct.Decision != "" {
		d.ResolveApproval(direct)
	}
}

func (d *Daemon) dispatchWatchPrompt(req protocol.PromptRequest) {
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return
	}
	agyBin, err := exec.LookPath("agy")
	if err != nil {
		if home, herr := os.UserHomeDir(); herr == nil {
			candidate := home + "/.local/bin/agy"
			if _, serr := os.Stat(candidate); serr == nil {
				agyBin = candidate
			}
		}
	}
	if agyBin == "" {
		d.logger.Printf("watch prompt dropped: `agy` CLI not found on PATH")
		return
	}

	d.logger.Printf("dispatching watch prompt to agy (workspace=%q): %q", req.WorkspaceName, text)
	cmd := exec.Command(agyBin, "-p", text)
	if strings.TrimSpace(req.WorkspacePath) != "" {
		if st, err := os.Stat(req.WorkspacePath); err == nil && st.IsDir() {
			cmd.Dir = req.WorkspacePath
		}
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		d.logger.Printf("watch prompt `agy -p` exited with error: %v (%s)", err, strings.TrimSpace(string(out)))
	}
}

func (d *Daemon) removeClient(conn *ws.Conn) {
	d.mu.Lock()
	delete(d.clients, conn)
	d.mu.Unlock()
	_ = conn.Close()
}

func (d *Daemon) broadcastState(state protocol.AgentState) {
	d.mu.Lock()
	conns := make([]*ws.Conn, 0, len(d.clients))
	for c := range d.clients {
		conns = append(conns, c)
	}
	d.mu.Unlock()

	env := protocol.WsEnvelope{
		Type:  "agent_state",
		State: &state,
	}
	for _, c := range conns {
		if err := c.WriteJSON(env); err != nil {
			d.removeClient(c)
		}
	}
}

func (d *Daemon) upsertSessionLocked(req protocol.HookCallbackRequest, nowMs int64) *protocol.SessionInfo {
	convID := strings.TrimSpace(req.ConversationID)
	if convID == "" {
		convID = "default-session"
	}
	sess, exists := d.sessions[convID]
	if !exists {
		sess = &protocol.SessionInfo{
			ConversationID: convID,
			WorkspaceName:  fallbackString(req.WorkspaceName, "default"),
			WorkspacePath:  req.WorkspacePath,
			Status:         protocol.StatusRunning,
		}
		d.sessions[convID] = sess
	} else {
		if req.WorkspaceName != "" {
			sess.WorkspaceName = req.WorkspaceName
		}
		if req.WorkspacePath != "" {
			sess.WorkspacePath = req.WorkspacePath
		}
	}
	sess.UpdatedAtUnixMs = nowMs
	return sess
}

func (d *Daemon) requireLoopback(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackAddr(r.RemoteAddr) {
			http.Error(w, "forbidden: loopback only", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

func (d *Daemon) requireLoopbackOrBearer(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackAddr(r.RemoteAddr) {
			if err := auth.VerifyRequest(r, d.token); err != nil {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
		}
		next(w, r)
	}
}

func isLoopbackAddr(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func decodeCallbackRequest(r *http.Request) (protocol.HookCallbackRequest, error) {
	defer r.Body.Close()
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return protocol.HookCallbackRequest{}, err
	}
	var req protocol.HookCallbackRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return protocol.HookCallbackRequest{}, err
	}
	if strings.TrimSpace(req.ConversationID) == "" {
		return protocol.HookCallbackRequest{}, errors.New("missing conversationId")
	}
	return req, nil
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func newRequestID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "req_fallback"
	}
	return "req_" + hex.EncodeToString(b[:])
}

func fallbackString(val, def string) string {
	if strings.TrimSpace(val) == "" {
		return def
	}
	return val
}
