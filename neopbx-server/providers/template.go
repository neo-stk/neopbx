// Package providers loads the SIP product templates shipped with NeoPBX.
package providers

// Template describes a provider product. The first variant is the default.
type Template struct {
	Format   int    `json:"format"`
	ID       string `json:"id"`
	Country  string `json:"country"`
	Provider string `json:"provider"`
	Product  string `json:"product"`
	// Aliases are other names people know the provider or the product by
	// ("Telekom", "QSC", "Unitymedia"). The console's search finds the
	// template by them.
	Aliases  []string  `json:"aliases,omitempty"`
	Sources  []Source  `json:"sources"`
	Variants []Variant `json:"variants"`
}

type Source struct {
	URL      string `json:"url"`
	ReadDate string `json:"read_date"`
}

// Variant describes a connection and cites the documentation for its settings.
type Variant struct {
	ID string `json:"id"`
	// LabelKey names the variant in plain words for the console's choice
	// (providers.variants.*). Variants of the same mode need one.
	LabelKey string `json:"label_key,omitempty"`
	Mode     string `json:"mode"`
	// LoginPerNumber marks an account where every number signs in by
	// itself (a consumer line, one login per number): a line carries one
	// number, and the console adds one line per number.
	LoginPerNumber bool `json:"login_per_number,omitempty"`
	// LoginPerBlock marks an account where every block of numbers signs in
	// by itself, with a login of its own: a line carries one block, and
	// the console adds one line per block.
	LoginPerBlock        bool                `json:"login_per_block,omitempty"`
	Registrar            *Server             `json:"registrar,omitempty"`
	Peer                 *Server             `json:"peer,omitempty"`
	OutboundProxy        *Server             `json:"outbound_proxy,omitempty"`
	Match                []string            `json:"match,omitempty"`
	Transports           []Transport         `json:"transports"`
	RecommendedTransport string              `json:"recommended_transport,omitempty"`
	Auth                 *Auth               `json:"auth,omitempty"`
	CallerID             []Identity          `json:"caller_id,omitempty"`
	CLIR                 *CLIR               `json:"clir,omitempty"`
	ForeignNumbers       *ForeignNumbers     `json:"foreign_numbers,omitempty"`
	Inbound              []Inbound           `json:"inbound,omitempty"`
	DialFormats          []string            `json:"dial_formats,omitempty"`
	Emergency            *Emergency          `json:"emergency,omitempty"`
	Media                Media               `json:"media"`
	Registration         *Registration       `json:"registration,omitempty"`
	KeepAlive            *KeepAlive          `json:"keep_alive,omitempty"`
	SessionTimers        *SessionTimers      `json:"session_timers,omitempty"`
	Limits               *Limits             `json:"limits,omitempty"`
	NAT                  *NAT                `json:"nat,omitempty"`
	Quirks               []string            `json:"quirks,omitempty"`
	Hints                []Hint              `json:"hints,omitempty"`
	Fields               []Field             `json:"fields"`
	Citations            map[string][]string `json:"citations"`
	Unknown              []string            `json:"unknown"`
}

// Server names a published host or an account field that supplies the host.
type Server struct {
	Host  string `json:"host,omitempty"`
	Input string `json:"input,omitempty"`
	DNS   string `json:"dns,omitempty"`
}

type Transport struct {
	Protocol         string `json:"protocol"`
	Port             int    `json:"port,omitempty"`
	Host             string `json:"host,omitempty"`
	AlternatePorts   []int  `json:"alternate_ports,omitempty"`
	UseOutboundProxy *bool  `json:"use_outbound_proxy,omitempty"`
	ProxyPort        int    `json:"proxy_port,omitempty"`
	Scheme           string `json:"scheme,omitempty"`
	SRTP             *SRTP  `json:"srtp,omitempty"`
}

type SRTP struct {
	Mode   string `json:"mode"`
	Keying string `json:"keying,omitempty"`
}

