package share

import (
	"bytes"
	"crypto/hmac"
	"encoding/hex"
	"testing"

	"github.com/cloudflare/circl/group"
)

// draft-irtf-cfrg-cpace-21 Appendix B.3 (initiator/responder order).
func TestCPaceRistrettoVector(t *testing.T) {
	decode := func(s string) []byte {
		t.Helper()
		b, err := hex.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	check := func(label string, b []byte, want string) {
		t.Helper()
		if hex.EncodeToString(b) != want {
			t.Fatalf("%s: got %x, want %s", label, b, want)
		}
	}
	encode := func(p group.Element) []byte {
		t.Helper()
		b, err := p.MarshalBinary()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	sid := decode("7e4b4791d6a8ef019b936c79fb7f2c57")
	g, err := cpaceGenerator([]byte("Password"), []byte("\x0bA_initiator\x0bB_responder"), sid)
	if err != nil {
		t.Fatal(err)
	}
	check("generator", encode(g), "222b6b195fe84b1652badb6f6a3ae3d24341e7306967f0b8115b40d5698c7e56")
	mul := func(p group.Element, scalar string) group.Element {
		t.Helper()
		s := group.Ristretto255.NewScalar()
		if err := s.UnmarshalBinary(decode(scalar)); err != nil {
			t.Fatal(err)
		}
		return group.Ristretto255.NewElement().Mul(p, s)
	}
	const a = "da3d23700a9e5699258aef94dc060dfda5ebb61f02a5ea77fad53f4ff0976d08"
	const b = "d2316b454718c35362d83d69df6320f38578ed5984651435e2949762d900b80d"
	ya, yb := mul(g, a), mul(g, b)
	check("Ya", encode(ya), "d6bac480f2c386c394efc7c47adb9925dcd2630b64f240c50f8d0eec482b9157")
	check("Yb", encode(yb), "3ea7e0b19560d7c0b0f5734f63b955286dfa8232b5ebe63324e2d9e7433f7258")
	const k = "80b69a8a76457ab6a4d7f887a4bf6b55a2f80ac19c333f917a05fc9887c8b40f"
	shared := encode(mul(yb, a))
	check("K initiator", shared, k)
	check("K responder", encode(mul(ya, b)), k)
	isk := cpaceISK(sid, shared, encode(ya), []byte("ADa"), encode(yb), []byte("ADb"))
	check("ISK", isk[:], "b69effbf61b51d56401c0f65601abe428de8206feaaf0e32198896dcae7b35cd2b38950a39dfd5d4a79164614c2984f7daa460b588c1e80c3fa2068af7900447")
}

func TestCPaceRejectsInvalidPoint(t *testing.T) {
	for name, encoded := range map[string][]byte{
		"empty":                      nil,
		"short":                      make([]byte, 31),
		"long":                       make([]byte, 33),
		"identity":                   make([]byte, 32),
		"negative":                   append([]byte{1}, make([]byte, 31)...),
		"noncanonical field modulus": append(append([]byte{0xed}, bytes.Repeat([]byte{0xff}, 30)...), 0x7f),
	} {
		t.Run(name, func(t *testing.T) {
			p, err := decodeCPacePoint(encoded)
			if err == nil || p != nil {
				t.Fatal("invalid point accepted")
			}
		})
	}
}

func TestCPaceServerFirstIdentityConfirmation(t *testing.T) {
	sid := cpaceLV([]byte("client nonce"), []byte("server nonce"))
	password := []byte("000007")
	ci := []byte("synthetic device identities")
	server, err := startCPace(password, ci, sid)
	if err != nil {
		t.Fatal(err)
	}
	client, err := startCPace(password, ci, sid)
	if err != nil {
		t.Fatal(err)
	}
	sk, err := server.sharedPoint(client.public)
	if err != nil {
		t.Fatal(err)
	}
	ck, err := client.sharedPoint(server.public)
	if err != nil {
		t.Fatal(err)
	}
	serverAD := cpaceLV([]byte("S"), []byte("server"), []byte("server certificate"))
	clientAD := cpaceLV([]byte("C"), []byte("client"), []byte("client certificate"))
	expected := cpaceISK(sid, sk, server.public, serverAD, client.public, clientAD)
	for _, tc := range []struct {
		name  string
		ad    []byte
		match bool
	}{
		{"bound identities", clientAD, true},
		{"different certificate", cpaceLV([]byte("C"), []byte("client"), []byte("other certificate")), false},
		{"different role", cpaceLV([]byte("S"), []byte("client"), []byte("client certificate")), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			actual := cpaceISK(sid, ck, server.public, serverAD, client.public, tc.ad)
			got := cpaceConfirmation(sid, actual, client.public, tc.ad)
			want := cpaceConfirmation(sid, expected, client.public, clientAD)
			if hmac.Equal(got, want) != tc.match {
				t.Fatal("unexpected client confirmation result")
			}
		})
	}
}
