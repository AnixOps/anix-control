package grpc

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	agentv1pb "github.com/AnixOps/anix-control/sdk/api/agent/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// gatedControlStream records sends; each Send first waits for a token on
// gate, so a test holds the writer inside a Send (the Agent not reading).
type gatedControlStream struct {
	recordingControlStream
	entered chan struct{}
	gate    chan struct{}
}

func (s *gatedControlStream) Send(message *agentv1pb.ControlToAgent) error {
	s.entered <- struct{}{}
	<-s.gate
	return s.recordingControlStream.Send(message)
}

func bulkMessage(id string) *agentv1pb.ControlToAgent {
	return &agentv1pb.ControlToAgent{RequestId: id, Payload: &agentv1pb.ControlToAgent_AliveList{AliveList: &agentv1pb.AliveList{}}}
}

func ackMessage(id string) *agentv1pb.ControlToAgent {
	return &agentv1pb.ControlToAgent{RequestId: id, Payload: &agentv1pb.ControlToAgent_HeartbeatAck{HeartbeatAck: &agentv1pb.HeartbeatAck{}}}
}

// ARC-001: an acknowledgement waiting with bulk messages is written first.
func TestAgentWriterWritesAcknowledgementsBeforeWaitingBulk(t *testing.T) {
	stream := &gatedControlStream{entered: make(chan struct{}, 8), gate: make(chan struct{})}
	writer := newAgentWriter(stream, false)
	defer writer.end(errAgentSessionEnded)

	var wg sync.WaitGroup
	write := func(message *agentv1pb.ControlToAgent) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			assert.NoError(t, writer.write(message))
		}()
	}
	write(bulkMessage("page-1"))
	<-stream.entered // the writer is inside page-1's Send
	write(bulkMessage("page-2"))
	write(ackMessage("ack"))
	// Both are queued once neither lane takes more (the lanes are
	// unbuffered, so this waits for the senders to block).
	time.Sleep(50 * time.Millisecond)
	close(stream.gate)
	wg.Wait()

	sent := stream.messages()
	require.Len(t, sent, 3)
	assert.Equal(t, []string{"page-1", "ack", "page-2"}, []string{sent[0].RequestId, sent[1].RequestId, sent[2].RequestId})
}

// ARC-001: a write that blocks past agentWriteLimit ends the session, and
// every waiting sender is released with that error at once.
func TestAgentWriterEndsTheSessionOnAStuckWrite(t *testing.T) {
	previous := agentWriteLimit
	agentWriteLimit = 50 * time.Millisecond
	t.Cleanup(func() { agentWriteLimit = previous })
	stream := &gatedControlStream{entered: make(chan struct{}, 8), gate: make(chan struct{})}
	defer close(stream.gate)
	writer := newAgentWriter(stream, false)

	results := make(chan error, 2)
	go func() { results <- writer.write(bulkMessage("stuck")) }()
	<-stream.entered
	go func() { results <- writer.write(ackMessage("waiting")) }()

	select {
	case <-writer.ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the session did not end on a stuck write")
	}
	assert.Equal(t, codes.DeadlineExceeded, status.Code(writer.err))
	for range 2 {
		assert.Equal(t, codes.DeadlineExceeded, status.Code(<-results))
	}
	// Later writes fail at once.
	assert.Equal(t, codes.DeadlineExceeded, status.Code(writer.write(bulkMessage("late"))))
}

// A failed Send is the sender's error and ends the session.
func TestAgentWriterEndsTheSessionOnASendError(t *testing.T) {
	writer := newAgentWriter(&recordingControlStream{err: status.Error(codes.Unavailable, "gone")}, false)
	assert.Equal(t, codes.Unavailable, status.Code(writer.write(bulkMessage("one"))))
	<-writer.ended
	assert.Equal(t, codes.Unavailable, status.Code(writer.write(ackMessage("two"))))
}

func meshForwardingSnapshot() *agentv1pb.ConfigSnapshot {
	return &agentv1pb.ConfigSnapshot{
		ConfigRevision: 4,
		ConfigJson:     []byte(`{"mesh":{"legacy\u005fforwarding":{"pairs":[{}]}}}`),
	}
}

func TestAgentWriterRejectsUnfencedMeshForwarding(t *testing.T) {
	stream := &recordingControlStream{}
	connection := &AgentControlConnection{stream: stream}
	defer connection.writer().end(errAgentSessionEnded)

	snapshot := meshForwardingSnapshot()
	assert.ErrorIs(t, connection.send(&agentv1pb.ControlToAgent{
		Payload: &agentv1pb.ControlToAgent_Config{Config: snapshot},
	}), errMeshForwardingConfigRejected)
	sent, err := connection.sendConfig(snapshot, true, configTriggerHello)
	assert.ErrorIs(t, err, errMeshForwardingConfigRejected)
	assert.False(t, sent)
	assert.Zero(t, connection.configSentMax)
	assert.Empty(t, stream.messages())
	require.NoError(t, connection.send(ackMessage("ack")))
	require.Len(t, stream.messages(), 1)
}

