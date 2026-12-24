package ari

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// The JSON shapes of ARI's data models, as far as NeoPBX reads them.

type wireCallerID struct {
	Name   string `json:"name"`
	Number string `json:"number"`
}

type wireDialplan struct {
	Context  string `json:"context"`
	Exten    string `json:"exten"`
	Priority int    `json:"priority"`
}

type wireChannel struct {
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	State        string       `json:"state"`
	Caller       wireCallerID `json:"caller"`
	Connected    wireCallerID `json:"connected"`
	Dialplan     wireDialplan `json:"dialplan"`
	CreationTime string       `json:"creationtime"`
	Language     string       `json:"language"`
}

func (w *wireChannel) model() asterisk.Channel {
	if w == nil {
		return asterisk.Channel{}
	}
	return asterisk.Channel{
		ID:        asterisk.ChannelID(w.ID),
		Name:      w.Name,
		State:     asterisk.ChannelState(w.State),
		Caller:    asterisk.Party{Name: w.Caller.Name, Number: w.Caller.Number},
		Connected: asterisk.Party{Name: w.Connected.Name, Number: w.Connected.Number},
		Dialplan:  asterisk.DialplanLocation{Context: w.Dialplan.Context, Extension: w.Dialplan.Exten, Priority: w.Dialplan.Priority},
		Language:  w.Language,
		CreatedAt: parseTime(w.CreationTime),
	}
}

type wireBridge struct {
	ID         string   `json:"id"`
	BridgeType string   `json:"bridge_type"`
	Name       string   `json:"name"`
	Channels   []string `json:"channels"`
}

func (w *wireBridge) model() asterisk.Bridge {
	if w == nil {
		return asterisk.Bridge{}
	}
	b := asterisk.Bridge{ID: asterisk.BridgeID(w.ID), Type: asterisk.BridgeType(w.BridgeType), Name: w.Name}
	for _, c := range w.Channels {
		b.Channels = append(b.Channels, asterisk.ChannelID(c))
	}
	return b
}

type wirePlayback struct {
	ID        string `json:"id"`
	MediaURI  string `json:"media_uri"`
	TargetURI string `json:"target_uri"`
	State     string `json:"state"`
}

func (w *wirePlayback) model() asterisk.Playback {
	if w == nil {
		return asterisk.Playback{}
	}
	return asterisk.Playback{ID: asterisk.PlaybackID(w.ID), MediaURI: w.MediaURI, Target: w.TargetURI, State: asterisk.PlaybackState(w.State)}
}

type wireRecording struct {
	Name      string `json:"name"`
	Format    string `json:"format"`
	TargetURI string `json:"target_uri"`
	State     string `json:"state"`
	Duration  int    `json:"duration"`
	Cause     string `json:"cause"`
}

func (w *wireRecording) model() asterisk.Recording {
	if w == nil {
		return asterisk.Recording{}
	}
	return asterisk.Recording{
		Name: w.Name, Format: w.Format, Target: w.TargetURI,
		State: asterisk.RecordingState(w.State), Duration: time.Duration(w.Duration) * time.Second, Cause: w.Cause,
	}
}

type wireEndpoint struct {
	Technology string   `json:"technology"`
	Resource   string   `json:"resource"`
	State      string   `json:"state"`
	ChannelIDs []string `json:"channel_ids"`
}

func (w *wireEndpoint) model() asterisk.Endpoint {
	if w == nil {
		return asterisk.Endpoint{}
	}
	e := asterisk.Endpoint{Tech: w.Technology, Resource: w.Resource, State: asterisk.EndpointState(w.State)}
	if e.State == "" {
		e.State = asterisk.EndpointUnknown
	}
	for _, c := range w.ChannelIDs {
		e.Channels = append(e.Channels, asterisk.ChannelID(c))
	}
	return e
}

type wireContact struct {
	URI           string `json:"uri"`
	ContactStatus string `json:"contact_status"`
	AOR           string `json:"aor"`
	RoundtripUsec string `json:"roundtrip_usec"`
}

type wireDeviceState struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

type wireApplication struct {
	Name       string   `json:"name"`
	ChannelIDs []string `json:"channel_ids"`
	BridgeIDs  []string `json:"bridge_ids"`
}

