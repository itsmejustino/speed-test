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
| `tools/cfmock` | Local stand-in for speed.cloudflare.com with fixed download and upload rates |

The exe embeds `web/index.html`, so text changes reach the desktop app only
with a new release. The web version updates on every push to main.

## Measurement decisions (don't undo without measuring)

- **Request sizing.** Each request is sized from the speed measured so far to
  take about 2 s (download) or 3 s (upload) per connection; the first is 2 MB.
  Doubling sizes caused bursts that Cloudflare refused. Upload at 1 s per
  request was accurate on the test server but read ~30% low live, because
  Cloudflare adds 50–300 ms per request. 3 s was the best balance.
- **Server-confirmed upload.** An upload request's answer means every byte
  arrived. Each request's bytes are spread over the time since the previous
  answer on its connection, then summed over a shared window, from the end of
  warm-up to the earliest last answer across connections. Needs ≥1 s of
  window; otherwise the sent-bytes figure is used and the result isn't marked
  confirmed. Same estimator in Go (`confirmedMbps`) and JS. An earlier version
  that used a separate window per connection read 3–6% high.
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

1. `go run ./tools/cfmock -down 400 -up 40`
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

- **Upload ceiling on multi-gigabit links**: about 1–2 Gbps, where M-Lab
  reached 6.6 Gbps on a GitHub runner. Likely the 25 MB request cap, six
  HTTP/1.1 connections and Cloudflare's per-request cost. Next fix: more
  connections and larger requests once speed passes about 1 Gbps, then
  re-check with `-compare`.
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
