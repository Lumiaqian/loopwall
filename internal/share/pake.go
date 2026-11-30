package share

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

const pakeSuite = "loopwall-v4-cpace-21-ristretto255"

var ErrPAKEUnsupported = errors.New("对方不支持安全六位码配对，请升级对方或手动选择完整配对码")

type pakeStartRequest struct{ Device, Name, Nonce, Suite string }
type pakeOffer struct {
	Session string
	Public  []byte
}
type pakeFinishRequest struct {
	Device, Session     string
	Public, MAC, Sealed []byte
}
type pakeAnswer struct{ MAC, Sealed []byte }
type pakeContext struct{ sid, serverAD, clientAD []byte }

func pairingContext(clientNonce, serverNonce, server, sfp, client, cfp string) pakeContext {
	return pakeContext{cpaceLV([]byte(clientNonce), []byte(serverNonce)), cpaceLV([]byte(pakeSuite), []byte("S"), []byte(server), []byte(sfp)), cpaceLV([]byte(pakeSuite), []byte("C"), []byte(client), []byte(cfp))}
}
func (p pakeContext) exchange(code string) (cpaceExchange, error) {
	return startCPace([]byte(code), cpaceLV(p.serverAD, p.clientAD), p.sid)
}

type pakePending struct {
	device, name, fp string
	expires          time.Time
	binding          pakeContext
	exchange         cpaceExchange
}

func tokenCipher(isk [64]byte, role string) (cipher.AEAD, error) {
	key, err := hkdf.Key(sha512.New, isk[:], nil, pakeSuite+" token "+role, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}
func (s *Server) pakeStart(w http.ResponseWriter, r *http.Request) {
	var q pakeStartRequest
	fp, ok := peerFingerprint(r)
	if !ok || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&q) != nil || q.Device == "" || len(q.Device) > 64 || len(q.Name) > 128 || !hex64(q.Nonce) || q.Suite != pakeSuite {
		http.Error(w, "invalid start", 400)
		return
	}
	sfp, err := s.store.CertFingerprint()
	if err != nil {
		http.Error(w, "local identity unavailable", 500)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.store.checkIdentity(q.Device, fp) != nil {
		http.Error(w, "identity changed", 409)
		return
	}
	if s.code == "" {
		http.Error(w, "code expired", 403)
		return
	}
	now := time.Now()
	for id, p := range s.pending {
		if !now.Before(p.expires) || p.fp == fp {
			delete(s.pending, id)
		}
	}
	if len(s.pending) >= 8 {
		http.Error(w, "busy", 429)
		return
	}
	id := randomHex(32)
	ctx := pairingContext(q.Nonce, id, s.store.Device(), sfp, q.Device, fp)
	x, err := ctx.exchange(s.code)
	if err != nil {
		http.Error(w, "exchange unavailable", 500)
		return
	}
	if s.pending == nil {
		s.pending = make(map[string]pakePending)
	}
	s.pending[id] = pakePending{q.Device, q.Name, fp, now.Add(30 * time.Second), ctx, x}
	writeJSON(w, pakeOffer{id, x.public})
}
func (s *Server) pakeFinish(w http.ResponseWriter, r *http.Request) {
	var q pakeFinishRequest
	fp, ok := peerFingerprint(r)
	if !ok || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&q) != nil {
		http.Error(w, "invalid finish", 400)
		return
	}
	s.mu.Lock()
	a, status := s.finishLocked(q, fp)
	s.mu.Unlock()
	if status != 200 {
		if status == 403 {
			time.Sleep(s.failDelay)
		}
		http.Error(w, http.StatusText(status), status)
		return
	}
	writeJSON(w, a)
}
func (s *Server) finishLocked(q pakeFinishRequest, fp string) (a pakeAnswer, status int) {
	p, ok := s.pending[q.Session]
	if !ok || p.fp != fp || p.device != q.Device {
		return a, 403
	}
	delete(s.pending, q.Session)
	if s.code == "" || !time.Now().Before(p.expires) {
		return a, 403
	}
	if s.store.checkIdentity(p.device, fp) != nil {
		return a, 409
	}
	ctx := p.binding
	shared, err := p.exchange.sharedPoint(q.Public)
	if err != nil {
		return a, 400
	}
	isk := cpaceISK(ctx.sid, shared, p.exchange.public, ctx.serverAD, q.Public, ctx.clientAD)
	if !hmac.Equal(q.MAC, cpaceConfirmation(ctx.sid, isk, q.Public, ctx.clientAD)) {
		s.failures++
		if s.failures >= maxFailures {
			s.code = ""
			clear(s.pending)
		}
		return a, 403
	}
	ca, err := tokenCipher(isk, "client")
	if err != nil {
		return a, 500
	}
	back, err := ca.Open(nil, nil, q.Sealed, ctx.sid)
	if err != nil || !hex64(string(back)) {
		return a, 400
	}
	sa, err := tokenCipher(isk, "server")
	if err != nil {
		return a, 500
	}
	token := randomHex(32)
	if err = s.store.commitPair(q.Device, p.name, fp, token, string(back)); err != nil {
		if errors.Is(err, ErrChangedCertificate) {
			return a, 409
		}
		return a, 500
	}
	s.rotateCodeLocked()
	return pakeAnswer{cpaceConfirmation(ctx.sid, isk, p.exchange.public, ctx.serverAD), sa.Seal(nil, nil, []byte(token), ctx.sid)}, 200
}

