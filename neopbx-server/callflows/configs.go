package callflows

import (
	"fmt"
	"net/mail"
	"slices"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/announcements"
	"github.com/neodeskapp/neopbx/neopbx-server/callflows/expr"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

func (c *checker) types(name string) (expr.Type, bool) {
	if t, ok := Builtins[name]; ok {
		return t, true
	}
	t, ok := c.prog.Vars[name]
	return t, ok
}

func exprParams(err error) (string, map[string]string) {
	e, ok := expr.AsError(err)
	if !ok {
		return expr.CodeUnexpected, map[string]string{}
	}
	p := map[string]string{"position": strconv.Itoa(e.Pos + 1)}
	if e.Arg != "" {
		p["name"] = clip(e.Arg)
	}
	if e.Want != "" {
		p["want"] = e.Want
	}
	if e.Got != "" {
		p["got"] = e.Got
	}
	return e.Code, p
}

// expression parses and checks an expression; want is the type its result
// must have (Any takes every type).
func (c *checker) expression(field, src string, want expr.Type) {
	e, err := expr.Parse(src)
	if err != nil {
		code, p := exprParams(err)
		c.err(code, field, p)
		return
	}
	t, err := e.Check(c.types)
	if err != nil {
		code, p := exprParams(err)
		c.err(code, field, p)
		return
	}
	if want != expr.Any && t != expr.Any && t != want {
		c.err(expr.CodeType, field, map[string]string{"want": want.String(), "got": t.String(), "position": "1"})
		return
	}
	c.prog.exprs[src] = e
}

func (c *checker) template(field, src string, secrets bool) {
	t, err := expr.ParseTemplate(src, secrets)
	if err != nil {
		code, p := exprParams(err)
		c.err(code, field, p)
		return
	}
	if err := t.Check(c.types); err != nil {
		code, p := exprParams(err)
		c.err(code, field, p)
		return
	}
	for _, s := range t.Secrets() {
		if !slices.Contains(c.env.Secrets, s) {
			c.err(FindSecret, field, map[string]string{"name": s})
		}
	}
	c.prog.tpls[tplKey(src, secrets)] = t
}

// variable checks a variable a component writes; want is the type it must
// have, Any for every type.
func (c *checker) variable(field, name string, required bool, want ...expr.Type) {
	if name == "" {
		if required {
			c.err(FindRequired, field, nil)
		}
		return
	}
	t, ok := c.prog.Vars[name]
	if !ok {
		c.err(FindVariableUnknown, field, map[string]string{"name": clip(name)})
		return
	}
	if len(want) > 0 && !slices.Contains(want, t) {
		names := make([]string, len(want))
		for i, w := range want {
			names[i] = w.String()
		}
		c.err(FindVariableType, field, map[string]string{"name": name, "want": strings.Join(names, ", "), "got": t.String()})
	}
}

func (c *checker) required(field, v string) bool {
	if strings.TrimSpace(v) == "" {
		c.err(FindRequired, field, nil)
		return false
	}
	return true
}

// integer checks a whole number; zero takes the default when the field's
// range leaves it out (a minimum above zero or a maximum below).
func (c *checker) integer(field string, v int) {
	f := c.field(field)
	if f == nil || f.Min == nil {
		return
	}
	if v == 0 && (*f.Min > 0 || *f.Max < 0) {
		return
	}
	if v < *f.Min || v > *f.Max {
		c.err(FindRange, field, map[string]string{"min": strconv.Itoa(*f.Min), "max": strconv.Itoa(*f.Max)})
	}
}

func (c *checker) field(name string) *Field {
	for i := range c.node.Component.Fields {
		if c.node.Component.Fields[i].Name == name {
			return &c.node.Component.Fields[i]
		}
	}
	return nil
}

func (c *checker) key(field, k string) {
	if k != "" && !slices.Contains(Keys, k) {
		c.err(FindKey, field, map[string]string{"key": clip(k)})
	}
}

func (c *checker) prompts(field string, items []Item, required bool) {
	if required && len(items) == 0 {
		c.err(FindRequired, field, nil)
	}
	if len(items) > 20 {
		c.err(FindRange, field, map[string]string{"min": "0", "max": "20"})
		return
	}
	asked := false
	for i, it := range items {
		f := fmt.Sprintf("%s.%d", field, i)
		if it.Prompt == "recording.ask_key" {
			if asked || !c.consentKeyMatches(it.Vars["key"]) {
				c.node.invalidQuestion = true
				c.err(FindConsentQuestion, f+".prompt", nil)
			}
			asked = true
		}
		kinds := 0
		for _, s := range []string{it.Prompt, it.Text, it.Recording} {
			if s != "" {
				kinds++
			}
		}
		if kinds != 1 || (it.Prompt == "" && len(it.Vars) > 0) {
			c.err(FindItem, f, nil)
			continue
		}
		switch {
		case it.Prompt != "":
			c.prompt(f, it)
		case it.Text != "":
			c.template(f+".text", it.Text, false)
			if !c.env.TextToSpeech {
				c.add(SeverityWarning, FindNoTTS, f+".text", nil)
			}
		case it.Recording != "":
			c.expression(f+".recording", it.Recording, expr.String)
		}
	}
}

func (c *checker) consentKeyMatches(source string) bool {
	menu, ok := c.node.Config.(*MenuConfig)
	if !ok {
		return false
	}
	key := strings.TrimSpace(source)
	if len(key) != 3 || key[0] != '\'' || key[2] != '\'' || !slices.Contains(menu.Options, key[1:2]) {
		return false
	}
	for port, next := range c.node.Next {
		if (port == key[1:2]) != (len(c.recordingSteps(next)) > 0) {
			return false
		}
	}
	return c.node.Next[key[1:2]] != ""
}

func (c *checker) prompt(field string, it Item) {
	if !rePrompt.MatchString(it.Prompt) {
		c.err(FindPrompt, field+".prompt", map[string]string{"prompt": clip(it.Prompt)})
		return
	}
	if _, own := prompts.AnnouncementID(it.Prompt); own {
		if c.env.Announcement != nil && !c.env.Announcement(it.Prompt) {
			c.err(FindPrompt, field+".prompt", map[string]string{"prompt": it.Prompt})
		}
		for _, name := range sortedKeys(it.Vars) {
			c.err(FindPromptVar, field+".vars", map[string]string{"prompt": it.Prompt, "name": clip(name)})
		}
		return
	}
	vars := map[string]string{}
	if c.env.Prompt != nil {
		v, ok := c.env.Prompt(it.Prompt)
		if !ok {
			c.err(FindPrompt, field+".prompt", map[string]string{"prompt": it.Prompt})
			return
		}
		vars = v
		for name := range vars {
			if _, given := it.Vars[name]; !given {
				c.err(FindPromptVar, field+".vars", map[string]string{"prompt": it.Prompt, "name": name})
			}
		}
	}
	for _, name := range sortedKeys(it.Vars) {
		kind, ok := vars[name]
		if c.env.Prompt != nil && !ok {
			c.err(FindPromptVar, field+".vars", map[string]string{"prompt": it.Prompt, "name": clip(name)})
			continue
		}
		want := expr.String
		if kind == "number" || kind == "duration" {
			want = expr.Number
		}
		if c.env.Prompt == nil {
			want = expr.Any
		}
		c.expression(field+".vars."+name, it.Vars[name], want)
	}
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func (c *checker) destination(field string, d *calling.Destination) {
	if d == nil || d.Kind == "" {
		c.err(FindRequired, field, nil)
		return
	}
	if c.env.Destination != nil {
		if err := c.env.Destination(*d); err != nil {
			c.err(FindDestination, field, map[string]string{"kind": d.Kind})
		}
	}
}

func (c *checker) extension(field, id string) {
	if !c.required(field, id) {
		return
	}
	if c.env.Extension != nil && !c.env.Extension(id) {
		c.err(FindExtension, field, nil)
	}
}

// configs checks each node's settings.
func (c *checker) configs() {
	for _, n := range c.doc.Nodes {
		cn := c.prog.Nodes[n.ID]
		if cn == nil || cn.Node.ID != n.ID || cn.Config == nil {
			continue
		}
		c.node = cn
		switch x := cn.Config.(type) {
		case *PlayConfig:
			c.prompts("prompts", x.Prompts, true)
		case *MenuConfig:
			c.prompts("prompts", x.Prompts, false)
			if len(x.Options) == 0 {
				c.err(FindRequired, "options", nil)
			}
			seen := map[string]bool{}
			for i, k := range x.Options {
				if !slices.Contains(Keys, k) || seen[k] {
					c.err(FindKey, fmt.Sprintf("options.%d", i), map[string]string{"key": clip(k)})
				}
				seen[k] = true
			}
			c.integer("timeout_seconds", x.TimeoutSeconds)
			c.integer("repeats", x.Repeats)
			c.integer("max_invalid", x.MaxInvalid)
			c.variable("variable", x.Variable, false, expr.String)
		case *InputConfig:
			c.prompts("prompts", x.Prompts, false)
			c.variable("variable", x.Variable, true, expr.String, expr.Number)
			c.integer("min_digits", x.MinDigits)
			c.integer("max_digits", x.MaxDigits)
			if x.MinDigits > 0 && x.MaxDigits > 0 && x.MinDigits > x.MaxDigits {
				c.err(FindDigits, "max_digits", nil)
			}
			c.key("stop_key", x.StopKey)
			c.integer("timeout_seconds", x.TimeoutSeconds)
			c.integer("digit_timeout_seconds", x.DigitTimeoutSeconds)
			c.integer("repeats", x.Repeats)
			if x.Valid != "" {
				c.expression("valid", x.Valid, expr.Bool)
			}
		case *RecordConfig:
			c.prompts("prompts", x.Prompts, false)
			c.variable("variable", x.Variable, true, expr.String)
			c.integer("max_seconds", x.MaxSeconds)
			c.integer("silence_seconds", x.SilenceSeconds)
			c.integer("quiet_level", x.QuietLevel)
			c.integer("heard_ms", x.HeardMS)
			c.key("stop_key", x.StopKey)
		case *TransferConfig:
			switch x.Target {
			case "destination":
				c.destination("destination", x.Destination)
				if c.toSelf(x.Destination) {
					c.add(SeverityWarning, FindSelfTransfer, "destination", nil)
				} else if c.comesBack(x.Destination) {
					c.add(SeverityWarning, FindFlowRound, "destination", nil)
				}
			case "number":
				if c.required("number", x.Number) {
					c.template("number", x.Number, false)
				}
				c.reach(x.Reach)
			default:
				c.err(FindChoice, "target", nil)
			}
		case *DiscordConfig:
			if c.required("channel_id", x.ChannelID) {
				c.destination("channel_id", &calling.Destination{Kind: string(engine.DestinationDiscordChannel), ID: x.ChannelID})
			}
			c.integer("alone_seconds", x.AloneSeconds)
			c.integer("max_minutes", x.MaxMinutes)
			for _, f := range []struct{ name, value string }{{"welcome", x.Welcome}, {"sound_join", x.SoundJoin}, {"sound_leave", x.SoundLeave}, {"sound_ring", x.SoundRing}} {
				if _, own := announcements.ParseKey(f.value); own {
					if c.env.Announcement != nil && !c.env.Announcement(f.value) {
						c.err(FindPrompt, f.name, map[string]string{"prompt": clip(f.value)})
					}
				} else if !slices.Contains(discordWelcomes, f.value) {
					c.err(FindChoice, f.name, nil)
				}
			}
			c.integer("ring_seconds", x.RingSeconds)
			if !slices.Contains(discordEnters, x.Enter) {
				c.err(FindChoice, "enter", nil)
			} else if x.Enter == DiscordRing && x.ChannelID != "" && c.env.DiscordRings != nil {
				if why := c.env.DiscordRings(x.ChannelID); why != "" {
					c.add(SeverityWarning, why, "enter", nil)
				}
			}
			if !slices.Contains(discordHints, x.ChatMessage) {
				c.err(FindChoice, "chat_message", nil)
			}
			if !slices.Contains(discordWaiting, x.Waiting) {
				c.err(FindChoice, "waiting", nil)
			}
			if !slices.Contains(discordHints, x.MuteHint) {
				c.err(FindChoice, "mute_hint", nil)
			}
			if x.MusicClass != "" && (!reMusicClass.MatchString(x.MusicClass) || c.env.Music != nil && !c.env.Music(x.MusicClass)) {
				c.err(FindMusic, "music_class", nil)
			}
		case *DisconnectConfig:
			c.prompts("prompts", x.Prompts, false)
		case *SpeechInputConfig:
			c.prompts("prompts", x.Prompts, false)
			c.variable("variable", x.Variable, true, expr.String)
			c.integer("timeout_seconds", x.TimeoutSeconds)
			if !c.env.SpeechToText {
				c.add(SeverityWarning, FindNoSpeech, "", nil)
			}
		case *ConditionConfig:
			if len(x.Branches) == 0 {
				c.err(FindRequired, "branches", nil)
			}
			if len(x.Branches) > 20 {
				c.err(FindRange, "branches", map[string]string{"min": "1", "max": "20"})
			}
			seen := map[string]bool{}
			for i, b := range x.Branches {
				f := fmt.Sprintf("branches.%d", i)
				if !reBranch.MatchString(b.ID) || seen[b.ID] || slices.Contains(reservedPorts, b.ID) {
					c.err(FindBranch, f+".id", map[string]string{"id": clip(b.ID)})
				}
				seen[b.ID] = true
				if c.required(f+".when", b.When) {
					c.expression(f+".when", b.When, expr.Bool)
				}
			}
		case *DateTimeConfig:
			if len(x.Times) == 0 && len(x.Dates) == 0 {
				c.err(FindRequired, "times", nil)
			}
			for i, r := range x.Times {
				f := fmt.Sprintf("times.%d", i)
				if !reClock.MatchString(r.From) || !reClock.MatchString(r.To) || r.From >= r.To {
					c.err(FindTime, f, nil)
				}
				for _, d := range r.Days {
					if d < 1 || d > 7 {
						c.err(FindTime, f+".days", nil)
						break
					}
				}
			}
			for i, r := range x.Dates {
				if !validDate(r.From) || !validDate(r.To) || r.From > r.To {
					c.err(FindDate, fmt.Sprintf("dates.%d", i), nil)
				}
			}
			for i, d := range x.DIDs {
				if !reE164.MatchString(d) {
					c.err(FindNumber, fmt.Sprintf("dids.%d", i), map[string]string{"number": clip(d)})
				}
			}
		case *OfficeHoursConfig:
			if c.required("schedule_id", x.ScheduleID) && c.env.Schedule != nil && !c.env.Schedule(x.ScheduleID) {
				c.err(FindSchedule, "schedule_id", nil)
			}
		case *SetConfig:
			if len(x.Assignments) == 0 {
				c.err(FindRequired, "assignments", nil)
			}
			for i, a := range x.Assignments {
				f := fmt.Sprintf("assignments.%d", i)
				c.variable(f+".variable", a.Variable, true)
				t := c.prog.Vars[a.Variable]
				if c.required(f+".value", a.Value) {
					c.expression(f+".value", a.Value, t)
				}
			}
		case *LoopConfig:
			c.integer("count", x.Count)
			if x.Count == 0 {
				c.err(FindRequired, "count", nil)
			}
			c.variable("variable", x.Variable, false, expr.Number)
		case *LogConfig:
			if c.required("message", x.Message) {
				c.template("message", x.Message, false)
			}
		case *HTTPConfig:
			c.prompts("while_waiting", x.WhileWaiting, false)
			c.http(x)
		case *LookupConfig:
			c.prompts("while_waiting", x.WhileWaiting, false)
			if c.required("provider", x.Provider) && !slices.Contains(c.env.Providers, x.Provider) {
				c.err(FindProvider, "provider", map[string]string{"provider": clip(x.Provider)})
			}
			if x.Number != "" {
				c.expression("number", x.Number, expr.String)
			}
			c.variable("name_variable", x.NameVariable, false, expr.String)
			c.variable("company_variable", x.CompanyVariable, false, expr.String)
		case *EmailConfig:
			for _, f := range []struct{ name, val string }{{"to", x.To}, {"subject", x.Subject}, {"body", x.Body}} {
				if c.required(f.name, f.val) {
					c.template(f.name, f.val, false)
				}
			}
			c.mailRecording(x)
		case *SendSMSConfig:
			for _, f := range []struct{ name, val string }{{"to", x.To}, {"text", x.Text}} {
				if c.required(f.name, f.val) {
					c.template(f.name, f.val, false)
				}
			}
		case *ChatPostConfig:
			if c.required("text", x.Text) {
				c.template("text", x.Text, false)
			}
		case *WebhookConfig:
			if c.required("event", x.Event) && !reEventName.MatchString(x.Event) {
				c.err(FindEventName, "event", nil)
			}
			for i, v := range x.Variables {
				c.variable(fmt.Sprintf("variables.%d", i), v, true)
			}
		case *SubFlowConfig:
			if c.required("flow_id", x.FlowID) && c.env.Flow != nil && !c.env.Flow(x.FlowID) {
				c.err(FindFlow, "flow_id", nil)
			}
			for i, v := range x.Inputs {
				c.variable(fmt.Sprintf("inputs.%d", i), v, true)
			}
			for i, v := range x.Outputs {
				c.variable(fmt.Sprintf("outputs.%d", i), v, true)
			}
		case *TagCallConfig:
			if c.required("tag", x.Tag) && !ValidTag(x.Tag) {
				c.err(FindTag, "tag", map[string]string{"max": strconv.Itoa(MaxTagRunes)})
			}
		case *ShowCallerAsConfig:
			if c.required("name", x.Name) {
				c.template("name", x.Name, false)
			}
		case *MakeCallConfig:
			c.extension("extension_id", x.ExtensionID)
			if c.required("number", x.Number) {
				c.template("number", x.Number, false)
			}
			c.reach(x.Reach)
			if x.When != "now" && x.When != "after_call" {
				c.err(FindChoice, "when", nil)
			}
		case *ExtensionStatusConfig:
			c.extension("extension_id", x.ExtensionID)
			c.variable("variable", x.Variable, true, expr.String)
		case *AgentLoginConfig:
			if x.Action != "login" && x.Action != "logout" {
				c.err(FindChoice, "action", nil)
			}
			if x.QueueID != "" && c.env.Queue != nil && !c.env.Queue(x.QueueID) {
				c.err(FindQueue, "queue_id", nil)
			}
		case *QueueStatusConfig:
			if c.required("queue_id", x.QueueID) && c.env.Queue != nil && !c.env.Queue(x.QueueID) {
				c.err(FindQueue, "queue_id", nil)
			}
			c.variable("waiting_variable", x.WaitingVariable, false, expr.Number)
			c.variable("longest_variable", x.LongestVariable, false, expr.Number)
		case *RecordCallConfig:
			if x.Record != "yes" && x.Record != "no" {
				c.err(FindChoice, "record", nil)
			}
		case *SetLanguageConfig:
			if c.required("language", x.Language) && !reLanguage.MatchString(x.Language) {
				c.err(FindLanguage, "language", map[string]string{"value": clip(x.Language)})
			} else if x.Language != "" && c.env.Language != nil && !c.env.Language(x.Language) {
				// The call would go on in English without saying so (#1020)
				c.err(FindLanguageSounds, "language", map[string]string{"value": clip(x.Language)})
			}
		}
	}
	c.node = nil
}

func (c *checker) reach(v string) {
	if v != "" && !slices.Contains(reaches, v) {
		c.err(FindChoice, "reach", nil)
	}
}

func (c *checker) http(x *HTTPConfig) {
	if !slices.Contains(methods, x.Method) {
		c.err(FindChoice, "method", nil)
	}
	if c.required("url", x.URL) {
		c.template("url", x.URL, true)
		if !strings.HasPrefix(x.URL, "https://") && !strings.HasPrefix(x.URL, "http://") {
			c.err(FindConfig, "url", map[string]string{"detail": "https://"})
		}
	}
	if len(x.Headers) > 20 {
		c.err(FindRange, "headers", map[string]string{"min": "0", "max": "20"})
	}
	for i, h := range x.Headers {
		f := fmt.Sprintf("headers.%d", i)
		if !reHeader.MatchString(h.Name) || slices.Contains(forbiddenHeaders, strings.ToLower(h.Name)) {
			c.err(FindHeader, f+".name", map[string]string{"name": clip(h.Name)})
			continue
		}
		c.template(f+".value", h.Value, true)
	}
	if x.Body != "" {
		if x.Method == "GET" || x.Method == "DELETE" {
			c.err(FindMethodBody, "body", map[string]string{"method": x.Method})
		}
		c.template("body", x.Body, true)
	}
	if x.ContentType != "" && (len(x.ContentType) > 100 || strings.ContainsAny(x.ContentType, "\r\n")) {
		c.err(FindHeader, "content_type", map[string]string{"name": "Content-Type"})
	}
	c.integer("timeout_ms", x.TimeoutMS)
	c.integer("max_bytes", x.MaxBytes)
	c.variable("status_variable", x.Status, false, expr.Number)
	c.variable("body_variable", x.BodyVar, false, expr.String)
	if len(x.Extract) > 20 {
		c.err(FindRange, "extract", map[string]string{"min": "0", "max": "20"})
	}
	for i, e := range x.Extract {
		f := fmt.Sprintf("extract.%d", i)
		c.variable(f+".variable", e.Variable, true)
		if !rePath.MatchString(e.Path) {
			c.err(FindPath, f+".path", map[string]string{"path": clip(e.Path)})
		}
	}
}

func validDate(s string) bool {
	if len(s) != 10 {
		return false
	}
	_, err := parseDate(s)
	return err == nil
}

// mailRecording checks the recording a mail sends along: a message one of
// the flow's record steps keeps, to one address typed into the step, never
// one a caller or another system could choose (#545).
func (c *checker) mailRecording(x *EmailConfig) {
	if x.Recording == "" {
		return
	}
	c.variable("recording", x.Recording, false, expr.String)
	recorded := false
	for _, n := range c.prog.Nodes {
		if r, ok := n.Config.(*RecordConfig); ok && r.Variable == x.Recording {
			recorded = true
		}
	}
	if !recorded {
		c.err(FindMailRecording, "recording", map[string]string{"name": clip(x.Recording)})
	}
	if x.To == "" {
		return
	}
	if a, err := mail.ParseAddress(strings.TrimSpace(x.To)); err != nil || a.Name != "" || strings.Contains(x.To, "{{") {
		c.err(FindMailRecipient, "to", nil)
	}
}
