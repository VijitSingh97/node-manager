package main

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func moneroAlertMonitor(t *testing.T, delivered bool) (*Monitor, *[]string) {
	t.Helper()
	var messages []string
	m := configuredMonitor(t, func(r *http.Request) (*http.Response, error) {
		var payload struct {
			Text string `json:"text"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		messages = append(messages, payload.Text)
		if !delivered {
			return response(http.StatusBadGateway, `{"ok":false}`), nil
		}
		return response(http.StatusOK, `{"ok":true}`), nil
	})
	m.configureNodes(false, true, t.TempDir())
	return m, &messages
}

func (m *Monitor) tickMonero(t *testing.T, info map[string]any) {
	m.tickConfiguredNodes(t.Context(), map[string]map[string]any{nodeMonero: info})
}

func monitorEvents(t *testing.T, m *Monitor) string {
	t.Helper()
	b, err := os.ReadFile(m.eventsLog)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

var moneroSynced = map[string]any{"initialblockdownload": false, "blocks": float64(3817248)}

func TestUndeliveredDownAlertLogsItsRecovery(t *testing.T) {
	m, messages := moneroAlertMonitor(t, false)
	m.tickMonero(t, moneroSynced)
	for range downAfterTicks {
		m.tickMonero(t, nil)
	}
	m.tickMonero(t, moneroSynced)

	events := monitorEvents(t, m)
	if !strings.Contains(events, "Monero: 🔴 node down — RPC unreachable for 3 minutes") {
		t.Fatalf("down alert not logged:\n%s", events)
	}
	if !strings.Contains(events, "Monero: 🟢 node recovered — RPC is answering again") {
		t.Fatalf("an undelivered down alert left no recovery line:\n%s", events)
	}
	if strings.Join(*messages, "\n") != "[alice] Monero: 🔴 node down — RPC unreachable for 3 minutes" {
		t.Fatalf("Telegram got a recovery for a down alert it never received: %q", *messages)
	}
	m.tickMonero(t, moneroSynced)
	if strings.Count(monitorEvents(t, m), "node recovered") != 1 {
		t.Fatalf("recovery logged more than once:\n%s", monitorEvents(t, m))
	}
}

func TestRunningNodeThatStopsAnsweringIsBusyNotDown(t *testing.T) {
	m, messages := moneroAlertMonitor(t, true)
	now := time.Date(2026, 11, 29, 21, 13, 38, 0, time.UTC)
	m.now = func() time.Time { return now }
	started := now.Add(-16 * time.Hour)
	m.nodeUpSince = func(id string) time.Time {
		if id == nodeMonero {
			return started
		}
		return time.Time{}
	}
	tick := func(info map[string]any) {
		m.tickMonero(t, info)
		now = now.Add(time.Minute)
	}

	tick(moneroSynced)
	for range downAfterTicks {
		tick(nil)
	}
	if len(*messages) != 0 {
		t.Fatalf("a busy node paged: %q", *messages)
	}
	if !strings.Contains(monitorEvents(t, m), "Monero: 🟡 node busy — RPC unanswered for 3 minutes while its container runs; node-down alert at 10 minutes") {
		t.Fatalf("busy streak not logged:\n%s", monitorEvents(t, m))
	}
	tick(moneroSynced)
	if len(*messages) != 0 || strings.Count(monitorEvents(t, m), "Monero: 🟢 node recovered") != 1 {
		t.Fatalf("busy recovery: messages %q events:\n%s", *messages, monitorEvents(t, m))
	}

	for range busyNodeDownAfterTicks {
		tick(nil)
	}
	tick(moneroSynced)
	want := []string{
		"[alice] Monero: 🔴 node down — RPC unreachable for 10 minutes",
		"[alice] Monero: 🟢 node recovered — RPC is answering again",
	}
	if strings.Join(*messages, "\n") != strings.Join(want, "\n") {
		t.Fatalf("hung node:\n%s\nwant:\n%s", strings.Join(*messages, "\n"), strings.Join(want, "\n"))
	}
	if strings.Count(monitorEvents(t, m), "node busy") != 2 {
		t.Fatalf("each busy streak should log once:\n%s", monitorEvents(t, m))
	}
}

func TestRestartedOrUnseenNodeStillAlertsAfterThreeMinutes(t *testing.T) {
	for name, upSince := range map[string]func(time.Time) time.Time{
		"restarted after its last answer": func(lastAnswer time.Time) time.Time { return lastAnswer.Add(30 * time.Second) },
		"host view unavailable":           func(time.Time) time.Time { return time.Time{} },
	} {
		t.Run(name, func(t *testing.T) {
			m, messages := moneroAlertMonitor(t, true)
			now := time.Date(2026, 11, 29, 21, 13, 38, 0, time.UTC)
			lastAnswer := now
			m.now = func() time.Time { return now }
			m.nodeUpSince = func(string) time.Time { return upSince(lastAnswer) }
			m.tickMonero(t, moneroSynced)
			for range downAfterTicks {
				now = now.Add(time.Minute)
				m.tickMonero(t, nil)
			}
			if strings.Join(*messages, "\n") != "[alice] Monero: 🔴 node down — RPC unreachable for 3 minutes" {
				t.Fatalf("messages = %q", *messages)
			}
		})
	}
}

func TestBusyNodeThatStopsMidStreakPagesAtOnce(t *testing.T) {
	m, messages := moneroAlertMonitor(t, true)
	now := time.Date(2026, 11, 29, 21, 13, 38, 0, time.UTC)
	m.now = func() time.Time { return now }
	up := now.Add(-time.Hour)
	m.nodeUpSince = func(string) time.Time { return up }
	m.tickMonero(t, moneroSynced)
	for range downAfterTicks + 1 {
		now = now.Add(time.Minute)
		m.tickMonero(t, nil)
	}
	if len(*messages) != 0 {
		t.Fatalf("busy node paged early: %q", *messages)
	}
	up = time.Time{}
	m.tickMonero(t, nil)
	if strings.Join(*messages, "\n") != "[alice] Monero: 🔴 node down — RPC unreachable for 3 minutes" {
		t.Fatalf("stopped container did not page on the next tick: %q", *messages)
	}
}

func TestSavedDownAlertStillRecoversAfterUpgrade(t *testing.T) {
	var state monitorState
	applyPersistedNodeState(&state, persistedNodeState{Fails: 3, DownAlerted: true, ChainKnown: true})
	if !state.downLogged || !state.downAlerted {
		t.Fatalf("a down_alerted state from before down_logged existed loads as %#v", state)
	}
}

func TestNodeUpSinceTrustsOnlyAFreshRunningHostView(t *testing.T) {
	started := time.Now().Add(-time.Hour).Unix()
	for name, tc := range map[string]struct {
		age     time.Duration
		running bool
		started int64
		want    bool
	}{
		"running":       {running: true, started: started, want: true},
		"stopped":       {started: started},
		"stale view":    {age: 10 * time.Minute, running: true, started: started},
		"no start time": {running: true},
		"future start":  {running: true, started: time.Now().Add(time.Hour).Unix()},
	} {
		t.Run(name, func(t *testing.T) {
			a := restartTestApp(t)
			writeControlFile(t, a.cfg.stateDir+"/host-stats.json", hostStatsFile{
				Updated: time.Now().Add(-tc.age).Unix(), CPUs: 4, MemTotalBytes: 1 << 30,
				Nodes:   map[string]hostStatsUsage{nodeMonero: {StartedAt: tc.started}},
				Running: map[string]bool{nodeMonero: tc.running},
			}, 0)
			got := a.nodeUpSince(nodeMonero)
			if got.IsZero() == tc.want || tc.want && got.Unix() != tc.started {
				t.Fatalf("nodeUpSince = %v, want running since %d: %v", got, tc.started, tc.want)
			}
		})
	}
}
