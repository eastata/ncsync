package main

import (
	"crypto/tls"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Exercise real TLS, HTTP and streaming XML alongside SQLite. The fixture server
// lives in the same cgroup, so its buffers and CPU are conservatively charged too.
// The separately retained service allowance is additional to these allocations.
func startService() func() {
	payload := strings.Repeat("p", 32<<10)
	entry := `<response><href>/fixture/item</href><propstat><prop><getetag>version</getetag><getcontentlength>4096</getcontentlength></prop></propstat></response>`
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/listing" {
			_, err := io.WriteString(w, "<multistatus>"+strings.Repeat(entry, 512)+"</multistatus>")
			must(err)
			return
		}
		for i := 0; i < 32; i++ {
			_, err := io.WriteString(w, payload)
			must(err)
		}
	}))
	client := server.Client()
	transport := client.Transport.(*http.Transport)
	transport.MaxConnsPerHost = 3
	transport.MaxIdleConnsPerHost = 3
	// An idle TLS connection stands in for push; no WebSocket parsing is modeled.
	idle, err := tls.Dial("tcp", server.Listener.Addr().String(), transport.TLSClientConfig.Clone())
	must(err)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	var bytes, listings atomic.Int64
	for worker := 0; worker < 3; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buffer := make([]byte, 256<<10)
			for {
				select {
				case <-stop:
					return
				default:
				}
				path := "/download"
				if worker == 2 {
					path = "/listing"
				}
				resp, err := client.Get(server.URL + path)
				must(err)
				if worker == 2 {
					decoder := xml.NewDecoder(io.LimitReader(resp.Body, 128<<10))
					for {
						_, err := decoder.Token()
						if err == io.EOF {
							break
						}
						must(err)
					}
					listings.Add(1)
				} else {
					n, err := io.CopyBuffer(io.Discard, struct{ io.Reader }{resp.Body}, buffer)
					must(err)
					bytes.Add(n)
				}
				must(resp.Body.Close())
				// Avoid turning the loopback fixture into an unlimited CPU benchmark.
				time.Sleep(10 * time.Millisecond)
			}
		}()
	}
	return func() {
		close(stop)
		wg.Wait()
		must(idle.Close())
		transport.CloseIdleConnections()
		server.Close()
		fmt.Printf("service_download_bytes=%d service_listings=%d goroutines_fixture_stopped=true\n", bytes.Load(), listings.Load())
	}
}
