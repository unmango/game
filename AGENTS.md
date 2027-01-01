# AGENTS.md

Guidance for AI agents working in this repository.

## Overview

`unmango/game` is a framework for incremental games whose progression can grow without bound.
It is a small server that owns a root seed and answers numeric questions: what an upgrade costs, how fast a rate grows, how much progress elapsed while the player was away.
Games built on it (the first is `github.com/UnstoppableMango/ouranosis`) hold the content and the rules.
This repo holds only the math and the identity behind it.

The design is described in `docs/design/` and the decisions behind it in `docs/decisions/`.
The architecture model in `docs/architecture/` draws the same system as a LikeC4 model (ADR 0007); update it when a service, package, or consumer is added.
It is published to GitHub Pages from `main` by `.github/workflows/pages.yml`, built by `nix build .#architecture`; link new elements to their source and ADRs with absolute GitHub URLs.
Read `docs/design/overview.md` before changing the API surface.

## Commands

All development tasks go through `make`.
The dev shell (`direnv allow` or `nix develop`) supplies `go`, `buf`, `ginkgo`, `gomod2nix`, and `likec4`.

```sh
make            # nix build plus buf build
make test       # go tool ginkgo run -r
make check      # nix flake check plus buf lint
make fmt        # nix fmt (treefmt: gofmt, nixfmt, actionlint)
make tidy       # go mod tidy and regenerate nix/gomod2nix.toml
make generate   # buf generate into gen/
make arch       # preview the LikeC4 architecture model
make arch-check # validate the LikeC4 model (nix flake check runs it too)
make update     # nix flake update
```

Run `make tidy` after any change to `go.mod`; the nix build reads `nix/gomod2nix.toml`, not `go.sum`.

## Architecture

```
proto/dev/unmango/game/v1alpha1/   protobuf messages and services, module buf.build/unmango/game
num/                               mantissa and exponent number type
seed/                              path addressed seed derivation
curve/                             curve evaluation, cumulative cost, inversion, time advance
identity/                          root seed, creation time, and keypair persistence
ledger/                            append-only event file and its fold
convert/                           wire to Go translation for Number and Curve, shared by clients
server/                            ConnectRPC handlers over the pure packages
gen/                               buf generated Go code, regenerated with make generate
cmd/game/                          the server binary
docs/architecture/                 LikeC4 model of the framework and its games
docs/design/                       design documents
docs/decisions/                    architecture decision records
nix/                               package derivation and gomod2nix lock
```

The `num`, `seed`, and `curve` packages are pure: no I/O, no clock, no global state.
`identity`, `ledger`, and `cmd/game` are the only places that touch the filesystem or the network.
The proto module is the public contract, and consumers import the generated code from the Buf Schema Registry rather than from this module.

Every numeric result is a deterministic function of the root seed and the request.
Do not add server-side state beyond identity and the ledger without an ADR.
The line format of `ledger.jsonl` (ADR 0008) is a contract with every player's data directory; a change to it is a breaking change.

Tests use Ginkgo and Gomega.
Golden values for seed derivation are part of the contract; a change to them is a breaking change for every game built on the framework.

## Agent skills

### Issue tracker

Issues live in this repo's GitHub Issues. See `docs/agents/issue-tracker.md`.

### Triage labels

The five default labels: `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context, with ADRs in `docs/decisions/`. See `docs/agents/domain.md`.
