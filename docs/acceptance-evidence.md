# Acceptance evidence

Each implementation phase was tested before its commit and push.

| Phase | Commit | Evidence |
|---|---|---|
| Compatibility spike | `569856b` | Embedded migration, SQLite WAL process writers, committed response loss, alternate-screen lifecycle, CGO-free cross-build. |
| Complete slice | `07987c6` | Stable retry: 2 requests / 1 receipt / 1 shipment. Fresh event: 2 IDs / 2 shipments / exit 1. Tests, race, and vet passed. |
| Playable preview | `c40a817` | Four distinct incidents; persisted cooldown and capacity; claim-before-send and effect-before-finalize child kills; tests, race, vet, and archives passed. |
| Full campaign | `5fbde6a` | All 12 canonical routes passed; all 12 losing routes failed from state; 30-delivery sandbox, progress, exports, sanitization, race, vet, and archives passed. |
| Release candidate | Phase 4 commit | Go 1.26.11 security upgrade; `govulncheck` clean; benchmarks repeated three times; GoReleaser config and snapshot succeeded; checksums and exact macOS arm64 archive smoke passed. |

The exact Phase 4 archive was extracted into a path containing spaces. Its archived binary reported the expected version, listed 13 missions including the tutorial, passed `verify all`, and completed two concurrent lost-response runs with isolated state. The final binary reported embedded SQLite 3.54.1. A subsequent [native compatibility run](https://github.com/jason3012/webhook-simulator/actions/runs/47007424598) passed the packaged-binary checks on macOS arm64 and Linux amd64, including both HTTP crash checkpoints.
