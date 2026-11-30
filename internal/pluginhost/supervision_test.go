//go:build unix

package pluginhost

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const supervisionTestTimeout = 10 * time.Second

func TestWatchdogRestartsKilledHostAtSameGeneration(t *testing.T) {
	manager, logs := newSupervisedTestManager(t)
	ref := writeVerifiedArtifactRef(t, "knowledge", "4.0.0")
	require.NoError(t, manager.Start(context.Background(), ref, 7))
	first := currentTestHost(manager, ref.PackageID)
	require.NotNil(t, first)

	crashTestHost(t, first)
	second := waitForReplacementHost(t, manager, ref.PackageID, first)

	require.EqualValues(t, 7, second.generation)
	require.Equal(t, ref.Version, second.version)
	require.True(t, sameArtifactRelease(ref, second.ref))
	require.NoError(t, dispatchTestRequest(manager, ref, 7))

	stats := hostStatsFor(t, manager, ref.PackageID)
	require.Equal(t, HostStats{
		PackageID: "knowledge", Version: "4.0.0", Generation: 7, State: HostStateRunning,
		Starts: 2, UnexpectedExits: 1, Restarts: 1,
	}, stats)
	require.True(t, logs.contains("plugin host [pkg:knowledge v:4.0.0 gen:7] exited unexpectedly: returned without an error"), logs.String())
	require.True(t, logs.contains("plugin host [pkg:knowledge v:4.0.0 gen:7] restarted by watchdog"), logs.String())
}

func TestWatchdogRestartKeepsConfiguredResponseLimit(t *testing.T) {
	manager, _ := newSupervisedTestManager(t)
	manager.maxResponse = 3 << 20
	ref := writeVerifiedArtifactRef(t, "knowledge", "4.0.0")
	require.NoError(t, manager.Start(context.Background(), ref, 7))
	first := currentTestHost(manager, ref.PackageID)
	require.NotNil(t, first)
	require.EqualValues(t, 3<<20, first.maxResponseBytes)

	crashTestHost(t, first)
	second := waitForReplacementHost(t, manager, ref.PackageID, first)
	require.EqualValues(t, 3<<20, second.maxResponseBytes, "a watchdog restart reuses the configured limit")
}

func TestWatchdogMarksHostFailedAfterRestartBudget(t *testing.T) {
	manager, logs := newSupervisedTestManager(t)
	manager.maxRestarts = 2
	ref := writeVerifiedArtifactRef(t, "knowledge", "4.0.0")
	require.NoError(t, manager.Start(context.Background(), ref, 7))
	host := currentTestHost(manager, ref.PackageID)

	for range manager.maxRestarts {
		crashTestHost(t, host)
		host = waitForReplacementHost(t, manager, ref.PackageID, host)
	}
	crashTestHost(t, host)
	require.Eventually(t, func() bool {
		return hostStatsFor(t, manager, ref.PackageID).State == HostStateFailed
	}, supervisionTestTimeout, 5*time.Millisecond)

	// Longer than any backoff delay: no further restart may happen.
	time.Sleep(10 * manager.restartMaxDelay)
	require.Same(t, host, currentTestHost(manager, ref.PackageID))
	stats := hostStatsFor(t, manager, ref.PackageID)
	require.EqualValues(t, 2, stats.Restarts)
	require.EqualValues(t, 3, stats.UnexpectedExits)
	require.EqualValues(t, 1, stats.Failures)
	err := dispatchTestRequest(manager, ref, 7)
	require.ErrorIs(t, err, ErrHostUnavailable)
	require.ErrorContains(t, err, "restart budget exhausted")
	require.True(t, logs.contains("plugin host [pkg:knowledge v:4.0.0 gen:7] failed: 2 restarts within"), logs.String())

	// An explicit lifecycle Start revives the host and resets the budget.
	require.NoError(t, manager.Start(context.Background(), ref, 7))
	revived := currentTestHost(manager, ref.PackageID)
	require.NotSame(t, host, revived)
	require.NoError(t, dispatchTestRequest(manager, ref, 7))
	require.Equal(t, HostStateRunning, hostStatsFor(t, manager, ref.PackageID).State)

	crashTestHost(t, revived)
	waitForReplacementHost(t, manager, ref.PackageID, revived)
	require.NoError(t, dispatchTestRequest(manager, ref, 7))
	require.EqualValues(t, 3, hostStatsFor(t, manager, ref.PackageID).Restarts)
}

