# Campaign and sandbox

`hookshift verify all --seed 42 --json` executes the canonical route for every incident and emits `hookshift.campaign.v1`. Each incident also accepts `--path losing`; that route makes an unsafe or incomplete operator choice and fails assertions derived from persisted delivery state.

| # | Incident | Canonical evidence |
|---:|---|---|
| 1 | Receiver offline | Finite retries preserve accepted work until restoration; premature exhaustion is terminal. |
| 2 | Lost response | Two physical requests under one delivery ID create one shipment. |
| 3 | Broken destination | The 404 remains in attempt history after route repair reopens the same delivery in a new retry epoch. |
| 4 | Worker crash | An expired durable claim is recovered and completed by a replacement. |
| 5 | Stale worker | A generation- and owner-fenced completion cannot overwrite the replacement's success. |
| 6 | Replay race | Repeated replay commands coalesce before one attempt is reserved. |
| 7 | Rate limit | Destination cooldown persists across database reopen and blocks early claim. |
| 8 | Slow destination | Inventory can complete while Shipping holds its destination capacity. |
| 9 | Partial fanout | Only the failed Shipping delivery is replayed; Inventory retains one attempt. |
| 10 | Poisonous event | The invalid event stays quarantined while a corrected event gets a new delivery ID. |
| 11 | Ordered state | A rejected version 2 remains in history, then version 1 and reopened version 2 complete in order. |
| 12 | Retry storm | Targeting the healthy destination protects its work before draining the failing cohort. |

The sandbox is deliberately bounded: 1–100 events and 1–3 app-owned fixture destinations. Its seed is included in stable event IDs, and its verifier asserts that every event/destination pair exists and ends in an accountable delivered state. For example:

```sh
hookshift sandbox --seed 42 --events 10 --destinations 3 --drop-response --json
```

The sandbox uses a real loopback receiver and checks its request journal and shipment records separately from the sender. With `--drop-response`, the receiver commits each shipment before closing the first request, so successful recovery takes two requests per delivery and still creates one shipment.

Use `play <incident> --progress <path>` to atomically update a schema-versioned campaign progress file. `verify <incident> --export <path>` atomically writes the complete verifier result. Display switches are accepted independently of scenario state, so ASCII, color, and motion choices cannot change scoring.
