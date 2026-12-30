package meetings

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/meetings"
)

// What people in a meeting do besides talking: files in the chat, questions
// and polls (docs/meetings.md). Each request carries the participant's key.
func registerRoom(h *handlers) {
	r := h.d.Router
	r.Post("/api/meet/{link}/files", h.sendFile, kit.TakesUpload("multipart/form-data"))
	r.Get("/api/meet/{link}/files/{file}", h.openFile)
	r.Get("/api/meet/{link}/questions", h.questions)
	r.Post("/api/meet/{link}/questions", h.ask)
	r.Post("/api/meet/{link}/questions/{question}/actions", h.questionAction)
	r.Get("/api/meet/{link}/polls", h.polls)
	r.Post("/api/meet/{link}/polls", h.startPoll)
	r.Post("/api/meet/{link}/polls/{poll}/votes", h.vote)
	r.Post("/api/meet/{link}/polls/{poll}/actions", h.pollAction)
}

// FileCheck checks the files of meetings as the chat checks a visitor's.
func FileCheck(s *chat.Service) meetings.FileCheck {
	return func(ctx context.Context, name string, data []byte) (string, string, error) {
		name, mediaType, err := s.CheckForeign(ctx, name, data)
		switch {
		case errors.Is(err, chat.ErrFileType):
			err = meetings.ErrFileType
		case errors.Is(err, chat.ErrFileInfected):
			err = meetings.ErrFileInfected
		case errors.Is(err, chat.ErrScanFailed):
			err = meetings.ErrFileUnchecked
		}
		return name, mediaType, err
	}
}

func (h *handlers) sendFile(w http.ResponseWriter, r *http.Request) {
	m, p, ok := h.attend(w, r)
	if !ok {
		return
	}
	name, data, done, ok := h.takeFile(w, r, h.svc.MayWrite(m, p))
	if !ok {
		return
	}
	defer done()
	msg, err := h.svc.SendFile(r.Context(), m, p, kit.ClientIP(r), name, data)
	if err != nil {
		fail(w, r, "send a file", err)
		return
	}
	kit.Created(w, r, msg)
}

// takeFile reads the form's file, unless refused says that this participant
// may not send one: that and its size come first, so that a refused file is not
// read. done gives back its place among the uploads (meetings.UploadSlot).
func (h *handlers) takeFile(w http.ResponseWriter, r *http.Request, refused error) (name string, data []byte, done func(), ok bool) {
	if refused != nil {
		fail(w, r, "", refused)
		return
	}
	if r.ContentLength > meetings.MaxFile+64<<10 {
		fail(w, r, "", meetings.ErrFileTooLarge)
		return
	}
	done, err := h.svc.UploadSlot(r.Context())
	if err != nil {
		return
	}
	// A large file may take longer than the pipeline's 30 seconds
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(10 * time.Minute))
	if name, data, err = filePart(r); err != nil {
		done()
		fail(w, r, "", err)
		return
	}
	return name, data, done, true
}

// filePart reads the form's file.
func filePart(r *http.Request) (string, []byte, error) {
	form, err := r.MultipartReader()
	if err != nil {
		return "", nil, meetings.ErrFileMissing
	}
	for {
		part, err := form.NextPart()
		if err != nil {
			return "", nil, sizeOr(err, meetings.ErrFileMissing)
		}
		if part.FormName() != "file" {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(part, meetings.MaxFile+1))
		if err != nil {
			return "", nil, sizeOr(err, meetings.ErrFileMissing)
		}
		if len(data) > meetings.MaxFile {
			return "", nil, meetings.ErrFileTooLarge
		}
		return part.FileName(), data, nil
	}
}

func sizeOr(err, other error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return meetings.ErrFileTooLarge
	}
	return other
}