// wireEvent holds every field of the events NeoPBX reads.
type wireEvent struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	// Application is the application the event was sent to.
	Application string `json:"application"`

	Channel        *wireChannel `json:"channel"`
	Args           []string     `json:"args"`
	ReplaceChannel *wireChannel `json:"replace_channel"`

	Cause    *int   `json:"cause"`
	CauseTxt string `json:"cause_txt"`
	SIPCause int    `json:"tech_cause"`
	Soft     bool   `json:"soft"`

	Digit      string `json:"digit"`
	DurationMS int    `json:"duration_ms"`
	// Duration is the talk time of ChannelTalkingFinished, in
	// milliseconds.
	Duration   int    `json:"duration"`
	MusicClass string `json:"musicclass"`
	Variable   string `json:"variable"`
	Value      string `json:"value"`

	Playback    *wirePlayback    `json:"playback"`
	Recording   *wireRecording   `json:"recording"`
	Bridge      *wireBridge      `json:"bridge"`
	Endpoint    *wireEndpoint    `json:"endpoint"`
	ContactInfo *wireContact     `json:"contact_info"`
	DeviceState *wireDeviceState `json:"device_state"`
	Message     *struct {
		Body string `json:"body"`
	} `json:"message"`

	State      string        `json:"state"`
	ReferTo    *wireReferTo  `json:"refer_to"`
	ReferredBy *wireReferrer `json:"referred_by"`

	Caller     *wireChannel `json:"caller"`
	Peer       *wireChannel `json:"peer"`
	DialStatus string       `json:"dialstatus"`
	DialString string       `json:"dialstring"`
	Forward    string       `json:"forward"`
}

// The parts of ChannelTransfer (Asterisk 22.3 and later).
type wireReferTo struct {
	RequestedDestination struct {
		ProtocolID  string `json:"protocol_id"`
		Destination string `json:"destination"`
		Params      []struct {
			Name  string `json:"parameter_name"`
			Value string `json:"parameter_value"`
		} `json:"additional_protocol_params"`
	} `json:"requested_destination"`
	DestinationChannel *wireChannel `json:"destination_channel"`
	ConnectedChannel   *wireChannel `json:"connected_channel"`
}

type wireReferrer struct {
	SourceChannel    *wireChannel `json:"source_channel"`
	ConnectedChannel *wireChannel `json:"connected_channel"`
}

func optChannel(w *wireChannel) *asterisk.Channel {
	if w == nil {
		return nil
	}
	c := w.model()
	return &c
}

