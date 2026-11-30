package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/cockroachdb/pebble/vfs"
)

const (
	utxoStateOff       = "off"
	utxoStateNotSeeded = "not_seeded"
	utxoStateSeeding   = "seeding"
	utxoStateCatching  = "catching_up"
	utxoStateReady     = "ready"
	utxoStateDegraded  = "degraded"
	utxoStateInvalid   = "invalid"

	utxoReadyLag       = 2
	utxoReasonNodeSync = "waiting for the node to sync"
	utxoReasonNodeTip  = "the node's newest block is more than 2 hours old"
	utxoMinFreeBytes   = 2_000_000_000
	utxoMilestone      = 1000

	utxoPhaseWaiting    = "waiting"
	utxoPhaseImporting  = "importing"
	utxoPhaseMerging    = "merging"
	utxoPhasePaused     = "paused"
	utxoPhaseCancelling = "cancelling"
	utxoPhaseReplaying  = "replaying"
	utxoPhaseRetrying   = "retrying"

	utxoAlertCap = 15 * time.Minute
)

var errUtxoSeedState = errors.New("index state does not allow a seed or reset")

// A replay chain this far behind resumes as a seed, with its guards, lock and thermal pause, instead of in the follower.
var utxoReplayGap int64 = 10_000

type utxoSeedResult struct {
	Outcome         string    `json:"outcome"`
	Reason          string    `json:"reason,omitempty"`
	FinishedAt      time.Time `json:"finished_at"`
	DurationSeconds float64   `json:"duration_seconds"`
}

type utxoSeedState struct {
	RequestID         string          `json:"request_id,omitempty"`
	SeedState         string          `json:"seed_state,omitempty"`
	Phase             string          `json:"phase,omitempty"`
	Progress          *float64        `json:"progress,omitempty"`
	Refusals          []seedRefusal   `json:"refusals,omitempty"`
	StartedAt         time.Time       `json:"started_at"`
	AlertsUntil       time.Time       `json:"alerts_suppressed_until"`
	VerifyAlertsUntil time.Time       `json:"verify_alerts_suppressed_until"`
	Last              *utxoSeedResult `json:"last_seed"`

	AutoRequestID string `json:"auto_request_id,omitempty"`
	AutoFailures  int    `json:"auto_failures,omitempty"`
	Mode          string `json:"mode,omitempty"`
	RebuildDir    string `json:"rebuild_dir,omitempty"`
}

type utxoManager struct {
	dir       string
	fs        vfs.FS
	rpc       utxoRPC
	chain     *utxoChainParams
	log       *log.Logger
	freeBytes func() uint64

	store    *utxoStore
	follower *utxoFollower
	bound    bool
	legacy   bool
	storeDir string
	build    *utxoStore
	buildDir string
	buildFol *utxoFollower
	lowDisk  atomic.Bool
	stop     context.CancelFunc
	// blocked names a block the index cannot apply; it stays parked there until the dashboard restarts.
	blocked string

	now            func() time.Time
	seedPath       string
	wake           chan struct{}
	blockWait      utxoRPC
	blockWaitRetry time.Duration
	onApplied      func()
	event          func(severity, text string)

	host       *utxoSeedHost
	bench      *utxoBenchHost
	temp       func() (float64, error)
	guards     func(context.Context) seedGuardInput
	checkEvery time.Duration

	mu            sync.Mutex
	state         string
	reason        string
	nodeTip       int64
	nodeHeaders   int64
	nodeIBD       bool
	nodeTipTime   int64
	tipClock      tipClock
	indexTip      *uint32
	seeding       bool
	autoSeedAt    time.Time
	waiting       string
	checked       bool
	hostPendingID string
	hostPendingAt time.Time
	seedProgress  *float64
	seedLogged    int
	phase         string
	refusals      []seedRefusal
	seed          utxoSeedState
}

