// Package mtls holds the two TLS configurations every Torhaus service needs:
// one for listening inside the installation, one for calling another service.
//
// Both sides are the same idea. Inside an installation, nothing talks to
// anything without a certificate from the installation's own CA, and every
// certificate has a name we chose, so a log line can say which component acted
// rather than that something did.
package mtls

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"math/big"
	"os"
	"strings"
)

// Server builds the configuration for a listener that admits only holders of a
// certificate from this CA. revokedFile may be empty; when it is not, it is
// read on every handshake, so revoking takes effect without a restart.
func Server(certFile, keyFile, caFile, revokedFile string, onAccept func(cn string, serial *big.Int)) (*tls.Config, error) {
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("server certificate: %w", err)
	}
	pool, err := pool(caFile)
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    pool,
		VerifyPeerCertificate: func(_ [][]byte, chains [][]*x509.Certificate) error {
			if len(chains) == 0 || len(chains[0]) == 0 {
				return errors.New("no verified client certificate")
			}
			peer := chains[0][0]
			if Revoked(revokedFile, peer.SerialNumber) {
				return fmt.Errorf("certificate %q (serial %s) is revoked",
					peer.Subject.CommonName, peer.SerialNumber)
			}
			if onAccept != nil {
				onAccept(peer.Subject.CommonName, peer.SerialNumber)
			}
			return nil
		},
	}, nil
}

// Client builds the configuration for calling another service: our certificate
// going out, theirs checked against the same CA coming back.
func Client(certFile, keyFile, caFile string) (*tls.Config, error) {
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("client certificate: %w", err)
	}
	p, err := pool(caFile)
	if err != nil {
		return nil, err
	}
	return &tls.Config{RootCAs: p, Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}, nil
}

func pool(caFile string) (*x509.CertPool, error) {
	pem, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("CA certificate: %w", err)
	}
	p := x509.NewCertPool()
	if !p.AppendCertsFromPEM(pem) {
		return nil, errors.New("CA certificate: nothing usable in " + caFile)
	}
	return p, nil
}

// Revoked reads the serial list fresh every time: a revocation must take
// effect at once, and a file that cannot be read means nothing is revoked
// rather than everything.
func Revoked(path string, serial *big.Int) bool {
	if path == "" || serial == nil {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	want := serial.String()
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == want {
			return true
		}
	}
	return false
}
