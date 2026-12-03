# Release validation record

Use the exact files attached to the draft release. Record the tag, archive name, SHA-256, OS version, architecture, browser, and terminal. Keep the result attached to the release candidate. Mark a result pending until somebody has run it on the target clean system.

## Clean-machine checks

1. Download the matching archive and checksum manifest in a browser on a clean macOS arm64 or Linux amd64 system. Verify the SHA-256, then extract the archive into a path containing spaces.
2. Run the binary as a standard user. Record any platform trust prompt and its exact outcome. On macOS, use a Developer ID Application signing identity and submit the distribution artifact for notarization before validating the signed candidate. Record the identity type and result without recording credentials.
3. Disconnect external networking while keeping loopback available. Open the mission picker, complete the tutorial, and run `./hookshift verify all --seed 42 --json`.
4. Record whether a second isolated launch works and whether the shell returned to normal after quit and Ctrl+C. If a check fails, retain stderr and the archive digest so the issue can be reproduced.

Current status: hosted native checks cover packaged binaries. Clean systems, Developer ID credentials, and a notarized artifact are still needed for browser download and trust evidence.

## First-time player sessions

Recruit three to five participants who have not used Hookshift. Give them the candidate archive and a neutral prompt: “Complete the tutorial and recover an order in Lost Response.” Ask them to think aloud, and avoid coaching. Record tutorial time, incident time, whether they finished unaided, and the first place they got stuck. Use anonymous participant IDs.

Compare the observations with the proposed two-minute tutorial and five-minute first-incident targets. Report individual results and recurring friction before deciding which changes a release needs.

Current status: awaiting participants. Reported benchmarks and automated terminal runs do not measure player completion times.
