package kit

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestADownloadIsCutOffWhenTheClientStopsReading: a slow client gets the
// whole file however long it takes, one that reads nothing is cut off.
func TestADownloadIsCutOffWhenTheClientStopsReading(t *testing.T) {
	const size = 64 << 20
	ended := make(chan error, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		d := NewDownload(w)
		d.stall = 300 * time.Millisecond
		defer d.Done()
		chunk := make([]byte, 1<<20)
		for range size / len(chunk) {
			if _, err := d.Write(chunk); err != nil {
				ended <- err
				return
			}
		}
		ended <- nil
	}))
	defer srv.Close()
	get := func() net.Conn {
		c, err := net.Dial("tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Write([]byte("GET / HTTP/1.1\r\nHost: x\r\n\r\n")); err != nil {
			t.Fatal(err)
		}
		return c
	}
	wait := func() error {
		select {
		case err := <-ended:
			return err
		case <-time.After(10 * time.Second):
			t.Fatal("the download still waits for its client")
			return nil
		}
	}
	stuck := get()
	defer stuck.Close()
	if err := wait(); err == nil {
		t.Error("a download nobody reads went through")
	}
	slow := get()
	defer slow.Close()
	start := time.Now()
	go func() {
		buf := make([]byte, 1<<20)
		for {
			if _, err := slow.Read(buf); err != nil {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	if err := wait(); err != nil {
		t.Errorf("a slow client was cut off after %s: %v", time.Since(start), err)
	}
}
