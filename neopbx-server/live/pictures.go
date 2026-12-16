package live

import "github.com/neodeskapp/neopbx/neopbx-server/events"

// TypePicturesChanged says a profile picture was set, changed or removed.
// It names nobody: an app reads GET /api/users/avatars again, which lists
// only the people the reader sees (#1102).
const TypePicturesChanged = "pictures.changed"

// PublishPicturesChanged tells the sockets aud reaches that a picture
// changed.
func PublishPicturesChanged(bus *events.Bus, aud Audience) {
	publish(bus, &Message{Type: TypePicturesChanged, Audience: aud})
}
