# Speed Test: notes for Claude

Read this before changing anything. It records what the project is for, how it
fits together, and the decisions behind it, so they aren't undone by accident.

## What this is and who it's for

An internet speed test against Cloudflare's network (speed.cloudflare.com). It
comes in two forms, sharing one page:

- **Desktop app** (`SpeedTest.exe`, Go): a local web server on
  `http://localhost:8765/` plus a measurement engine. It adds what a browser
  can't do: ICMP ping, route tracing, network adapter details, TCP counters, a
  command-line mode and comparisons with other tests.
- **Web version** (GitHub Pages, https://itsmejustino.github.io/speed-test/):
  the same `web/index.html`, running its own JavaScript engine in a Web Worker.

The owner is a network engineer. Goals, in order:

1. **Accuracy.** As accurate as any speed test on the web, or more. Every
   number must be defensible; when in doubt, measure (see Validating accuracy).
2. **A real tool for IT and network troubleshooting.** Settings, findings,
   copyable reports, CSV/JSON, CLI.
3. **Friendly for newcomers without dumbing down.** Plain language and one
   simple score up front, full detail below. Never trade quality for simplicity.

## Writing style (UI text, guide, README, release notes)

- **American English** (fiber, center, license, color, -ize). Distances in km
  with miles in brackets.
- Plain words, short sentences, no filler. Explain a term the first time it's
  used. The owner prefers tight text, but not at the cost of assuming knowledge.
- The "What the numbers mean" guide (`#guideBox` in `web/index.html`): each
  entry has a one-line summary, a first line saying why the number matters, a
  short "how it works" paragraph, thresholds, fixes, then sources.
- **Sources must be credible**: IETF RFCs, ITU, FCC, Cloudflare, Cisco,
  Microsoft, M-Lab, ACM, Netflix (for streaming speeds). Check every link works
  before adding it. No blogs or forums.
- In the guide, write `Wi&#8209;Fi` and `FQ&#8209;CoDel` (non-breaking hyphen)
  so they don't split across lines.

## Layout

| File | Role |
|---|---|
| `main.go` | Flags, HTTP server, API handlers, `guarded` (changes need the `X-Speedtest` header) |
| `localonly.go` | Refuses requests not for the local page: Host must be localhost/127.0.0.1/[::1] on our port (blocks DNS rebinding), foreign Origins and cross-site API calls refused, no framing |
| `engine.go` | The Go measurement engine: idle phase, download, upload, loaded latency, request sizing, server-confirmed upload |
| `meta.go` | Cloudflare `/meta` (server/client info), setup timing (DNS, TCP, TLS, TTFB) via httptrace |
| `icmp_windows.go` / `icmp_other.go` | ICMP echo on Windows; TCP-connect timing elsewhere |
| `route.go` | Route tracing |
| `adapter*.go` | Network adapter details: GetAdaptersAddresses (Windows amd64/arm64), /sys and /proc (Linux) |
| `tcpstats_*.go` | TCP retransmission counters (Windows) |
| `radar.go` | Optional Cloudflare Radar comparison with other users (needs an API token) |
| `store.go` | settings.json, history.json, event hub for the page |
| `secret*.go` | The saved Radar token is encrypted with Windows DPAPI; 0600 file elsewhere |
| `cli.go` | `-run` mode: text report or `-json` |
| `compare.go` | `-compare`: runs this test, M-Lab `ndt7-client` and Ookla `speedtest` back to back, rotating order, median and spread, CSV |
| `web/index.html` | The whole page, the web engine (`<script type="text/plain" id="engineSrc">`, run in a blob Worker), styles, guide |
| `tools/cfmock` | Local stand-in for speed.cloudflare.com with fixed download and upload rates; `-delay` mimics Cloudflare's per-request cost, `-perreq` caps each request's own rate |
| `cpu*.go` | How busy the whole computer's processor is (GetSystemTimes on Windows, /proc/stat on Linux) |
| `tools/cfprobe` | Experiment tool: measures how the real service scales with connection count and request size (per-request rate, server answer time); `-ping N` times TCP connections from outside the app, to run beside a load. `probe.yml` runs it on a GitHub Windows runner |

The exe embeds `web/index.html`, so text changes reach the desktop app only
with a new release. The web version updates on every push to main.

## Measurement decisions (don't undo without measuring)

- **Request sizing.** Each request is sized to take about 2 s (download) or
  3 s (upload) per connection. Doubling sizes caused bursts that Cloudflare
  refused. Upload at 1 s per request was accurate on the test server but read
  ~30% low live, because Cloudflare adds 50–300 ms per request. 3 s was the
  best balance. Downloads: first 2 MB, then from the speed so far.
  **Uploads (Go engine):** first 256 KB, then from that connection's own last
  server-confirmed request, at most 4× the previous one. Sizing from bytes
  *sent* overshot: the send buffers swallow several MB at the start, so on a
  slow uplink requests ran past the end of the phase (10 Mbps failed outright;
  40 Mbps went unconfirmed 2 runs in 8, reading 15–18% low). The 4× cap stops
  an early answer, taken while one connection had the line to itself, from
  sizing a request the shared line can't finish.
- **Connections scale up on fast lines (Go engine).** Measured live from a
  GitHub Windows runner (`tools/cfprobe`, Dec 2026): each connection to
  Cloudflare tops out around 0.4–1.1 Gbps up and 1–2 Gbps down, varying by
  runner, and the total grows with the count (16 connections: about 11 Gbps
  up). So six can't fill a multi-gigabit line; that was the old 1–2 Gbps
  upload ceiling. Rule: once a second from 1 s in, while each connection
  carries ≥200 Mbps and the last batch raised the total by ≥10%, open another
  batch of the setting's count, up to 24, until 40% of the phase (6 s at
  most). The steady state starts 1 s after the last batch. `fixedStreams`
  turns it off (single-flow troubleshooting). Each phase reports the count it
  used (`streams`). A 1 Gbps line with six connections never triggers it.
