package contract

// The tables of the matrix and the coverage check. Every entry names a
// route as openapi.json writes it; planProblems and CheckCoverage fail on
// one that does not exist.

// matrixSkips are the routes the matrix sends nothing to, each with its
// reason. A route goes here when a placeholder request would change what
// the rest of the run sees: it ends the role's session, or the sessions of
// everyone. A route on this list needs a case.
var matrixSkips = []Exclusion{
	{"POST /api/auth/logout", "ends the role's session; cases/auth covers it"},
	{"POST /api/auth/logout-everywhere", "ends every session of the role's account; cases/auth covers it"},
	{"GET /api/fax/printers/found", "answers what stands in the network of whoever runs the suite; cases/fax covers its refusals"},
	{"POST /api/backups", "starts a backup in the background, which the next role's request would race (409 or 202); cases/backups covers its checks"},
}

// matrixHeadInCases lists routes with a HEAD case that checks the binary
// response headers. They leave the matrix's HEAD sample unchanged.
var matrixHeadInCases = map[string]bool{
	"GET /api/auth/oidc/{id}/icon":                true,
	"GET /api/settings/oidc/providers/{id}/icon":  true,
	"GET /api/app/discovery":                      true,
	"GET /api/app/sign-in/provider/browser":       true,
	"GET /api/me/app-sessions":                    true,
	"GET /api/users/{id}/app-sessions":            true,
	"GET /api/settings/apps":                      true,
	"GET /.well-known/apple-app-site-association": true,
	"GET /.well-known/assetlinks.json":            true,
	"GET /app/return":                             true,
	"GET /api/me/devices/{id}/push/pending":       true,
	"GET /api/settings/push-relay":                true,
	"GET /api/console/home":                       true,
}

// caseExclusions are the routes no case covers, each with its reason. The
// matrix still sends to them.
var caseExclusions = []Exclusion{}

// matrixRouteParams points a route's path parameters at something that
// exists, by route and parameter name. Every other parameter is MissingID.
var matrixRouteParams = map[string]map[string]string{}

// matrixQueries gives a route a query.
var matrixQueries = map[string]string{}

