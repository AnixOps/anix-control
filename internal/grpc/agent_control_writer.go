package grpc

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	agentv1pb "github.com/AnixOps/anix-control/sdk/api/agent/v1"
	"github.com/AnixOps/anix-control/v5/internal/meshregion"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// agentWriteLimit is how long one write to an Agent stream may block (the
// peer's flow-control window full: the Agent stopped reading) before the
// session ends. Variable so tests can lower it.
var agentWriteLimit = 2 * time.Minute

// A migration grant temporarily holds a source lease, and the other lane
// cannot write until this check and Send finish.
const meshForwardingWriteLimit = 2 * time.Second

var errMeshForwardingConfigRejected = status.Error(codes.FailedPrecondition, "mesh forwarding configuration cannot be sent without current authority")

// errAgentSessionEnded answers writes after the session's handler returned.
var errAgentSessionEnded = status.Error(codes.Canceled, "agent session ended")

// agentWriter is the one goroutine that writes a session's stream
// (backend review ARC-001). Senders still wait for their message to be
// written and get the stream's error, as with a direct Send, but:
//
//   - acknowledgements (heartbeat, report, maintenance) are written before
//     waiting bulk messages (configuration, user pages, alive lists,
//     operations);
//   - a write blocked for agentWriteLimit ends the session, and every
//     waiting sender, the handler's receive loop included, is released at
//     once with that error. The handler then returns, which cancels the
//     stream and unblocks the stuck Send.
//
// Messages of one lane keep their order; operations are bulk, so they stay
// in the order their senders wrote them.
type agentWriter struct {
	stream  agentv1pb.AgentControlService_ControlStreamServer
	urgent  chan agentWrite
	bulk    chan agentWrite
	ended   chan struct{}
	endOnce sync.Once
	err     error
	// opened is closed once the session takes messages besides the HelloAck.
	opened chan struct{}
}

type agentWrite struct {
	message *agentv1pb.ControlToAgent
	result  chan error
	mesh    *meshForwardingWrite
}

type meshForwardingWrite struct {
	ctx         context.Context
	lockCurrent func() func()
	acquire     func(context.Context) (func(), error)
}

// newAgentWriter starts a session's writer. With awaitHelloAck, every other
// message waits until the HelloAck is written.
func newAgentWriter(stream agentv1pb.AgentControlService_ControlStreamServer, awaitHelloAck bool) *agentWriter {
	w := &agentWriter{stream: stream, urgent: make(chan agentWrite), bulk: make(chan agentWrite), ended: make(chan struct{}), opened: make(chan struct{})}
	if !awaitHelloAck {
		close(w.opened)
	}
	go w.run()
	return w
}

func (w *agentWriter) run() {
	for {
		var next agentWrite
		select {
		case next = <-w.urgent:
		default:
			select {
			case next = <-w.urgent:
			case next = <-w.bulk:
			case <-w.ended:
				return
			}
		}
		if next.mesh != nil {
			if err := w.writeMeshForwarding(next); err != nil {
				w.end(err)
				return
			}
			continue
		}
		watchdog := time.AfterFunc(agentWriteLimit, func() {
			w.end(status.Errorf(codes.DeadlineExceeded, "agent did not read its stream for %s", agentWriteLimit))
		})
		err := w.stream.Send(next.message)
		watchdog.Stop()
		if err == nil && next.message.GetHelloAck() != nil {
			w.open()
		}
		next.result <- err
		if err != nil {
			w.end(err)
			return
		}
	}
}

// open releases the messages that waited for the HelloAck. Only run calls it.
func (w *agentWriter) open() {
	select {
	case <-w.opened:
	default:
		close(w.opened)
	}
}