func TestDispatchToExitedHostFailsFast(t *testing.T) {
	manager, _ := newSupervisedTestManager(t)
	manager.restartBaseDelay = time.Hour
	ref := writeVerifiedArtifactRef(t, "knowledge", "4.0.0")
	require.NoError(t, manager.Start(context.Background(), ref, 7))
	host := currentTestHost(manager, ref.PackageID)

	crashTestHost(t, host)
	require.Eventually(t, func() bool {
		return hostStatsFor(t, manager, ref.PackageID).State == HostStateRestarting
	}, supervisionTestTimeout, 5*time.Millisecond)

	started := time.Now()
	err := dispatchTestRequest(manager, ref, 7)
	require.Less(t, time.Since(started), time.Second)
	require.ErrorIs(t, err, ErrHostUnavailable)
	require.ErrorContains(t, err, "watchdog restart pending")

	_, err = manager.Health(context.Background(), ref.PackageID, ref.Version, 7)
	require.ErrorIs(t, err, ErrHostUnavailable)
	_, err = manager.OpenWebSocket(context.Background(), WebSocketInput{
		PackageID: ref.PackageID, Version: ref.Version, Generation: 7, RouteID: "knowledge.ws",
		RequestID: "ws-1", PrincipalJSON: []byte(`{}`), Deadline: time.Now().Add(time.Second),
	})
	require.ErrorIs(t, err, ErrHostUnavailable)
	// A stale generation still reports the generation mismatch first.
	require.ErrorIs(t, dispatchTestRequest(manager, ref, 6), ErrGenerationUnavailable)
}

func TestManagerStopEndsTheHostCleanly(t *testing.T) {
	manager, logs := newSupervisedTestManager(t)
	ref := writeVerifiedArtifactRef(t, "knowledge", "4.0.0")
	require.NoError(t, manager.Start(context.Background(), ref, 7))
	host := currentTestHost(manager, ref.PackageID)

	require.NoError(t, manager.Stop(context.Background(), ref.PackageID, ref.Version, 8))

	require.True(t, hostExited(host))
	require.NoError(t, host.waitErr)
	require.False(t, logs.contains("exited unexpectedly"), logs.String())
	require.Equal(t, HostStateStopped, hostStatsFor(t, manager, ref.PackageID).State)
}

func TestShutdownCancelsPendingRestart(t *testing.T) {
	manager, _ := newSupervisedTestManager(t)
	// The timer never fires during the test; the pending restart is fired by
	// hand after the shutdown (see TestLifecycleOperationsCancelPendingRestart).
	manager.restartBaseDelay = time.Hour
	manager.restartMaxDelay = time.Hour
	ref := writeVerifiedArtifactRef(t, "knowledge", "4.0.0")
	require.NoError(t, manager.Start(context.Background(), ref, 7))
	host := currentTestHost(manager, ref.PackageID)

	crashTestHost(t, host)
	waitForTestHostState(t, manager, ref.PackageID, HostStateRestarting)
	manager.mu.Lock()
	token := host.recoveryToken
	manager.mu.Unlock()
	require.NotZero(t, token, "a restart is pending")
	require.NoError(t, manager.Shutdown(context.Background()))

	manager.recoverHost(host, token)
	stats := hostStatsFor(t, manager, ref.PackageID)
	require.Zero(t, stats.Restarts)
	require.EqualValues(t, 1, stats.Starts)
	require.Equal(t, HostStateStopped, stats.State)
	require.Nil(t, currentTestHost(manager, ref.PackageID))
}

func TestLifecycleOperationsCancelPendingRestart(t *testing.T) {
	tests := []struct {
		name string
		// operate gets next, a 4.1.0 artifact written before the host is
		// killed, so no file I/O widens the window before the restart fires.
		operate func(t *testing.T, manager *Supervisor, ref, next ArtifactRef)
		check   func(t *testing.T, manager *Supervisor, ref ArtifactRef)
	}{
		{
			name: "stop",
			operate: func(t *testing.T, manager *Supervisor, ref, _ ArtifactRef) {
				require.NoError(t, manager.Stop(context.Background(), ref.PackageID, ref.Version, 8))
			},
			check: func(t *testing.T, manager *Supervisor, ref ArtifactRef) {
				require.Nil(t, currentTestHost(manager, ref.PackageID))
			},
		},
		{
			name: "drain",
			operate: func(t *testing.T, manager *Supervisor, ref, _ ArtifactRef) {
				require.NoError(t, manager.Drain(context.Background(), ref.PackageID, ref.Version, 8, time.Now().Add(time.Second)))
			},
			check: func(t *testing.T, manager *Supervisor, ref ArtifactRef) {
				require.Equal(t, HostStateExited, hostStatsFor(t, manager, ref.PackageID).State)
				require.NoError(t, manager.Stop(context.Background(), ref.PackageID, ref.Version, 8))
				require.Nil(t, currentTestHost(manager, ref.PackageID))
			},
		},
		{
			name: "newer generation",
			operate: func(t *testing.T, manager *Supervisor, _, next ArtifactRef) {
				require.NoError(t, manager.Start(context.Background(), next, 8))
			},
			check: func(t *testing.T, manager *Supervisor, ref ArtifactRef) {
				host := currentTestHost(manager, ref.PackageID)
				require.NotNil(t, host)
				require.EqualValues(t, 8, host.generation)
				require.False(t, hostExited(host))
				require.EqualValues(t, 2, hostStatsFor(t, manager, ref.PackageID).Starts)
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			manager, _ := newSupervisedTestManager(t)
			// The timer never fires during the test: the pending restart is
			// fired by hand below, after the operation, so a slow runner
			// cannot let it win the race against the operation.
			manager.restartBaseDelay = time.Hour
			manager.restartMaxDelay = time.Hour
			ref := writeVerifiedArtifactRef(t, "knowledge", "4.0.0")
			next := writeVerifiedArtifactRef(t, "knowledge", "4.1.0")
			require.NoError(t, manager.Start(context.Background(), ref, 7))
			host := currentTestHost(manager, ref.PackageID)

			crashTestHost(t, host)
			waitForTestHostState(t, manager, ref.PackageID, HostStateRestarting)
			manager.mu.Lock()
			token := host.recoveryToken
			manager.mu.Unlock()
			require.NotZero(t, token, "a restart is pending")
			test.operate(t, manager, ref, next)

			// The pending restart fires after the operation: it must find
			// itself cancelled and restart nothing.
			manager.recoverHost(host, token)
			require.Zero(t, hostStatsFor(t, manager, ref.PackageID).Restarts)
			test.check(t, manager, ref)
		})
	}
}

