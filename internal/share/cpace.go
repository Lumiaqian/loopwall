package share

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha512"
	"encoding/binary"
	"errors"

	ristretto "github.com/bwesterb/go-ristretto"
	"github.com/cloudflare/circl/group"
)

const cpaceDSI = "CPaceRistretto255"

// cpaceLV implements draft-irtf-cfrg-cpace-21 Appendix A's LEB128 lengths.
func cpaceLV(fields ...[]byte) []byte {
	var out []byte
	for _, field := range fields {
		out = binary.AppendUvarint(out, uint64(len(field)))
		out = append(out, field...)
	}
	return out
}

func cpaceGenerator(password, ci, sid []byte) (group.Element, error) {
	prefix := cpaceLV([]byte(cpaceDSI), password)
	padding := make([]byte, max(0, sha512.BlockSize-len(prefix)-1))
	input := append(prefix, cpaceLV(padding, ci, sid)...)
	// DeriveDalek hashes once with SHA-512 and maps both digest halves.
	encoded := new(ristretto.Point).DeriveDalek(input).Bytes()
	return decodeCPacePoint(encoded[:])
}

func decodeCPacePoint(encoded []byte) (group.Element, error) {
	point := group.Ristretto255.NewElement()
	if err := point.UnmarshalBinary(encoded); err != nil {
		return nil, err
	}
	if point.IsIdentity() {
		return nil, errors.New("CPace identity element")
	}
	return point, nil
}

func cpaceISK(sid, shared, ya, ada, yb, adb []byte) [sha512.Size]byte {
	return sha512.Sum512(cpaceLV([]byte(cpaceDSI+"_ISK"), sid, shared, ya, ada, yb, adb))
}

// Each exchange owns a fresh secret scalar. Only the public encoding is sent.
type cpaceExchange struct {
	secret group.Scalar
	public []byte
}

func startCPace(password, ci, sid []byte) (cpaceExchange, error) {
	generator, err := cpaceGenerator(password, ci, sid)
	if err != nil {
		return cpaceExchange{}, err
	}
	secret := group.Ristretto255.RandomNonZeroScalar(rand.Reader)
	public, err := group.Ristretto255.NewElement().Mul(generator, secret).MarshalBinary()
	if err != nil {
		return cpaceExchange{}, err
	}
	return cpaceExchange{secret: secret, public: public}, nil
}

func (e cpaceExchange) sharedPoint(peer []byte) ([]byte, error) {
	p, err := decodeCPacePoint(peer)
	if err != nil {
		return nil, err
	}
	k := group.Ristretto255.NewElement().Mul(p, e.secret)
	if k.IsIdentity() {
		return nil, errors.New("CPace shared identity")
	}
	return k.MarshalBinary()
}

// cpaceConfirmation authenticates one role's encoded public point and AD (§10.4).
func cpaceConfirmation(sid []byte, isk [sha512.Size]byte, public, ad []byte) []byte {
	h := sha512.New()
	h.Write([]byte("CPaceMac"))
	h.Write(sid)
	h.Write(isk[:])
	mac := hmac.New(sha512.New, h.Sum(nil))
	mac.Write(cpaceLV(public, ad))
	return mac.Sum(nil)
}
