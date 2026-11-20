// Package authtest has a software passkey device for tests.
package authtest

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"testing"

	"github.com/fxamacker/cbor/v2"
)

var b64 = base64.RawURLEncoding

// Device is a software passkey authenticator, as a browser and a phone
// would be together.
type Device struct {
	keys    map[string]*ecdsa.PrivateKey // credential id → key
	handles map[string][]byte
	rpIDs   map[string]string
	count   uint32
}

func NewDevice() *Device {
	return &Device{keys: map[string]*ecdsa.PrivateKey{}, handles: map[string][]byte{}, rpIDs: map[string]string{}}
}

func options(t testing.TB, v any) map[string]any {
	t.Helper()
	b, _ := json.Marshal(v)
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m["publicKey"].(map[string]any)
}

func clientData(typ, challenge, origin string) []byte {
	b, _ := json.Marshal(map[string]any{"type": typ, "challenge": challenge, "origin": origin, "crossOrigin": false})
	return b
}

// Create answers navigator.credentials.create.
func (d *Device) Create(t testing.TB, opts any, origin string) []byte {
	t.Helper()
	pk := options(t, opts)
	rpID := pk["rp"].(map[string]any)["id"].(string)
	handle, _ := b64.DecodeString(pk["user"].(map[string]any)["id"].(string))
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	id := make([]byte, 16)
	_, _ = rand.Read(id)
	d.keys[string(id)], d.handles[string(id)], d.rpIDs[string(id)] = key, handle, rpID

	x, y := make([]byte, 32), make([]byte, 32)
	key.PublicKey.X.FillBytes(x)
	key.PublicKey.Y.FillBytes(y)
	cose, _ := cbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: x, -3: y})
	rpHash := sha256.Sum256([]byte(rpID))
	var auth bytes.Buffer
	auth.Write(rpHash[:])
	auth.WriteByte(0x45) // user present, verified, attested data
	_ = binary.Write(&auth, binary.BigEndian, uint32(0))
	auth.Write(make([]byte, 16)) // AAGUID
	_ = binary.Write(&auth, binary.BigEndian, uint16(len(id)))
	auth.Write(id)
	auth.Write(cose)
	att, _ := cbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": auth.Bytes()})
	b, _ := json.Marshal(map[string]any{
		"id": b64.EncodeToString(id), "rawId": b64.EncodeToString(id), "type": "public-key",
		"response": map[string]any{
			"clientDataJSON":    b64.EncodeToString(clientData("webauthn.create", pk["challenge"].(string), origin)),
			"attestationObject": b64.EncodeToString(att),
		},
		"clientExtensionResults": map[string]any{},
	})
	return b
}

// Get answers navigator.credentials.get with a passkey for the address.
func (d *Device) Get(t testing.TB, opts any, origin string) []byte {
	t.Helper()
	pk := options(t, opts)
	rpID := pk["rpId"].(string)
	var id string
	for k, r := range d.rpIDs {
		if r == rpID {
			id = k
		}
	}
	if id == "" {
		t.Fatalf("no passkey for %s on this device", rpID)
	}
	d.count++
	rpHash := sha256.Sum256([]byte(rpID))
	var auth bytes.Buffer
	auth.Write(rpHash[:])
	auth.WriteByte(0x05)
	_ = binary.Write(&auth, binary.BigEndian, d.count)
	cd := clientData("webauthn.get", pk["challenge"].(string), origin)
	cdHash := sha256.Sum256(cd)
	digest := sha256.Sum256(append(auth.Bytes(), cdHash[:]...))
	sig, _ := ecdsa.SignASN1(rand.Reader, d.keys[id], digest[:])
	b, _ := json.Marshal(map[string]any{
		"id": b64.EncodeToString([]byte(id)), "rawId": b64.EncodeToString([]byte(id)), "type": "public-key",
		"response": map[string]any{
			"clientDataJSON":    b64.EncodeToString(cd),
			"authenticatorData": b64.EncodeToString(auth.Bytes()),
			"signature":         b64.EncodeToString(sig),
			"userHandle":        b64.EncodeToString(d.handles[id]),
		},
		"clientExtensionResults": map[string]any{},
	})
	return b
}
