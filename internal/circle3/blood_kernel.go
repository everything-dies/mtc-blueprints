package circle3

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

// DispatchScore is the unpacked output of Blood's zero-allocation `b_score_dispatch` kernel.
type DispatchScore struct {
	DistanceMeters uint64
	ETASeconds     uint64
	SurgeBps       uint64
}

// BloodWasmKernel runs a freestanding Blood `wasm32-unknown-unknown` module in-process
// via wazero (pure Go, zero CGo) with strict capability verification: the module MUST
// declare zero host imports so it cannot touch filesystem, network, clock, or env.
type BloodWasmKernel struct {
	mu       sync.Mutex
	rt       wazero.Runtime
	mod      api.Module
	dispatch api.Function
	prefix   api.Function
	rootFn   api.Function
	scratch  uint32
	capBytes uint32
}

// NewBloodWasmKernel compiles and instantiates the Blood WASM module, failing closed if
// the module requests any host imports.
func NewBloodWasmKernel(ctx context.Context, wasmBytes []byte) (*BloodWasmKernel, error) {
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().
		WithMemoryLimitPages(64).     // Hard 4 MiB linear memory cap.
		WithCloseOnContextDone(true)) // Preempt runaway WASM loops on context cancel/deadline.

	compiled, err := rt.CompileModule(ctx, wasmBytes)
	if err != nil {
		_ = rt.Close(ctx)
		return nil, fmt.Errorf("compile blood wasm: %w", err)
	}
	if imports := compiled.ImportedFunctions(); len(imports) > 0 {
		_ = rt.Close(ctx)
		return nil, fmt.Errorf("blood wasm kernel violated zero-host-import invariant: %d imports", len(imports))
	}

	mod, err := rt.InstantiateModule(ctx, compiled, wazero.NewModuleConfig().WithName("mtc_blood_kernel"))
	if err != nil {
		_ = rt.Close(ctx)
		return nil, fmt.Errorf("instantiate blood wasm: %w", err)
	}

	dispatch := mod.ExportedFunction("b_score_dispatch")
	prefix := mod.ExportedFunction("b_score_prefix_rank")
	rootFn := mod.ExportedFunction("b_kernel_root")
	if dispatch == nil || prefix == nil || rootFn == nil {
		_ = rt.Close(ctx)
		return nil, errors.New("blood wasm kernel missing expected exports (b_score_dispatch, b_score_prefix_rank, b_kernel_root)")
	}

	mem := mod.Memory()
	if mem == nil {
		_ = rt.Close(ctx)
		return nil, errors.New("blood wasm kernel missing exported linear memory")
	}
	// Allocate 1 dedicated 64 KiB scratch page above Blood's stack/data for slice marshaling.
	prevPages, ok := mem.Grow(1)
	if !ok {
		_ = rt.Close(ctx)
		return nil, errors.New("failed to grow blood wasm scratch page")
	}

	return &BloodWasmKernel{
		rt:       rt,
		mod:      mod,
		dispatch: dispatch,
		prefix:   prefix,
		rootFn:   rootFn,
		scratch:  prevPages * 65536,
		capBytes: 65536,
	}, nil
}

// Close releases the wazero runtime and all sandboxed linear memory.
func (k *BloodWasmKernel) Close(ctx context.Context) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.rt.Close(ctx)
}

// VerifyMagic invokes `b_kernel_root` and verifies Blood's `MTC1` anchor tag.
func (k *BloodWasmKernel) VerifyMagic(ctx context.Context) (uint32, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	res, err := k.rootFn.Call(ctx, 0x4d54_4331)
	if err != nil {
		return 0, err
	}
	return api.DecodeU32(res[0]), nil
}

// ScoreDispatch executes Blood's zero-allocation `b_score_dispatch` kernel.
func (k *BloodWasmKernel) ScoreDispatch(
	ctx context.Context,
	driverLatE6, driverLonE6, riderLatE6, riderLonE6 int32,
	activeDrivers, pendingRiders uint32,
) (DispatchScore, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	res, err := k.dispatch.Call(
		ctx,
		api.EncodeI32(driverLatE6),
		api.EncodeI32(driverLonE6),
		api.EncodeI32(riderLatE6),
		api.EncodeI32(riderLonE6),
		api.EncodeU32(activeDrivers),
		api.EncodeU32(pendingRiders),
	)
	if err != nil {
		return DispatchScore{}, err
	}
	packed := res[0]
	return DispatchScore{
		DistanceMeters: (packed >> 40) & 0x00ff_ffff,
		ETASeconds:     (packed >> 20) & 0x000f_ffff,
		SurgeBps:       packed & 0x000f_ffff,
	}, nil
}

// ScorePrefixRank executes Blood's zero-allocation `b_score_prefix_rank` kernel across the WASM C ABI.
func (k *BloodWasmKernel) ScorePrefixRank(ctx context.Context, prefix, term string, baseWeight uint32) (uint64, error) {
	total := len(prefix) + len(term)
	if total <= 0 || total > math.MaxUint32 {
		return 0, fmt.Errorf("invalid prefix+term length: %d", total)
	}
	totalU32 := uint32(total)
	if totalU32 > k.capBytes {
		return 0, fmt.Errorf("prefix+term length %d exceeds scratch page %d", totalU32, k.capBytes)
	}
	prefixLen := len(prefix)
	if prefixLen < 0 || prefixLen > math.MaxUint32 {
		return 0, fmt.Errorf("invalid prefix length: %d", prefixLen)
	}
	prefixU32 := uint32(prefixLen)

	buf := make([]byte, total)
	copy(buf, prefix)
	copy(buf[prefixLen:], term)

	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.mod.Memory().Write(k.scratch, buf) {
		return 0, errors.New("failed to write slice into blood wasm linear memory")
	}
	res, err := k.prefix.Call(
		ctx,
		api.EncodeU32(k.scratch),
		api.EncodeU32(totalU32),
		api.EncodeU32(prefixU32),
		api.EncodeU32(baseWeight),
	)
	if err != nil {
		return 0, err
	}
	return res[0], nil
}
