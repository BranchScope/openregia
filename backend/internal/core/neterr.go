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
		said *i18n.Message
	)
	switch {
	case err == nil:
		return ""
	case errors.As(err, &said): // already written for people
		return i18n.Pack(said)
	case errors.As(err, &dns):
		return i18n.Note("cant_find_the_server_name_check", "name", dns.Name)
	case errors.Is(err, syscall.ECONNREFUSED):
		return i18n.Note("the_server_is_there_but_doesnt")
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return i18n.Note("the_server_cant_be_reached")
	case errors.As(err, &cert), errors.As(err, &auth), errors.As(err, &host):
		return i18n.Note("the_servers_security_certificate_isnt_valid")
	case strings.Contains(err.Error(), "unable to authenticate"):
		return i18n.Note("the_server_doesnt_accept_this_username")
	case errors.As(err, &to) && to.Timeout():
		return i18n.Note("the_server_didnt_answer_in_time")
	}
	return i18n.Pack(err)
}
