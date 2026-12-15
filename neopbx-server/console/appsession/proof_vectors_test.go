package appsession_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

type dpopVectorFile struct {
	Key        dpopVectorKey  `json:"key"`
	ClockUnix  int64          `json:"clock_unix"`
	Vectors    []dpopVector   `json:"vectors"`
	BadTargets []targetVector `json:"targets"`
}

type dpopVectorKey struct {
	ScalarHex  string `json:"scalar_hex"`
	X          string `json:"x"`
	Y          string `json:"y"`
	Thumbprint string `json:"thumbprint"`
}

type dpopVector struct {
	Name             string   `json:"name"`
	Method           string   `json:"method"`
	Address          string   `json:"address"`
	Path             string   `json:"path"`
	Target           string   `json:"target"`
	Token            string   `json:"token"`
	Ath              string   `json:"ath"`
	Jti              string   `json:"jti"`
	ProofParts       []string `json:"proof_parts"`
	ClientProofParts []string `json:"client_proof_parts,omitempty"`
}

type targetVector struct {
	Scheme string `json:"scheme"`
	Host   string `json:"host"`
	Path   string `json:"path"`
	Target string `json:"target"`
}

func fixedVectorKey(t *testing.T, scalarHex string) *ecdsa.PrivateKey {
	t.Helper()
	b, err := hex.DecodeString(scalarHex)
	if err != nil || len(b) != 32 {
		t.Fatalf("bad test scalar hex: %v", err)
	}
	curve := elliptic.P256()
	d := new(big.Int).SetBytes(b)
	x, y := curve.ScalarBaseMult(d.Bytes())
	return &ecdsa.PrivateKey{
		PublicKey: ecdsa.PublicKey{Curve: curve, X: x, Y: y},
		D:         d,
	}
}

