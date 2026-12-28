package app

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"net"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
)

func (s *TLSController) pair(v tlsCredential) (api.DeviceTLSEndpoint, *tls.Certificate, string) {
	ep := api.DeviceTLSEndpoint{Source: v.Source, Listen: v.Listen, KeyRef: v.KeyRef}
	var pair *tls.Certificate
	switch v.Source {
	case "disabled":
		return ep, nil, "verified"
	case "host":
		ep.Listen = s.HostListen
		pair = s.HostPair
		if pair == nil {
			return ep, nil, "missing_preset"
		}
	case "console":
		p, err := tls.X509KeyPair(v.Certificate, v.PrivateKey)
		if err != nil || p.Leaf == nil {
			return ep, nil, "key_mismatch"
		}
		pair = &p
	default:
		return ep, nil, "invalid"
	}
	leaf := pair.Leaf
	sum := sha256.Sum256(leaf.Raw)
	ep.Fingerprint = hex.EncodeToString(sum[:])
	ep.NotBefore, ep.NotAfter = leaf.NotBefore.UnixMilli(), leaf.NotAfter.UnixMilli()
	ep.Domains = append(ep.Domains, leaf.DNSNames...)
	for _, ip := range leaf.IPAddresses {
		ep.Domains = append(ep.Domains, ip.String())
	}
	now := time.Now()
	if !now.Before(leaf.NotAfter) {
		return ep, nil, "expired"
	}
	if now.Before(leaf.NotBefore) {
		return ep, nil, "early"
	}
	name := v.ServerName
	if name == "" && len(ep.Domains) > 0 {
		name = ep.Domains[0]
		if strings.HasPrefix(name, "*.") {
			name = "device" + name[1:]
		}
	}
	if name == "" || leaf.VerifyHostname(name) != nil {
		return ep, nil, "hostname"
	}
	ep.ServerName = name
	// Check the supplied chain in order. TLS clients still need to trust
	// the issuer independently; this local trial does not change trust roots.
	parent := leaf
	for _, der := range pair.Certificate[1:] {
		issuer, err := x509.ParseCertificate(der)
		if err != nil || parent.CheckSignatureFrom(issuer) != nil || now.Before(issuer.NotBefore) || !now.Before(issuer.NotAfter) {
			return ep, nil, "chain"
		}
		parent = issuer
	}
	if !handshake(pair, name, parent) {
		return ep, nil, "handshake"
	}
	return ep, pair, "verified"
}

// A full TLS 1.3 handshake on a private pipe verifies that this exact key can
// serve the selected identity. Never dial the operator-provided server name.
func handshake(pair *tls.Certificate, name string, issuer *x509.Certificate) bool {
	left, right := net.Pipe()
	defer left.Close()
	defer right.Close()
	deadline := time.Now().Add(3 * time.Second)
	_ = left.SetDeadline(deadline)
	_ = right.SetDeadline(deadline)
	roots := x509.NewCertPool()
	roots.AddCert(issuer)
	client := tls.Client(left, &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots, ServerName: name})
	server := tls.Server(right, &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{*pair}, SessionTicketsDisabled: true})
	done := make(chan error, 1)
	go func() { done <- server.Handshake() }()
	if client.Handshake() != nil {
		return false
	}
	return <-done == nil
}
