// Package share lets Macs on a local network pull copies of each other's
// videos: a server that shares this Mac's library over HTTPS to the
// devices paired with it, and a client that pairs with other Macs and
// downloads from them. Bonjour, which finds them, is the platform's.
package share

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Lumiaqian/loopwall/internal/catalog"
)

// Granted is a device paired to pull from this Mac.
type Granted struct {
	Name      string `json:"name"`
	TokenHash string `json:"tokenHash"` // SHA-256 of its token, hex
	PairedAt  int64  `json:"pairedAt"`
	// ClientFingerprint is the SHA-256, hex, of the certificate the device
	// paired with: its requests must present that certificate as well as
	// the token. Empty for a pairing of the legacy kind, by token alone.
	ClientFingerprint string `json:"clientFingerprint,omitempty"`
}

// Paired is a Mac this one pulls from.
type Paired struct {
	Name        string `json:"name"`
	Token       string `json:"token"`
	Fingerprint string `json:"fingerprint"` // SHA-256 of its certificate, hex
	// Verified is a pairing made with a long code, which named the
	// peer's certificate before anything was sent. One made with six
	// digits, or kept from before there were long codes, pinned whatever
	// answered: it is legacy, and the peer may be an impostor.
	Verified bool `json:"verified,omitempty"`
}

// state is share.json: this Mac's identity, the devices granted its
// library, the Macs it pulls from, and what it pulled.
type state struct {
	Device  string             `json:"device"`
	Granted map[string]Granted `json:"granted,omitempty"`
	Peers   map[string]Paired  `json:"peers,omitempty"`
	// Imported maps a peer's device and its video's ID, "device/id", to
	// the local copy's ID.
	Imported map[string]string `json:"imported,omitempty"`
}

// Store keeps sharing's state in a directory, with the certificate the
// server presents. Its methods may be called from any goroutine.
type Store struct {
	dir string
	mu  sync.Mutex
	s   state

	certMu sync.Mutex
	cert   *tls.Certificate // loaded once
}

// OpenStore loads the state kept in dir, making this Mac's identity the
// first time.
func OpenStore(dir string) (*Store, error) {
	st := &Store{dir: dir}
	b, err := os.ReadFile(st.path())
	switch {
	case err == nil:
		if err = json.Unmarshal(b, &st.s); err != nil {
			return nil, err
		}
	case !os.IsNotExist(err):
		return nil, err
	}
	if st.s.Device == "" {
		st.s.Device = randomHex(16)
		if err = st.saveLocked(); err != nil {
			return nil, err
		}
	}
	return st, nil
}

func (st *Store) path() string { return filepath.Join(st.dir, "share.json") }

func (st *Store) saveLocked() error { return catalog.AtomicJSON(st.path(), st.s) }

// Device is this Mac's identifier, which its Bonjour record carries.
func (st *Store) Device() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.s.Device
}

// Grant records a device paired to pull from this Mac, by its token's hash
// and, unless empty, the fingerprint of the certificate it must present.
func (st *Store) Grant(device, name, token, clientFingerprint string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	if err := st.checkIdentityLocked(device, clientFingerprint); err != nil {
		return err
	}
	if st.s.Granted == nil {
		st.s.Granted = map[string]Granted{}
	}
	st.s.Granted[device] = Granted{Name: name, TokenHash: hashHex(token), PairedAt: time.Now().Unix(), ClientFingerprint: clientFingerprint}
	return st.saveLocked()
}

// Revoke forgets a device paired to pull from this Mac.
func (st *Store) Revoke(device string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	delete(st.s.Granted, device)
	return st.saveLocked()
}

// Granted returns the devices paired to pull from this Mac.
func (st *Store) Granted() map[string]Granted {
	st.mu.Lock()
	defer st.mu.Unlock()
	out := make(map[string]Granted, len(st.s.Granted))
	for k, v := range st.s.Granted {
		out[k] = v
	}
	return out
}

func (st *Store) granted(device string) (Granted, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	g, ok := st.s.Granted[device]
	return g, ok
}

// restoreGrant puts back a grant as it was, its token's hash and all.
func (st *Store) restoreGrant(device string, g Granted) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.s.Granted == nil {
		st.s.Granted = map[string]Granted{}
	}
	st.s.Granted[device] = g
	return st.saveLocked()
}

