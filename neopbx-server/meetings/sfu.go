package meetings

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-jose/go-jose/v4"
	josejwt "github.com/go-jose/go-jose/v4/jwt"
)

// SFU is the server's client of LiveKit: it makes the tokens browsers
// join with and calls LiveKit's server API (Twirp over HTTP with JSON) with
// tokens of its own. LiveKit listens on 127.0.0.1 only; browsers reach its
// signalling through the server's /sfu socket.
type SFU struct {
	// URL is LiveKit's HTTP address, such as http://127.0.0.1:7880.
	URL string
	// Key and Secret are the API key pair the server wrote into LiveKit's
	// configuration.
	Key, Secret string
	// HTTP is the client for the server API, http.DefaultClient for nil.
	HTTP *http.Client
	// Now is the clock, time.Now for nil.
	Now func() time.Time
}

// ErrSFU is a call LiveKit refused or did not answer.
var ErrSFU = errors.New("meetings: the SFU refused the request")

func (s *SFU) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *SFU) client() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	return &http.Client{Timeout: 10 * time.Second}
}

// Grant is the video grant of a LiveKit token: which room and what the
// holder may do there.
type Grant struct {
	Room                 string   `json:"room,omitempty"`
	RoomJoin             bool     `json:"roomJoin,omitempty"`
	RoomCreate           bool     `json:"roomCreate,omitempty"`
	RoomList             bool     `json:"roomList,omitempty"`
	RoomAdmin            bool     `json:"roomAdmin,omitempty"`
	RoomRecord           bool     `json:"roomRecord,omitempty"`
	CanPublish           *bool    `json:"canPublish,omitempty"`
	CanSubscribe         *bool    `json:"canSubscribe,omitempty"`
	CanPublishData       *bool    `json:"canPublishData,omitempty"`
	CanPublishSources    []string `json:"canPublishSources,omitempty"`
	CanUpdateOwnMetadata *bool    `json:"canUpdateOwnMetadata,omitempty"`
	Hidden               bool     `json:"hidden,omitempty"`
}

// sipGrant lets a token manage LiveKit SIP's trunks and dispatch rules.
type sipGrant struct {
	Admin bool `json:"admin,omitempty"`
	Call  bool `json:"call,omitempty"`
}

type claims struct {
	josejwt.Claims
	Name       string            `json:"name,omitempty"`
	Metadata   string            `json:"metadata,omitempty"`
	Attributes map[string]string `json:"attributes,omitempty"`
	Video      *Grant            `json:"video,omitempty"`
	SIP        *sipGrant         `json:"sip,omitempty"`
	SHA256     string            `json:"sha256,omitempty"`
}

// The sources a participant may publish, as LiveKit names them.
const (
	SourceCamera      = "camera"
	SourceMicrophone  = "microphone"
	SourceScreen      = "screen_share"
	SourceScreenAudio = "screen_share_audio"
)

// TokenRequest is what a participant's token says.
type TokenRequest struct {
	Identity   string
	Name       string
	Metadata   string
	Attributes map[string]string
	Grant      Grant
	TTL        time.Duration
}

func (s *SFU) sign(c claims) (string, error) {
	if s.Key == "" || len(s.Secret) < 32 {
		return "", ErrSFUOff
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.HS256, Key: []byte(s.Secret)}, (&jose.SignerOptions{}).WithType("JWT"))
	if err != nil {
		return "", err
	}
	return josejwt.Signed(signer).Claims(c).Serialize()
}

// Token makes a token a browser joins a room with.
func (s *SFU) Token(req TokenRequest) (string, time.Time, error) {
	now := s.now()
	exp := now.Add(req.TTL)
	g := req.Grant
	tok, err := s.sign(claims{
		Claims: josejwt.Claims{Issuer: s.Key, Subject: req.Identity, ID: req.Identity,
			NotBefore: josejwt.NewNumericDate(now.Add(-10 * time.Second)), Expiry: josejwt.NewNumericDate(exp)},
		Name: req.Name, Metadata: req.Metadata, Attributes: req.Attributes, Video: &g,
	})
	return tok, exp, err
}

// serverToken is a short token for one call of the server API.
func (s *SFU) serverToken(g Grant, sip bool) (string, error) {
	now := s.now()
	c := claims{
		Claims: josejwt.Claims{Issuer: s.Key, Subject: "neopbx-server",
			NotBefore: josejwt.NewNumericDate(now.Add(-10 * time.Second)), Expiry: josejwt.NewNumericDate(now.Add(time.Minute))},
		Video: &g,
	}
	if sip {
		c.SIP = &sipGrant{Admin: true, Call: true}
	}
	return s.sign(c)
}

