package sysadmin

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/mailtemplates"
)

// MailTemplateItem is one template in the list.
type MailTemplateItem struct {
	Name string `json:"name"`
	// Subject is the mail's subject in the language, which names it in the
	// list; "" for the texts all mails share.
	Subject string `json:"subject"`
	// Keys counts its texts, Changed the ones changed in the language.
	Keys    int `json:"keys"`
	Changed int `json:"changed"`
}

// MailTemplate is a template's texts in one language.
type MailTemplate struct {
	Name  string             `json:"name"`
	Lang  string             `json:"lang"`
	Texts []MailTemplateText `json:"texts"`
}

// MailTemplateText is one text: the file's, the admin's, its variables.
type MailTemplateText struct {
	Key     string `json:"key"`
	Default string `json:"default"`
	// Text is the changed text, "" when the default applies.
	Text      string   `json:"text"`
	Variables []string `json:"variables"`
}

// MailPreview is a template laid out with sample values.
type MailPreview struct {
	Subject string `json:"subject"`
	Text    string `json:"text"`
	HTML    string `json:"html"`
}

// templateLang is the language of the request's ?lang=, the server's
// default when it names none.
func (h *handlers) templateLang(w http.ResponseWriter, r *http.Request, lang string) (string, bool) {
	if lang == "" {
		lang = h.d.DefaultLanguage()
	}
	if !h.d.I18n.Has(lang) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.language_invalid", "language_invalid")
		return "", false
	}
	return lang, true
}

func (h *handlers) template(w http.ResponseWriter, r *http.Request) (mailtemplates.Template, bool) {
	t, ok := mailtemplates.Find(h.d.I18n, r.PathValue("name"))
	if !ok {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.mail_template_not_found", "mail_template_not_found")
	}
	return t, ok
}

func (h *handlers) templateAnswer(t mailtemplates.Template, lang string, changed map[string]string) MailTemplate {
	out := MailTemplate{Name: t.Name, Lang: lang, Texts: []MailTemplateText{}}
	for _, key := range t.Keys {
		def := mailtemplates.Default(h.d.I18n, lang, key)
		vars := mailtemplates.Variables(def)
		if vars == nil {
			vars = []string{}
		}
		out.Texts = append(out.Texts, MailTemplateText{Key: key, Default: def, Text: changed[key], Variables: vars})
	}
	return out
}

func (h *handlers) listMailTemplates(w http.ResponseWriter, r *http.Request) {
	lang, ok := h.templateLang(w, r, r.URL.Query().Get("lang"))
	if !ok {
		return
	}
	limit, offset, ok := kit.PageParams(w, r, 100, 500)
	if !ok {
		return
	}
	changed, err := mailtemplates.Changed(r.Context(), h.d.Store, lang)
	if err != nil {
		routeutil.Internal(w, r, "mail templates", err)
		return
	}
	all := mailtemplates.Templates(h.d.I18n)
	items := []MailTemplateItem{}
	for i, t := range all {
		if i < offset || len(items) >= limit {
			continue
		}
		n := 0
		for _, k := range t.Keys {
			if _, ok := changed[k]; ok {
				n++
			}
		}
		subject := ""
		for _, k := range t.Keys {
			if t.Name != mailtemplates.Common && strings.HasPrefix(k[strings.LastIndex(k, ".")+1:], "subject") {
				subject = h.d.I18n.T(lang, k, nil)
				break
			}
		}
		items = append(items, MailTemplateItem{Name: t.Name, Subject: subject, Keys: len(t.Keys), Changed: n})
	}
	kit.OK(w, r, kit.Page[MailTemplateItem]{Items: items, Total: len(all), Limit: limit, Offset: offset})
}

func (h *handlers) getMailTemplate(w http.ResponseWriter, r *http.Request) {
	t, ok := h.template(w, r)
	if !ok {
		return
	}
	lang, ok := h.templateLang(w, r, r.URL.Query().Get("lang"))
	if !ok {
		return
	}
	changed, err := mailtemplates.Changed(r.Context(), h.d.Store, lang)
	if err != nil {
		routeutil.Internal(w, r, "mail template", err)
		return
	}
	kit.OK(w, r, h.templateAnswer(t, lang, changed))
}

type templateBody struct {
	Lang  string            `json:"lang"`
	Texts map[string]string `json:"texts"`
}