type utxoIndexStatus struct {
	Enabled      bool     `json:"enabled"`
	State        string   `json:"state"`
	Reason       string   `json:"reason"`
	IndexTip     *uint32  `json:"index_tip_height"`
	NodeTip      *int64   `json:"node_tip_height"`
	Behind       *int64   `json:"blocks_behind"`
	SeedProgress *float64 `json:"seed_progress"`

	Phase                 string          `json:"phase"`
	StartedAt             *time.Time      `json:"started_at"`
	Refusals              []seedRefusal   `json:"refusals"`
	LastSeed              *utxoSeedResult `json:"last_seed"`
	AlertsSuppressedUntil *time.Time      `json:"alerts_suppressed_until"`
	NodePruned            *bool           `json:"node_pruned"`
	NeedsHost             bool            `json:"needs_host"`
	NodeSynced            bool            `json:"node_synced"`
	WaitingFor            string          `json:"waiting_for"`
	QueuedAfter           string          `json:"queued_after,omitempty"`
	RetryAt               *time.Time      `json:"retry_at,omitempty"`
	SeedStopped           string          `json:"seed_stopped,omitempty"`
	P2PKMissing           bool            `json:"p2pk_missing,omitempty"`
	Rebuilding            bool            `json:"rebuilding,omitempty"`
}

func newUtxoManager(dir string, fs vfs.FS, rpc utxoRPC, logger *log.Logger, chain *utxoChainParams) *utxoManager {
	if fs == nil {
		fs = vfs.Default
	}
	m := &utxoManager{dir: dir, fs: fs, rpc: rpc, chain: chain, log: logger,
		now: time.Now, wake: make(chan struct{}, 1), blockWaitRetry: utxoFollowInterval, checkEvery: seedCheckEvery,
		temp: func() (float64, error) { return hottestThermalC(seedThermalGlob) },
		freeBytes: func() uint64 {
			if d := diskUsage(dir); d.Total > 0 {
				return d.Free
			}
			return math.MaxUint64
		}}
	m.guards = m.gatherSeedGuards
	m.mu.Lock()
	m.openLocked()
	m.mu.Unlock()
	return m
}

func (m *utxoManager) openLocked() {
	m.bound, m.indexTip, m.follower, m.legacy = false, nil, nil, false
	m.storeDir = m.dir
	if err := m.fs.MkdirAll(m.dir, 0o700); err != nil {
		m.log.Printf("utxo index: cannot create the index directory: %v", err)
		m.store = &utxoStore{invalidReason: "cannot create the index directory"}
		m.setLocked(utxoStateInvalid, m.store.invalidReason)
		return
	}
	if m.fs == vfs.Default {
		// A Docker volume mount point already exists, so MkdirAll leaves its mode alone.
		if err := os.Chmod(m.dir, 0o700); err != nil {
			m.log.Printf("utxo index: cannot restrict the index directory: %v", err)
		}
	}
	name, drops := m.settleLayoutLocked()
	if name != "" {
		m.storeDir = m.fs.PathJoin(m.dir, name)
	}
	store, err := openUtxoStoreFS(m.storeDir, m.fs, m.chain.ReverseIndex)
	if err != nil {
		m.log.Printf("utxo index: cannot open the store: %v", err)
		m.store = &utxoStore{invalidReason: "cannot open the index store"}
		m.setLocked(utxoStateInvalid, m.store.invalidReason)
		return
	}
	m.store = store
	m.removeLeftovers(drops)
	if m.legacy = store.Legacy(); m.legacy {
		m.log.Print("utxo index: this index predates P2PK counting and rebuilds once the node is synced")
	}
	m.follower = newUtxoFollower(store, m.rpc)
	m.follower.chain, m.follower.onBlock = m.chain, m.progress
	switch height, _, hasTip, _ := store.Tip(); {
	case !store.Valid():
		m.setLocked(utxoStateInvalid, store.InvalidReason())
	case hasTip:
		m.indexTip = &height
		m.setLocked(utxoStateCatching, "")
	default:
		m.setLocked(utxoStateNotSeeded, "")
	}
}

func (m *utxoManager) set(state, reason string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.setLocked(state, reason)
}

func (m *utxoManager) setLocked(state, reason string) {
	if m.seedingInPlaceLocked() && state != utxoStateSeeding && state != utxoStateInvalid {
		return
	}
	if m.state == state && m.reason == reason {
		return
	}
	m.state, m.reason = state, reason
	if reason != "" {
		m.log.Printf("utxo index: state=%s reason=%q", state, reason)
		return
	}
	m.log.Printf("utxo index: state=%s", state)
}

func (m *utxoManager) setTip(height uint32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.indexTip = &height
}

