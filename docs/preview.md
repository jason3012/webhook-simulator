# Playable preview

The preview uses the same sender store and scenario controller for `play` and `verify`. `hookshift list --json` is the versioned campaign index.

| Incident | Decision and durable evidence |
|---|---|
| Lost response | Retry the stable delivery or publish fresh. The receiver journal distinguishes physical requests from deduplicated shipments. |
| Stale worker | Recover an expired lease and let a replacement finish. Generation, owner, and lease fencing reject the original worker's late failure. |
| Rate limit | Honor a destination cooldown. The verifier closes and reopens SQLite, proves an early claim is ineligible, and completes at the eligible tick. |
| Partial fanout | Keep the successful Inventory delivery intact while replaying only Shipping. Attempt counts prove healthy work was not repeated. |

Destination capacity is enforced while claiming rather than after dispatch. Targeted replay can move queued or waiting work earlier, but an inflight replay coalesces with the active attempt. Cooldown and capacity are destination-owned state.

The crash verifier launches the same executable as a child and waits for its checkpoint over a pipe. At `claim-before-send`, it kills the child after a durable claim and checks that the loopback receiver saw no requests before recovery. At `effect-before-finalize`, it kills the child after the receiver acknowledges its committed transaction. The replacement reopens the sender file and retries over loopback HTTP. The receiver journal records two physical requests and one shipment in the second case.
