package blueprints_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/everything-dies/mechanization-takes-command/platform/storetest"
	"github.com/everything-dies/mtc-blueprints/app"
	"github.com/everything-dies/mtc-blueprints/service"
	mtcgrpc "github.com/everything-dies/mtc-grpc"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

func TestPolyglot10RustTonicGRPCForceRLSPG17(t *testing.T) {
	pool := requirePG(t)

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

	openapi, err := os.ReadFile("../openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	anatomy, err := os.ReadFile("../anatomy.json")
	if err != nil {
		t.Fatal(err)
	}

	gw, err := mtcgrpc.NewGateway(mtcgrpc.GatewayConfig{
		OpenAPI: openapi,
		Anatomy: anatomy,
		Package: "blueprints.v1",
	})
	if err != nil {
		t.Fatal(err)
	}

	srvProtocols := new(http.Protocols)
	srvProtocols.SetHTTP1(true)
	srvProtocols.SetUnencryptedHTTP2(true)
	srv := httptest.NewUnstartedServer(gw.Wrap(svc.HTTP))
	srv.Config.Protocols = srvProtocols
	srv.Start()
	t.Cleanup(srv.Close)

	// Always verify standard binary HTTP/2 gRPC (application/grpc) directly from Go first.
	idxOp, ok := gw.Schema().Operations["/blueprints.v1.Service/IndexCatalogTerm"]
	if !ok {
		t.Fatal("missing /blueprints.v1.Service/IndexCatalogTerm procedure")
	}
	reqMsg := dynamicpb.NewMessage(idxOp.RequestDesc)
	bodyFD := idxOp.RequestDesc.Fields().ByName("body")
	bodyMsg := dynamicpb.NewMessage(bodyFD.Message())
	bodyMsg.Set(bodyFD.Message().Fields().ByName("term"), protoreflect.ValueOfString("go-h2-grpc-probe"))
	bodyMsg.Set(bodyFD.Message().Fields().ByName("weight"), protoreflect.ValueOfInt32(10))
	reqMsg.Set(bodyFD, protoreflect.ValueOfMessage(bodyMsg))
	raw, err := proto.Marshal(reqMsg)
	if err != nil {
		t.Fatal(err)
	}

	var frameLen uint32
	if n := len(raw); n >= 0 && n <= math.MaxUint32 {
		frameLen = uint32(n)
	} else {
		t.Fatalf("gRPC payload out of range: %d", n)
	}
	var frame bytes.Buffer
	frame.WriteByte(0)
	if writeErr := binary.Write(&frame, binary.BigEndian, frameLen); writeErr != nil {
		t.Fatal(writeErr)
	}
	frame.Write(raw)

	clientProtocols := new(http.Protocols)
	clientProtocols.SetUnencryptedHTTP2(true)
	h2Client := &http.Client{Transport: &http.Transport{Protocols: clientProtocols}}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/blueprints.v1.Service/IndexCatalogTerm", &frame)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/grpc")
	req.Header.Set("Authorization", "Bearer acme-token")
	resp, err := h2Client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected HTTP 200 for binary gRPC, got %d", resp.StatusCode)
	}

	// Execute the real Rust (tonic) client generated from ../../service.proto when cargo + protoc are installed (enabled in CI).
	_, cargoErr := exec.LookPath("cargo")
	_, protocErr := exec.LookPath("protoc")
	if cargoErr != nil || protocErr != nil {
		t.Logf("skipping live Rust tonic execution (cargo=%v, protoc=%v)", cargoErr, protocErr)
		return
	}

	rustDir, err := filepath.Abs("../polyglot/rust-grpc")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "cargo", "run", "--quiet")
	cmd.Dir = rustDir
	cmd.Env = append(os.Environ(), "MTC_GRPC_ADDR="+srv.URL)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Rust tonic gRPC client failed: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "rust-grpc: verified binary HTTP/2 gRPC") {
		t.Fatalf("unexpected Rust client output: %s", string(out))
	}
	t.Log(strings.TrimSpace(string(out)))

	// Verify the reservation confirmed by Rust was persisted in PostgreSQL 17 under acme.
	admin := storetest.Admin(t, pool)
	var status string
	if err := admin.QueryRow(t.Context(), "SELECT status FROM public.reservations WHERE listing_id = 'villa-rust-1' AND tenant = 'acme'").Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "confirmed" {
		t.Fatalf("expected Rust-confirmed reservation status 'confirmed', got %q", status)
	}
}