func (c *Client) pairPAKE(ctx context.Context, peer Peer, code string) error {
	cert, err := c.store.Certificate()
	if err != nil {
		return err
	}
	device := c.store.Device()
	var seen string
	post := func(path string, body, reply any) error {
		hc := httpClient(&cert, func(fp string) error {
			if seen != "" && seen != fp {
				return ErrChangedCertificate
			}
			return c.store.checkIdentity(peer.Device, fp)
		}, func(fp string) error { seen = fp; return nil }, 15*time.Second)
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, "POST", "https://"+peer.Addr+"/v1/pair/pake/"+path, bytes.NewReader(b))
		if err != nil {
			return err
		}
		resp, err := hc.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		switch resp.StatusCode {
		case 200:
			return json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(reply)
		case 403:
			return ErrWrongCode
		case 404:
			return ErrPAKEUnsupported
		case 409:
			return ErrChangedCertificate
		default:
			return errors.New(resp.Status)
		}
	}
	var offer pakeOffer
	nonce := randomHex(32)
	if err = post("start", pakeStartRequest{device, c.name, nonce, pakeSuite}, &offer); err != nil {
		return err
	}
	if !hex64(offer.Session) {
		return ErrCodeFormat
	}
	binding := pairingContext(nonce, offer.Session, peer.Device, seen, device, Fingerprint(cert.Certificate[0]))
	x, err := binding.exchange(code)
	if err != nil {
		return err
	}
	shared, err := x.sharedPoint(offer.Public)
	if err != nil {
		return err
	}
	isk := cpaceISK(binding.sid, shared, offer.Public, binding.serverAD, x.public, binding.clientAD)
	back := randomHex(32)
	ca, err := tokenCipher(isk, "client")
	if err != nil {
		return err
	}
	var answer pakeAnswer
	err = post("finish", pakeFinishRequest{device, offer.Session, x.public, cpaceConfirmation(binding.sid, isk, x.public, binding.clientAD), ca.Seal(nil, nil, []byte(back), binding.sid)}, &answer)
	if err != nil {
		return err
	}
	if !hmac.Equal(answer.MAC, cpaceConfirmation(binding.sid, isk, offer.Public, binding.serverAD)) {
		return ErrWrongCode
	}
	sa, err := tokenCipher(isk, "server")
	if err != nil {
		return err
	}
	token, err := sa.Open(nil, nil, answer.Sealed, binding.sid)
	if err != nil || !hex64(string(token)) {
		return ErrWrongCode
	}
	return c.store.commitPair(peer.Device, peer.Name, seen, back, string(token))
}