func (m *utxoManager) progress(height uint32) {
	m.setTip(height)
	if m.freeBytes() < utxoMinFreeBytes {
		m.lowDisk.Store(true)
		m.mu.Lock()
		stop := m.stop
		m.mu.Unlock()
		if stop != nil {
			stop()
		}
	}
	if height%utxoMilestone == 0 {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.log.Printf("utxo index: following height=%d node_tip=%d", height, m.nodeTip)
	}
}

func (m *utxoManager) Status() utxoIndexStatus {
	if m == nil {
		return utxoIndexStatus{State: utxoStateOff}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	st := utxoIndexStatus{Enabled: true, P2PKMissing: m.legacy, Rebuilding: m.seeding && m.build != nil, State: m.state, Reason: m.reason, IndexTip: m.indexTip, SeedProgress: m.seedProgress,
		Phase: m.phase, Refusals: slices.Clone(m.refusals), LastSeed: m.seed.Last}
	if st.Refusals == nil {
		st.Refusals = []seedRefusal{}
	}
	if m.seeding {
		started := m.seed.StartedAt
		st.StartedAt = &started
	}
	if m.alertsSuppressedLocked() {
		until := m.alertsEndLocked()
		st.AlertsSuppressedUntil = &until
	}
	waiting := m.waiting
	if m.state != utxoStateNotSeeded && m.state != utxoStateInvalid && !m.legacy {
		waiting = ""
	}
	st.WaitingFor = waiting
	if next := m.nextAutoSeedLocked(); !next.IsZero() && (m.state == utxoStateNotSeeded || m.state == utxoStateInvalid || m.legacy) {
		st.RetryAt = &next
	}
	st.NodeSynced = waiting != waitNodeSync && (m.state != utxoStateNotSeeded || m.checked)
	if m.seed.AutoFailures >= utxoAutoSeedTries && (m.state != utxoStateReady || m.legacy) {
		st.SeedStopped = "failed"
		if m.seed.Last != nil && m.seed.Last.Outcome == "cancelled" {
			st.SeedStopped = "cancelled"
		}
	}
	if m.nodeTip > 0 {
		tip := m.nodeTip
		st.NodeTip = &tip
		if m.indexTip != nil {
			behind := max(0, tip-int64(*m.indexTip))
			st.Behind = &behind
		}
	}
	if st.State == utxoStateReady && ((st.Behind != nil && *st.Behind > utxoReadyLag) || (m.follower != nil && m.follower.Status().State == utxoFollowRollback)) {
		st.State = utxoStateCatching
	} else if reason := m.nodeBehindLocked(); st.State == utxoStateReady && reason != "" {
		st.State, st.Reason = utxoStateCatching, reason
		if m.indexTip != nil {
			behind := max(m.nodeHeaders, m.nodeTip) - int64(*m.indexTip)
			st.Behind = &behind
		}
	}
	return st
}

func nodeBehindNetwork(ibd bool, blocks, headers int64) bool {
	return ibd || headers > 0 && headers-blocks > utxoReadyLag
}

func chainTipStale(tipTime int64, now time.Time) bool {
	return tipTime > 0 && now.Unix()-tipTime > int64(familyWatchTipMaxAge.Seconds())
}

func chainBehind(ibd bool, blocks, headers, tipTime int64, now time.Time) bool {
	return nodeBehindNetwork(ibd, blocks, headers) || chainTipStale(tipTime, now)
}

type tipClock struct {
	mu   sync.Mutex
	hash string
	time int64
}

func (c *tipClock) at(ctx context.Context, rpc utxoRPC, hash string) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if hash == "" {
		return 0
	}
	if c.hash != hash {
		var header familyBlockHeader
		if rpc.call(ctx, "getblockheader", []any{hash}, &header) != nil || header.Time <= 0 {
			return 0
		}
		c.hash, c.time = hash, header.Time
	}
	return c.time
}

func (m *utxoManager) nodeBehindLocked() string {
	switch {
	case nodeBehindNetwork(m.nodeIBD, m.nodeTip, m.nodeHeaders):
		return utxoReasonNodeSync
	case chainTipStale(m.nodeTipTime, m.now()):
		return utxoReasonNodeTip
	}
	return ""
}

func (m *utxoManager) currentStore() *utxoStore {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.store
}

