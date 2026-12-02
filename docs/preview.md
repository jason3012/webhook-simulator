# Playable preview

The preview uses the same sender store and scenario controller for `play` and `verify`. `hookshift list --json` is the versioned campaign index.

| Incident | Decision and durable evidence |
|---|---|
| Lost response | Retry the stable delivery or publish fresh. The receiver journal distinguishes physical requests from deduplicated shipments. |
| Stale worker | Recover an expired lease and let a replacement finish. Generation, owner, and lease fencing reject the original worker's late failure. |
| Rate limit | Honor a destination cooldown. The verifier closes and reopens SQLite, proves an early claim is ineligible, and completes at the eligible tick. |
| Partial fanout | Keep the successful Inventory delivery intact while replaying only Shipping. Attempt counts prove healthy work was not repeated. |

Destination capacity is enforced while claiming rather than after dispatch. Targeted replay can move queued or waiting work earlier, but an inflight replay coalesces with the active attempt. Cooldown and capacity are destination-owned state.

The hidden child-worker path is used only by the crash verifier. `hookshift spike crash-recovery --checkpoint claim-before-send` kills the same executable after a durable claim. The `effect-before-finalize` checkpoint kills it after the receiver effect commits but before sender completion. Both reopen the same files; the latter observes two requests and one shipment.
