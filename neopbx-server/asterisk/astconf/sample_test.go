package astconf

// sampleConfig is the representative model the golden files are written
// from: every kind of device and trunk, NAT, TLS, the failsafe with a
// fallback that rings two devices and an outside number, hints with and
// without presence, and two music on hold classes. The addresses and numbers
// are documentation ones; the passwords are not secrets.
func sampleConfig() Config {
	cfg := Defaults()
	cfg.System.Directories = Directories{
		Config: "/etc/asterisk",
		VarLib: "/var/lib/asterisk",
		Spool:  "/var/spool/asterisk",
		Run:    "/var/run/asterisk",
		Log:    "/var/log/asterisk",
	}
	cfg.System.RunUser = "asterisk"
	cfg.System.RunGroup = "asterisk"
	cfg.System.TLS.Enabled = true
	cfg.System.TLSCertFile = "/etc/neopbx/tls/fullchain.pem"
	cfg.System.TLSKeyFile = "/etc/neopbx/tls/privkey.pem"
	cfg.System.ExternalAddress = "203.0.113.10"
	cfg.System.LocalNetworks = []string{"192.168.0.0/16", "10.0.0.0/8"}
	cfg.System.ARIPassword = "test-only-ari-password"
	cfg.System.STUNServer = "stun.example.net:3478"
	cfg.System.TURNServer = "turn.example.net"
	cfg.System.TURNUsername = "neopbx"
	cfg.System.TURNPassword = "test-only-turn-password"
	cfg.System.ICEHostCandidates = []ICEHostCandidate{{Local: "192.168.1.10", Public: "203.0.113.10", KeepLocal: true}}
	cfg.System.AMI = AMIServer{Port: 5038, Secret: "test-only-ami-secret"}
	cfg.RequestLimit = RequestLimit{AddressPerSecond: 100, PhonePerSecond: 30,
		Exempt: []string{"203.0.113.10/32", "203.0.113.10/32"}, Shared: []string{"127.0.0.0/8", "2001:db8:5::/48"}}
	cfg.ACL = ACL{
		Deny:   []string{"203.0.113.0/24", "2001:db8:bad::/64", "198.51.100.7/32", "198.51.100.7/32"},
		Permit: []string{"203.0.113.50/32"},
	}

	cfg.Devices = []Device{
		{
			ID:             "w9c8",
			Extension:      "100",
			DisplayName:    "Anna Example (web)",
			Password:       "test-only-device-password-3",
			Transport:      TransportWS,
			Codecs:         []string{"opus", "alaw", "ulaw"},
			WebRTC:         true,
			Video:          true,
			EmergencyRoute: []EmergencyHop{{TrunkID: "t1", CallerID: "+493023125101"}},
		},
		{
			ID:             "d1a2",
			Extension:      "100",
			DisplayName:    "Anna Example",
			Password:       "test-only;device#password-1",
			Transport:      TransportUDP,
			Codecs:         []string{"g722", "alaw", "ulaw"},
			EmergencyRoute: []EmergencyHop{{TrunkID: "t1", CallerID: "+493023125101"}},
			Mailbox:        "100@neopbx",
			// A phone with a port for a fax machine: T.38 on its endpoint.
			T38:    true,
			DTMF:   "info",
			NATOff: true,
		},
		{
			ID:          "d2b3",
			Extension:   "101",
			DisplayName: "Bernd Müller-Lüdenscheidt",
			Password:    "test-only-device-password-2",
			Transport:   TransportTLS,
			Codecs:      []string{"g722", "alaw"},
			SRTP:        true,
			MaxContacts: 2,
			MusicOnHold: "jazz",
			// Its department sends emergency calls through its own trunk
			// first, then through the server's.
			EmergencyRoute: []EmergencyHop{{TrunkID: "t4", CallerID: "+493023125001"}, {TrunkID: "t1", CallerID: "+493023125001"}},
		},
	}
	cfg.Devices = append(cfg.Devices, Device{
		// A softphone that offers ICE candidates and SRTP when the other
		// side takes it.
		ID:           "s4c5",
		Extension:    "102",
		DisplayName:  "Carla Example",
		Password:     "test-only-device-password-4",
		Transport:    TransportTLS,
		Codecs:       []string{"opus", "g722", "alaw"},
		SRTPOptional: true,
		ICE:          true,
	})
	cfg.Devices = append(cfg.Devices, Device{
		ID:        "t5c6",
		Extension: "102",
		Password:  "test-only-device-password-5",
		Transport: TransportTCP,
		Codecs:    []string{"alaw"},
	})
	cfg.Trunks = []Trunk{
		{
			ID:        "t2",
			Mode:      TrunkAddress,
			Host:      "198.51.100.7",
			Port:      5070,
			Transport: TransportTCP,
			Match:     []string{"198.51.100.0/28"},
			Codecs:    []string{"alaw"},
			DIDs:      []string{"+493023125200"},
		},
		{
			ID:                  "t1",
			Mode:                TrunkRegister,
			Host:                "203.0.113.20",
			Transport:           TransportUDP,
			Username:            "23125100",
			Password:            "test-only;trunk#password",
			FromUser:            "23125100",
			FromDomain:          "sip.example.com",
			ContactUser:         "23125100",
			Codecs:              []string{"alaw", "ulaw", "g722"},
			SendPAI:             true,
			RegistrationSeconds: 600,
			DIDs:                []string{"+493023125100", "+493023125101"},
		},
		{
			// A trunk like Telekom's: registration through an outbound
			// proxy found by NAPTR and SRV, a separate registration
			// identity, a digest realm, optional SRTP, T.38, session
			// timers, CRLF keep-alives and no NAT helpers. It signs in for
			// a whole block of numbers (#211).
			ID:                    "t4",
			BulkRegistration:      true,
			Mode:                  TrunkRegister,
			Host:                  "sip-trunk.example.net",
			Transport:             TransportTLS,
			Username:              "3023125000",
			AuthUsername:          "user@example.net",
			Password:              "test-only-trunk-password-3",
			FromDomain:            "sip-trunk.example.net",
			ClientDomain:          "reg.example.net",
			ClientPort:            5061,
			ServerUser:            "3023125000",
			Realm:                 "example.net",
			OutboundProxy:         "proxy.example.net",
			Codecs:                []string{"g722", "alaw"},
			SendPAI:               true,
			SRTPOptional:          true,
			T38:                   true,
			DTMF:                  "rfc4733",
			SessionTimers:         "yes",
			SessionMinSeconds:     90,
			SessionExpiresSeconds: 1800,
			QualifySeconds:        -1,
			KeepAliveSeconds:      30,
			NATOff:                true,
			RegistrationSeconds:   600,
			DIDs:                  []string{"+493023125000"},
		},
	}
	cfg.Trunks = append(cfg.Trunks,
		// A bridge's two ends: another system registers at b5, and b6
		// registers at another system.
		Trunk{ID: "b5", Mode: TrunkPeer, Transport: TransportUDP, Password: "test-only-bridge-password-5", Codecs: []string{"g722", "alaw"}, SendPAI: true},
		Trunk{
			ID: "b6", Mode: TrunkRegister, Host: "pbx-b.example.net", Transport: TransportTLS, Username: "trk-b2",
			Password: "test-only-bridge-password-6", FromUser: "trk-b2", Codecs: []string{"g722", "alaw"}, SendPAI: true,
		},
	)
	cfg.Emergency = Emergency{
		Countries: []string{"DE"},
		Route:     []EmergencyHop{{TrunkID: "t1", CallerID: "+493023125100", Chosen: true}, {TrunkID: "t2"}},
		Aliases:   map[string]string{"0110": "110", "0112": "112"},
	}
	cfg.InboundFallback = InboundFallback{
		DeviceIDs:   []string{"d1a2", "w9c8"},
		Number:      "+491713920023",
		TrunkID:     "t1",
		Mark:        "40718263955104827361",
		RingSeconds: 45,
	}
	cfg.Hints = []Hint{
		{Extension: "101", DeviceIDs: []string{"d2b3"}},
		{Extension: "100", DeviceIDs: []string{"d1a2", "w9c8"}, Presence: true, CustomState: true, Department: "2"},
	}
	cfg.SubscribeScopes = []SubscribeScope{{ID: "s1", Departments: []string{"3", "2"}}}
	for i := range cfg.Devices {
		if cfg.Devices[i].ID == "d1a2" {
			cfg.Devices[i].SubscribeScope = "s1"
		}
	}
	cfg.MusicOnHold = []MusicOnHoldClass{
		{Name: "jazz", Directory: "/var/lib/neopbx/moh/jazz", Sort: "alpha", Revision: "0a1b2c3d4e5f"},
		{Name: "default", Directory: "/var/lib/neopbx/moh/default"},
	}
	cfg.Fax = Fax{Enabled: true}
	cfg.Modules = append(sampleRequiredModules(), "bridge_native_rtp", "codec_alaw", "codec_ulaw", "codec_g722")
	return cfg
}