func (m *utxoManager) Tip() (height uint32, hash [32]byte, ok bool) {
	if m == nil || m.Status().State != utxoStateReady {
		return
	}
	height, hash, has, err := m.currentStore().Tip()
	return height, hash, has && err == nil
}

func (m *utxoManager) Lookup(scripts [][]byte) (coins []utxoCoin, height uint32, hash [32]byte, ok bool) {
	if m == nil || m.Status().State != utxoStateReady {
		return
	}
	return m.lookupAtTip(scripts)
}

func (m *utxoManager) lookupAtTip(scripts [][]byte) (coins []utxoCoin, height uint32, hash [32]byte, ok bool) {
	store := m.currentStore()
	for range 2 {
		h, tipHash, has, err := store.Tip()
		if err != nil || !has {
			return
		}
		found, err := store.Lookup(scripts)
		h2, tipHash2, _, err2 := store.Tip()
		if err != nil || err2 != nil {
			return
		}
		if h == h2 && tipHash == tipHash2 {
			return found, h, tipHash, true
		}
	}
	return
}

func (m *utxoManager) run(ctx context.Context) {
	t := time.NewTicker(utxoFollowInterval)
	defer t.Stop()
	var poll <-chan time.Time
	if m.host != nil {
		pt := time.NewTicker(seedPollEvery)
		defer pt.Stop()
		poll = pt.C
	}
	if m.blockWait != nil {
		go m.waitBlocks(ctx)
	}
	for {
		if m.follower != nil {
			m.tick(ctx)
		}
	wait:
		for {
			select {
			case <-ctx.Done():
				_ = m.currentStore().Close()
				return
			case <-t.C:
				break wait
			case <-m.wake:
				break wait
			case <-poll:
				m.pollSeed(ctx)
				m.maybeAutoSeed(ctx)
				if m.bench != nil {
					m.pollVerify(ctx)
				}
			}
		}
	}
}

func (m *utxoManager) execSeed(ctx context.Context, fn func(context.Context) error) error {
	if err := m.startSeed(); err != nil {
		return err
	}
	stopFollow := m.followWhileBuilding(ctx)
	err := fn(ctx)
	stopFollow()
	m.finishSeed(err)
	return err
}

