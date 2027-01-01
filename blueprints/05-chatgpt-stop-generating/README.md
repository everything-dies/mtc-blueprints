# 05. ChatGPT Stop Generating

## Whiteboard Myth vs. Real Primitive

**The Myth**: "Hold an open database transaction while calling the LLM API to roll back on failure."  
**The Reality**: Holding open database transactions during multi-second network calls exhausts connection pools instantly.

The real primitive is **outside-tx execution with cross-pod cancellation**. Prepare the state transactionally, release the database, execute the slow IO, and react dynamically across the cluster.

## Architecture Breakdown

- **Circle 1**: PostgreSQL 17 for tracking inference request state transitions.
- **Circle 2**: 
  - Compile-time outside-tx `Prepare` pattern: 0ms DB hold during the actual inference generation.
  - `mtc-realtime` (v0.2.0) `pgbus` acting as a cross-pod `CancelBus`, allowing Pod A to signal cancellation to Pod B with strict tenant isolation.
- **Circle 3**: OpenAI-compatible open-weight inference endpoints.

## 1 -> 1,000 -> 1,000,000 Evolution

1. **1-1,000**: Synchronous HTTP blocks.
2. **1,000-10,000**: DB transactions released prior to generation. `mtc-realtime` propagates user "Stop" clicks to interrupt the streaming HTTP context on the exact pod handling the generation.
3. **1,000,000+**: Dedicated GPU KV-cache scheduling queues. 

## Honest Limits & Trade-offs

- **Inference Compute Bounds**: The system is limited by the external model's compute availability, not the database throughput.
- **Not vLLM**: This manages the orchestration and cancellation flow; it does not replace the internal batching or GPU memory management of inference servers.

## How to Run the Live Test

Verify 0ms DB hold during generation and cross-pod interrupt:
```bash
go test -race -v -run TestInference .
```
