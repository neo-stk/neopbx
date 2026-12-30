module github.com/neodeskapp/neopbx/call-engine-asterisk-test

go 1.26.0

require (
	github.com/gobwas/ws v1.5.0
	github.com/neodeskapp/neopbx/neopbx-server v0.0.0
	github.com/neodeskapp/neopbx/relay v0.0.0
)

require (
	github.com/darui3018823/opus v1.9.1 // indirect
	github.com/emiago/sipgo v1.7.4 // indirect
	github.com/gobwas/httphead v0.1.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/icholy/digest v1.2.0 // indirect
	github.com/pion/dtls/v3 v3.1.16 // indirect
	github.com/pion/logging v0.2.4 // indirect
	github.com/pion/randutil v0.1.0 // indirect
	github.com/pion/rtcp v1.2.19 // indirect
	github.com/pion/rtp v1.10.5 // indirect
	github.com/pion/srtp/v3 v3.1.3 // indirect
	github.com/pion/transport/v5 v5.1.1 // indirect
	golang.org/x/crypto v0.60.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
)

replace github.com/neodeskapp/neopbx/neopbx-server => ../../../../../../neopbx-server

replace github.com/neodeskapp/neopbx/relay => ../../../../../../relay
