// Command cfmock is a local stand-in for speed.cloudflare.com, for checking
// accuracy against a known speed: /meta, /locations, /__down and /__up, with
// download and upload each shaped to a fixed total rate.
//
//	go run ./tools/cfmock -down 400 -up 40
//
// Desktop app: set Settings > Server to http://127.0.0.1:9000.
// Web version: serve web/ locally and open ?web&server=http://127.0.0.1:9000
// (add &noprogress to mimic Safari's sparse upload progress).
//
// Like Cloudflare, /meta and downloads over 10 MB need a Referer.
package main

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"
)

type bucket struct {
	mu   sync.Mutex
	rate float64 // bytes/s
	tok  float64
	last time.Time
}

func (b *bucket) take(n int) {
	for {
		b.mu.Lock()
		now := time.Now()
		b.tok += now.Sub(b.last).Seconds() * b.rate
		if b.tok > b.rate/20 {
			b.tok = b.rate / 20
		}
		b.last = now
		if b.tok >= float64(n) {
			b.tok -= float64(n)
			b.mu.Unlock()
			return
		}
		need := (float64(n) - b.tok) / b.rate
		b.mu.Unlock()
		time.Sleep(time.Duration(need * float64(time.Second)))
	}
}

func main() {
	downMbps := flag.Float64("down", 400, "download rate in Mbps")
	upMbps := flag.Float64("up", 40, "upload rate in Mbps")
	addr := flag.String("addr", "127.0.0.1:9000", "listen address")
	flag.Parse()
	down := &bucket{rate: *downMbps * 1e6 / 8, last: time.Now()}
	up := &bucket{rate: *upMbps * 1e6 / 8, last: time.Now()}
	fmt.Printf("cfmock on http://%s: download %.0f Mbps, upload %.0f Mbps\n", *addr, *downMbps, *upMbps)
	buf := make([]byte, 64<<10)
	http.HandleFunc("/meta", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") == "" {
			w.WriteHeader(403)
			fmt.Fprint(w, "{}")
			return
		}
		fmt.Fprint(w, `{"hostname":"speed.cloudflare.com","clientIp":"73.14.122.9","httpProtocol":"HTTP/1.1","asn":7922,"asOrganization":"Comcast Cable","colo":{"iata":"DEN","lat":39.861698,"lon":-104.672997,"cca2":"US","region":"North America","city":"Denver"},"country":"US","city":"Aurora","region":"Colorado","postalCode":"80014","latitude":"39.66","longitude":"-104.83"}`)
	})
	http.HandleFunc("/locations", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"iata":"DEN","lat":39.8561,"lon":-104.6737,"cca2":"US","region":"North America","city":"Denver"}]`)
	})
	http.HandleFunc("/__down", func(w http.ResponseWriter, r *http.Request) {
		// Like Cloudflare: large downloads need a Referer.
		if n, _ := strconv.ParseInt(r.URL.Query().Get("bytes"), 10, 64); n > 10e6 && r.Header.Get("Referer") == "" {
			http.Error(w, "forbidden", 403)
			return
		}
		n, _ := strconv.ParseInt(r.URL.Query().Get("bytes"), 10, 64)
		w.Header().Set("Content-Length", strconv.FormatInt(n, 10))
		for n > 0 {
			k := int64(len(buf))
			if n < k {
				k = n
			}
			down.take(int(k))
			if _, err := w.Write(buf[:k]); err != nil {
				return
			}
			n -= k
		}
	})
	http.HandleFunc("/__up", func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 64<<10)
		for {
			n, err := r.Body.Read(b)
			if n > 0 {
				up.take(n)
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				return
			}
		}
		w.Write([]byte("ok"))
	})
	err := http.ListenAndServe(*addr, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Expose-Headers", "Server-Timing")
		w.Header().Set("Timing-Allow-Origin", "*")
		w.Header().Set("Server-Timing", `cfSpeedEdge;dur=1, cfSpeedWorker;dur=2, cfL4;desc="?proto=TCP&rtt=12000&min_rtt=10000&rtt_var=2000&sent=1000&recv=900&lost=0&retrans=3"`)
		if r.Method == "OPTIONS" {
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST")
			w.Header().Set("Access-Control-Allow-Headers", "*")
			return
		}
		http.DefaultServeMux.ServeHTTP(w, r)
	}))
	if err != nil {
		fmt.Println(err)
	}
}