// sampleRequiredModules lists what the sample's files need.
func sampleRequiredModules() []string {
	return []string{
		"app_dial", "app_stack", "app_stasis", "bridge_simple", "chan_pjsip", "func_callerid", "func_channel", "func_db", "func_logic", "func_presencestate", "func_strings",
		"pbx_config", "res_ari", "res_fax", "res_fax_spandsp", "res_format_attr_h264", "res_format_attr_vp8", "res_http_websocket", "res_musiconhold", "res_mwi_external",
		"res_pjsip", "res_pjsip_authenticator_digest", "res_pjsip_caller_id",
		"res_pjsip_dialog_info_body_generator", "res_pjsip_endpoint_identifier_ip",
		"res_pjsip_endpoint_identifier_user", "res_pjsip_exten_state", "res_pjsip_header_funcs", "res_pjsip_mwi",
		"res_pjsip_mwi_body_generator", "res_pjsip_nat",
		"res_pjsip_outbound_authenticator_digest", "res_pjsip_outbound_registration",
		"res_pjsip_pidf_body_generator", "res_pjsip_pubsub", "res_pjsip_registrar",
		"res_pjsip_sdp_rtp", "res_pjsip_session", "res_pjsip_t38",
		"res_pjsip_transport_websocket", "res_rtp_asterisk", "res_srtp", "res_stasis", "res_stasis_device_state",
	}
}