// twirp calls a method of LiveKit's server API.
func (s *SFU) twirp(ctx context.Context, service, method string, g Grant, sip bool, in, out any) error {
	tok, err := s.serverToken(g, sip)
	if err != nil {
		return err
	}
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(s.URL, "/")+"/twirp/livekit."+service+"/"+method, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := s.client().Do(req)
	if err != nil {
		return fmt.Errorf("%w: %s: %v", ErrSFUUnavailable, method, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Code string `json:"code"`
			Msg  string `json:"msg"`
		}
		_ = json.Unmarshal(data, &e)
		if e.Code == "not_found" {
			return fmt.Errorf("%w: %s: %s", errSFUNotFound, method, e.Msg)
		}
		return fmt.Errorf("%w: %s: %d %s %s", ErrSFU, method, resp.StatusCode, e.Code, e.Msg)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%w: %s: %v", ErrSFU, method, err)
	}
	return nil
}

var errSFUNotFound = errors.New("meetings: not found in the SFU")

// Health asks LiveKit whether it serves.
func (s *SFU) Health(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(s.URL, "/")+"/", nil)
	if err != nil {
		return err
	}
	resp, err := s.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: status %d", ErrSFU, resp.StatusCode)
	}
	return nil
}

// RoomOptions are the settings a room is made with.
type RoomOptions struct {
	MaxParticipants int
	// EmptyTimeout closes a room nobody joined after that many seconds;
	// DepartureTimeout one everybody left.
	EmptyTimeout, DepartureTimeout int
}

// CreateRoom makes a room, or returns the one that exists by that name.
func (s *SFU) CreateRoom(ctx context.Context, name string, o RoomOptions) error {
	return s.twirp(ctx, "RoomService", "CreateRoom", Grant{RoomCreate: true}, false, map[string]any{
		"name": name, "max_participants": o.MaxParticipants, "empty_timeout": o.EmptyTimeout, "departure_timeout": o.DepartureTimeout,
	}, nil)
}

// DeleteRoom closes a room and disconnects everybody in it.
func (s *SFU) DeleteRoom(ctx context.Context, name string) error {
	err := s.twirp(ctx, "RoomService", "DeleteRoom", Grant{RoomCreate: true}, false, map[string]any{"room": name}, nil)
	if errors.Is(err, errSFUNotFound) {
		return nil
	}
	return err
}

// Track is a published track of a participant in the SFU.
type Track struct {
	SID    string `json:"sid"`
	Source string `json:"source"`
	Muted  bool   `json:"muted"`
}

// RoomParticipant is a participant as the SFU reports it.
type RoomParticipant struct {
	SID        string            `json:"sid"`
	Identity   string            `json:"identity"`
	Name       string            `json:"name"`
	Kind       string            `json:"kind"`
	Attributes map[string]string `json:"attributes"`
	Tracks     []Track           `json:"tracks"`
}

// ParticipantID is the meeting participant behind an SFU participant: a
// browser's identity is participant-<id>, a caller through LiveKit SIP
// carries the id in the attribute neopbx.participant.
func (p RoomParticipant) ParticipantID() string {
	if v := p.Attributes[AttributeParticipant]; v != "" {
		return v
	}
	return strings.TrimPrefix(p.Identity, IdentityPrefix)
}

// IdentityPrefix starts the SFU identity of a browser participant.
const IdentityPrefix = "participant-"

// AttributeParticipant names the attribute that holds the participant's
// id for callers through LiveKit SIP.
const AttributeParticipant = "neopbx.participant"

// AttributeSpotlight marks the one participant everybody sees large.
const AttributeSpotlight = "neopbx.spotlight"

// sources maps LiveKit's source names in the JSON API (an enum) to ours.
var sources = map[string]string{"CAMERA": SourceCamera, "MICROPHONE": SourceMicrophone, "SCREEN_SHARE": SourceScreen, "SCREEN_SHARE_AUDIO": SourceScreenAudio}

func (t *Track) normalise() {
	if s, ok := sources[t.Source]; ok {
		t.Source = s
	}
}

// ListParticipants lists the participants of a room.
func (s *SFU) ListParticipants(ctx context.Context, room string) ([]RoomParticipant, error) {
	var out struct {
		Participants []RoomParticipant `json:"participants"`
	}
	err := s.twirp(ctx, "RoomService", "ListParticipants", Grant{RoomAdmin: true, Room: room}, false, map[string]any{"room": room}, &out)
	if errors.Is(err, errSFUNotFound) {
		return nil, nil
	}
	for i := range out.Participants {
		for j := range out.Participants[i].Tracks {
			out.Participants[i].Tracks[j].normalise()
		}
	}
	return out.Participants, err
}

