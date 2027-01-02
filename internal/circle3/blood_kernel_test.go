package circle3

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/sys"
)

func TestBloodWasmKernelZeroCGo(t *testing.T) {
	if _, err := exec.LookPath("blood"); err != nil {
		t.Skipf("blood compiler not on PATH: %v", err)
	}
	if _, lldErr := exec.LookPath("wasm-ld"); lldErr != nil {
		t.Skipf("wasm-ld not on PATH: %v", lldErr)
	}

	kernelDir, err := filepath.Abs("../../polyglot/blood/kernel")
	if err != nil {
		t.Fatal(err)
	}
	kernelRoot, err := os.OpenRoot(kernelDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = kernelRoot.Remove("mtc_blood_kernel.wasm")
		_ = kernelRoot.Close()
	})

	cmd := exec.CommandContext(t.Context(), "blood", "build", "mtc_blood_kernel.root", "-o", "mtc_blood_kernel.wasm", "--emit", "cdylib", "--target", "wasm32-unknown-unknown")
	cmd.Dir = kernelDir
	if out, buildErr := cmd.CombinedOutput(); buildErr != nil {
		t.Fatalf("blood wasm build failed: %v\n%s", buildErr, string(out))
	}

	wasmBytes, err := kernelRoot.ReadFile("mtc_blood_kernel.wasm")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("compiled freestanding Blood wasm32 kernel: %d bytes", len(wasmBytes))

	kernel, err := NewBloodWasmKernel(t.Context(), wasmBytes)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := kernel.Close(t.Context()); closeErr != nil {
			t.Error(closeErr)
		}
	})

	magic, err := kernel.VerifyMagic(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if magic != 0x4d54_4331 {
		t.Fatalf("expected MTC1 magic 0x4d544331, got 0x%x", magic)
	}

	score, err := kernel.ScoreDispatch(t.Context(), 52_521_918, 13_413_215, 52_516_275, 13_377_704, 10, 20)
	if err != nil {
		t.Fatal(err)
	}
	if score.DistanceMeters < 2000 || score.DistanceMeters > 3500 {
		t.Fatalf("unexpected dispatch distance: %+v", score)
	}
	if score.SurgeBps != 12_500 {
		t.Fatalf("expected 1.25x surge (12500 bps), got %+v", score)
	}

	exact, err := kernel.ScorePrefixRank(t.Context(), "go", "GO", 100)
	if err != nil {
		t.Fatal(err)
	}
	pref, err := kernel.ScorePrefixRank(t.Context(), "go", "golang", 100)
	if err != nil {
		t.Fatal(err)
	}
	subseq, err := kernel.ScorePrefixRank(t.Context(), "pgtr", "postgres-trigram", 100)
	if err != nil {
		t.Fatal(err)
	}
	if exact <= pref || pref <= subseq || subseq == 0 {
		t.Fatalf("expected exact > pref > subseq > 0, got exact=%d pref=%d subseq=%d", exact, pref, subseq)
	}
	t.Logf("wazero executed Blood wasm32 (0 CGo, 0 host imports): dispatch=%+v rank=(exact=%d pref=%d subseq=%d)", score, exact, pref, subseq)
}

// TestWazeroContextCancellationPreemptsInfiniteLoop verifies the same runtime configuration
// used by BloodWasmKernel (WithMemoryLimitPages + WithCloseOnContextDone) deterministically
// preempts an adversarial infinite loop inside a sandboxed WASM module when the caller's
// context deadline expires, with zero CGo and zero host imports.
func TestWazeroContextCancellationPreemptsInfiniteLoop(t *testing.T) {
	// Minimal valid WASM binary: (module (func (export "spin") (loop (br 0))))
	infiniteLoopWasm := []byte{
		0x00, 0x61, 0x73, 0x6d, // magic \0asm
		0x01, 0x00, 0x00, 0x00, // version 1
		0x01, 0x04, 0x01, 0x60, 0x00, 0x00, // type section: () -> ()
		0x03, 0x02, 0x01, 0x00, // function section: func 0 has type 0
		0x07, 0x08, 0x01, 0x04, 's', 'p', 'i', 'n', 0x00, 0x00, // export "spin" -> func 0
		0x0a, 0x09, 0x01, 0x07, 0x00, 0x03, 0x40, 0x0c, 0x00, 0x0b, 0x0b, // code: loop; br 0; end; end
	}

	rt := wazero.NewRuntimeWithConfig(t.Context(), wazero.NewRuntimeConfig().
		WithMemoryLimitPages(64).
		WithCloseOnContextDone(true))
	defer func() { _ = rt.Close(t.Context()) }()

	compiled, err := rt.CompileModule(t.Context(), infiniteLoopWasm)
	if err != nil {
		t.Fatalf("compile infinite-loop wasm: %v", err)
	}
	if imports := compiled.ImportedFunctions(); len(imports) != 0 {
		t.Fatalf("expected 0 host imports, got %d", len(imports))
	}
	mod, err := rt.InstantiateModule(t.Context(), compiled, wazero.NewModuleConfig().WithName("spin_test"))
	if err != nil {
		t.Fatalf("instantiate spin_test: %v", err)
	}

	callCtx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, callErr := mod.ExportedFunction("spin").Call(callCtx)
	elapsed := time.Since(start)

	if callErr == nil {
		t.Fatal("expected infinite-loop WASM execution to be preempted on context deadline")
	}
	var exitErr *sys.ExitError
	if !errors.Is(callErr, context.DeadlineExceeded) && !errors.As(callErr, &exitErr) {
		t.Fatalf("expected context deadline or wazero exit error, got: %v", callErr)
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("preemption took too long: %s (expected < 500ms)", elapsed)
	}
	t.Logf("wazero preempted adversarial WASM infinite loop in %s: %v", elapsed.Round(time.Millisecond), callErr)
}
