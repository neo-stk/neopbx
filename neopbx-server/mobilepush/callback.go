package mobilepush

import "time"

// The app of a phone at a blocked address reads one item there and answers one
// call: that of a wake for the emergency service calling back. The wake's
// handle is random and only the phone it went to knows it.

// callBackKept is how long a wake for a call back is remembered: longer than
// it rings, so that the app also reads there that the call is over.
const callBackKept = time.Hour

// callBackWake is a wake for a call that may be the emergency service calling
// back.
type callBackWake struct {
	device     int64
	call       string
	session    int64
	appSession string
	at         time.Time
}

func (s *Service) noteCallBack(t token, handle, call string) {
	w := callBackWake{device: t.device, call: call, session: t.session.Int64, appSession: t.appSession.String, at: s.now()}
	if t.kept != nil {
		w.session, w.appSession = t.kept.Session, t.kept.AppSession
	}
	s.callBackMu.Lock()
	defer s.callBackMu.Unlock()
	for h, old := range s.callBacks {
		if w.at.Sub(old.at) > callBackKept {
			delete(s.callBacks, h)
		}
	}
	if s.callBacks == nil {
		s.callBacks = map[string]callBackWake{}
	}
	s.callBacks[handle] = w
}

// ForCallBack reports whether the handle is of a wake that told the device of
// the emergency service calling back.
func (s *Service) ForCallBack(device int64, handle string) bool {
	if s == nil {
		return false
	}
	s.callBackMu.Lock()
	defer s.callBackMu.Unlock()
	w, ok := s.callBacks[handle]
	return ok && w.device == device && s.now().Sub(w.at) <= callBackKept
}

// WokenByCallBack reports whether the call woke the app of a sign-in because
// the emergency service may be calling back.
func (s *Service) WokenByCallBack(call string, session int64, appSession string) bool {
	if s == nil {
		return false
	}
	s.callBackMu.Lock()
	defer s.callBackMu.Unlock()
	for _, w := range s.callBacks {
		if w.call == call && s.now().Sub(w.at) <= callBackKept &&
			(appSession != "" && w.appSession == appSession || session != 0 && w.session == session) {
			return true
		}
	}
	return false
}
