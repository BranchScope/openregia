package core

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"strings"
	"syscall"

	"openregia/internal/i18n"
)

// Explain turns the most common network errors into a sentence that helps solve them.
func Explain(err error) string {
	var (
		dns  *net.DNSError
		to   net.Error
		cert *tls.CertificateVerificationError
		auth x509.UnknownAuthorityError
		host x509.HostnameError
	)
	switch {
	case err == nil:
		return ""
	case errors.As(err, &dns):
		return i18n.Note("Can't find the server “{name}”: check the address", dns.Name)
	case errors.Is(err, syscall.ECONNREFUSED):
		return i18n.Note("The server is there but doesn't accept connections on that port")
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return i18n.Note("The server can't be reached")
	case errors.As(err, &cert), errors.As(err, &auth), errors.As(err, &host):
		return i18n.Note("The server's security certificate isn't valid")
	case strings.Contains(err.Error(), "unable to authenticate"):
		return i18n.Note("The server doesn't accept this username or password")
	case errors.As(err, &to) && to.Timeout():
		return i18n.Note("The server didn't answer in time")
	}
	return i18n.Pack(err)
}
