package voicemail

import (
	"context"
	"errors"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Files writes messages and greetings into a media folder without a
// running service: the sample data of devseed, and later an importer.
type Files struct{ s *Service }

// NewFiles works on the voicemail folder of mediaDir.
func NewFiles(mediaDir string) (*Files, error) {
	if mediaDir == "" {
		return nil, errors.New("voicemail: a media folder is required")
	}
	return &Files{s: &Service{o: Options{MediaDir: mediaDir}}}, nil
}

// SeedMessage is a message to store as if a caller had left it.
type SeedMessage struct {
	CallerNumber, CallerName string
	CallerExtensionID        *int64
	ReceivedAt               time.Time
	WAV                      []byte
	Heard                    bool
}

// PutMessage writes a message's file and its row in the transaction.
func (f *Files) PutMessage(ctx context.Context, tx *store.Tx, b Box, sm SeedMessage) (int64, error) {
	d, ok := wavDuration(sm.WAV)
	if !ok {
		return 0, errors.New("voicemail: the message is no PCM WAV file")
	}
	m := Message{BoxID: b.ID, CallerNumber: sm.CallerNumber, CallerName: sm.CallerName, CallerExtensionID: sm.CallerExtensionID,
		ReceivedAt: httpx.TimeOf(sm.ReceivedAt), DurationMS: d.Milliseconds(), SizeBytes: int64(len(sm.WAV))}
	m.file = Folder + "/messages/" + idText(b.ID) + "/" + randomToken(12) + ".wav"
	if err := f.s.writeFile(m.file, sm.WAV); err != nil {
		return 0, err
	}
	id, err := insertMessage(ctx, tx, m)
	if err != nil {
		f.s.removeFile(m.file)
		return 0, err
	}
	if sm.Heard {
		if err := setHeard(ctx, tx, id, true, 0, sm.ReceivedAt.Add(time.Hour)); err != nil {
			return 0, err
		}
	}
	return id, nil
}

// WriteGreeting writes a converted greeting's files (WriteGreetingFiles).
func (f *Files) WriteGreeting(c media.Converted, original []byte) (string, error) {
	return f.s.writeGreeting(greetingsFolder, c, original)
}

// SetPINHash stores a PIN's hash (PINs.Hash) for a box.
func SetPINHash(ctx context.Context, q store.Querier, boxID int64, hash string, now time.Time) error {
	return setPIN(ctx, q, boxID, hash, now)
}