func (m *utxoManager) startSeed() error {
	m.mu.Lock()
	state, busy, legacy := m.state, m.seeding, m.legacy
	m.mu.Unlock()
	if busy || !seedableState(state, m.replays(), legacy) {
		return errUtxoSeedState
	}
	if state == utxoStateInvalid {
		if err := m.resetStore(); err != nil {
			return err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.seeding || m.state == utxoStateInvalid || !seedableState(m.state, m.replayingLocked(), m.legacy) {
		return errUtxoSeedState
	}
	if m.legacy && m.replayBehindLocked() {
		if err := m.wipeLocked(); err != nil {
			return err
		}
	}
	beside := m.legacy && m.state != utxoStateNotSeeded
	if beside {
		if err := m.beginBuildLocked(); err != nil {
			m.log.Printf("utxo index: cannot start the rebuild: %v", err)
			return err
		}
	}
	zero := 0.0
	m.seeding, m.phase, m.seedProgress, m.refusals = true, utxoPhaseWaiting, &zero, nil
	m.seedLogged = 0
	m.seed.SeedState, m.seed.Phase, m.seed.Progress = utxoSeedRunning, utxoPhaseWaiting, &zero
	m.seed.StartedAt, m.seed.AlertsUntil, m.seed.RebuildDir = m.now(), time.Time{}, m.buildDir
	if !beside {
		m.setLocked(utxoStateSeeding, "")
	}
	m.persistSeedLocked()
	return nil
}

func (m *utxoManager) finishSeed(err error) {
	err, beside := m.settleBuild(err)
	if m.event != nil {
		defer m.event(seedEvent(err))
	}
	m.mu.Lock()
	replay := m.replayingLocked() && !beside
	outcome := "ok"
	switch {
	case errors.Is(err, context.Canceled):
		outcome = "cancelled"
	case err != nil:
		outcome = "failed"
	}
	now := m.now()
	m.seeding, m.phase, m.seedProgress = false, "", nil
	m.seed.SeedState, m.seed.Phase, m.seed.Progress, m.seed.RebuildDir = outcome, "", nil, ""
	// After a failure Core may still be hashing with RPC stalled, so only success ends the hold early.
	if err == nil {
		m.seed.AlertsUntil = time.Time{}
	}
	m.seed.Last = &utxoSeedResult{Outcome: outcome, Reason: seedErrorClass(err), FinishedAt: now, DurationSeconds: now.Sub(m.seed.StartedAt).Seconds()}
	switch {
	case errors.Is(err, errSeedUserCancel):
		// The user stopped it, so no automatic seed starts until they ask for one.
		m.seed.AutoFailures = utxoAutoSeedTries
	case !replay || err == nil:
		// A stopped replay keeps its blocks and an integrity error makes it invalid, so a replay never backs off.
		m.countAutoSeedLocked(err == nil)
	}
	m.persistSeedLocked()
	m.log.Printf("utxo index: seed outcome=%s duration=%.0fs", outcome, m.seed.Last.DurationSeconds)
	if err == nil {
		m.setLocked(utxoStateCatching, "")
		m.mu.Unlock()
		return
	}
	if beside {
		m.mu.Unlock()
		return
	}
	if replay {
		if errors.Is(err, errUtxoBlockTooLarge) {
			m.stopAtBlockLocked(err)
		} else if m.state == utxoStateSeeding {
			state := utxoStateNotSeeded
			if m.indexTip != nil {
				state = utxoStateCatching
			}
			m.setLocked(state, "")
		}
		m.mu.Unlock()
		return
	}
	m.setLocked(utxoStateNotSeeded, "")
	m.mu.Unlock()
	_ = m.resetStore()
}

func (m *utxoManager) stopAtBlockLocked(err error) {
	m.blocked = err.Error()
	m.log.Printf("utxo index: stopped: %s", m.blocked)
	m.setLocked(utxoStateDegraded, m.blocked)
}

func seedableState(state string, replay, legacy bool) bool {
	return state == utxoStateNotSeeded || state == utxoStateInvalid || replay && state == utxoStateCatching || legacy && (state == utxoStateReady || state == utxoStateCatching)
}

func (m *utxoManager) replayFraction() float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	tip := m.indexTip
	if m.build != nil {
		tip = nil
		if h, _, ok, err := m.build.Tip(); ok && err == nil {
			tip = &h
		}
	}
	if tip == nil || m.nodeTip <= 0 {
		return 0
	}
	return min(1, float64(*tip)/float64(m.nodeTip))
}

func (m *utxoManager) replayBehindLocked() bool {
	return m.replayingLocked() && m.state == utxoStateCatching && m.indexTip != nil && m.nodeTip-int64(*m.indexTip) > utxoReplayGap
}

func (m *utxoManager) setSeedPhase(phase string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.seeding {
		if m.phase != phase {
			m.log.Printf("utxo index: seed phase=%s", phase)
		}
		m.phase, m.seed.Phase = phase, phase
		m.persistSeedLocked()
	}
}

func (m *utxoManager) setSeedProgress(fraction float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.seeding {
		return
	}
	m.seedProgress = &fraction
	if step := int(fraction*10) * 10; step > m.seedLogged {
		m.seedLogged = step
		m.log.Printf("utxo index: seed progress=%d%%", step)
	}
	if m.seed.Progress == nil || int(fraction*100) != int(*m.seed.Progress*100) {
		m.seed.Progress = &fraction
		m.persistSeedLocked()
	}
}

func (m *utxoManager) setRefusals(refusals []seedRefusal) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.refusals = refusals
}

func (m *utxoManager) resetStore() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.seeding || m.state != utxoStateNotSeeded && m.state != utxoStateInvalid {
		return errUtxoSeedState
	}
	return m.wipeLocked()
}

func (m *utxoManager) wipeLocked() error {
	_ = m.store.Close()
	if err := clearUtxoDir(m.fs, m.dir); err != nil {
		m.log.Printf("utxo index: cannot clear the index directory: %v", err)
		m.store = &utxoStore{invalidReason: "cannot clear the index directory"}
		m.follower, m.indexTip = nil, nil
		m.setLocked(utxoStateInvalid, m.store.invalidReason)
		return err
	}
	m.openLocked()
	return nil
}

