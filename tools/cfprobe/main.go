// Command cfprobe measures how Cloudflare's speed test service scales: total
// throughput by number of connections and by request size, each request's own
// rate, and how long the server takes to answer (upload: from the last byte
// sent to the answer; download: time to first byte). An experiment tool for
// deciding how the engine should scale on multi-gigabit lines.
//
//	go run ./tools/cfprobe -dir up -conns 1,2,4,6,8,12,16 -sizes 50 -seconds 8
package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var server = flag.String("server", "https://speed.cloudflare.com", "server")

var block = func() []byte { b := make([]byte, 1<<20); _, _ = rand.Read(b); return b }()

type body struct {
	left  int64
	off   int
	sent  *int64
	eofAt *time.Time
}

func (b *body) Read(p []byte) (int, error) {
	if b.left <= 0 {
		if b.eofAt.IsZero() {
			*b.eofAt = time.Now()
		}
		return 0, io.EOF
	}
	n := len(p)
	if int64(n) > b.left {
		n = int(b.left)
	}
	if r := len(block) - b.off; n > r {
		n = r
	}
	copy(p, block[b.off:b.off+n])
	b.off = (b.off + n) % len(block)
	b.left -= int64(n)
	atomic.AddInt64(b.sent, int64(n))
	return n, nil
}

type reqStat struct {
	start, end time.Duration
	wait       time.Duration // upload: last byte to answer; download: to first byte
	bytes      int64
	status     int
}

func headers(req *http.Request) {
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36 SpeedTest-probe")
	req.Header.Set("Referer", *server+"/")
	req.Header.Set("Origin", *server)
}

func transport() *http.Transport {
	return &http.Transport{
		ForceAttemptHTTP2:   false,
		TLSNextProto:        map[string]func(string, *tls.Conn) http.RoundTripper{},
		MaxIdleConnsPerHost: 1,
		DisableCompression:  true,
		ReadBufferSize:      256 << 10,
		WriteBufferSize:     256 << 10,
	}
}

func one(dir string, conns int, size int64, secs, warm float64) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(secs*float64(time.Second)))
	defer cancel()
	t0 := time.Now()
	var moved int64
	var mu sync.Mutex
	stats := make([][]reqStat, conns)
	var wg sync.WaitGroup
	for i := 0; i < conns; i++ {
		wg.Add(1)
		go func(slot int) {
			defer wg.Done()
			tr := transport()
			defer tr.CloseIdleConnections()
			c := &http.Client{Transport: tr}
			for ctx.Err() == nil {
				st := reqStat{start: time.Since(t0), bytes: size}
				var req *http.Request
				var eof time.Time
				if dir == "up" {
					req, _ = http.NewRequestWithContext(ctx, "POST", *server+"/__up", &body{left: size, sent: &moved, eofAt: &eof})
					req.ContentLength = size
					req.Header.Set("Content-Type", "application/octet-stream")
				} else {
					req, _ = http.NewRequestWithContext(ctx, "GET", *server+"/__down?bytes="+strconv.FormatInt(size, 10), nil)
				}
				headers(req)
				sent := time.Now()
				resp, err := c.Do(req)
				if err != nil {
					if ctx.Err() == nil {
						st.status = -1
						mu.Lock()
						stats[slot] = append(stats[slot], st)
						mu.Unlock()
						time.Sleep(300 * time.Millisecond)
					}
					continue
				}
				if dir == "up" {
					if !eof.IsZero() {
						st.wait = time.Since(eof)
					}
				} else {
					st.wait = time.Since(sent)
				}
				st.status = resp.StatusCode
				buf := make([]byte, 256<<10)
				var got int64
				for {
					n, err := resp.Body.Read(buf)
					got += int64(n)
					if dir == "down" {
						atomic.AddInt64(&moved, int64(n))
					}
					if err != nil {
						break
					}
				}
				_ = resp.Body.Close()
				if dir == "down" && got < size {
					continue // cut off at the end
				}
				st.end = time.Since(t0)
				mu.Lock()
				stats[slot] = append(stats[slot], st)
				mu.Unlock()
				if resp.StatusCode != 200 {
					time.Sleep(300 * time.Millisecond)
				}
			}
		}(i)
	}
	// Sample moved bytes at warm and at the end.
	time.Sleep(time.Duration(warm * float64(time.Second)))
	b0, tw := atomic.LoadInt64(&moved), time.Since(t0)
	<-ctx.Done()
	b1, te := atomic.LoadInt64(&moved), time.Since(t0)
	wg.Wait()
	rawMbps := float64(b1-b0) * 8 / 1e6 / (te - tw).Seconds()

	// Confirmed (completed requests), spread evenly over each request's own
	// interval, inside [warm, earliest last completion].
	end := time.Duration(1 << 62)
	for _, s := range stats {
		var last time.Duration
		for _, r := range s {
			if r.status == 200 && r.end > last {
				last = r.end
			}
		}
		if last > 0 && last < end {
			end = last
		}
	}
	var conf float64
	var perReq, waits []float64
	codes := map[int]int{}
	for _, s := range stats {
		prev := time.Duration(0)
		for _, r := range s {
			codes[r.status]++
			if r.status != 200 {
				continue
			}
			lo, hi := prev, r.end
			prev = r.end
			perReq = append(perReq, float64(r.bytes)*8/1e6/(r.end-r.start).Seconds())
			waits = append(waits, float64(r.wait.Microseconds())/1000)
			if hi <= lo {
				continue
			}
			a, z := lo, hi
			if a < tw {
				a = tw
			}
			if z > end {
				z = end
			}
			if z > a {
				conf += float64(r.bytes) * float64(z-a) / float64(hi-lo)
			}
		}
	}
	confMbps := 0.0
	if end > tw && end < time.Duration(1<<62) {
		confMbps = conf * 8 / 1e6 / (end - tw).Seconds()
	}
	var cs []string
	for k, v := range codes {
		cs = append(cs, fmt.Sprintf("%d×%d", k, v))
	}
	sort.Strings(cs)
	fmt.Printf("%-4s conns=%-3d size=%4dMB  raw=%7.0f  confirmed=%7.0f  perReq med=%6.0f p90=%6.0f Mbps  wait med=%5.0f p90=%5.0f ms  n=%d  %s\n",
		dir, conns, size/1e6, rawMbps, confMbps, pct(perReq, 50), pct(perReq, 90), pct(waits, 50), pct(waits, 90), len(perReq), strings.Join(cs, " "))
}

