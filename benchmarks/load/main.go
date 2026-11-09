// Command load is a small closed-loop HTTP load generator: C concurrent clients each
// open a connection, send one GET, read the full response, repeat for D seconds.
// Usage: go run ./benchmarks/load -url 127.0.0.1:8080 -path /user/1 -c 64 -d 5s
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

func main() {
	addr := flag.String("url", "127.0.0.1:8080", "host:port")
	path := flag.String("path", "/", "request path")
	conc := flag.Int("c", 64, "concurrent clients")
	dur := flag.Duration("d", 5*time.Second, "duration")
	keep := flag.Bool("k", false, "keep-alive: each client reuses one connection")
	flag.Parse()
	req := fmt.Sprintf("GET %s HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n", *path)
	if *keep {
		req = fmt.Sprintf("GET %s HTTP/1.1\r\nHost: x\r\n\r\n", *path)
	}
	var ok, bad int64
	var mu sync.Mutex
	var lats []time.Duration
	deadline := time.Now().Add(*dur)
	var wg sync.WaitGroup
	for i := 0; i < *conc; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var local []time.Duration
			if *keep {
				for time.Now().Before(deadline) { // one connection, reconnect only after an error
					c, err := net.DialTimeout("tcp", *addr, 2*time.Second)
					if err != nil {
						atomic.AddInt64(&bad, 1)
						continue
					}
					rd := bufio.NewReader(c)
					for time.Now().Before(deadline) {
						t0 := time.Now()
						c.SetDeadline(time.Now().Add(5 * time.Second))
						io.WriteString(c, req)
						resp, err := http.ReadResponse(rd, nil)
						if err != nil {
							atomic.AddInt64(&bad, 1)
							break
						}
						io.Copy(io.Discard, resp.Body)
						resp.Body.Close()
						if resp.StatusCode == 200 {
							atomic.AddInt64(&ok, 1)
							local = append(local, time.Since(t0))
						} else {
							atomic.AddInt64(&bad, 1)
						}
					}
					c.Close()
				}
				mu.Lock()
				lats = append(lats, local...)
				mu.Unlock()
				return
			}
			for time.Now().Before(deadline) {
				t0 := time.Now()
				c, err := net.DialTimeout("tcp", *addr, 2*time.Second)
				if err != nil {
					atomic.AddInt64(&bad, 1)
					continue
				}
				c.SetDeadline(time.Now().Add(5 * time.Second))
				io.WriteString(c, req)
				b, _ := io.ReadAll(c)
				c.Close()
				if len(b) > 12 && string(b[9:12]) == "200" {
					atomic.AddInt64(&ok, 1)
					local = append(local, time.Since(t0))
				} else {
					atomic.AddInt64(&bad, 1)
				}
			}
			mu.Lock()
			lats = append(lats, local...)
			mu.Unlock()
		}()
	}
	wg.Wait()
	sort.Slice(lats, func(i, j int) bool { return lats[i] < lats[j] })
	p := func(q float64) time.Duration {
		if len(lats) == 0 {
			return 0
		}
		return lats[int(float64(len(lats)-1)*q)]
	}
	fmt.Printf("ok=%d errors=%d rps=%.0f p50=%v p99=%v p99.9=%v max=%v\n", ok, bad,
		float64(ok)/dur.Seconds(), p(0.5), p(0.99), p(0.999), p(1))
}