func (m *utxoManager) setSeedStatePath(path string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.seedPath = path
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &m.seed)
	}
	m.refusals = m.seed.Refusals
	if m.seed.SeedState != utxoSeedRunning && m.seed.SeedState != utxoSeedChecking {
		return
	}
	interrupted := m.seed.SeedState == utxoSeedRunning
	replay := m.replayingLocked()
	now := m.now()
	switched := interrupted && m.seed.RebuildDir != "" && m.storeDir == m.fs.PathJoin(m.dir, m.seed.RebuildDir)
	m.seed.SeedState, m.seed.Phase, m.seed.Progress, m.seed.RebuildDir = utxoOutcomeFailed, "", nil, ""
	if switched {
		m.seed.SeedState = utxoOutcomeOK
		m.seed.Last = &utxoSeedResult{Outcome: utxoOutcomeOK, FinishedAt: now, DurationSeconds: now.Sub(m.seed.StartedAt).Seconds()}
		m.persistSeedLocked()
		m.log.Print("utxo index: a rebuild switched in before the restart and is kept")
		return
	}
	if interrupted {
		m.seed.Last = &utxoSeedResult{Outcome: utxoOutcomeFailed, Reason: errSeedInterrupted.Error(), FinishedAt: now, DurationSeconds: now.Sub(m.seed.StartedAt).Seconds()}
		if !replay || m.legacy {
			m.countAutoSeedLocked(false)
		}
		if !replay && !m.legacy {
			_ = m.wipeLocked()
		}
	}
	m.persistSeedLocked()
	if replay && !m.legacy {
		m.log.Print("utxo index: a replay was interrupted by a restart and resumes from its last block")
		return
	}
	m.log.Print("utxo index: a seed was interrupted by a restart and its partial index was discarded")
}

func (m *utxoManager) persistSeedLocked() {
	if m.seedPath == "" {
		return
	}
	m.seed.Refusals = m.refusals
	raw, _ := json.Marshal(m.seed)
	if err := writePrivateFileAtomic(m.seedPath, raw); err != nil {
		m.log.Print("utxo index: seed state could not be persisted")
	}
}

func (m *utxoManager) suppressAlerts(until time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.seed.StartedAt.IsZero() {
		m.seed.StartedAt = m.now()
	}
	m.seed.AlertsUntil = until
	m.persistSeedLocked()
}

func (m *utxoManager) alertsEndLocked() time.Time {
	if m.seed.AlertsUntil.IsZero() || m.seed.StartedAt.IsZero() {
		return time.Time{}
	}
	end, limit := m.seed.AlertsUntil, m.seed.StartedAt.Add(utxoAlertCap)
	if limit.Before(end) {
		end = limit
	}
	return end
}

func (m *utxoManager) alertsSuppressedLocked() bool {
	end := m.alertsEndLocked()
	return !end.IsZero() && m.now().Before(end)
}

func (m *utxoManager) AlertsSuppressed() bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.alertsSuppressedLocked() || m.now().Before(m.seed.VerifyAlertsUntil)
}

