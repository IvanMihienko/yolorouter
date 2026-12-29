# Protocol refresh §11: offline performance comparison

## Follow-up: allocation fix (`fd1cbb8`)

The first comparison below exposed an extra copy of the inline media envelope.
The scanner now uses `json.Unmarshal` directly on the input when it can exclude
numeric literals. Numeric and ambiguous escaped inputs still use `UseNumber`
to preserve exact values. Both paths validate the entire input; see
`TestRefreshEnvelopePrecision`. The numeric path may still pay the extra cost.

A repeat on the same host with the identical request benchmark gave these
medians of six runs (not interleaved with the original reference series):

| Fixture | µs/op | B/op | allocs/op | B/op vs original reference |
|---|---:|---:|---:|---:|
| `TextChat` | 8.06 | 5,841 | 105 | +0.53% |
| `MixedChat` | 3328.04 | 910,531 | 361 | -1.25% |
| `MixedGemini` | 3703.39 | 998,190 | 481 | -1.33% |
| `MixedScanOnly` | 372.88 | 152,130 | 97 | +0.28% |

```bash
GOMAXPROCS=2 GIN_MODE=release go test -mod=readonly ./internal/gateway -run '^$' -bench '^BenchmarkRefreshRequest$' -benchmem -benchtime=300ms -count=6
```

These figures concern allocation traffic, not RSS. This repeat does not measure
streaming latency or supersede the initial SSE timing caveats.

## Initial measurement before optimization

**The clearest regression is allocation volume for inline media.** Chat passthrough
allocated 58.1% more bytes per mixed request and Chat → Gemini 55.7% more.
In-memory stream processing also took longer on both tested routes. Loopback
results were more variable; they do not establish a production latency budget.

## Results (2026-12-29)

Each cell is **reference `db5166b` → refresh `7a08289`**. Times are microseconds
per operation. Each value is the median of 12 independent Go benchmark means,
not a percentile of individual requests. Changes are ratios of unrounded medians;
bytes and object counts are rounded to whole units. A dash means no SSE event.

| Case | First event, µs | Total, µs | B/op | allocs/op |
|---|---:|---:|---:|---:|
| `TextChat` | — | 8.18 → 9.27 (+13.3%) | 5,810 → 6,658 (+14.6%) | 105 → 111 |
| `MixedChat` | — | 3,520.10 → 3,520.73 (+0.0%) | 922,066 → 1,457,916 (+58.1%) | 364 → 396 |
| `MixedGemini` | — | 4,128.62 → 3,871.68 (-6.2%) | 1,011,670 → 1,575,177 (+55.7%) | 482 → 516 |
| `MixedScanOnly` | — | 419.45 → 407.35 (-2.9%) | 151,709 → 413,226 (+172.4%) | 97 → 111 |
| `ChatToChat/JSON` | — | 20.16 → 19.47 (-3.4%) | 19,257 → 20,104 (+4.4%) | 196 → 202 |
| `ChatToChat/SSE` | 23.49 → 24.60 (+4.7%) | 117.33 → 128.90 (+9.9%) | 134,680 → 135,648 (+0.7%) | 1,210 → 1,217 |
| `ChatToChat/LoopbackSSE` | 114.86 → 138.90 (+20.9%) | 245.79 → 295.56 (+20.3%) | 143,132 → 144,130 (+0.7%) | 1,304 → 1,311 |
| `MessagesToChat/JSON` | — | 18.78 → 22.35 (+19.0%) | 21,497 → 23,978 (+11.5%) | 225 → 259 |
| `MessagesToChat/SSE` | 30.41 → 33.49 (+10.1%) | 145.95 → 156.12 (+7.0%) | 198,968 → 198,427 (-0.3%) | 1,884 → 1,887 |
| `MessagesToChat/LoopbackSSE` | 159.84 → 150.59 (-5.8%) | 334.11 → 323.04 (-3.3%) | 207,478 → 206,936 (-0.3%) | 1,978 → 1,981 |

Apple M1, darwin/arm64, Go 1.25.7, `GOMAXPROCS=2`, one request at a time.
All 24 measured invocations passed (240 case results). Each pair used separate
processes on the same shared machine; the starting revision alternated. No
samples were discarded from this series. The 300 ms target lets Go choose N;
for example, MixedGemini ran 49–98 iterations per sample across the two trees.

## Interpretation

- **Media:** `MixedScanOnly` isolates `scanInput` in `internal/gateway/native_input.go`.
  One scan added 261,517 B/op. Admission scans the original request; `inputManifest.matches`
  scans the prepared wire again for nonempty manifests. Two such increments
  (~523 KB) account for most of the observed ~536 KB / ~564 KB increases, though
  the second wire and allocator reuse can differ. The refresh replaced `json.Unmarshal`
  with a `json.Decoder` using `UseNumber` and an EOF check, and added resource,
  role and origin checks. Go 1.25.7's decoder grows a separate buffer by
  `2*cap + 512` while reading a JSON value. For this >64 KiB value the successive
  capacities alone sum to 257,024 bytes per scan, before allocator rounding.
  This supports a buffering explanation, not a per-line allocation attribution.
  The scan and both mixed cases allocated more in every pair. Do not infer a
  Gemini speedup from the median: it took longer in 8 of 12 pairs.
- **Processing:** the small Chat request added about 849 B/op, consistent with
  the same admission change even without attachments. Messages also runs
  `requiresNativeContract` (another JSON inspection) and a richer request decoder;
  the translated JSON case added 34 allocations and 19.0% time. The new
  `internal/protocols/sse.go` scanner validates JSON data lines for fragmentation
  and checks terminal boundaries. That is extra work even on these single-line
  events. In-memory SSE total rose in 12/12 Chat pairs and 11/12 Messages pairs
  with less than 1% change in bytes. These are plausible contributors, not
  isolated CPU measurements. No profiles were taken.
