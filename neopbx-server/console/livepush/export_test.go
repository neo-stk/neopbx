package livepush

import "github.com/neo-stk/neopbx/neopbx-server/console/access"

// AddForTest adds a socket that sends with send and holds these grants
// and this extension.
func (s *Service) AddForTest(send func([]byte), g *access.Grants, extension string) {
	s.add(&client{send: send, grants: g, extension: extension})
}