// RemoveParticipant disconnects a participant; with token revocation on
// in LiveKit's configuration its tokens stop working too.
func (s *SFU) RemoveParticipant(ctx context.Context, room, identity string) error {
	err := s.twirp(ctx, "RoomService", "RemoveParticipant", Grant{RoomAdmin: true, Room: room}, false,
		map[string]any{"room": room, "identity": identity}, nil)
	if errors.Is(err, errSFUNotFound) {
		return nil
	}
	return err
}

// MuteTrack mutes a published track; one that is gone sends nothing.
func (s *SFU) MuteTrack(ctx context.Context, room, identity, trackSID string) error {
	err := s.twirp(ctx, "RoomService", "MutePublishedTrack", Grant{RoomAdmin: true, Room: room}, false,
		map[string]any{"room": room, "identity": identity, "track_sid": trackSID, "muted": true}, nil)
	if errors.Is(err, errSFUNotFound) {
		return nil
	}
	return err
}

// Permission is what a participant in the room may do now.
type Permission struct {
	CanPublish        bool     `json:"can_publish"`
	CanSubscribe      bool     `json:"can_subscribe"`
	CanPublishData    bool     `json:"can_publish_data"`
	CanPublishSources []string `json:"can_publish_sources"`
}

// UpdateParticipant changes a participant's rights and attributes while it
// is in the room.
func (s *SFU) UpdateParticipant(ctx context.Context, room, identity string, perm *Permission, attributes map[string]string) error {
	body := map[string]any{"room": room, "identity": identity}
	if perm != nil {
		srcs := make([]string, 0, len(perm.CanPublishSources))
		for _, src := range perm.CanPublishSources {
			srcs = append(srcs, strings.ToUpper(src))
		}
		body["permission"] = map[string]any{"can_publish": perm.CanPublish, "can_subscribe": perm.CanSubscribe,
			"can_publish_data": perm.CanPublishData, "can_publish_sources": srcs}
	}
	if attributes != nil {
		body["attributes"] = attributes
	}
	err := s.twirp(ctx, "RoomService", "UpdateParticipant", Grant{RoomAdmin: true, Room: room}, false, body, nil)
	if errors.Is(err, errSFUNotFound) {
		return nil
	}
	return err
}

// SendData sends a message on a topic to everybody in a room, or only to the
// identities named, through the SFU's data channel.
func (s *SFU) SendData(ctx context.Context, room, topic string, data []byte, to ...string) error {
	body := map[string]any{"room": room, "data": base64.StdEncoding.EncodeToString(data), "kind": "RELIABLE", "topic": topic}
	if len(to) > 0 {
		body["destination_identities"] = to
	}
	err := s.twirp(ctx, "RoomService", "SendData", Grant{RoomAdmin: true, Room: room}, false, body, nil)
	if errors.Is(err, errSFUNotFound) {
		return nil
	}
	return err
}

// StartRecording starts a room composite egress into a file of the
// egress's output folder and returns its id.
func (s *SFU) StartRecording(ctx context.Context, room, filepath string, audioOnly bool) (string, error) {
	var out struct {
		EgressID string `json:"egress_id"`
		Alt      string `json:"egressId"`
	}
	body := map[string]any{
		"room_name":  room,
		"layout":     "grid",
		"audio_only": audioOnly,
		"file_outputs": []map[string]any{{
			"file_type": "MP4",
			"filepath":  filepath,
		}},
	}
	if audioOnly {
		body["file_outputs"] = []map[string]any{{"file_type": "OGG", "filepath": filepath}}
	}
	if err := s.twirp(ctx, "Egress", "StartRoomCompositeEgress", Grant{RoomRecord: true, Room: room}, false, body, &out); err != nil {
		return "", err
	}
	if out.EgressID == "" {
		out.EgressID = out.Alt
	}
	return out.EgressID, nil
}

// StopRecording stops an egress.
func (s *SFU) StopRecording(ctx context.Context, egressID string) error {
	err := s.twirp(ctx, "Egress", "StopEgress", Grant{RoomRecord: true}, false, map[string]any{"egress_id": egressID}, nil)
	if errors.Is(err, errSFUNotFound) {
		return nil
	}
	return err
}

// SIPReady asks LiveKit for its SIP trunks, which it keeps on the bus:
// an error says LiveKit or the bus does not answer.
func (s *SFU) SIPReady(ctx context.Context) error {
	var trunks struct{}
	return s.twirp(ctx, "SIP", "ListSIPInboundTrunk", Grant{}, true, map[string]any{}, &trunks)
}

