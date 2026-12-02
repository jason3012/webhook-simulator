# Architecture

`cmd/hookshift` is the composition root for interactive play, versioned mission discovery, the headless verifier, and private compatibility probes. The first complete slice shares one delivery implementation across the player and verifier paths.

The sender database owns immutable events, logical deliveries, leases, retry epochs, and attempt history. Publish commits the event and delivery atomically. Reusing an event ID with the same payload returns the stable delivery; reusing it with different content is rejected. Claims reserve and record an attempt before HTTP. Completion is accepted only for the active generation, owner, and lease.

The receiver database is independent. Every actual HTTP arrival is appended to `request_journal`, while `receiver_receipts` and `shipments` are inserted together and keyed by delivery ID. The lost-response fixture commits that transaction before aborting the first response for each delivery. A stable-ID retry therefore produces two requests, one receipt, and one shipment. A fresh event produces a second delivery ID and a second business effect.

Scenario time is expressed as logical integer ticks. HTTP deadlines and shutdown use bounded wall time. The verifier queries sender and receiver tables after the loopback server has exercised the real transport, so its assertions do not depend on the game verdict alone.
