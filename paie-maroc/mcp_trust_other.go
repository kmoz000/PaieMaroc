//go:build !darwin && !windows

package main

import (
	"context"
	"crypto/x509"
	"errors"
)

var errMCPTrustManual = errors.New("sous Linux, ajoutez le certificat exporté vous-même : copiez-le dans /usr/local/share/ca-certificates/ (extension .crt) puis lancez « sudo update-ca-certificates »")

func (systemTrustStore) Install(context.Context, string, *x509.Certificate) error {
	return errMCPTrustManual
}

func (systemTrustStore) Remove(context.Context, string, *x509.Certificate) error {
	return errors.New("sous Linux, retirez le certificat de /usr/local/share/ca-certificates/ puis lancez « sudo update-ca-certificates --fresh »")
}