- **Don't overload the computer being tested (`cpu.go`).** No batch is added
  while the whole computer's processor is ≥70% busy (`maxAddCPU`). Found live
  on a 4-core runner: 24 connections receiving 11 Gbps kept the processor
  80–100% busy, and pings from a *separate* program rose from 9.5 to 32 ms
  (loaded latency +74 ms in the app), while 7 Gbps of upload at 25% busy added
  nothing. So the "bufferbloat" was the computer, not the line. With the cap:
  download 11–14.5 Gbps at +0.1–4.6 ms. A stricter rule (predicting CPU after
  the next batch) would hold +0 ms but read a 14 Gbps line about 20% low;
  throughput accuracy won. Each phase reports `cpuPct` (measured part), and at
  ≥90% the result carries a note that the computer may be the limit.
- **Server-confirmed upload.** An upload request's answer means every byte
  arrived. Each request's bytes are spread over the time since the previous
  answer on its connection, then summed over a shared window, from the end of
  warm-up to the earliest last answer across connections. Needs ≥1 s of
  window, and an answer on every connection (a connection with none would
  silently drop its bytes and read low); otherwise the sent-bytes figure is
  used and the result isn't marked confirmed. A connection opened mid-phase
  spreads its first request from when it opened, not from the phase start.
  Same estimator in Go (`confirmedMbps`) and JS. An earlier version that used
  a separate window per connection read 3–6% high.
- **Warm-up** (default 2.5 s) is left out of each phase while TCP ramps up.
- **Ping in the browser:** Resource Timing minus Cloudflare's Server-Timing
  (`cfSpeedEdge` + `cfSpeedWorker`), after warm-up pings.
- **Referer.** Cloudflare refuses `/meta` and downloads over 10 MB without a
  Referer. A blob Worker sends none, so every fetch passes `referrer: cfg.page`.
- **Safari** reports upload progress sparsely. The web engine uses XHR uploads
  in steps (`UP_STEPS`), counts completed requests, and allows 12 s without
  progress when fewer than 8 progress events have arrived.
- **Score** = the weakest of three ratings (video calls, gaming, streaming),
  so one weak spot isn't averaged away. Thresholds: Cloudflare AIM bands,
  Microsoft Teams network targets, Netflix speed recommendations.

## Building and testing

```
go vet ./... && go test -race ./...
GOOS=windows GOARCH=amd64 go vet ./...      # Windows-only code
golangci-lint run ./... && GOOS=windows golangci-lint run ./...
go run . -no-browser                        # page at http://localhost:8765/
go run . -run -seconds 5                    # one test in the terminal
```

For page changes, also check it in a real browser at desktop width and phone
width (390 px) in light and dark themes: no sideways scrolling, no clipped
tiles. The page has extensive mobile CSS (breakpoints at 640 and 380 px,
44 px touch targets on coarse pointers, safe-area insets).

### Validating accuracy

1. `go run ./tools/cfmock -down 400 -up 40` (also check a slow uplink,
   `-down 50 -up 10 -delay 150ms`, and a multi-gigabit line with a
   per-connection limit, `-down 5000 -up 5000 -perreq 400 -delay 100ms`)
2. Desktop: Settings > Server = `http://127.0.0.1:9000`. Web: serve `web/` and
   open `?web&server=http://127.0.0.1:9000` (add `&noprogress` to mimic Safari).
3. Results should be within about 2% of the configured rates.

Then check live, and with `SpeedTest.exe -compare -rounds 10` on a wired line
with `ndt7-client.exe` and Ookla's `speedtest.exe` next to it.

## CI and releases

- `.github/workflows/build.yml`: Linux tests; Windows tests (incl. DPAPI and a
  live CLI run and an M-Lab comparison, both allowed to fail); on a `v*` tag,
  builds `SpeedTest.exe` and attaches it to the release.
- `.github/workflows/pages.yml`: deploys `web/` to GitHub Pages on push to
  main. Its deploy step occasionally fails with "No artifacts named
  github-pages"; re-running the job fixes it.
- To release: make sure main is green, then create the release on GitHub
  (Releases > Draft a new release, new tag `vX.Y.Z` on main). Creating the tag
  starts the build that attaches the exe a couple of minutes later. Release
  notes: what changed for the user, in plain words. Only publish when the
  owner asks.
- Commit as `itsmejustino <itsmejustino@users.noreply.github.com>`.
- Never commit `settings.json`, `history.json` or any token.

## Known limits and next steps

- **Web version on multi-gigabit lines**: a browser runs every request over
  one shared HTTP/2 connection, so it is held to one connection's rate (about
  0.4–1.1 Gbps up from a runner). The desktop app has no such limit.
- Download varies a lot run to run on very fast links (1.6–7.8 Gbps on CI).
- Ping differs from M-Lab by about 1 ms by design: M-Lab reads the kernel's TCP
  minimum RTT; we time a full round trip.
- Ideas not started yet: repeat mode (run N times, report median and spread),
  single-connection vs multi-connection result as a finding, UDP packet loss
  via a TURN Worker, responsiveness (RPM) per the IETF draft.

## Versions

v1.0.0, v1.1.0 (IT features, mobile layout), v1.1.1 (score tile,
server-confirmed upload, `-compare`, token encryption, localhost lockdown),
v1.1.2 (fuller, tighter guide; American English; wider sources).
