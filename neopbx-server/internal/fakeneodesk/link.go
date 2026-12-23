package fakeneodesk

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Link is the other half of the NeoDesk link (docs/lookup.md): what NeoDesk
// asks NeoPBX with the API token an admin gave it. The requests and what is
// read of the answers follow neo-stk/neodesk, console/neopbx/client.go and
// state.go, so a route or a member NeoDesk needs cannot change unseen here.
type Link struct {
	// Base is NeoPBX's address without a trailing slash.
	Base  string
	Token string
}

// Ringing is a call that rings at an extension, as NeoDesk shows it with
// the people it knows under the caller's number.
type Ringing struct {
	CallID    string
	Extension string
	Number    string
	Name      string
	People    []Person
}

func (l Link) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, l.Base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+l.Token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "NeoDesk-NeoPBX-Link/1")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// NeoDesk follows no redirect: its token goes to one address
	c := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		return fmt.Errorf("fakeneodesk: %s %s: %d %s", method, path, res.StatusCode, raw)
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil || len(env.Data) == 0 {
		return fmt.Errorf("fakeneodesk: %s %s: no data in %s", method, path, raw)
	}
	return json.Unmarshal(env.Data, out)
}

// Check is NeoDesk's test of the link: it reads one extension.
func (l Link) Check(ctx context.Context) error {
	var page struct {
		Total int `json:"total"`
	}
	return l.do(ctx, http.MethodGet, "/api/extensions?limit=1&offset=0", nil, &page)
}

type extensionPage struct {
	Items []struct {
		ID        string  `json:"id"`
		Number    string  `json:"number"`
		AccountID *string `json:"account_id"`
	} `json:"items"`
}

// Extension finds an extension by its number, as set for a person in
// NeoDesk, or by the e-mail address of its NeoPBX account.
func (l Link) Extension(ctx context.Context, number, email string) (string, error) {
	var page extensionPage
	if number != "" {
		if err := l.do(ctx, http.MethodGet, "/api/extensions?limit=50&offset=0&q="+url.QueryEscape(number), nil, &page); err != nil {
			return "", err
		}
		for _, e := range page.Items {
			if e.Number == number {
				return e.ID, nil
			}
		}
		return "", fmt.Errorf("fakeneodesk: no extension %s", number)
	}
	var users struct {
		Items []struct {
			ID    string `json:"id"`
			Email string `json:"email"`
		} `json:"items"`
	}
	if err := l.do(ctx, http.MethodGet, "/api/users?limit=50&offset=0&q="+url.QueryEscape(email), nil, &users); err != nil {
		return "", err
	}
	if err := l.do(ctx, http.MethodGet, "/api/extensions?limit=200&offset=0", nil, &page); err != nil {
		return "", err
	}
	for _, u := range users.Items {
		if !strings.EqualFold(u.Email, email) {
			continue
		}
		for _, e := range page.Items {
			if e.AccountID != nil && *e.AccountID == u.ID {
				return e.ID, nil
			}
		}
	}
	return "", fmt.Errorf("fakeneodesk: no extension of %s", email)
}

// Call is click to call from the extension with an id.
func (l Link) Call(ctx context.Context, extensionID, number string) (string, error) {
	var call struct {
		ID string `json:"id"`
	}
	err := l.do(ctx, http.MethodPost, "/api/calls", map[string]string{"extension_id": extensionID, "number": number}, &call)
	if err == nil && call.ID == "" {
		err = fmt.Errorf("fakeneodesk: a call without an id")
	}
	return call.ID, err
}

// Incoming are the calls that ring at an extension number now, with the
// people s knows under each caller's number: NeoDesk's notice.
func (s *Server) Incoming(ctx context.Context, l Link, extension string) ([]Ringing, error) {
	type party struct {
		Extension string `json:"extension"`
		Name      string `json:"name"`
		Number    string `json:"number"`
	}
	var state struct {
		Calls []struct {
			ID        string `json:"id"`
			State     string `json:"state"`
			Direction string `json:"direction"`
			From      party  `json:"from"`
			To        party  `json:"to"`
			StartedAt string `json:"started_at"`
		} `json:"calls"`
	}
	if err := l.do(ctx, http.MethodGet, "/api/call-control/state", nil, &state); err != nil {
		return nil, err
	}
	var out []Ringing
	for _, c := range state.Calls {
		if c.State != "ringing" || c.To.Extension != extension || c.Direction == "outbound" {
			continue
		}
		if _, err := time.Parse(time.RFC3339Nano, c.StartedAt); err != nil {
			continue
		}
		r := Ringing{CallID: c.ID, Extension: c.To.Extension, Number: c.From.Number, Name: c.From.Name}
		if r.Number == "" {
			r.Number = c.From.Extension
		}
		s.mu.Lock()
		for _, p := range s.people {
			if p.Phone == r.Number {
				r.People = append(r.People, p)
			}
		}
		s.mu.Unlock()
		out = append(out, r)
	}
	return out, nil
}
