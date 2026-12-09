package internalprotocol

// ClientServiceConfig is the gRPC service config that clients of the
// Forecaster service should use. It load balances across all resolved
// backends and retries calls that fail with UNAVAILABLE (for instance when
// an upstream instance crashes or is restarted).
const ClientServiceConfig = `{
  "loadBalancingConfig": [{"round_robin": {}}],
  "methodConfig": [{
    "name": [{"service": "internalprotocol.Forecaster"}],
    "retryPolicy": {
      "maxAttempts": 3,
      "initialBackoff": "0.05s",
      "maxBackoff": "0.5s",
      "backoffMultiplier": 2,
      "retryableStatusCodes": ["UNAVAILABLE"]
    }
  }]
}`