// EnsureSIP makes LiveKit SIP take calls from Asterisk: one inbound trunk
// that accepts only Asterisk's address and passes the participant header
// on as an attribute, and one dispatch rule that puts a call to
// sip:<room>@... into that room. It leaves rules it finds alone.
func (s *SFU) EnsureSIP(ctx context.Context, asteriskAddress string) error {
	var trunks struct {
		Items []struct {
			ID   string `json:"sip_trunk_id"`
			Name string `json:"name"`
		} `json:"items"`
	}
	if err := s.twirp(ctx, "SIP", "ListSIPInboundTrunk", Grant{}, true, map[string]any{}, &trunks); err != nil {
		return err
	}
	trunkID := ""
	for _, t := range trunks.Items {
		if t.Name == sipTrunkName {
			trunkID = t.ID
		}
	}
	if trunkID == "" {
		var out struct {
			ID string `json:"sip_trunk_id"`
		}
		err := s.twirp(ctx, "SIP", "CreateSIPInboundTrunk", Grant{}, true, map[string]any{"trunk": map[string]any{
			"name":                  sipTrunkName,
			"allowed_addresses":     []string{asteriskAddress},
			"headers_to_attributes": map[string]string{SIPHeaderParticipant: AttributeParticipant},
		}}, &out)
		if err != nil {
			return err
		}
		trunkID = out.ID
	}
	var rules struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	if err := s.twirp(ctx, "SIP", "ListSIPDispatchRule", Grant{}, true, map[string]any{}, &rules); err != nil {
		return err
	}
	for _, r := range rules.Items {
		if r.Name == sipRuleName {
			return nil
		}
	}
	return s.twirp(ctx, "SIP", "CreateSIPDispatchRule", Grant{}, true, map[string]any{"dispatch_rule": map[string]any{
		"name":      sipRuleName,
		"trunk_ids": []string{trunkID},
		"rule":      map[string]any{"dispatch_rule_callee": map[string]any{"room_prefix": "", "randomize": false}},
	}}, nil)
}

const (
	sipTrunkName = "neopbx-asterisk"
	sipRuleName  = "neopbx-meetings"
	// SIPHeaderParticipant carries the participant's id from Asterisk to
	// LiveKit SIP.
	SIPHeaderParticipant = "X-NeoPBX-Participant"
)

// Event is a webhook event of LiveKit.
type Event struct {
	Event string `json:"event"`
	Room  *struct {
		Name string `json:"name"`
	} `json:"room"`
	Participant *RoomParticipant `json:"participant"`
	EgressInfo  *EgressInfo      `json:"egressInfo"`
	ID          string           `json:"id"`
	CreatedAt   json.Number      `json:"createdAt"`
}

// EgressInfo is what LiveKit reports about a recording.
type EgressInfo struct {
	EgressID string `json:"egressId"`
	RoomName string `json:"roomName"`
	Status   string `json:"status"`
	Error    string `json:"error"`
	File     *struct {
		Filename string      `json:"filename"`
		Size     json.Number `json:"size"`
		Duration json.Number `json:"duration"`
	} `json:"file"`
	FileResults []struct {
		Filename string      `json:"filename"`
		Size     json.Number `json:"size"`
		Duration json.Number `json:"duration"`
	} `json:"fileResults"`
}

// ErrWebhook is a webhook whose signature does not hold.
var ErrWebhook = errors.New("meetings: the SFU event is not signed by the SFU")

// ReadEvent checks a webhook's signature (a token of LiveKit's key with
// the SHA-256 of the body) and reads the event.
func (s *SFU) ReadEvent(body []byte, authorization string) (*Event, error) {
	tok := strings.TrimSpace(strings.TrimPrefix(authorization, "Bearer "))
	if tok == "" || s.Secret == "" {
		return nil, ErrWebhook
	}
	parsed, err := josejwt.ParseSigned(tok, []jose.SignatureAlgorithm{jose.HS256})
	if err != nil {
		return nil, ErrWebhook
	}
	var c claims
	if err := parsed.Claims([]byte(s.Secret), &c); err != nil {
		return nil, ErrWebhook
	}
	if err := c.Claims.ValidateWithLeeway(josejwt.Expected{Issuer: s.Key, Time: s.now()}, time.Minute); err != nil {
		return nil, ErrWebhook
	}
	sum := sha256.Sum256(body)
	want := base64.StdEncoding.EncodeToString(sum[:])
	if subtle.ConstantTimeCompare([]byte(c.SHA256), []byte(want)) != 1 {
		return nil, ErrWebhook
	}
	var ev Event
	if err := json.Unmarshal(body, &ev); err != nil {
		return nil, ErrWebhook
	}
	if ev.Participant != nil {
		for j := range ev.Participant.Tracks {
			ev.Participant.Tracks[j].normalise()
		}
	}
	return &ev, nil
}