func (m *utxoManager) tick(ctx context.Context) {
	m.mu.Lock()
	skip := m.state == utxoStateInvalid || m.seedingInPlaceLocked() || m.blocked != ""
	wasReady := m.state == utxoStateReady
	m.mu.Unlock()
	if skip {
		return
	}
	var info blockchainInfo
	if m.rpc.call(ctx, "getblockchaininfo", nil, &info) != nil {
		m.mu.Lock()
		if m.state == utxoStateReady {
			m.setLocked(utxoStateCatching, "node is not answering")
		}
		m.mu.Unlock()
		return
	}
	m.mu.Lock()
	wasNodeBehind := m.nodeBehindLocked() != ""
	m.mu.Unlock()
	tipTime := m.tipClock.at(ctx, m.rpc, info.BestBlockHash)
	m.mu.Lock()
	m.nodeTip, m.nodeHeaders, m.nodeIBD, m.nodeTipTime = info.Blocks, info.Headers, info.InitialBlockDownload, tipTime
	nodeBehind := m.nodeBehindLocked() != ""
	m.mu.Unlock()
	if !m.bound {
		var genesis string
		if m.rpc.call(ctx, "getblockhash", []any{uint32(0)}, &genesis) != nil {
			return
		}
		if err := m.store.BindChain(info.Chain, genesis); err != nil {
			if errors.Is(err, errUtxoChainMismatch) || errors.Is(err, errUtxoBroken) {
				m.fail(err)
				return
			}
			m.mu.Lock()
			if !m.seedingInPlaceLocked() {
				m.setLocked(m.state, "chain identity not recorded yet")
			}
			m.mu.Unlock()
			return
		}
		m.bound = true
	}
	height, before, hasTip, err := m.store.Tip()
	if err != nil {
		m.fail(err)
		return
	}
	if !hasTip {
		m.set(utxoStateNotSeeded, "")
		return
	}
	m.setTip(height)
	if m.replays() && m.host != nil && info.Blocks-int64(height) > utxoReplayGap {
		m.set(utxoStateCatching, "")
		return
	}
	if info.Pruned && int64(height)+1 < info.PruneHeight {
		m.invalidate("index is behind the node's retained blocks; seed it again")
		return
	}
	if m.freeBytes() < utxoMinFreeBytes {
		m.set(utxoStateDegraded, "less than 2 GB free on the index filesystem")
		return
	}
	if info.Blocks-int64(height) > utxoReadyLag {
		m.set(utxoStateCatching, "")
	}
	m.lowDisk.Store(false)
	stepCtx, stop := context.WithCancel(ctx)
	m.mu.Lock()
	m.stop = stop
	m.mu.Unlock()
	err = m.follower.Step(stepCtx)
	stop()
	if ctx.Err() != nil {
		return
	}
	if errors.Is(err, errUtxoBlockTooLarge) {
		m.mu.Lock()
		m.stopAtBlockLocked(err)
		m.mu.Unlock()
		return
	}
	if m.lowDisk.Load() {
		height, _, _, _ = m.store.Tip()
		m.setTip(height)
		m.set(utxoStateDegraded, "less than 2 GB free on the index filesystem")
		return
	}
	if st := m.follower.Status().State; st == utxoFollowError || errors.Is(err, syscall.ENOSPC) {
		m.fail(err)
		return
	}
	height, after, _, _ := m.store.Tip()
	m.setTip(height)
	if err == nil && info.Blocks-int64(height) <= utxoReadyLag {
		m.set(utxoStateReady, "")
		if (after != before || !wasReady || wasNodeBehind != nodeBehind) && m.onApplied != nil {
			m.onApplied()
		}
		return
	}
	m.set(utxoStateCatching, "")
}

// waitBlocks long-polls bitcoind so a new block wakes a ready index at once; catch-up keeps the ticker.
func (m *utxoManager) waitBlocks(ctx context.Context) {
	tip := ""
	for ctx.Err() == nil {
		m.mu.Lock()
		ready := m.state == utxoStateReady
		m.mu.Unlock()
		if !ready {
			select {
			case <-ctx.Done():
			case <-time.After(m.blockWaitRetry):
			}
			continue
		}
		params := m.chain.waitArgs(tip)
		var res struct {
			Hash string `json:"hash"`
		}
		if err := m.blockWait.call(ctx, "waitfornewblock", params, &res); err != nil || res.Hash == "" {
			select {
			case <-ctx.Done():
			case <-time.After(m.blockWaitRetry):
			}
			continue
		}
		if res.Hash != tip {
			select {
			case m.wake <- struct{}{}:
			default:
			}
		}
		tip = res.Hash
	}
}

func (m *utxoManager) fail(err error) {
	switch {
	case errors.Is(err, errUtxoChainMismatch):
		m.invalidate("index was built for a different chain")
	case errors.Is(err, errUtxoReorgTooDeep):
		m.invalidate("indexed tip is no longer on the node's chain and the fork is deeper than the undo journal")
	case errors.Is(err, errUtxoBroken), errors.Is(err, syscall.ENOSPC):
		m.invalidate("storage error while following the chain")
	case err == nil:
		m.invalidate("follower stopped")
	default:
		m.invalidate("follower error: " + utxoErrorClass(err))
	}
}

func utxoErrorClass(err error) string {
	for _, target := range slices.Concat(utxoIntegrityErrors, []error{errUtxoFollowStop}) {
		if errors.Is(err, target) {
			return target.Error()
		}
	}
	return "unclassified error"
}

