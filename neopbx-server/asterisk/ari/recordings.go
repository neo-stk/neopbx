package ari

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

var _ asterisk.Recordings = (*Client)(nil)

// MuteRecording makes a live recording write silence (POST
// /recordings/live/{name}/mute). Asterisk keeps writing frames, so the
// file keeps its time line; app.c's recorder replaces each voice frame
// with silence while muted.
func (c *Client) MuteRecording(ctx context.Context, name string) error {
	return c.do(ctx, "mute recording", http.MethodPost, "recordings/live/"+seg(name)+"/mute", nil, nil, nil, nil)
}

// UnmuteRecording ends the silence (DELETE /recordings/live/{name}/mute).
func (c *Client) UnmuteRecording(ctx context.Context, name string) error {
	return c.do(ctx, "unmute recording", http.MethodDelete, "recordings/live/"+seg(name)+"/mute", nil, nil, nil, nil)
}

// StoredRecording copies the file of a finished recording to w (GET
// /recordings/stored/{name}/file). The answer is streamed, so a long
// recording does not sit in memory.
func (c *Client) StoredRecording(ctx context.Context, name string, w io.Writer) error {
	const op = "get stored recording"
	if name == "" {
		return asterisk.NewError(op, asterisk.ErrInvalid, "a name is required")
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.cfg.RequestTimeout*6)
		defer cancel()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base.String()+"/recordings/stored/"+seg(name)+"/file", nil)
	if err != nil {
		return &asterisk.Error{Op: op, Kind: asterisk.ErrInvalid, Err: err}
	}
	req.Header.Set("Authorization", basicAuth(c.cfg.Username, c.cfg.Password))
	resp, err := c.http.Do(req)
	if err != nil {
		return &asterisk.Error{Op: op, Kind: asterisk.ErrUnavailable, Err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var msg struct {
			Message string `json:"message"`
			Error   string `json:"error"`
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		_ = json.Unmarshal(data, &msg)
		m := msg.Message
		if m == "" {
			m = msg.Error
		}
		return &asterisk.Error{Op: op, Kind: kindFor(resp.StatusCode, m, nil), Status: resp.StatusCode, Message: m}
	}
	if _, err := io.Copy(w, resp.Body); err != nil {
		return &asterisk.Error{Op: op, Kind: asterisk.ErrUnavailable, Err: err}
	}
	return nil
}

// StoredRecordings lists the names of the finished recordings (GET
// /recordings/stored).
func (c *Client) StoredRecordings(ctx context.Context) ([]string, error) {
	var list []struct {
		Name string `json:"name"`
	}
	if err := c.do(ctx, "list stored recordings", http.MethodGet, "recordings/stored", nil, nil, &list, nil); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(list))
	for _, r := range list {
		names = append(names, r.Name)
	}
	return names, nil
}

// DeleteStoredRecording removes the file of a finished recording (DELETE
// /recordings/stored/{name}).
func (c *Client) DeleteStoredRecording(ctx context.Context, name string) error {
	if name == "" {
		return asterisk.NewError("delete stored recording", asterisk.ErrInvalid, "a name is required")
	}
	return c.do(ctx, "delete stored recording", http.MethodDelete, "recordings/stored/"+seg(name), nil, nil, nil, nil)
}

// LiveRecording reports whether Asterisk still writes a recording (GET
// /recordings/live/{name}).
func (c *Client) LiveRecording(ctx context.Context, name string) (bool, error) {
	_, err := c.RecordingState(ctx, name)
	if errors.Is(err, asterisk.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// RecordingState is the state of a recording Asterisk was asked for: queued
// until it begins. ErrNotFound once it is over.
func (c *Client) RecordingState(ctx context.Context, name string) (asterisk.RecordingState, error) {
	var live struct {
		State asterisk.RecordingState `json:"state"`
	}
	err := c.do(ctx, "get live recording", http.MethodGet, "recordings/live/"+seg(name), nil, nil, &live, nil)
	return live.State, err
}