type Auth struct {
	Username     *Binding `json:"username,omitempty"`
	AuthUsername *Binding `json:"auth_username,omitempty"`
	FromUser     *Binding `json:"from_user,omitempty"`
	FromDomain   *Binding `json:"from_domain,omitempty"`
	ContactUser  *Binding `json:"contact_user,omitempty"`
	// SavedContactUser is the contact user of lines saved before the
	// variant took its registration user from the main number
	// (Inputs.RegistrationUser).
	SavedContactUser *Binding `json:"saved_contact_user,omitempty"`
	ServerUser       *Binding `json:"server_user,omitempty"`
	ClientPort       int      `json:"client_port,omitempty"`
	ClientDomain     *Binding `json:"client_domain,omitempty"`
	Realm            string   `json:"realm,omitempty"`
}

// Binding selects an account value, the service host, or a published literal.
type Binding struct {
	Input   string `json:"input,omitempty"`
	Literal string `json:"literal,omitempty"`
	Format  string `json:"format,omitempty"`
}

type Identity struct {
	Header  string   `json:"header"`
	Formats []string `json:"formats,omitempty"`
	Purpose string   `json:"purpose,omitempty"`
	Use     string   `json:"use,omitempty"`
}

type CLIR struct {
	Privacy       string `json:"privacy,omitempty"`
	AnonymousFrom *bool  `json:"anonymous_from,omitempty"`
	Notes         string `json:"notes,omitempty"`
}

// ForeignNumbers is what the provider says about calls that show a number that
// is not the line's (CLIP no screening).
type ForeignNumbers struct {
	// Always: every line has it, nothing has to be ordered.
	Always bool `json:"always,omitempty"`
	// Diversion: a forwarded call names the line's number in Diversion.
	Diversion bool `json:"diversion,omitempty"`
	// Display: the user in From is always the line's own, and the provider
	// reads the number shown from From's display name, P-Preferred-Identity or
	// P-Asserted-Identity, whichever the customer chose there.
	Display bool `json:"display,omitempty"`
}

type Inbound struct {
	Source string `json:"source"`
	Header string `json:"header,omitempty"`
	Format string `json:"format,omitempty"`
}

type Emergency struct {
	Numbers              []string `json:"numbers,omitempty"`
	LocationRequired     *bool    `json:"location_required,omitempty"`
	RegistrationRequired *bool    `json:"registration_required,omitempty"`
	Notes                string   `json:"notes,omitempty"`
}

type Media struct {
	// Codecs is empty when the provider publishes none (/media/codecs in
	// unknown): the trunk then offers the generic G.711 pair.
	Codecs     []string `json:"codecs,omitempty"`
	CodecOrder string   `json:"codec_order,omitempty"`
	G722       *bool    `json:"g722,omitempty"`
	Opus       *bool    `json:"opus,omitempty"`
	T38        *bool    `json:"t38,omitempty"`
	DTMF       string   `json:"dtmf,omitempty"`
}

type Registration struct {
	Method        string `json:"method,omitempty"`
	ExpirySeconds int    `json:"expiry_seconds,omitempty"`
	MinSeconds    int    `json:"min_seconds,omitempty"`
	MaxSeconds    int    `json:"max_seconds,omitempty"`
}

type KeepAlive struct {
	Method     string `json:"method"`
	Seconds    *int   `json:"seconds,omitempty"`
	MinSeconds int    `json:"min_seconds,omitempty"`
}

type SessionTimers struct {
	Mode            string `json:"mode,omitempty"`
	MinSeconds      int    `json:"min_seconds,omitempty"`
	IntervalSeconds int    `json:"interval_seconds,omitempty"`
}

type Limits struct {
	MultipleRegistrations *bool  `json:"multiple_registrations,omitempty"`
	MaxRegistrations      int    `json:"max_registrations,omitempty"`
	MultipleChannels      *bool  `json:"multiple_channels,omitempty"`
	MaxChannels           int    `json:"max_channels,omitempty"`
	Notes                 string `json:"notes,omitempty"`
}

type NAT struct {
	ForceRPort     *bool    `json:"force_rport,omitempty"`
	RewriteContact *bool    `json:"rewrite_contact,omitempty"`
	SymmetricRTP   *bool    `json:"symmetric_rtp,omitempty"`
	Notes          []string `json:"notes,omitempty"`
}

type Field struct {
	ID       string `json:"id"`
	LabelKey string `json:"label_key"`
	Required bool   `json:"required"`
	// PerNumber marks a value the provider hands out for each number of a
	// variant with LoginPerNumber (each number's own password), or for each
	// block of one with LoginPerBlock.
	PerNumber bool `json:"per_number,omitempty"`
}
