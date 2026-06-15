package gateway

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"conduit/internal/config"
	"conduit/internal/gctx"
	"conduit/internal/ipc"
	"conduit/internal/plugins"
)

// Pipeline orchestrates plugin hooks around upstream proxying.
type Pipeline struct {
	cfg         *config.Config
	pool        *ipc.Pool
	proxy       *Proxy
	pluginIDs   []string
	hookTimeout time.Duration
	logger      *slog.Logger
}

// NewPipeline wires IPC, plugin discovery, and proxy helpers from configuration.
func NewPipeline(cfg *config.Config, logger *slog.Logger) (*Pipeline, error) {
	if logger == nil {
		logger = slog.Default()
	}

	pluginIDs, err := plugins.DiscoverIDs(cfg.PluginsDir)
	if err != nil {
		return nil, err
	}

	var pool *ipc.Pool
	if len(pluginIDs) > 0 {
		pool, err = ipc.NewPool(cfg.SocketPath, 0)
		if err != nil {
			return nil, err
		}
	}

	return &Pipeline{
		cfg:         cfg,
		pool:        pool,
		proxy:       NewProxy(),
		pluginIDs:   pluginIDs,
		hookTimeout: time.Duration(cfg.HookTimeoutMs) * time.Millisecond,
		logger:      logger,
	}, nil
}

// Close releases pooled runtime connections.
func (pipeline *Pipeline) Close() error {
	if pipeline.pool == nil {
		return nil
	}
	return pipeline.pool.Close()
}

// Handle runs the full hook pipeline for a matched route.
func (pipeline *Pipeline) Handle(
	writer http.ResponseWriter,
	request *http.Request,
	matched *MatchedRoute,
) {
	ctxMap, err := pipeline.buildCtxMap(request)
	if err != nil {
		http.Error(writer, "bad request", http.StatusBadRequest)
		return
	}

	proxyMatch, client, shouldRunHooks, ok := pipeline.prepareHooks(writer, request, matched, ctxMap)
	if !ok {
		return
	}
	if client != nil {
		defer pipeline.pool.Release(client)
	}

	captured, ok := pipeline.proxyUpstream(writer, request, proxyMatch, ctxMap, client, shouldRunHooks)
	if !ok {
		return
	}

	writeResponseFromCtx(writer, ctxMap, captured.Body)
}

func (pipeline *Pipeline) buildCtxMap(request *http.Request) (map[string]any, error) {
	snapshot, err := gctx.NewSnapshot(request, nil, pipeline.cfg.BodyThresholdBytes)
	if err != nil {
		return nil, err
	}
	return snapshot.ToMap(), nil
}

func (pipeline *Pipeline) prepareHooks(
	writer http.ResponseWriter,
	request *http.Request,
	matched *MatchedRoute,
	ctxMap map[string]any,
) (*MatchedRoute, *ipc.Client, bool, bool) {
	client, shouldRunHooks, unavailable := pipeline.acquireRuntimeClient(request.Context())
	if unavailable {
		pipeline.handleRuntimeUnavailable(writer, request, matched)
		return nil, nil, false, false
	}

	proxyMatch := matched
	if shouldRunHooks {
		decision, err := pipeline.runBeforeHooks(request.Context(), client, ctxMap, matched)
		if err != nil {
			pipeline.logger.Warn("beforeRequest hook failed", "error", err)
		}
		if decision.reject != nil {
			writeRejectResponse(writer, ctxMap, decision.reject)
			return nil, nil, false, false
		}
		if decision.forwardMatch != nil {
			proxyMatch = decision.forwardMatch
		}
	}

	return proxyMatch, client, shouldRunHooks, true
}

func (pipeline *Pipeline) proxyUpstream(
	writer http.ResponseWriter,
	request *http.Request,
	proxyMatch *MatchedRoute,
	ctxMap map[string]any,
	client *ipc.Client,
	shouldRunHooks bool,
) (*CapturedResponse, bool) {
	if err := applyRequestFromCtx(request, ctxMap); err != nil {
		http.Error(writer, "bad request", http.StatusBadRequest)
		return nil, false
	}

	captured, err := pipeline.proxy.Capture(request, proxyMatch)
	if err != nil {
		http.Error(writer, "bad gateway", http.StatusBadGateway)
		return nil, false
	}

	gctx.AttachResponse(
		ctxMap,
		captured.StatusCode,
		captured.Headers,
		captured.Body,
		pipeline.cfg.BodyThresholdBytes,
	)

	if shouldRunHooks {
		decision, err := pipeline.runAfterHooks(request.Context(), client, ctxMap)
		if err != nil {
			pipeline.logger.Warn("afterResponse hook failed", "error", err)
		}
		if decision.reject != nil {
			writeRejectResponse(writer, ctxMap, decision.reject)
			return nil, false
		}
	}

	return captured, true
}