func pct(v []float64, p float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	return s[int(float64(len(s)-1)*p/100+0.5)]
}

func ints(s string) []int {
	var out []int
	for _, f := range strings.Split(s, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(f)); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func main() {
	dir := flag.String("dir", "up", "up or down")
	conns := flag.String("conns", "6", "comma-separated connection counts")
	sizes := flag.String("sizes", "25", "comma-separated request sizes in MB")
	secs := flag.Float64("seconds", 8, "seconds per run")
	warm := flag.Float64("warm", 2, "seconds left out at the start")
	pause := flag.Float64("pause", 2, "seconds between runs")
	pingSecs := flag.Float64("ping", 0, "instead: time TCP connections to the server, 10 a second, for this many seconds (run it beside a load to see latency under load from outside that program)")
	flag.Parse()
	if *pingSecs > 0 {
		pingFor(*pingSecs)
		return
	}
	for _, c := range ints(*conns) {
		for _, s := range ints(*sizes) {
			one(*dir, c, int64(s)*1e6, *secs, *warm)
			time.Sleep(time.Duration(*pause * float64(time.Second)))
		}
	}
}

// pingFor times a TCP connection to the server 10 times a second and prints
// the median and 90th percentile.
func pingFor(secs float64) {
	u := strings.TrimPrefix(strings.TrimPrefix(*server, "https://"), "http://")
	port := "443"
	if strings.HasPrefix(*server, "http://") {
		port = "80"
	}
	if h, p, err := net.SplitHostPort(u); err == nil {
		u, port = h, p
	}
	ips, err := net.LookupIP(u)
	if err != nil || len(ips) == 0 {
		fmt.Println("ping: no address:", err)
		return
	}
	addr := net.JoinHostPort(ips[0].String(), port)
	var rtts []float64
	lost := 0
	end := time.Now().Add(time.Duration(secs * float64(time.Second)))
	for time.Now().Before(end) {
		t := time.Now()
		c, err := net.DialTimeout("tcp", addr, time.Second)
		if err != nil {
			lost++
		} else {
			rtts = append(rtts, float64(time.Since(t).Microseconds())/1000)
			_ = c.Close()
		}
		time.Sleep(100*time.Millisecond - time.Since(t))
	}
	fmt.Printf("ping %s: median %.1f ms, p90 %.1f ms, n=%d, lost %d\n", addr, pct(rtts, 50), pct(rtts, 90), len(rtts), lost)
}
