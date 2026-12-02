package highs

import (
	"context"
	"sync/atomic"

	"github.com/bububa/highsgo/internal/abi"
)

var interruptCallbackTypes = [...]abi.HighsInt{
	abi.CallbackSimplexInterrupt,
	abi.CallbackIpmInterrupt,
	abi.CallbackMipInterrupt,
	abi.CallbackQpInterrupt,
}

// attachCancel wires ctx.Done() into HiGHS's cooperative interrupt callbacks
// using a single process-wide purego callback trampoline.
//
// The returned cleanup function MUST be invoked before releasing m.mu. It
// stops all interrupt callbacks, detaches the callback pointer, synchronously
// joins the watcher goroutine, and unregisters the cancellation token.
func attachCancel(ctx context.Context, api *abi.API, handle uintptr) func() {
	if ctx.Done() == nil || api == nil || api.SetCallback == nil || api.StartCallback == nil || api.StopCallback == nil {
		return func() {}
	}
	cbPtr := abi.InterruptCallbackPtr()
	if cbPtr == 0 {
		return func() {}
	}

	var cancelled atomic.Bool
	token, unregister := abi.RegisterInterruptFlag(&cancelled)

	if rc := api.SetCallback(handle, cbPtr, token); rc == abi.StatusError {
		unregister()
		return func() {}
	}

	started := make([]abi.HighsInt, 0, len(interruptCallbackTypes))
	for _, ct := range interruptCallbackTypes {
		if rc := api.StartCallback(handle, ct); rc != abi.StatusError {
			started = append(started, ct)
		}
	}

	stopWatch := make(chan struct{})
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		select {
		case <-ctx.Done():
			cancelled.Store(true)
		case <-stopWatch:
		}
	}()

	return func() {
		for _, ct := range started {
			_ = api.StopCallback(handle, ct)
		}
		_ = api.SetCallback(handle, 0, 0)
		close(stopWatch)
		<-watchDone
		unregister()
	}
}