func (h *handlers) openFile(w http.ResponseWriter, r *http.Request) {
	m, p, ok := h.attend(w, r)
	if !ok {
		return
	}
	id, ok := routeutil.ID(w, r, "file", "api_errors.chat_file_not_found", "chat_file_not_found")
	if !ok {
		return
	}
	f, data, err := h.svc.OpenFile(r.Context(), m, p, id)
	if err != nil {
		fail(w, r, "open a file", err)
		return
	}
	defer data.Close()
	// Never shown in the page of this server: whoever sent it may be anybody
	w.Header().Set("Content-Type", f.MediaType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	http.ServeContent(w, r, "", time.Time{}, data)
}

func (h *handlers) questions(w http.ResponseWriter, r *http.Request) {
	if m, p, ok := h.attend(w, r); ok {
		h.answerQuestions(w, r, m, p, nil)
	}
}

// answerQuestions answers the list as it is after what was done.
func (h *handlers) answerQuestions(w http.ResponseWriter, r *http.Request, m *meetings.Meeting, p *meetings.Participant, err error) {
	var list []meetings.Question
	if err == nil {
		list, err = h.svc.Questions(r.Context(), m, p)
	}
	if err != nil {
		fail(w, r, "questions", err)
		return
	}
	kit.OK(w, r, kit.Page[meetings.Question]{Items: list, Total: len(list), Limit: len(list), Offset: 0})
}

type askInput struct {
	Body string `json:"body"`
}

func (h *handlers) ask(w http.ResponseWriter, r *http.Request) {
	m, p, ok := h.attend(w, r)
	if !ok {
		return
	}
	var in askInput
	if !kit.Bind(w, r, &in) {
		return
	}
	h.answerQuestions(w, r, m, p, h.svc.Ask(r.Context(), m, p, in.Body))
}

type questionActionInput struct {
	Action string `json:"action"`
	Answer string `json:"answer"`
}

func (h *handlers) questionAction(w http.ResponseWriter, r *http.Request) {
	m, p, ok := h.attend(w, r)
	if !ok {
		return
	}
	id, ok := routeutil.ID(w, r, "question", "api_errors.meeting_question_not_found", "meeting_question_not_found")
	if !ok {
		return
	}
	var in questionActionInput
	if !kit.Bind(w, r, &in) {
		return
	}
	h.answerQuestions(w, r, m, p, h.svc.ActOnQuestion(r.Context(), m, p, id, in.Action, in.Answer))
}

func (h *handlers) polls(w http.ResponseWriter, r *http.Request) {
	if m, p, ok := h.attend(w, r); ok {
		h.answerPolls(w, r, m, p, nil)
	}
}

func (h *handlers) answerPolls(w http.ResponseWriter, r *http.Request, m *meetings.Meeting, p *meetings.Participant, err error) {
	var list []meetings.Poll
	if err == nil {
		list, err = h.svc.Polls(r.Context(), m, p)
	}
	if err != nil {
		fail(w, r, "polls", err)
		return
	}
	kit.OK(w, r, kit.Page[meetings.Poll]{Items: list, Total: len(list), Limit: len(list), Offset: 0})
}

type pollInput struct {
	Question string   `json:"question"`
	Options  []string `json:"options"`
	Several  bool     `json:"several"`
}

func (h *handlers) startPoll(w http.ResponseWriter, r *http.Request) {
	m, p, ok := h.attend(w, r)
	if !ok {
		return
	}
	var in pollInput
	if !kit.Bind(w, r, &in) {
		return
	}
	h.answerPolls(w, r, m, p, h.svc.StartPoll(r.Context(), m, p, kit.ClientIP(r), in.Question, in.Options, in.Several))
}

type voteInput struct {
	Options []int `json:"options"`
}

// poll reads the poll of the path and the body for a request on one.
func (h *handlers) poll(w http.ResponseWriter, r *http.Request, in any) (m *meetings.Meeting, p *meetings.Participant, id int64, ok bool) {
	if m, p, ok = h.attend(w, r); !ok {
		return
	}
	if id, ok = routeutil.ID(w, r, "poll", "api_errors.meeting_poll_not_found", "meeting_poll_not_found"); !ok {
		return
	}
	ok = kit.Bind(w, r, in)
	return
}

func (h *handlers) vote(w http.ResponseWriter, r *http.Request) {
	var in voteInput
	if m, p, id, ok := h.poll(w, r, &in); ok {
		h.answerPolls(w, r, m, p, h.svc.Vote(r.Context(), m, p, id, in.Options))
	}
}

func (h *handlers) pollAction(w http.ResponseWriter, r *http.Request) {
	var in actionInput
	if m, p, id, ok := h.poll(w, r, &in); ok {
		h.answerPolls(w, r, m, p, h.svc.ActOnPoll(r.Context(), m, p, kit.ClientIP(r), id, in.Action))
	}
}
