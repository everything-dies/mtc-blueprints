package blueprints_test

import (
	"bytes"
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/everything-dies/mechanization-takes-command/platform/storetest"
	"github.com/everything-dies/mtc-blueprints/app"
	"github.com/everything-dies/mtc-blueprints/internal/bloodgen"
	"github.com/everything-dies/mtc-blueprints/internal/circle3"
	"github.com/everything-dies/mtc-blueprints/service"
)

func TestBloodClientZeroDrift(t *testing.T) {
	spec, err := os.ReadFile("../openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	want, err := bloodgen.Generate(spec, "mtc_blood_client")
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("../polyglot/blood/client/src/generated.blood")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("polyglot/blood/client/src/generated.blood drifted from openapi.json; run: go run ./cmd/gen-blood")
	}
}

func runBloodCheckTestLint(t *testing.T, dir string) {
	t.Helper()
	for _, sub := range []string{"check", "test", "lint"} {
		var cmd *exec.Cmd
		switch sub {
		case "check":
			cmd = exec.CommandContext(t.Context(), "blood", "check")
		case "test":
			cmd = exec.CommandContext(t.Context(), "blood", "test")
		case "lint":
			cmd = exec.CommandContext(t.Context(), "blood", "lint")
		}
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("blood %s failed in %s: %v\n%s", sub, dir, err, string(out))
		}
	}
}

func TestPolyglot11BloodNativeHTTPAndWasmPG17(t *testing.T) {
	pool := requirePG(t)

	if _, bloodErr := exec.LookPath("blood"); bloodErr != nil {
		t.Skipf("blood compiler not on PATH: %v", bloodErr)
	}

	deps := newDependencies(pool, nil)
	svc, err := service.NewServiceWithServices(deps, app.Services{})
	if err != nil {
		t.Fatal(err)
	}
	if startErr := svc.Start(t.Context()); startErr != nil {
		t.Fatal(startErr)
	}
	t.Cleanup(func() {
		if stopErr := svc.Stop(context.WithoutCancel(t.Context())); stopErr != nil {
			t.Error(stopErr)
		}
	})

	srv := httptest.NewServer(svc.HTTP)
	t.Cleanup(srv.Close)

	// ── Part 1: Native Blood HTTP client (zero-drift generated from openapi.json) ───────────
	clientDir, err := filepath.Abs("../polyglot/blood/client")
	if err != nil {
		t.Fatal(err)
	}
	runBloodCheckTestLint(t, clientDir)

	runCmd := exec.CommandContext(t.Context(), "blood", "run")
	runCmd.Dir = clientDir
	runCmd.Env = append(os.Environ(), "MTC_HTTP_ADDR="+srv.URL)
	clientOutBytes, err := runCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("blood run failed: %v\n%s", err, string(clientOutBytes))
	}
	clientOut := string(clientOutBytes)
	if !strings.Contains(clientOut, "blood-client: verified zero-drift Blood HTTP client + PG 17 FORCE RLS") {
		t.Fatalf("unexpected Blood client output: %s", clientOut)
	}
	t.Log(strings.TrimSpace(clientOut))

	// Verify the reservation confirmed by Blood is persisted in PostgreSQL 17 under acme.
	admin := storetest.Admin(t, pool)
	var status string
	if scanErr := admin.QueryRow(t.Context(), "SELECT status FROM public.reservations WHERE listing_id = 'villa-blood-1' AND tenant = 'acme'").Scan(&status); scanErr != nil {
		t.Fatal(scanErr)
	}
	if status != "confirmed" {
		t.Fatalf("expected Blood-confirmed reservation status 'confirmed', got %q", status)
	}

	// Verify the catalog term indexed by Blood is persisted in PostgreSQL 17 under acme.
	var indexedTerm string
	var weightU32 uint32
	if scanErr := admin.QueryRow(t.Context(), "SELECT term, weight FROM public.catalog_terms WHERE term = 'blood-effect-bridge' AND tenant = 'acme'").Scan(&indexedTerm, &weightU32); scanErr != nil {
		t.Fatal(scanErr)
	}

	// ── Part 2: Freestanding Blood wasm32 kernel executed inside Go via wazero (0 CGo) ─────
	if _, lldErr := exec.LookPath("wasm-ld"); lldErr != nil {
		t.Logf("skipping Blood wasm32 build (wasm-ld not on PATH: %v)", lldErr)
		return
	}
	kernelDir, err := filepath.Abs("../polyglot/blood/kernel")
	if err != nil {
		t.Fatal(err)
	}
	runBloodCheckTestLint(t, kernelDir)

	kernelRoot, err := os.OpenRoot(kernelDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = kernelRoot.Remove("mtc_blood_kernel.wasm")
		_ = kernelRoot.Close()
	})

	buildCmd := exec.CommandContext(t.Context(), "blood", "build", "mtc_blood_kernel.root", "-o", "mtc_blood_kernel.wasm", "--emit", "cdylib", "--target", "wasm32-unknown-unknown")
	buildCmd.Dir = kernelDir
	if out, buildErr := buildCmd.CombinedOutput(); buildErr != nil {
		t.Fatalf("blood wasm build failed: %v\n%s", buildErr, string(out))
	}

	wasmBytes, err := kernelRoot.ReadFile("mtc_blood_kernel.wasm")
	if err != nil {
		t.Fatal(err)
	}
	kernel, err := circle3.NewBloodWasmKernel(t.Context(), wasmBytes)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := kernel.Close(context.WithoutCancel(t.Context())); closeErr != nil {
			t.Error(closeErr)
		}
	})

	// Score the live PG 17 catalog term created by Blood's native HTTP client using Blood's WASM kernel.
	rankExact, err := kernel.ScorePrefixRank(t.Context(), "blood-effect-bridge", indexedTerm, weightU32)
	if err != nil {
		t.Fatal(err)
	}
	rankPrefix, err := kernel.ScorePrefixRank(t.Context(), "blood", indexedTerm, weightU32)
	if err != nil {
		t.Fatal(err)
	}
	rankSubseq, err := kernel.ScorePrefixRank(t.Context(), "beb", indexedTerm, weightU32)
	if err != nil {
		t.Fatal(err)
	}
	if rankExact <= rankPrefix || rankPrefix <= rankSubseq || rankSubseq == 0 {
		t.Fatalf("unexpected Blood WASM prefix ranking for %q: exact=%d prefix=%d subseq=%d", indexedTerm, rankExact, rankPrefix, rankSubseq)
	}

	dispatch, err := kernel.ScoreDispatch(t.Context(), 52_521_918, 13_413_215, 52_516_275, 13_377_704, 10, 20)
	if err != nil {
		t.Fatal(err)
	}
	if dispatch.SurgeBps != 12_500 || dispatch.DistanceMeters < 2000 {
		t.Fatalf("unexpected Blood WASM dispatch score: %+v", dispatch)
	}
	t.Logf("blood-wasm: verified %d-byte zero-import wasm32 kernel via wazero (0 CGo): term=%q rank=(%d > %d > %d) dispatch=%+v",
		len(wasmBytes), indexedTerm, rankExact, rankPrefix, rankSubseq, dispatch)
}