// matrixVolatile are marks set by hand for a matrix route (jsonpath.go),
// each with its reason.
var matrixVolatile = map[string][]string{
	// Made of the schedule with the ids of its targets
	"GET /api/backups/schedule":    {"?data.revision"},
	"GET /api/lookup/redirect-url": {"data.redirect_key", "data.redirect_url"},
	// The link is a one-time credential. Its expiry depends on the run.
	"POST /api/me/app-enrolments": {"?data.link", "?data.expires_at"},
	"GET /api/app/discovery":      {"data.version"},
	// The server lists addresses from the runner's network namespace.
	"GET /api/settings/network":   {"data.automatic_local_networks"},
	"PATCH /api/settings/network": {"data.settings.automatic_local_networks"},
	// The whole description: a golden of it would only repeat openapi.json
	"GET /api/openapi.json": {"$"},
	// The texts of the console, in English for a language it does not
	// have: a golden would only repeat the language file
	"GET /api/console/strings/{lang}": {"$"},
	// The metrics change with every request; cases/system/metrics reads them
	"GET /metrics": {"$"},
	// The CSV holds the seed's times, which move with the day of the seed
	"GET /api/calls/export": {"$"},
	// Every account of the seed: GET /api/users has the shape, and a golden
	// of the list would change with each account the seed adds
	"GET /api/users/export": {"$"},
	// What the role's account did in the run so far
	"GET /api/me/security-events": {"data.items", "data.total", "data.limit"},
	// The webhook's address holds a token each server makes for itself
	"GET /api/chat/sms": {"data.webhook_path", "data.webhook_url"},
	// The server writes events of its own start into the event log
	"GET /api/event-log":        {"data.items", "data.total"},
	"GET /api/event-log/export": {"$"},
	// The phone catalogue grows with every maker and model. Goldens of the
	// whole list made every two phone pull requests collide; the schema
	// check still reads each answer, and cases/phones reads one maker.
	"GET /api/provisioning/models":  {"data.items", "data.total"},
	"GET /api/provisioning/vendors": {"data.items", "data.total"},
	// Active sessions depend on which roles signed in earlier in the run
	"GET /api/sessions": {"data.items", "data.total"},
	// A widget's public key is random; whether a seeded visitor is still
	// on the site depends on how long ago the seed ran
	"GET /api/live-chat/widgets":  {"data.items[*].public_key"},
	"GET /api/live-chat/visitors": {"data.items[*].active"},
	// A report's period is the last seven days
	"GET /api/reports/{id}": {"?data.from", "?data.to"},
	// The address of the texts carries their revision, which changes with
	// every change of a language file; the boot script holds that address
	"GET /api/console/bootstrap": {"data.lang.strings_url"},
	// A new random SIP password, for the device the store made or found;
	// the user names the device's id
	"POST /api/webcaller/credentials": {"?data.password", "?data.username"},
	// Each server makes its own VAPID key pair for Web Push
	"GET /api/webcaller/me":   {"?data.push.public_key"},
	"GET /api/webcaller/push": {"?data.public_key"},
	"GET /console-boot.js":    {"$"},
	// The seed points the provider and the directory at the fake ones of
	// the test stack, on ports that change from run to run
	"GET /api/settings/oidc/providers": {"data.items[*].issuer_url"},
	"GET /api/settings/ldap":           {"data.port"},
	// The seeded lookup provider NeoDesk asks the test stack's fake
	// NeoDesk, on a port that changes from run to run
	"GET /api/lookup/providers": {"data.items[*].base_url"},
	// The provider catalogue grows with every template: the answer is held
	// against openapi.json, and the case "provider" keeps one template
	"GET /api/providers": {"data.items", "data.total"},
	// Whether a seeded schedule is open, closed or on a holiday depends on
	// the day and the time the contract runs (#697)
	"GET /api/schedules": {"data.items[*].state.state", "data.items[*].state.reason", "data.items[*].state.holiday",
		"data.items[*].state.next"},
	// The same for the office hours a number's path follows
	"GET /api/incoming-paths": {"?data.items[*].schedule.state"},
	// The speech status names the server's CPU: whether it can run the
	// local engine and how many threads a job takes
	"GET /api/speech/status": {"data.default_threads", "data.local.cpu_supported", "data.local.arch"},
	// Each server makes its own self-signed certificate at the first start
	"GET /api/certificates": certificateVolatile,
	// Meeting links and numbers are random, new for each meeting
	"GET /api/meetings":           {"data.items[*].link", "data.items[*].number", "data.items[*].url"},
	"GET /api/meetings/personal":  {"data.link", "data.number", "data.url"},
	"POST /api/meetings/personal": {"data.link", "data.number", "data.url"},
	// The backup folder of the instance, its free space and the sizes of
	// what a backup would hold
	"GET /api/settings/call-records": {"data.folder"},
	"GET /api/backups/status":        {"data.folder", "data.free_bytes", "data.contents"},
	// The seeded target writes into the instance's folder
	"GET /api/backup-targets": {"data.items[*].path"},
	// The seeded kiosk link's token is random, and its hint with it
	"GET /api/wallboards": {"data.items[*].kiosk_hint"},
	// The sizes of the seeded backups differ with the database's pages,
	// their database's kind with the stack's. Their schema version is the
	// number of migrations, which every new migration would change here
	"GET /api/backups": {"data.items[*].size_bytes", "data.items[*].files_bytes", "data.items[*].files_count", "data.items[*].database", "data.items[*].schema_version"},
	// Whether PDFs can be sent depends on poppler-utils on the machine
	"GET /api/fax/limits": {"data.pdf", "data.types"},
	// The free space of the instance's disk; the encrypted seeded
	// recording has a new random nonce, so a new checksum, on each seed
	"GET /api/recordings/settings":   {"data.storage.free_bytes"},
	"PATCH /api/recordings/settings": {"data.storage.free_bytes"},
	"GET /api/recordings":            {"data.items[*].sha256"},
	// Who keeps the database at an update depends on the stack's
	"GET /api/system/updates":        {"data.database_copy"},
	"POST /api/system/updates/check": {"data.database_copy"},
	// The disks of the machine and what the instance's data takes
	"GET /api/system/storage":          {"data.measured_at", "data.disks", "data.areas"},
	"POST /api/system/storage/measure": {"data.measured_at", "data.disks", "data.areas"},
	// The instance's port and folders, and the database's address on
	// PostgreSQL. The count goes up with every new setting, and the list
	// says which ones there are
	"GET /api/system/parameters": {"data.items[*].value", "data.items[*].set", "data.items[*].source", "data.total"},
	// Admin Home attention depends on the runner's disk space, version on the
	// build, and recent activity on the seed's timestamps and earlier requests.
	"GET /api/console/home": {"data.attention", "data.figures.version.current", "data.recent_activity"},
}

// certificateVolatile are the parts of a certificate status that differ
// between two servers: the certificates themselves (serial, fingerprint,
// dates, days left).
var certificateVolatile = []string{"data.active", "data.sources"}

// matrixVolatileHeaders are headers of a matrix route that only have to
// be present.
var matrixVolatileHeaders = map[string][]string{
	// The exports' file names hold the day they were made
	"GET /api/calls/export":     {"Content-Disposition"},
	"GET /api/event-log/export": {"Content-Disposition"},
	"GET /api/phonebook/export": {"Content-Disposition"},
	"GET /api/users/export":     {"Content-Disposition"},
}