func TestWatchdogIgnoresExpectedExits(t *testing.T) {
	manager, logs := newSupervisedTestManager(t)
	ref := writeVerifiedArtifactRef(t, "knowledge", "4.0.0")
	require.NoError(t, manager.Start(context.Background(), ref, 7))
	replacement := writeVerifiedArtifactRef(t, "knowledge", "4.1.0")
	require.NoError(t, manager.Start(context.Background(), replacement, 8))
	require.NoError(t, manager.Stop(context.Background(), replacement.PackageID, replacement.Version, 9))

	time.Sleep(3 * manager.restartMaxDelay)
	stats := hostStatsFor(t, manager, ref.PackageID)
	require.Zero(t, stats.UnexpectedExits)
	require.Zero(t, stats.Restarts)
	require.False(t, logs.contains("exited unexpectedly"), logs.String())
}

func TestRestartDelayBacksOffExponentiallyWithCap(t *testing.T) {
	manager := &Supervisor{restartBaseDelay: time.Second, restartMaxDelay: 30 * time.Second}
	var delays []time.Duration
	for previous := range 7 {
		delays = append(delays, manager.restartDelay(previous))
	}
	require.Equal(t, []time.Duration{
		time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second, 30 * time.Second,
	}, delays)
}

type testLogCapture struct {
	mu      sync.Mutex
	builder strings.Builder
}

func (c *testLogCapture) logf(format string, args ...any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, _ = fmt.Fprintf(&c.builder, format, args...)
	c.builder.WriteByte('\n')
}

func (c *testLogCapture) contains(value string) bool {
	return strings.Contains(c.String(), value)
}

func (c *testLogCapture) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.builder.String()
}

func newSupervisedTestManager(t *testing.T) (*Supervisor, *testLogCapture) {
	t.Helper()
	manager := newHostTestManager(t, ManagerConfig{})
	logs := &testLogCapture{}
	manager.logf = logs.logf
	manager.restartBaseDelay = 10 * time.Millisecond
	manager.restartMaxDelay = 40 * time.Millisecond
	manager.restartWindow = time.Minute
	t.Cleanup(func() { _ = manager.Shutdown(context.Background()) })
	return manager, logs
}

func currentTestHost(manager *Supervisor, packageID string) *hostProcess {
	manager.mu.RLock()
	defer manager.mu.RUnlock()
	return manager.hosts[hostKey(packageID, "")]
}

func waitForReplacementHost(t *testing.T, manager *Supervisor, packageID string, previous *hostProcess) *hostProcess {
	t.Helper()
	var replacement *hostProcess
	require.Eventually(t, func() bool {
		replacement = currentTestHost(manager, packageID)
		return replacement != nil && replacement != previous && !hostExited(replacement)
	}, supervisionTestTimeout, 5*time.Millisecond)
	return replacement
}

func waitForTestHostState(t *testing.T, manager *Supervisor, packageID, state string) {
	t.Helper()
	require.Eventually(t, func() bool {
		return hostStatsFor(t, manager, packageID).State == state
	}, supervisionTestTimeout, 5*time.Millisecond)
}

func hostStatsFor(t *testing.T, manager *Supervisor, packageID string) HostStats {
	t.Helper()
	for _, stats := range manager.Stats() {
		if stats.PackageID == packageID {
			return stats
		}
	}
	return HostStats{}
}

func dispatchTestRequest(manager *Supervisor, ref ArtifactRef, generation uint64) error {
	response, err := manager.Dispatch(context.Background(), DispatchInput{
		PackageID: ref.PackageID, Version: ref.Version, Generation: generation,
		RequestID: "request-supervision", RouteID: "knowledge.article.list", Method: "GET",
		PrincipalJSON: []byte(`{"actor_id":7}`), Deadline: time.Now().Add(time.Second),
	})
	if err != nil {
		return err
	}
	if response.StatusCode != 202 {
		return fmt.Errorf("unexpected status %d", response.StatusCode)
	}
	return nil
}