// decodeEvent turns one WebSocket message into an event. It returns nil
// and no error for event types NeoPBX does not use.
func decodeEvent(data []byte) (asterisk.Event, error) {
	var w wireEvent
	if err := json.Unmarshal(data, &w); err != nil {
		return nil, fmt.Errorf("ari: event: %w", err)
	}
	at := asterisk.At{At: parseTime(w.Timestamp)}
	cause := asterisk.Cause(0)
	if w.Cause != nil {
		cause = asterisk.Cause(*w.Cause)
	}
	switch w.Type {
	case "StasisStart":
		ev := asterisk.StasisStart{At: at, Channel: w.Channel.model(), Args: w.Args}
		if ev.Args == nil {
			ev.Args = []string{}
		}
		if w.ReplaceChannel != nil {
			r := w.ReplaceChannel.model()
			ev.Replaced = &r
		}
		return ev, nil
	case "StasisEnd":
		return asterisk.StasisEnd{At: at, Channel: w.Channel.model()}, nil
	case "ChannelStateChange":
		return asterisk.ChannelStateChange{At: at, Channel: w.Channel.model()}, nil
	case "ChannelHangupRequest":
		return asterisk.ChannelHangupRequest{At: at, Channel: w.Channel.model(), Cause: cause, SIPCause: w.SIPCause, Soft: w.Soft}, nil
	case "ChannelDestroyed":
		return asterisk.ChannelDestroyed{At: at, Channel: w.Channel.model(), Cause: cause, CauseText: w.CauseTxt, SIPCause: w.SIPCause}, nil
	case "ChannelDtmfReceived":
		return asterisk.ChannelDTMF{At: at, Channel: w.Channel.model(), Digit: w.Digit, Duration: time.Duration(w.DurationMS) * time.Millisecond}, nil
	case "ChannelHold":
		return asterisk.ChannelHold{At: at, Channel: w.Channel.model(), MusicClass: w.MusicClass}, nil
	case "ChannelUnhold":
		return asterisk.ChannelUnhold{At: at, Channel: w.Channel.model()}, nil
	case "ChannelTalkingStarted":
		return asterisk.ChannelTalkingStarted{At: at, Channel: w.Channel.model()}, nil
	case "ChannelTalkingFinished":
		return asterisk.ChannelTalkingFinished{At: at, Channel: w.Channel.model(), Duration: time.Duration(w.Duration) * time.Millisecond}, nil
	case "ChannelVarset":
		ev := asterisk.ChannelVarset{At: at, Variable: w.Variable, Value: w.Value}
		if w.Channel != nil {
			ch := w.Channel.model()
			ev.Channel = &ch
		}
		return ev, nil
	case "PlaybackStarted":
		return asterisk.PlaybackStarted{At: at, Playback: w.Playback.model()}, nil
	case "PlaybackFinished":
		return asterisk.PlaybackFinished{At: at, Playback: w.Playback.model()}, nil
	case "RecordingStarted":
		return asterisk.RecordingStarted{At: at, Recording: w.Recording.model()}, nil
	case "RecordingFinished":
		return asterisk.RecordingFinished{At: at, Recording: w.Recording.model()}, nil
	case "RecordingFailed":
		return asterisk.RecordingFailed{At: at, Recording: w.Recording.model()}, nil
	case "ChannelEnteredBridge":
		return asterisk.ChannelEnteredBridge{At: at, Bridge: w.Bridge.model(), Channel: w.Channel.model()}, nil
	case "ChannelLeftBridge":
		return asterisk.ChannelLeftBridge{At: at, Bridge: w.Bridge.model(), Channel: w.Channel.model()}, nil
	case "BridgeDestroyed":
		return asterisk.BridgeDestroyed{At: at, Bridge: w.Bridge.model()}, nil
	case "EndpointStateChange":
		return asterisk.EndpointStateChange{At: at, Endpoint: w.Endpoint.model()}, nil
	case "ContactStatusChange":
		ev := asterisk.ContactStatusChange{At: at, Endpoint: w.Endpoint.model()}
		if w.ContactInfo != nil {
			ev.Contact = asterisk.Contact{URI: w.ContactInfo.URI, AOR: w.ContactInfo.AOR, Status: asterisk.ContactStatus(w.ContactInfo.ContactStatus)}
			if us, err := strconv.ParseFloat(w.ContactInfo.RoundtripUsec, 64); err == nil {
				ev.Contact.RoundTrip = time.Duration(us * float64(time.Microsecond))
			}
		}
		return ev, nil
	case "Dial":
		ev := asterisk.Dial{At: at, Peer: w.Peer.model(), Status: asterisk.DialStatus(w.DialStatus), DialString: w.DialString, Forward: w.Forward}
		if w.Caller != nil {
			c := w.Caller.model()
			ev.Caller = &c
		}
		return ev, nil
	case "TextMessageReceived":
		ev := asterisk.TextMessage{At: at}
		if w.Endpoint != nil {
			ev.Endpoint = w.Endpoint.Resource
		}
		if w.Message != nil {
			ev.Body = w.Message.Body
		}
		return ev, nil
	case "DeviceStateChanged":
		ev := asterisk.DeviceStateChanged{At: at}
		if w.DeviceState != nil {
			ev.Name = strings.TrimPrefix(w.DeviceState.Name, "Stasis:")
			ev.State = asterisk.DeviceState(w.DeviceState.State)
		}
		return ev, nil
	case "ApplicationReplaced":
		if strings.HasSuffix(w.Application, holderSuffix) {
			// The client's own application says whether it was replaced
			return nil, nil
		}
		return asterisk.ApplicationReplaced{At: at}, nil
	case "ChannelTransfer":
		ev := asterisk.ChannelTransfer{At: at, State: w.State}
		if w.ReferredBy != nil {
			ev.Channel = w.ReferredBy.SourceChannel.model()
			ev.Peer = optChannel(w.ReferredBy.ConnectedChannel)
		}
		if w.ReferTo != nil {
			d := w.ReferTo.RequestedDestination
			ev.Destination, ev.ReplacesCallID = d.Destination, d.ProtocolID
			for _, p := range d.Params {
				if ev.Params == nil {
					ev.Params = map[string]string{}
				}
				ev.Params[p.Name] = p.Value
			}
			ev.Replaced = optChannel(w.ReferTo.DestinationChannel)
			ev.ReplacedPeer = optChannel(w.ReferTo.ConnectedChannel)
		}
		return ev, nil
	}
	return nil, nil
}

// parseTime reads ARI's timestamps ("2026-12-05T10:00:00.123+0000") and
// returns them in UTC. An unreadable or empty value gives the zero time.
func parseTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	for _, layout := range []string{"2006-01-02T15:04:05.000-0700", "2006-01-02T15:04:05-0700", time.RFC3339Nano} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}
