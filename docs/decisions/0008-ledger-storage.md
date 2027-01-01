# 0008. The ledger is a JSON Lines file

## Status

Accepted

## Context

ADR 0006 fixed the ledger's interface (`Append`, `Fold`, `Stream`) and its durability rule, and left the storage format open.
A server is one player's root, so the ledger has one writer and holds one player's events.
The server already keeps its identity as a JSON file in the data directory.
The interface also left three points open: the source of an event's timestamp, the paths a fold covers, and the end of a stream.

## Decision

The ledger is `ledger.jsonl` in the data directory, next to `identity.json`.
Each line is one event as a JSON object, in the order the events were appended:

```json
{"path":"character/strength","time":"2026-12-25T07:00:00Z","mantissa":2.5,"exponent":3}
```

`time` is RFC 3339 in UTC with up to nanosecond precision.
`mantissa` and `exponent` are the normalized delta of ADR 0004.
Go's JSON encoding round-trips a `float64` exactly, so the stored delta is the appended delta.

`Append` writes the line and calls `fsync` before it returns.
A failed write is truncated away and reported, so the file only ever grows by whole lines.
If the truncation also fails, the ledger refuses further appends until the server restarts.
A crash mid-write can leave a last line with no newline.
`Open` drops that line, because its `Append` never returned.
A complete line that fails to parse is damage, and the server refuses to start on it.

The server folds the file once at start and keeps one total per path in memory.
`Fold` reads that total and `Stream` reads the file.

The open points of the interface are settled as follows.

- The caller supplies the timestamp, following ADR 0006's rule that time is an input. Offline progress can then carry the time it was earned. File order is append order, and timestamps need not increase.
- `Append` rejects an empty path, a missing timestamp, and a delta that is zero, negative, infinite, or not a number.
- `Fold` sums the events at exactly one path. A path with no events folds to zero.
- `Stream` replays the events recorded when the call starts, then ends. An empty path replays every event, and any other path replays the events at exactly that path.

## Alternatives

- **Length-delimited protobuf.** Smaller, and it reuses the wire messages. It gives up reading and repairing the file with a text editor, and a torn record is harder to tell from a damaged one.
- **SQLite or an embedded key-value store.** Both bring indexes and transactions the ledger does not use, plus a dependency. SQLite needs cgo or a large pure Go port, and either complicates the Nix build.
- **`protojson` lines.** Its output is deliberately unstable between releases, which is a poor fit for a file format.

## Consequences

- `ledger.jsonl` is a contract with every player's data directory. A change to the line format needs a migration or a new file name.
- The ledger adds no dependency, and `cat`, `grep`, and `jq` work on it.
- Every `Append` costs one `fsync`. That suits a game appending a few events per second. Batching appends behind one `fsync` is the first step if it stops suiting.
- Start-up time and file size grow with the number of events, and memory grows with the number of distinct paths. Compaction into a snapshot of totals is a later decision, and it would give up per-event history.
- `Stream` does not follow new events. A client that wants live updates calls it again, and a follow mode can be added to the request later.
- Folding a subtree of paths is left to the game, which knows its paths.
- Nothing stops two servers from opening one data directory, and running two is unsupported. A lock file is the fix if it happens in practice.
- The ledger trusts its caller, as the calculator does. Any client that reaches the listener can append and read events, so access control is a decision for the server as a whole.
- Deltas near the limits of the `int64` exponent inherit the overflow behavior of `num`.