func (m *utxoManager) invalidate(reason string) {
	err := m.store.MarkInvalid(reason)
	if err != nil {
		if ns, oerr := openUtxoStoreFS(m.storeDir, m.fs, m.chain.ReverseIndex); oerr == nil {
			err = ns.MarkInvalid(reason)
			m.mu.Lock()
			m.store = ns
			m.mu.Unlock()
		}
	}
	if err != nil {
		m.log.Printf("utxo index: invalid state could not be persisted: %v", err)
	}
	m.set(utxoStateInvalid, reason)
}

// utxoDirClash names a directory that a chain's index directory equals, sits in or contains; resetting that index would wipe it.
func utxoDirClash(cfg config, id, dir string) string {
	others := []string{cfg.utxoIndexDir, cfg.stateDir, cfg.dataDir}
	for other, node := range cfg.nodes {
		others = append(others, node.DataDir)
		if other != id && node.UTXOIndex {
			others = append(others, node.UTXOIndexDir)
		}
	}
	for _, other := range others {
		if other != "" && pathsOverlap(dir, other) {
			return other
		}
	}
	return ""
}

func pathsOverlap(a, b string) bool {
	inside := func(x, y string) bool {
		rel, err := filepath.Rel(y, x)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	a, b = filepath.Clean(a), filepath.Clean(b)
	return inside(a, b) || inside(b, a)
}

// newChainUtxo builds the index for a chain other than Bitcoin; its seed holds that chain's watch scan.
func (a *app) newChainUtxo(node nodeConfig, chain *utxoChainParams, logger *log.Logger) *utxoManager {
	// shortcut: 64 MiB holds a 32 MB Bitcoin Cash block as hex; raise it, and utxoBlockOpsCap, if Bitcoin Cash blocks grow past 32 MB.
	rpc := &rpcClient{url: node.RPCURL, user: node.RPCUser, password: node.RPCPassword, client: newInternalHTTPClient(2 * time.Minute), maxBody: 64 << 20}
	logger = log.New(logger.Writer(), logger.Prefix()+node.ID+": ", logger.Flags())
	m := newUtxoManager(node.UTXOIndexDir, nil, rpc, logger, chain)
	m.blockWait = rpc
	m.event = a.indexEvent(node.ID)
	if a.cfg.stateDir != "" {
		m.setSeedStatePath(filepath.Join(a.cfg.stateDir, node.ID+"-utxo-seed.json"))
		dump := *rpc
		dump.client, dump.maxBody = newInternalHTTPClient(0), 1<<20
		hold, release := func() bool { return true }, func() {}
		if store := a.familyWatch.stores[node.ID]; store != nil {
			hold, release = store.scanMu.TryLock, store.scanMu.Unlock
		}
		m.configureSeed(utxoSeedHost{prefix: node.ID + "-", stateDir: a.cfg.stateDir, dataDir: node.DataDir, dump: &dump, hold: hold, release: release, lock: &a.utxoSeedLock,
			autoSeed: func() (string, string) { return a.queueSeedHostAction(node.ID) }, helper: a.seedHelperAvailable, autoResult: a.seedHostResult, otherSeedActive: a.anySeedActive})
		m.configureBench(a.chainBenchHost(node.ID, rpc, chain, hold, release))
	}
	return m
}

func (a *app) apiUtxoIndex(w http.ResponseWriter, r *http.Request) {
	if chain := r.URL.Query().Get("chain"); chain != "" && chain != nodeBitcoin {
		if utxoChains[chain] == nil {
			http.Error(w, "unknown chain", http.StatusNotFound)
			return
		}
		st := a.chainUtxo[chain].Status()
		st.NeedsHost = a.needsHost(a.chainUtxo[chain], st)
		st.QueuedAfter = a.queuedAfter(a.chainUtxo[chain], st)
		writeJSON(w, st)
		return
	}
	st := a.utxo.Status()
	if st.State == utxoStateOff && !a.cfg.bitcoinDisabled {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		var chain blockchainInfo
		if a.rpc.call(ctx, "getblockchaininfo", nil, &chain) == nil {
			st.NodePruned = &chain.Pruned
		}
	}
	st.NeedsHost = a.needsHost(a.utxo, st)
	st.QueuedAfter = a.queuedAfter(a.utxo, st)
	writeJSON(w, st)
}
