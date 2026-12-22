// load keeps a number of connections busy with one request and prints what came back as JSON.
//
// usage: load URL CONNECTIONS SECONDS [FORM]
package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

func main() {
	url := os.Args[1]
	conns, _ := strconv.Atoi(os.Args[2])
	secs, _ := strconv.ParseFloat(os.Args[3], 64)
	client := &http.Client{
		Transport:     &http.Transport{MaxIdleConnsPerHost: conns, DisableCompression: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	var times []float64
	errors := 0
	start := time.Now()
	end := start.Add(time.Duration(secs * float64(time.Second)))
	for range conns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var mine []float64
			bad := 0
			for time.Now().Before(end) {
				t := time.Now()
				var r *http.Response
				var err error
				if len(os.Args) > 4 {
					r, err = client.Post(url, "application/x-www-form-urlencoded", strings.NewReader(os.Args[4]))
				} else {
					r, err = client.Get(url)
				}
				if err != nil {
					bad++
					continue
				}
				io.Copy(io.Discard, r.Body)
				r.Body.Close()
				if r.StatusCode >= 400 {
					bad++
				}
				mine = append(mine, float64(time.Since(t).Microseconds())/1000)
			}
			mu.Lock()
			times = append(times, mine...)
			errors += bad
			mu.Unlock()
		}()
	}
	wg.Wait()
	took := time.Since(start).Seconds()
	sort.Float64s(times)
	at := func(q float64) float64 { return times[int(q*float64(len(times)-1))] }
	json.NewEncoder(os.Stdout).Encode(map[string]any{
		"rps": float64(len(times)) / took, "p50": at(.5), "p99": at(.99), "errors": errors,
	})
}