// failText answers a text that does not check.
func failText(w http.ResponseWriter, r *http.Request, err error) {
	var bad *mailtemplates.ErrText
	if errors.As(err, &bad) {
		switch bad.Reason {
		case "variables":
			vars := ""
			for i, v := range bad.Allowed {
				if i > 0 {
					vars += ", "
				}
				vars += "{" + v + "}"
			}
			if vars == "" {
				routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.mail_template_no_variables", "mail_template_variables")
				return
			}
			kit.FailCode(w, r, http.StatusBadRequest, kit.T(r, "api_errors.mail_template_variables", kit.Vars{"variables": vars}), "mail_template_variables")
		case "link":
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.mail_template_link", "mail_template_link")
		case "too_long":
			kit.FailCode(w, r, http.StatusBadRequest, kit.T(r, "api_errors.mail_template_too_long", kit.Vars{"max": mailtemplates.MaxText}), "mail_template_too_long")
		default:
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.mail_template_key_invalid", "mail_template_key_invalid")
		}
		return
	}
	routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.language_invalid", "language_invalid")
}

// signInByToken keeps an API token from the texts of sign-in mails
// unless the server lets tokens change sign-in settings (decision P148a).
// It answers and reports false when refused.
func (h *handlers) signInByToken(w http.ResponseWriter, r *http.Request, t mailtemplates.Template) bool {
	return !mailtemplates.SignIn(t.Name) || !signinsettings.TokenRefused(w, r, h.a)
}

// notifySignIn mails the owners after a token changed a sign-in mail.
func (h *handlers) notifySignIn(r *http.Request, t mailtemplates.Template) {
	if mailtemplates.SignIn(t.Name) && signinsettings.ByToken(r) {
		signinsettings.Notify(r.Context(), h.d, h.a, r, signinsettings.AreaMailTexts)
	}
}

func (h *handlers) saveMailTemplate(w http.ResponseWriter, r *http.Request) {
	t, ok := h.template(w, r)
	if !ok || !h.signInByToken(w, r, t) {
		return
	}
	var in templateBody
	if !kit.Bind(w, r, &in) {
		return
	}
	lang, ok := h.templateLang(w, r, in.Lang)
	if !ok {
		return
	}
	if err := mailtemplates.Check(h.d.I18n, t, lang, in.Texts); err != nil {
		failText(w, r, err)
		return
	}
	ctx := r.Context()
	var next map[string]string
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		current, err := mailtemplates.Changed(ctx, h.d.Store, lang)
		if err != nil {
			return err
		}
		if next, err = mailtemplates.Save(ctx, tx, current, in.Texts, lang, time.Now()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "mail_template.changed", TargetType: "mail_template",
			TargetID: t.Name, Details: map[string]any{"lang": lang, "keys": len(in.Texts)}})
	})
	if err != nil {
		routeutil.Internal(w, r, "save mail template", err)
		return
	}
	h.d.I18n.SetOverrides(lang, next)
	h.notifySignIn(r, t)
	kit.OK(w, r, h.templateAnswer(t, lang, next))
}

func (h *handlers) resetMailTemplate(w http.ResponseWriter, r *http.Request) {
	t, ok := h.template(w, r)
	if !ok || !h.signInByToken(w, r, t) {
		return
	}
	lang, ok := h.templateLang(w, r, r.URL.Query().Get("lang"))
	if !ok {
		return
	}
	ctx := r.Context()
	reset := map[string]string{}
	for _, k := range t.Keys {
		reset[k] = ""
	}
	var next map[string]string
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		current, err := mailtemplates.Changed(ctx, h.d.Store, lang)
		if err != nil {
			return err
		}
		if next, err = mailtemplates.Save(ctx, tx, current, reset, lang, time.Now()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "mail_template.reset", TargetType: "mail_template",
			TargetID: t.Name, Details: map[string]any{"lang": lang}})
	})
	if err != nil {
		routeutil.Internal(w, r, "reset mail template", err)
		return
	}
	h.d.I18n.SetOverrides(lang, next)
	h.notifySignIn(r, t)
	kit.OK(w, r, h.templateAnswer(t, lang, next))
}

func (h *handlers) previewMailTemplate(w http.ResponseWriter, r *http.Request) {
	t, ok := h.template(w, r)
	if !ok {
		return
	}
	var in templateBody
	if !kit.Bind(w, r, &in) {
		return
	}
	lang, ok := h.templateLang(w, r, in.Lang)
	if !ok {
		return
	}
	if err := mailtemplates.Check(h.d.I18n, t, lang, in.Texts); err != nil {
		failText(w, r, err)
		return
	}
	p, err := mailtemplates.Render(h.d.I18n, t, lang, in.Texts)
	if err != nil {
		routeutil.Internal(w, r, "preview mail template", err)
		return
	}
	kit.OK(w, r, MailPreview{Subject: p.Subject, Text: p.Text, HTML: p.HTML})
}
