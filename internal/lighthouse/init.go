package lighthouse

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"math/big"
	"time"

	"github.com/basilyes/friends_network/internal/ids"
	"github.com/basilyes/friends_network/internal/pki"
)

// newState creates first-run lighthouse state from an already validated config.
// It generates the identity keypair, the Nebula keypair, and a self-signed
// claim TLS certificate and never creates a claim code or URL.
func newState(cfg *Config) (*State, error) {
	idPub, idPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	nebPub, nebPriv, err := pki.GenerateNebulaKey()
	if err != nil {
		return nil, err
	}
	certPEM, keyPEM, pin, err := selfSignedTLS(cfg.Name)
	if err != nil {
		return nil, err
	}
	idKeyPEM, err := x509.MarshalPKCS8PrivateKey(idPriv)
	if err != nil {
		return nil, err
	}
	return &State{
		InstanceID:      ids.New("lh"),
		Name:            cfg.Name,
		IdentityPubKey:  base64.StdEncoding.EncodeToString(idPub),
		IdentityPrivPEM: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: idKeyPEM})),
		NebulaPubKey:    pki.NebulaPublicPEM(nebPub),
		NebulaPrivPEM:   pki.NebulaPrivatePEM(nebPriv),
		TLSCertPEM:      certPEM,
		TLSKeyPEM:       keyPEM,
		TLSPin:          pin,
	}, nil
}

func selfSignedTLS(name string) (certPEM, keyPEM, pin string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", "", err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return "", "", "", err
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: name, Organization: []string{"friendsnet"}},
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().AddDate(1, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{name},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		return "", "", "", err
	}
	certPEM = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	keyDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return "", "", "", err
	}
	keyPEM = string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}))
	parsed, perr := x509.ParseCertificate(der)
	if perr != nil {
		return "", "", "", perr
	}
	pin, err = pki.SPKIFingerprint(parsed)
	if err != nil {
		return "", "", "", err
	}
	return certPEM, keyPEM, pin, nil
}