func signFixedProof(t *testing.T, key *ecdsa.PrivateKey, at time.Time, jti, method, target, token string) string {
	t.Helper()
	b64 := base64.RawURLEncoding.EncodeToString
	head, err := json.Marshal(map[string]any{
		"typ": "dpop+jwt",
		"alg": "ES256",
		"jwk": map[string]string{
			"kty": "EC",
			"crv": "P-256",
			"x":   b64(key.X.FillBytes(make([]byte, 32))),
			"y":   b64(key.Y.FillBytes(make([]byte, 32))),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	claims := map[string]any{
		"jti": jti,
		"htm": method,
		"htu": target,
		"iat": at.Unix(),
	}
	if token != "" {
		sum := sha256.Sum256([]byte(token))
		claims["ath"] = b64(sum[:])
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	message := b64(head) + "." + b64(payload)
	hash := sha256.Sum256([]byte(message))
	r, s, err := ecdsa.Sign(rand.Reader, key, hash[:])
	if err != nil {
		t.Fatal(err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return message + "." + b64(sig)
}

func TestDPoPVectorsMatchServerVerifier(t *testing.T) {
	vectorPath := filepath.Join("testdata", "dpop_vectors.json")
	if os.Getenv("UPDATE_DPOP_VECTORS") == "1" {
		const scalarHex = "0102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f20"
		key := fixedVectorKey(t, scalarHex)
		b64 := base64.RawURLEncoding.EncodeToString
		x := b64(key.X.FillBytes(make([]byte, 32)))
		y := b64(key.Y.FillBytes(make([]byte, 32)))
		tpHash := sha256.Sum256([]byte(`{"crv":"P-256","kty":"EC","x":"` + x + `","y":"` + y + `"}`))
		at := time.Unix(1796655600, 0).UTC()
		accessTok := "npa_" + "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		refreshTok := "npr_" + "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		ath := func(tok string) string {
			if tok == "" {
				return ""
			}
			sum := sha256.Sum256([]byte(tok))
			return b64(sum[:])
		}
		specs := []dpopVector{
			{
				Name:    "public password sign-in without ath",
				Method:  "POST",
				Address: "https://pbx.example",
				Path:    "/api/app/sign-in/password",
				Target:  "https://pbx.example/api/app/sign-in/password",
				Jti:     "vector-jti-password-0001",
			},
			{
				Name:    "authenticated GET with access token and query stripped",
				Method:  "GET",
				Address: "https://pbx.example",
				Path:    "/api/me?limit=10",
				Target:  "https://pbx.example/api/me",
				Token:   accessTok,
				Ath:     ath(accessTok),
				Jti:     "vector-jti-api-get-0002",
			},
			{
				Name:    "refresh token rotation with custom port",
				Method:  "POST",
				Address: "https://pbx.example:8443",
				Path:    "/api/app/refresh",
				Target:  "https://pbx.example:8443/api/app/refresh",
				Token:   refreshTok,
				Ath:     ath(refreshTok),
				Jti:     "vector-jti-refresh-0003",
			},
			{
				Name:    "websocket upgrade uses https target and strips device query",
				Method:  "GET",
				Address: "https://pbx.example",
				Path:    "/ws/sip?device=dev-1",
				Target:  "https://pbx.example/ws/sip",
				Token:   accessTok,
				Ath:     ath(accessTok),
				Jti:     "vector-jti-wss-sip-0004",
			},
			{
				Name:    "loopback http development server",
				Method:  "GET",
				Address: "http://127.0.0.1:3376",
				Path:    "/ws/console-events",
				Target:  "http://127.0.0.1:3376/ws/console-events",
				Token:   accessTok,
				Ath:     ath(accessTok),
				Jti:     "vector-jti-loopback-0005",
			},
		}
		for i := range specs {
			specs[i].ProofParts = strings.Split(signFixedProof(t, key, at, specs[i].Jti, specs[i].Method, specs[i].Target, specs[i].Token), ".")
		}
		vf := dpopVectorFile{
			Key: dpopVectorKey{
				ScalarHex:  scalarHex,
				X:          x,
				Y:          y,
				Thumbprint: b64(tpHash[:]),
			},
			ClockUnix: at.Unix(),
			Vectors:   specs,
			BadTargets: []targetVector{
				{Scheme: "https", Host: "PBX.EXAMPLE:443", Path: "/api/me?limit=1", Target: "https://pbx.example/api/me"},
				{Scheme: "https", Host: "[2001:DB8::1]:443", Path: "/api/me", Target: "https://[2001:db8::1]/api/me"},
				{Scheme: "https", Host: "PBX.EXAMPLE:8443", Path: "/api/me?a=1", Target: "https://pbx.example:8443/api/me"},
				{Scheme: "http", Host: "127.0.0.1:80", Path: "/api/me", Target: "http://127.0.0.1/api/me"},
			},
		}
		if err := os.MkdirAll(filepath.Dir(vectorPath), 0o755); err != nil {
			t.Fatal(err)
		}
		out, err := json.MarshalIndent(vf, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(vectorPath, append(out, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	raw, err := os.ReadFile(vectorPath)
	if err != nil {
		t.Fatalf("read %s: %v", vectorPath, err)
	}
	var vf dpopVectorFile
	if err := json.Unmarshal(raw, &vf); err != nil {
		t.Fatalf("parse %s: %v", vectorPath, err)
	}

	for _, tv := range vf.BadTargets {
		r := httptest.NewRequest("GET", "http://internal.example"+tv.Path, nil)
		if got := appsession.Target(r, tv.Scheme, tv.Host); got != tv.Target {
			t.Errorf("Target(%s, %s, %s) = %q, want %q", tv.Scheme, tv.Host, tv.Path, got, tv.Target)
		}
	}

	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		at := time.Unix(vf.ClockUnix, 0).UTC()
		s := appsession.New(db, func() time.Time { return at })
		for _, v := range vf.Vectors {
			proof := strings.Join(v.ProofParts, ".")
			tp, err := s.Prove(ctx, proof, v.Method, v.Target, v.Token)
			if err != nil {
				t.Fatalf("%s: Prove rejected valid vector: %v", v.Name, err)
			}
			if tp != vf.Key.Thumbprint {
				t.Fatalf("%s: thumbprint = %q, want %q", v.Name, tp, vf.Key.Thumbprint)
			}
			if _, err := s.Prove(ctx, proof, v.Method, v.Target, v.Token); !errors.Is(err, appsession.ErrInvalid) {
				t.Fatalf("%s: replayed vector was not refused: %v", v.Name, err)
			}
			if len(v.ClientProofParts) == 3 {
				clientProof := strings.Join(v.ClientProofParts, ".")
				ctp, err := s.Prove(ctx, clientProof, v.Method, v.Target, v.Token)
				if err != nil {
					t.Fatalf("%s: Prove rejected Dart client proof: %v", v.Name, err)
				}
				if ctp != vf.Key.Thumbprint {
					t.Fatalf("%s: Dart client proof thumbprint = %q, want %q", v.Name, ctp, vf.Key.Thumbprint)
				}
			}
		}
	})
}