// Pair records a Mac this one pulls from.
func (st *Store) Pair(device string, p Paired) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	fp := ""
	if p.Verified {
		fp = p.Fingerprint
	}
	if err := st.checkIdentityLocked(device, fp); err != nil {
		return err
	}
	if st.s.Peers == nil {
		st.s.Peers = map[string]Paired{}
	}
	st.s.Peers[device] = p
	return st.saveLocked()
}

// Unpair forgets a Mac this one pulls from.
func (st *Store) Unpair(device string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	delete(st.s.Peers, device)
	return st.saveLocked()
}

// Paired returns how this Mac pulls from device, if it is paired.
func (st *Store) Paired(device string) (Paired, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	p, ok := st.s.Peers[device]
	return p, ok
}

// Imported returns the local ID of the copy of device's video id, if one
// was pulled.
func (st *Store) Imported(device, id string) (string, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	local, ok := st.s.Imported[device+"/"+id]
	return local, ok
}

// RecordImport remembers that device's video id was pulled as local.
func (st *Store) RecordImport(device, id, local string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.s.Imported == nil {
		st.s.Imported = map[string]string{}
	}
	st.s.Imported[device+"/"+id] = local
	return st.saveLocked()
}

// Certificate returns the certificate this Mac presents, as the server and
// as a client, making it the first time: self-signed, as the devices pin
// its fingerprint on pairing.
func (st *Store) Certificate() (tls.Certificate, error) {
	st.certMu.Lock()
	defer st.certMu.Unlock()
	if st.cert == nil {
		c, err := st.loadCertificate()
		if err != nil {
			return tls.Certificate{}, err
		}
		st.cert = &c
	}
	return *st.cert, nil
}

// CertFingerprint is the fingerprint of Certificate, in hex.
func (st *Store) CertFingerprint() (string, error) {
	c, err := st.Certificate()
	if err != nil {
		return "", err
	}
	return Fingerprint(c.Certificate[0]), nil
}

func (st *Store) loadCertificate() (tls.Certificate, error) {
	certPath, keyPath := filepath.Join(st.dir, "share-cert.pem"), filepath.Join(st.dir, "share-key.pem")
	if c, err := tls.LoadX509KeyPair(certPath, keyPath); err == nil {
		return c, nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return tls.Certificate{}, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "Loopwall " + st.Device()},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().AddDate(20, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return tls.Certificate{}, err
	}
	if err = os.MkdirAll(st.dir, 0700); err != nil {
		return tls.Certificate{}, err
	}
	if err = os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0600); err != nil {
		return tls.Certificate{}, err
	}
	if err = os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600); err != nil {
		return tls.Certificate{}, err
	}
	return tls.LoadX509KeyPair(certPath, keyPath)
}

// Fingerprint is the SHA-256 of a certificate, hex, which pairing pins.
func Fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

func hashHex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(errors.New("share: no randomness: " + err.Error()))
	}
	return hex.EncodeToString(b)
}

func (st *Store) checkIdentity(device, fp string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.checkIdentityLocked(device, fp)
}

func (st *Store) checkIdentityLocked(device, fp string) error {
	if p := st.s.Peers[device]; p.Verified && p.Fingerprint != fp {
		return ErrChangedCertificate
	}
	if pin := st.s.Granted[device].ClientFingerprint; pin != "" && pin != fp {
		return ErrChangedCertificate
	}
	return nil
}

// commitPair saves both directions in one atomic replacement.
func (st *Store) commitPair(device, name, fp, incoming, outgoing string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	if err := st.checkIdentityLocked(device, fp); err != nil {
		return err
	}
	next := st.s
	next.Granted = make(map[string]Granted, len(st.s.Granted)+1)
	maps.Copy(next.Granted, st.s.Granted)
	next.Peers = make(map[string]Paired, len(st.s.Peers)+1)
	maps.Copy(next.Peers, st.s.Peers)
	next.Peers[device] = Paired{Name: name, Fingerprint: fp, Token: outgoing, Verified: true}
	next.Granted[device] = Granted{Name: name, ClientFingerprint: fp, TokenHash: hashHex(incoming), PairedAt: time.Now().Unix()}
	if err := catalog.AtomicJSON(st.path(), next); err != nil {
		return err
	}
	st.s = next
	return nil
}
