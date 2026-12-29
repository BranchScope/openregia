package core

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"strings"
	"syscall"
)

// Explain traduce gli errori di rete più comuni in una frase che aiuta a risolverli.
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
		return "Non trovo il server «" + dns.Name + "»: controlla l'indirizzo"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "Il server c'è ma non accetta connessioni su quella porta"
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return "Il server non è raggiungibile"
	case errors.As(err, &cert), errors.As(err, &auth), errors.As(err, &host):
		return "Il certificato di sicurezza del server non è valido"
	case strings.Contains(err.Error(), "unable to authenticate"):
		return "Il server non accetta questo nome utente o questa password"
	case errors.As(err, &to) && to.Timeout():
		return "Il server non ha risposto in tempo"
	}
	return err.Error()
}
