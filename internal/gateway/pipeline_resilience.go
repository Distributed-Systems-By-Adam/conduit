package gateway

import (
	"context"
	"errors"
	"io"
	"net"
	"time"

	"conduit/internal/ipc"
)

type hookRoundTripResult struct {
	output *ipc.HookOutput
	err    error
}

// timedRoundTripHook runs one plugin hook and records its duration on the trace.
func (pipeline *Pipeline) timedRoundTripHook(
	ctx context.Context,
	client *ipc.Client,
	hook ipc.HookName,
	pluginID string,
	ctxMap map[string]any,
) (*ipc.HookOutput, error) {
	start := time.Now()
	output, err := pipeline.roundTripHook(ctx, client, hook, pluginID, ctxMap)
	requestTraceFrom(ctx).recordPlugin(string(hook), pluginID, time.Since(start))
	return output, err
}

func (pipeline *Pipeline) roundTripHook(
	ctx context.Context,
	client *ipc.Client,
	hook ipc.HookName,
	pluginID string,
	ctxMap map[string]any,
) (*ipc.HookOutput, error) {
	hardDeadline := time.Now().Add(pipeline.hardCeiling)
	hookCtx, cancel := context.WithTimeout(ctx, pipeline.hookTimeout)
	defer cancel()

	input := ipc.HookInput{
		Hook:     hook,
		PluginID: pluginID,
		Ctx:      ctxMap,
	}

	resultCh := make(chan hookRoundTripResult, 1)
	go func() {
		output, err := client.RoundTripWithHardDeadline(hookCtx, hardDeadline, input)
		resultCh <- hookRoundTripResult{output: output, err: err}
	}()

	select {
	case result := <-resultCh:
		if result.err != nil {
			return pipeline.handleHookRoundTripError(hook, pluginID, client, result.err)
		}
		return result.output, nil
	case <-hookCtx.Done():
		pipeline.logger.Warn(
			"hook timed out; treating as continue",
			"hook", hook,
			"plugin", pluginID,
			"timeout", pipeline.hookTimeout,
		)
		_ = client.Discard()
		<-resultCh
		return ipc.ContinueOutput(), nil
	}
}

func (pipeline *Pipeline) refreshHookClient(
	ctx context.Context,
	current *ipc.Client,
) *ipc.Client {
	if current != nil && !current.IsBroken() {
		return current
	}

	replacement, err := pipeline.pool.Acquire(ctx)
	if err != nil {
		pipeline.logger.Warn("runtime unavailable for afterResponse hooks", "error", err)
		return nil
	}

	if current != nil {
		pipeline.pool.Release(current)
	}
	return replacement
}

func (pipeline *Pipeline) handleHookRoundTripError(
	hook ipc.HookName,
	pluginID string,
	client *ipc.Client,
	err error,
) (*ipc.HookOutput, error) {
	if isHookTimeout(err) {
		pipeline.logger.Warn(
			"hook timed out; treating as continue",
			"hook", hook,
			"plugin", pluginID,
			"timeout", pipeline.hookTimeout,
		)
		_ = client.Discard()
		return ipc.ContinueOutput(), nil
	}

	if shouldDiscardHookConnection(err) {
		_ = client.Discard()
	}
	return nil, err
}

func isHookTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func shouldDiscardHookConnection(err error) bool {
	if isHookTimeout(err) {
		return true
	}
	return errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed)
}