// writeMeshForwarding acquires authority only once the bulk lane has handed
// off the request. A rejected grant completes just this request. A transport
// error ends the writer, as it does for every other message.
func (w *agentWriter) writeMeshForwarding(next agentWrite) error {
	ctx, cancel := context.WithTimeout(next.mesh.ctx, meshForwardingWriteLimit)
	defer cancel()
	if err := ctx.Err(); err != nil {
		next.result <- fmt.Errorf("%w: %v", errMeshForwardingConfigRejected, err)
		return nil
	}
	// A database driver may take time to unwind a cancelled query. Keep
	// that cleanup off the writer and never admit a late lease.
	type leaseResult struct {
		release func()
		err     error
	}
	lease := make(chan leaseResult)
	go func() {
		release, err := next.mesh.acquire(ctx)
		select {
		case lease <- leaseResult{release: release, err: err}:
		case <-ctx.Done():
			if release != nil {
				release()
			}
		}
	}()
	var err error
	select {
	case result := <-lease:
		err = result.err
		if result.release != nil {
			defer result.release()
		} else if err == nil {
			err = errMeshForwardingConfigRejected
		}
	case <-ctx.Done():
		err = ctx.Err()
	case <-w.ended:
		return w.err
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		releaseStream := next.mesh.lockCurrent()
		if releaseStream == nil {
			err = errMeshForwardingConfigRejected
		} else {
			defer releaseStream()
		}
	}
	if err != nil {
		next.result <- fmt.Errorf("%w: %v", errMeshForwardingConfigRejected, err)
		return nil
	}
	select {
	case <-w.ended:
		return w.err
	default:
	}
	stopWatchdog := context.AfterFunc(ctx, func() {
		w.end(status.FromContextError(ctx.Err()).Err())
	})
	if err := ctx.Err(); err != nil {
		stopWatchdog()
		return status.FromContextError(err).Err()
	}
	err = w.stream.Send(next.message)
	stopWatchdog()
	if err == nil && ctx.Err() != nil {
		err = status.FromContextError(ctx.Err()).Err()
	}
	next.result <- err
	return err
}

// end ends the session with err; the first error wins.
func (w *agentWriter) end(err error) {
	w.endOnce.Do(func() {
		w.err = err
		close(w.ended)
	})
}

// write queues message in its lane and waits until it is written or the
// session ends.
func (w *agentWriter) write(message *agentv1pb.ControlToAgent) error {
	return w.enqueue(message, nil)
}

func (w *agentWriter) enqueue(message *agentv1pb.ControlToAgent, mesh *meshForwardingWrite) error {
	if hasMeshForwardingGrant(message.GetConfig()) != (mesh != nil) {
		return errMeshForwardingConfigRejected
	}
	lane := w.bulk
	switch message.Payload.(type) {
	case *agentv1pb.ControlToAgent_HeartbeatAck, *agentv1pb.ControlToAgent_ReportAck, *agentv1pb.ControlToAgent_MaintenanceAck:
		lane = w.urgent
	}
	request := agentWrite{message: message, result: make(chan error, 1), mesh: mesh}
	var cancelled <-chan struct{}
	if mesh != nil {
		cancelled = mesh.ctx.Done()
	}
	if message.GetHelloAck() == nil {
		select {
		case <-w.opened:
		case <-w.ended:
			return w.err
		case <-cancelled:
			return mesh.ctx.Err()
		}
	}
	select {
	case lane <- request:
	case <-w.ended:
		return w.err
	case <-cancelled:
		return mesh.ctx.Err()
	}
	select {
	case err := <-request.result:
		return err
	case <-w.ended:
		return w.err
	}
}

func hasMeshForwardingGrant(snapshot *agentv1pb.ConfigSnapshot) bool {
	var document map[string]json.RawMessage
	if snapshot == nil || json.Unmarshal(snapshot.GetConfigJson(), &document) != nil {
		return false
	}
	var mesh map[string]json.RawMessage
	if json.Unmarshal(document[meshregion.Member], &mesh) != nil {
		return false
	}
	_, found := mesh["legacy_forwarding"]
	return found
}
