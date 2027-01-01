package circle3

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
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