- **Loopback:** Chat first-event time rose in 9/12 pairs and total in 10/12.
  The first-event means spanned 105–217 → 107–331 µs for Chat and
  113–394 → 112–210 µs for Messages. The larger Chat shift than in memory and
  the reversed direction for Messages cannot be assigned to the scanner alone.
  Socket scheduling, GC and other work on the host are included. Treat these
  as observations to repeat on an idle host, not proof of a network regression
  or a translated-route improvement.

## What one operation measures

- `BenchmarkRefreshRequest`: prebuilt Chat bytes through `Admit`, `Supports`
  and `PrepareUpstream` (Go `ns/op`), or one manifest scan for the diagnostic
  row. The text is `hello`. Mixed adds 65,536 base64 characters (48 KiB decoded)
  of synthetic video plus three decoded bytes each of PDF and WAV markers.
  These test wire handling, not playable media or provider acceptance. The
  final prepared request is checked for text, destination and attachment order.
- `BenchmarkRefreshDelivery`: Chat or Messages ingress, one forced Chat egress.
  `total-ns/op` starts before admission and ends after `Deliver` and delivery-tool
  release. It includes request preparation, Gin test context, model wrapper,
  response handling and recorder, but excludes final assertions. Go's ordinary
  `ns/op` also includes those checks. `JSON` and `SSE` supply in-memory HTTP
  responses. The answer is `begin` plus 31 `piece` markers, one per content
  delta in SSE, followed by stop/usage and `[DONE]` upstream. Each operation
  checks completion, HTTP status, usage (7/32), alias and content; SSE checks
  marker counts and the ingress-specific terminal suffix, not full SDK parsing.
- `first-ns/op` uses the same start and ends on the first recorder flush containing
  a complete SSE data event (LF blank line). No preamble in these fixtures.
  A Messages `message_start` counts; this is **not** time to first token,
  upstream first byte, or arrival at a remote client.
- `LoopbackSSE` adds an actual HTTP POST to a local `httptest.Server` using a
  dedicated transport without a proxy. The mock reads and checks the POST,
  flushes the first delta and waits for an acknowledgement from the downstream
  recorder before writing the rest. No sleeps. A five-second HTTP timeout bounds
  failure. Exact Content-Length, keep-alive allowed, no delay after terminal;
  this does not test a provider holding the stream open. The first connection
  is included, server construction is not. Only the upstream leg uses sockets.

`B/op` and `allocs/op` are Go heap allocation traffic during the benchmark loop,
including the harness, checks and, on loopback, both HTTP peers. They are **not**
peak heap, retained memory, RSS or a concurrency limit. Fixture construction is
outside `b.Loop`. No public router, auth, database, persistent capture, retries,
TLS, real provider pacing, downstream backpressure or large concurrent uploads.
This subset is not the 32-cell compatibility grid. Before sizing deployments,
measure peak live memory and tail latency under concurrent, near-limit bodies
and paced streams with the intended logging and transport settings. Do not
raise attachment limits based on this sample.

## Reproduce offline

Use two existing source trees and the **same**
[`refresh_bench_test.go`](../../internal/gateway/refresh_bench_test.go) in both
(`internal/gateway/`), with Go 1.25.7 on PATH and all modules already cached.
The reference copy is scratch-only. Benchmark SHA-256:
`e8f5978b605c07fce85ec876c657f06aebdb20b3143d594e486b6f2ead2bc507`.

The shared checkout moved to `da890ae` by measurement time. The tested
production sources, not that moving HEAD, define the comparison. Before and
after each invocation we checked non-test `internal/` files and module manifests
against the designated revision and checked for untracked non-test sources.
Named-file `go test` selects the revision's gateway Go files plus only this
benchmark, excluding other tests and unrelated lab changes. The two snapshots
have no platform-specific gateway file selection requirements on this host.

Run from the refresh tree using Bash and Python 3. If using a fresh reference
tree, first place the identical benchmark there without overwriting other work.

```bash
set -eu
export GOWORK=off GOPROXY=off GONOPROXY=none GOSUMDB=off GOTOOLCHAIN=local
export GOFLAGS= GIN_MODE=release GOMAXPROCS=2
base=.scratch/protocol-refresh/base
bench=internal/gateway/refresh_bench_test.go
cmp "$bench" "$base/$bench"
go version
run() (
  cd "$1"
  rev=$2
  check() {
    git diff --exit-code --name-only "$rev" -- internal go.mod go.sum ':!**/*_test.go'
    test -z "$(git ls-files --others --exclude-standard -- internal ':!**/*_test.go')"
  }
  check
  files=$(git ls-tree --name-only "$rev:internal/gateway" | python3 -c '
import sys
print(" ".join("internal/gateway/" + f for f in sys.stdin.read().split()
               if f.endswith(".go") and not f.endswith("_test.go")))')
  printf '%s\n' "$rev"
  go test -mod=readonly -run '^$' -bench '^BenchmarkRefresh' -benchmem \
    -benchtime=300ms -count=1 $files "$bench"
  check
)
for i in {1..6}; do
  run "$base" db5166b
  run . 7a08289
  run . 7a08289
  run "$base" db5166b
done
```

Group by revision, case and metric. Take the arithmetic mean of the sixth
and seventh sorted values for each group of 12, divide nanoseconds by 1,000
for µs and compute `100 * (refresh / reference - 1)` before rounding.
