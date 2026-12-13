package lighthouse

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"time"

	"github.com/basilyes/friends_network/internal/ids"
	"github.com/basilyes/friends_network/internal/pki"
)

// InitOptions controls lighthouse initialization.
type InitOptions struct {
	Dir               string
	Name              string
	PublicHost        string
	ClaimAddr         string
	AdminAddr         string
	ClaimPort         int
	TransferPortStart int
	TransferPortEnd   int
	UDPPortStart      int
	UDPPortEnd        int
	// UDPPort is the deprecated single-port alias for a one-port range.
	UDPPort    int
	NebulaMode string
	Now        time.Time
}

// InitResult reports the generated lighthouse details. Initialization creates
// no claim code; the operator mints one explicitly with a claim-code command.
type InitResult struct {
	InstanceID string
	TLSPin     string
	Dir        string
}

// Init creates a lighthouse instance. It generates the identity keypair, the
// Nebula keypair, and a self-signed claim TLS certificate. It never generates a
// claim code or URL.
func Init(opts InitOptions) (*InitResult, error) {
	if opts.Now.IsZero() {
		opts.Now = time.Now()
	}
	if err := EnsureMissing(opts.Dir); err != nil {
		return nil, err
	}
	if opts.PublicHost == "" {
		return nil, fmt.Errorf("public host is required")
	}
	cfg := DefaultConfig(opts.Name, opts.PublicHost)
	if opts.ClaimAddr != "" {
		cfg.ClaimAddr = opts.ClaimAddr
	}
	if opts.AdminAddr != "" {
		cfg.AdminAddr = opts.AdminAddr
	}
	if opts.ClaimPort != 0 {
		cfg.ClaimPort = opts.ClaimPort
	}
	if opts.TransferPortStart != 0 {
		cfg.TransferPortStart = opts.TransferPortStart
	}
	if opts.TransferPortEnd != 0 {
		cfg.TransferPortEnd = opts.TransferPortEnd
	}
	if opts.UDPPortStart != 0 {
		cfg.UDPPortStart = opts.UDPPortStart
		cfg.UDPPortEnd = opts.UDPPortEnd
	}
	if opts.UDPPortEnd != 0 {
		cfg.UDPPortEnd = opts.UDPPortEnd
	}
	if opts.UDPPortStart == 0 && opts.UDPPortEnd == 0 && opts.UDPPort != 0 {
		cfg.UDPPortStart = opts.UDPPort
		cfg.UDPPortEnd = opts.UDPPort
	}
	if opts.NebulaMode != "" {
		cfg.NebulaMode = opts.NebulaMode
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	paths := Layout(opts.Dir)
	for _, d := range []string{paths.Dir, paths.ConfigDir, paths.DataDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, err
		}
	}
	if err := cfg.Save(paths.ConfigPath); err != nil {
		return nil, err
	}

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
	state := &State{
		InstanceID:      ids.New("lh"),
		Name:            cfg.Name,
		IdentityPubKey:  base64.StdEncoding.EncodeToString(idPub),
		IdentityPrivPEM: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: idKeyPEM})),
		NebulaPubKey:    pki.NebulaPublicPEM(nebPub),
		NebulaPrivPEM:   pki.NebulaPrivatePEM(nebPriv),
		TLSCertPEM:      certPEM,
		TLSKeyPEM:       keyPEM,
		TLSPin:          pin,
	}
	if err := SaveState(paths.StatePath, state); err != nil {
		return nil, err
	}
	return &InitResult{InstanceID: state.InstanceID, TLSPin: pin, Dir: opts.Dir}, nil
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