func TestAgentWriterRejectsMeshForwardingOnStreamReplacement(t *testing.T) {
	stream := &recordingControlStream{}
	node := agentcontrol.AgentNode{Kind: agentcontrol.NodeKindProxy, ID: 7}
	caps := []*agentv1pb.Capability{{
		Name: agentcontrol.CapabilityMeshLegacyForwarding, Version: agentcontrol.CapabilityVersionV1,
	}}
	connection := &AgentControlConnection{
		NodeID:             node.ID,
		SessionID:          "original",
		principal:          agentPrincipal{Node: node, Serial: "serial", SPIFFEID: "spiffe://control/node", NotAfter: time.Now().Add(time.Hour)},
		Capabilities:       caps,
		ServerCapabilities: caps,
		configNegotiated:   true,
		stream:             stream,
	}
	manager := NewAgentControlManager()
	require.NoError(t, manager.register(context.Background(), connection))
	defer connection.writer().end(errAgentSessionEnded)

	released := make(chan struct{})
	sent, err := connection.sendMeshForwardingConfig(context.Background(), manager, node, connection.SessionID,
		meshForwardingSnapshot(), true, configTriggerHello, func(context.Context) (func(), error) {
			if err := manager.register(context.Background(), &AgentControlConnection{NodeID: node.ID, SessionID: "replacement"}); err != nil {
				return nil, err
			}
			return func() { close(released) }, nil
		})
	assert.ErrorIs(t, err, errMeshForwardingConfigRejected)
	assert.False(t, sent)
	assert.Zero(t, connection.configSentMax)
	assert.Empty(t, stream.messages())
	require.NoError(t, connection.send(ackMessage("ack")))
	<-released
}

func TestAgentManagerWaitsForDispatchedGrantAfterUnregister(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		manager := NewAgentControlManager()
		original := &AgentControlConnection{
			NodeID: 7, SessionID: "original",
			principal: agentPrincipal{NotAfter: time.Now().Add(time.Hour)},
		}
		require.NoError(t, manager.register(context.Background(), original))
		release := manager.lockMeshDispatch(original)
		require.NotNil(t, release)
		defer func() {
			if release != nil {
				release()
			}
		}()

		// The old handler may return and cancel the in-flight Send.
		manager.unregister(original)
		require.False(t, manager.isCurrent(original))

		replacement := &AgentControlConnection{NodeID: 7, SessionID: "replacement"}
		registered := make(chan error, 1)
		go func() {
			registered <- manager.register(context.Background(), replacement)
		}()
		synctest.Wait()
		require.False(t, manager.isCurrent(replacement))

		canceled, cancel := context.WithCancel(context.Background())
		canceledRegistration := make(chan error, 1)
		go func() {
			canceledRegistration <- manager.register(canceled, &AgentControlConnection{NodeID: 7, SessionID: "canceled"})
		}()
		synctest.Wait()
		cancel()
		require.ErrorIs(t, <-canceledRegistration, context.Canceled)
		require.False(t, manager.isCurrent(replacement))

		other := &AgentControlConnection{NodeID: 8, SessionID: "unrelated"}
		require.NoError(t, manager.register(context.Background(), other))
		require.True(t, manager.isCurrent(other))

		release()
		release = nil
		require.NoError(t, <-registered)
		require.True(t, manager.isCurrent(replacement))
		require.Nil(t, manager.lockMeshDispatch(original))
	})
}

func TestAgentWriterChecksMeshForwardingAfterWaitingForBulkLane(t *testing.T) {
	stream := &gatedControlStream{entered: make(chan struct{}, 3), gate: make(chan struct{})}
	defer close(stream.gate)
	writer := newAgentWriter(stream, false)
	defer writer.end(errAgentSessionEnded)
	first := make(chan error, 1)
	go func() { first <- writer.write(bulkMessage("first")) }()
	<-stream.entered

	acquired := make(chan struct{})
	released := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		result <- writer.enqueue(&agentv1pb.ControlToAgent{
			RequestId: "mesh", Payload: &agentv1pb.ControlToAgent_Config{Config: meshForwardingSnapshot()},
		}, &meshForwardingWrite{
			ctx:         context.Background(),
			lockCurrent: func() func() { return func() {} },
			acquire: func(context.Context) (func(), error) {
				close(acquired)
				return func() { close(released) }, nil
			},
		})
	}()
	select {
	case <-acquired:
		t.Fatal("acquired source authority while the bulk lane was blocked")
	default:
	}
	stream.gate <- struct{}{}
	require.NoError(t, <-first)
	<-stream.entered
	select {
	case <-released:
		t.Fatal("released source authority while writing the grant")
	default:
	}
	stream.gate <- struct{}{}
	require.NoError(t, <-result)
	<-released
	require.Len(t, stream.messages(), 2)
}

func TestAgentWriterServesAcknowledgementsAfterMeshAuthorityCheckIsCancelled(t *testing.T) {
	stream := &recordingControlStream{}
	writer := newAgentWriter(stream, false)
	defer writer.end(errAgentSessionEnded)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	acquiring, finish, released := make(chan struct{}), make(chan struct{}), make(chan struct{})
	defer close(finish)
	result := make(chan error, 1)
	go func() {
		result <- writer.enqueue(&agentv1pb.ControlToAgent{
			Payload: &agentv1pb.ControlToAgent_Config{Config: meshForwardingSnapshot()},
		}, &meshForwardingWrite{
			ctx:         ctx,
			lockCurrent: func() func() { return func() {} },
			acquire: func(context.Context) (func(), error) {
				close(acquiring)
				<-finish
				return func() { close(released) }, nil
			},
		})
	}()
	<-acquiring
	cancel()
	require.ErrorIs(t, <-result, errMeshForwardingConfigRejected)
	require.NoError(t, writer.write(ackMessage("ack")))
	sent := stream.messages()
	require.Len(t, sent, 1)
	assert.Equal(t, "ack", sent[0].GetRequestId())
	finish <- struct{}{}
	<-released
}