func (pipeline *Pipeline) acquireRuntimeClient(
	ctx context.Context,
) (client *ipc.Client, shouldRunHooks bool, unavailable bool) {
	if len(pipeline.pluginIDs) == 0 {
		return nil, false, false
	}

	client, err := pipeline.pool.Acquire(ctx)
	if err != nil {
		return nil, false, true
	}
	return client, true, false
}

func (pipeline *Pipeline) handleRuntimeUnavailable(
	writer http.ResponseWriter,
	request *http.Request,
	matched *MatchedRoute,
) {
	if matched.Route.FailPolicy == config.FailPolicyOpen {
		pipeline.proxy.ServeHTTP(writer, request, matched)
		return
	}
	http.Error(writer, "plugin runtime unavailable", http.StatusServiceUnavailable)
}

type hookDecision struct {
	reject       *ipc.RejectInfo
	forwardMatch *MatchedRoute
}

func (pipeline *Pipeline) runBeforeHooks(
	ctx context.Context,
	client *ipc.Client,
	ctxMap map[string]any,
	matched *MatchedRoute,
) (hookDecision, error) {
	return pipeline.runHookChain(ctx, client, ipc.HookBeforeRequest, ctxMap, &matched.Route)
}

func (pipeline *Pipeline) runAfterHooks(
	ctx context.Context,
	client *ipc.Client,
	ctxMap map[string]any,
) (hookDecision, error) {
	return pipeline.runHookChain(ctx, client, ipc.HookAfterResponse, ctxMap, nil)
}

func (pipeline *Pipeline) runHookChain(
	ctx context.Context,
	client *ipc.Client,
	hook ipc.HookName,
	ctxMap map[string]any,
	route *config.Route,
) (hookDecision, error) {
	var decision hookDecision
	var chainErr error

	for _, pluginID := range pipeline.pluginIDs {
		output, err := pipeline.roundTripHook(ctx, client, hook, pluginID, ctxMap)
		if err != nil {
			chainErr = err
			pipeline.logger.Warn("hook round trip failed", "hook", hook, "plugin", pluginID, "error", err)
			continue
		}

		gctx.ApplyPatch(ctxMap, output.CtxPatch)
		next, stop := pipeline.applyHookAction(hook, output, route)
		if next.forwardMatch != nil {
			decision.forwardMatch = next.forwardMatch
		}
		if next.reject != nil {
			decision.reject = next.reject
		}
		if stop {
			break
		}
	}

	return decision, chainErr
}

func (pipeline *Pipeline) roundTripHook(
	ctx context.Context,
	client *ipc.Client,
	hook ipc.HookName,
	pluginID string,
	ctxMap map[string]any,
) (*ipc.HookOutput, error) {
	hookCtx, cancel := context.WithTimeout(ctx, pipeline.hookTimeout)
	defer cancel()

	return client.RoundTrip(hookCtx, ipc.HookInput{
		Hook:     hook,
		PluginID: pluginID,
		Ctx:      ctxMap,
	})
}

func (pipeline *Pipeline) applyHookAction(
	hook ipc.HookName,
	output *ipc.HookOutput,
	route *config.Route,
) (hookDecision, bool) {
	switch output.Action {
	case ipc.ActionContinue, ipc.ActionModify:
		return hookDecision{}, false
	case ipc.ActionReject:
		return hookDecision{reject: output.Reject}, true
	case ipc.ActionForward:
		return pipeline.applyForwardAction(hook, output, route)
	default:
		return hookDecision{}, false
	}
}

func (pipeline *Pipeline) applyForwardAction(
	hook ipc.HookName,
	output *ipc.HookOutput,
	route *config.Route,
) (hookDecision, bool) {
	if hook != ipc.HookBeforeRequest {
		pipeline.logger.Warn("forward ignored during afterResponse; treating as continue")
		return hookDecision{}, false
	}
	if output.Forward == nil || output.Forward.Target == "" {
		pipeline.logger.Warn("forward action missing target; treating as continue")
		return hookDecision{}, false
	}

	var routeConfig config.Route
	if route != nil {
		routeConfig = *route
	}
	forwardMatch, err := matchedRouteFromForward(output.Forward.Target, routeConfig)
	if err != nil {
		pipeline.logger.Warn("invalid forward target", "target", output.Forward.Target, "error", err)
		return hookDecision{}, true
	}
	return hookDecision{forwardMatch: forwardMatch}, true
}
