package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// selfSigned loads the test certificate from dir, or creates one that names
// this machine's host name and addresses. For test installations only.
func selfSigned(dir string) (tls.Certificate, error) {
	certFile, keyFile := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if c, err := tls.LoadX509KeyPair(certFile, keyFile); err == nil {
		return c, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return tls.Certificate{}, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	host, _ := os.Hostname()
	tpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "Torhaus test " + host},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().AddDate(1, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"localhost", host, host + ".local", host + ".fritz.box"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.IsGlobalUnicast() {
				tpl.IPAddresses = append(tpl.IPAddresses, n.IP)
			}
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	kb, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return tls.Certificate{}, err
	}
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		return tls.Certificate{}, err
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), 0o600); err != nil {
		return tls.Certificate{}, err
	}
	return tls.LoadX509KeyPair(certFile, keyFile)
}

// ---- the installation's own CA ------------------------------------------------

// clientCertAuth builds the TLS config for a listener that accepts only clients
// holding a certificate from this installation's CA.
//
// Why a client certificate at all: a password travels — it can be read over a
// shoulder, copied out of a password manager, phished. A client certificate
// cannot be used without the key file that goes with it, every one of them has
// a name we chose, and any single one can be taken away without touching the
// others.
//
// Revocation is a file of serial numbers, read on every handshake. No CRL
// distribution, no OCSP responder, nothing to be unreachable at the wrong
// moment: the listener either sees the serial in the file or it does not.
func clientCertAuth(certFile, keyFile, caFile, revokedFile string) (*tls.Config, error) {
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("server certificate: %w", err)
	}
	caPEM, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("CA certificate: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("CA certificate: nothing usable in " + caFile)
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
			if revoked(revokedFile, peer.SerialNumber) {
				logJSON("client_cert_refused", "reason", "revoked",
					"cn", peer.Subject.CommonName, "serial", peer.SerialNumber.String())
				return fmt.Errorf("client certificate %s (serial %s) is revoked",
					peer.Subject.CommonName, peer.SerialNumber)
			}
			logJSON("client_cert_accepted", "cn", peer.Subject.CommonName,
				"serial", peer.SerialNumber.String(), "until", peer.NotAfter.Format(time.RFC3339))
			return nil
		},
	}, nil
}

// revoked reads the serial list fresh every time: revoking must take effect at
// once, without restarting anything.
func revoked(path string, serial *big.Int) bool {
	if path == "" || serial == nil {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false // no list, nothing revoked
	}
	want := serial.String()
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == want {
			return true
		}
	}
	return false
}
