package kit

import (
	"net/http"
	"time"
)

// downloadStall is how long a download waits for a client that takes nothing.
const downloadStall = time.Minute

// Download writes a large answer that may take as long as it needs while the
// client reads: every write has its own deadline, so a client that stops
// reading is cut off (#2759). Between two writes there is none: over HTTP/2 it
// would end the download while the server fetches the next part.
type Download struct {
	http.ResponseWriter
	rc    *http.ResponseController
	stall time.Duration
}

// NewDownload is a Download into w. Done ends it.
func NewDownload(w http.ResponseWriter) *Download {
	return &Download{ResponseWriter: w, rc: http.NewResponseController(w), stall: downloadStall}
}

// Unwrap is for http.ResponseController.
func (d *Download) Unwrap() http.ResponseWriter { return d.ResponseWriter }

func (d *Download) Write(b []byte) (int, error) {
	_ = d.rc.SetWriteDeadline(time.Now().Add(d.stall))
	n, err := d.ResponseWriter.Write(b)
	if err == nil {
		_ = d.rc.SetWriteDeadline(time.Time{})
	}
	return n, err
}

// Done sends what is left and takes the deadline off the connection, which
// the client may use for its next request.
func (d *Download) Done() {
	_ = d.rc.SetWriteDeadline(time.Now().Add(d.stall))
	_ = d.rc.Flush()
	_ = d.rc.SetWriteDeadline(time.Time{})
}
